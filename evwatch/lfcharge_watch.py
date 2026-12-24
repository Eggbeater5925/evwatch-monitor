"""
lfcharge_watch.py — 雷风充电（lfcharge.com，小程序「户外充电」）充电桩监控

盯的是「这一单有没有在充、充了多少、花了多少」，到点自动结束。
与麦希充 / 荟铭 / 充电啦同一套推送、CSV、状态文件约定。

这家最省心的地方：**不需要 token**。抓包里 137 个请求的 token 字段全是空字符串，
所有接口只认 data 里的 userId —— 配一次 user_id 就永久有效，没有续期这回事。

计费模型（用 6 笔实测订单反推，全部吻合到 0.01 元）：
  * 电费 = 度数 × 0.8 元/度
  * 服务费按功率档、以「元/小时」计：0-40W 0.2 / 41-200W 0.45 / 201-400W 0.65 /
    401-600W 0.8 / 601-1000W 1.6 / 1001-1500W 2.3
  * **没有免费时长**（4.5 分钟那单也收了 0.2 元）
  * 服务费按**实际秒数**算，合计四舍五入到 0.1 元（settlingVolume=10 分）
  * 余额预付、结束多退少补：payMoney 是预付，actualMoney 才是实扣

用法：
  python evwatch/lfcharge_watch.py ping               # 验 userId + 余额 + 当前订单
  python evwatch/lfcharge_watch.py status             # 在充看实时数据，不在看最近一单
  python evwatch/lfcharge_watch.py orders             # 最近订单
  python evwatch/lfcharge_watch.py once               # 一份完整快照（JSON）
  python evwatch/lfcharge_watch.py fee [--order-no X] # 费用拆分 + 模型反算
  python evwatch/lfcharge_watch.py stop [--confirm]   # 结束当前充电（不加 --confirm 只试运行）
  python evwatch/lfcharge_watch.py watch --interval 300 --interval-active 60
  python evwatch/lfcharge_watch.py sim                # 离线看消息文案，不联网
"""
from __future__ import annotations

import argparse
import json
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from evwatch import lfcharge as lf  # noqa: E402
from evwatch import paths  # noqa: E402
from evwatch.csvsink import CsvSink  # noqa: E402
from evwatch.net import describe as net_describe  # noqa: E402
from evwatch.notify import push as push_any  # noqa: E402

HEADER = ['ts', 'orderNo', 'active', 'orderStatus', 'elapsed_min',
          'power', 'voltage', 'current', 'quantity', 'estCost', 'actualMoney']

TAG = '【电池充电桩·雷风】'

DEFAULT_MAX_POWER = 1500.0      # 费率表最高档 1001-1500W
DEFAULT_ELECTRICITY = 0.8


# ────────────────────────── 小工具 ──────────────────────────

def rotate_csv_if_needed(path: str, header: list[str]) -> None:
    """表头换了就把旧文件挪走，别让两种列混在一个文件里"""
    if not os.path.exists(path) or os.path.getsize(path) == 0:
        return
    try:
        first = open(path, encoding='utf-8').readline().strip()
    except Exception:
        return
    if first != ','.join(header):
        bak = path + '.old'
        try:
            os.replace(path, bak)
            print(f'   CSV 表头变了，旧文件已转存 {bak}')
        except Exception as e:
            print(f'   旧 CSV 转存失败：{e}')


def _money(v) -> str:
    return f'¥{v:.2f}' if isinstance(v, (int, float)) else '未知'


def _f(v):
    try:
        return float(v)
    except (TypeError, ValueError):
        return None


def elapsed_minutes(s: dict, now: float | None = None) -> int | None:
    """已充分钟数：结束后优先用接口的 theChargingTime；在充用 startTime（毫秒）算到 now"""
    if not s.get('active') and s.get('minutes') is not None:
        return s['minutes']
    secs = lf.elapsed_seconds(s, now)
    if not s.get('startTime'):
        return s.get('minutes')
    return int(secs // 60)


def read_battery(path: str, max_age: float = 300) -> dict | None:
    """读小哈电池日志最后一行，返回 {soc, current, age}；读不到/过期返回 None。"""
    if not path or not os.path.exists(path):
        return None
    try:
        with open(path, encoding='utf-8') as fh:
            lines = fh.readlines()[-20:]
    except OSError:
        return None
    for line in reversed(lines):
        q = line.strip().split(',')
        if len(q) < 6 or q[0] == 'ts':
            continue
        try:
            ts = int(float(q[0])); soc = int(float(q[2]))
            cur = float(q[4]) if q[4] else 0.0
        except (ValueError, IndexError):
            continue
        age = time.time() - ts
        if age > max_age:
            return None
        return {'soc': soc, 'current': cur, 'age': age}
    return None


def push(cfg: dict, text: str, args) -> bool:
    if getattr(args, 'dry_run', False):
        print('   [dry-run] 不发送')
        return False
    return push_any(
        text,
        dingtalk_webhook=getattr(args, 'dingtalk', None) or cfg.get('dingtalk_webhook'),
        dingtalk_secret=getattr(args, 'dingtalk_secret', None) or cfg.get('dingtalk_secret'),
        wecom_webhook=getattr(args, 'webhook', None),
    )


# ────────────────────────── 费率 / 文案 ──────────────────────────

def load_rules(cfg: dict) -> dict:
    """取站点计费规则（QuerySateService → chargingRulesVO），取不到用实测默认值。"""
    qr = str(cfg.get('device_qr_no') or '').strip()
    base = {'electricity': float(cfg.get('electricity') or DEFAULT_ELECTRICITY),
            'rates': [], 'settling': 0.1, 'name': '', 'rules_id': None}
    if not qr:
        return base
    try:
        site = lf.site_info(qr)
    except Exception as e:  # noqa: BLE001
        print(f'   费率查询失败（用默认值）：{e}')
        return base
    rules = lf.parse_rules(site)
    if cfg.get('electricity'):
        rules['electricity'] = float(cfg['electricity'])
    return rules


def fee_bits(s: dict) -> str:
    """一句话费用：实扣/估算 + 电费 + 服务费"""
    amt = s.get('actualMoney') if not s.get('active') else None
    if amt is None:
        amt = s.get('estCost') if s.get('estCost') is not None else s.get('actualMoney')
    parts = []
    ca = s.get('chargeCost')
    sa = s.get('serviceFee')
    if ca is None:
        ca = s.get('estElec')
    if sa is None:
        sa = s.get('estService')
    if ca is not None:
        parts.append(f'电费 {_money(ca)}')
    if sa is not None:
        parts.append(f'服务费 {_money(sa)}')
    return f'合计 {_money(amt)}' + ('（' + ' + '.join(parts) + '）' if parts else '')


def start_text(s: dict, rules: dict) -> str:
    bits = [f"订单 {s.get('orderNo')}"]
    if s.get('station'):
        bits.append(str(s['station']))
    if s.get('power') is not None:
        bits.append(f"当前 {s['power']:.0f}W")
    rates = rules.get('rates') or []
    if rates:
        lo = min(r['cost'] for r in rates)
        hi = max(r['cost'] for r in rates)
        svc = f'服务费按功率档 {lo:g}~{hi:g} 元/时（无免费时长）'
    else:
        svc = '服务费按功率档（无免费时长）'
    return (f"{TAG}开始充电：{'，'.join(bits)}。电费 {rules.get('electricity', 0.8):g} 元/度 + "
            f"{svc}，合计四舍五入到 0.1 元")


def end_text(s: dict) -> str:
    bits = [f"订单 {s.get('orderNo')}"]
    reason = s.get('stopReasonText') or ''
    bits.append(f"原因：{reason or '未知'}")
    m = elapsed_minutes(s)
    if m is not None:
        bits.append(f"时长 {m} 分")
    if s.get('quantity') is not None:
        bits.append(f"用电 {s['quantity']:.3f} 度")
    bits.append(fee_bits(s))
    if s.get('payMoney') is not None and s.get('actualMoney') is not None:
        diff = round(s['payMoney'] - s['actualMoney'], 2)
        if diff > 0.001:
            bits.append(f"预付 {_money(s['payMoney'])} 退 {_money(diff)}")
    return f'{TAG}充电结束：' + '，'.join(bits)


def progress_text(s: dict, el: int | None) -> str:
    extra = f"{s['power']:.0f}W，" if s.get('power') is not None else ''
    q = s.get('quantity')
    cost = s.get('actualMoney') if not s.get('active') else None
    if cost is None:
        cost = s.get('estCost') if s.get('estCost') is not None else s.get('actualMoney')
    return (f"{TAG}充电中 {el if el is not None else 0} 分钟，{extra}"
            f"已充 {(q or 0):.3f} 度，{_money(cost or 0)}（订单 {s.get('orderNo')}）")


def over_power_text(s: dict, limit: float) -> str:
    return (f"{TAG}功率 {s.get('power') or 0:.0f}W 达到桩额定 {limit:.0f}W —— "
            f"费率最高档只到 1500W，超过可能被桩限流/断电。把充电器电流降一档"
            f"（订单 {s.get('orderNo')}）")


def idle_text(s: dict) -> str:
    return (f"{TAG}已计费但没充上电：订单 {s.get('orderNo')} 功率 0W，"
            f"已过 {elapsed_minutes(s) or 0} 分钟。检查充电器有没有插好/被拔，"
            f"否则白占着订单")


# ────────────────────────── 状态 ──────────────────────────

class LfState:
    """喂快照，吐该推什么。状态落盘，重启不重推。"""

    def __init__(self, state_path: str | None = None):
        self.active: bool | None = None
        self.order_no: str | None = None
        self.order_id: str | None = None
        self.started_at: int | None = None
        self.noload_alerted = False
        self.over_power_alerted = False
        self.soc_warned = False
        self.stop_fail = 0
        self.last_end_no: str | None = None
        self.state_path = state_path
        self._load()

    def _load(self):
        if not self.state_path or not os.path.exists(self.state_path):
            return
        try:
            d = json.load(open(self.state_path, encoding='utf-8'))
            self.active = d.get('active')
            self.order_no = d.get('order_no')
            self.order_id = d.get('order_id')
            self.started_at = d.get('started_at')
            self.noload_alerted = bool(d.get('noload_alerted'))
            self.over_power_alerted = bool(d.get('over_power_alerted'))
            self.soc_warned = bool(d.get('soc_warned'))
            self.stop_fail = int(d.get('stop_fail') or 0)
            self.last_end_no = d.get('last_end_no')
        except Exception:
            pass

    def save(self):
        if not self.state_path:
            return
        try:
            json.dump({'active': self.active, 'order_no': self.order_no,
                       'order_id': self.order_id, 'started_at': self.started_at,
                       'noload_alerted': self.noload_alerted,
                       'over_power_alerted': self.over_power_alerted,
                       'soc_warned': self.soc_warned,
                       'stop_fail': self.stop_fail,
                       'last_end_no': self.last_end_no},
                      open(self.state_path, 'w', encoding='utf-8'), ensure_ascii=False)
        except Exception:
            pass

    def reset_round(self, no: str | None, oid: str | None, ts: int):
        self.order_no, self.order_id = no, oid
        self.started_at = ts
        self.noload_alerted = self.over_power_alerted = self.soc_warned = False
        self.stop_fail = 0


_UNSET = object()


def stop_reason(s: dict, el: int | None, args, st: LfState | None = None,
                bat=_UNSET) -> str | None:
    """要不要自动停。返回原因；None = 继续充

    bat：外部已经读过电池日志就传进来（None = 读不到/过期），避免重复读盘；
    不传则自己读（selftest / 老调用方式）。
    """
    if getattr(args, 'no_auto_stop', False):
        return None
    soc_cap = getattr(args, 'soc_cap', 0) or 0
    if soc_cap > 0:
        if bat is _UNSET:
            bat = read_battery(getattr(args, 'battery_csv', ''), getattr(args, 'battery_max_age', 300))
        if bat and bat['soc'] >= soc_cap:
            return (f"电池 SOC {bat['soc']}% ≥ {soc_cap:g}%"
                    f"（{bat['current']:.1f}A；桩端 {(s.get('power') or 0):.0f}W）")
    mm = getattr(args, 'max_minutes', 0) or 0
    if mm and el is not None and el >= mm:
        return f"已充 {el} 分钟 ≥ 上限 {mm:g} 分钟"
    mc = getattr(args, 'max_cost', 0) or 0
    cost = s.get('actualMoney') if s.get('actualMoney') is not None else s.get('estCost')
    if mc and (cost or 0) >= mc:
        return f"费用 {_money(cost)} ≥ 上限 {_money(mc)}"
    return None


# ────────────────────────── 配置 ──────────────────────────

def load_config(path: str, fallback: str | None = None) -> dict:
    """主配置 config/lfcharge.json；fallback（session.json）提供钉钉。"""
    cfg: dict = {}
    if fallback and os.path.exists(fallback):
        try:
            sess = json.load(open(fallback, encoding='utf-8'))
        except Exception as e:
            print(f'{fallback} 读不了：{e}')
        else:
            cfg.update({k: v for k, v in sess.items() if k.startswith('dingtalk')})
    if os.path.exists(path):
        try:
            cfg.update(json.load(open(path, encoding='utf-8')))
        except Exception as e:
            print(f'{path} 读不了：{e}')
    return cfg


# ────────────────────────── 展示 ──────────────────────────

def print_snapshot(s: dict) -> None:
    if s.get('idle'):
        print('当前没有在充订单')
        return
    state = '充电中' if s.get('active') else '已结束'
    print(f"订单 {s.get('orderNo')}  {state}")
    if s.get('station'):
        print(f"  站点   : {s.get('station')}")
    if s.get('startTime'):
        print(f"  时段   : {lf.fmt_ts(s.get('startTime'))} → {lf.fmt_ts(s.get('endTime')) or '…'}")
    m = elapsed_minutes(s)
    if m is not None:
        print(f"  已充   : {m} 分钟")
    if s.get('power') is not None:
        extra = ''
        if s.get('voltage') is not None:
            extra += f"  电压 {s['voltage']:.1f}V"
        if s.get('current') is not None:
            extra += f"  电流 {s['current']:.2f}A(电池侧)"
        print(f"  功率   : {s['power']:.1f}W{extra}")
    if s.get('quantity') is not None:
        print(f"  电量   : {s['quantity']:.3f} 度")
    if s.get('actualMoney') is not None:
        print(f"  实扣   : {_money(s.get('actualMoney'))}"
              f"（电费 {_money(s.get('chargeCost'))} + 服务费 {_money(s.get('serviceFee'))}）")
        if s.get('payMoney') is not None:
            print(f"  预付   : {_money(s.get('payMoney'))}")
    if s.get('estCost') is not None:
        print(f"  估算   : {_money(s.get('estCost'))}（电费 {_money(s.get('estElec'))} + "
              f"服务费 {_money(s.get('estService'))}）")
    if not s.get('active'):
        print(f"  结束   : {s.get('stopReasonText') or '未知'}"
              f"（endCode={s.get('endCode')} endSource={s.get('endSource')}）")


def fee_lines(s: dict, rules: dict | None) -> list[str]:
    """把电费/服务费拆成几行，能反算就反算"""
    out = []
    q = s.get('quantity')
    ca, sa = s.get('chargeCost'), s.get('serviceFee')
    amt = s.get('actualMoney')
    if ca is None and s.get('estElec') is not None:
        ca = s.get('estElec')
    if sa is None and s.get('estService') is not None:
        sa = s.get('estService')
    if amt is None:
        amt = s.get('estCost')
    if ca is not None:
        line = f"电费   {_money(ca)}"
        if q and (rules or {}).get('electricity'):
            line += f"（{q:.3f} 度 × {rules['electricity']:g} 元/度 = {q * rules['electricity']:.4f}）"
        out.append(line)
    if sa is not None:
        line = f"服务费 {_money(sa)}"
        hourly = s.get('estHourly')
        secs = lf.elapsed_seconds(s)
        if hourly and secs:
            desc = lf.hourly_rate_for(s.get('power'), (rules or {}).get('rates') or [])[1]
            line += (f"（{desc} → {secs} 秒 = {secs / 3600:.4f} 小时 × {hourly:g} 元/时"
                     f" = {hourly * secs / 3600:.4f}）")
        out.append(line)
    step = (rules or {}).get('settling') or 0.1
    out.append(f"合计   {_money(amt)}（四舍五入到 {step:g} 元）")
    if s.get('payMoney') is not None and amt is not None:
        diff = round((s['payMoney'] or 0) - amt, 2)
        out.append(f"预付   {_money(s['payMoney'])} → 实扣 {_money(amt)}，"
                   f"{'退' if diff >= 0 else '补'} {_money(abs(diff))}")
    return out


# ────────────────────────── 命令 ──────────────────────────

def cmd_ping(args, cfg: dict) -> int:
    uid = cfg.get('user_id')
    if not uid:
        print('配置缺 user_id（config/lfcharge.json）')
        return 2
    try:
        u = lf.user_info(uid, str(cfg.get('open_id') or ''))
        print(f'userId : {uid}')
        print(f'余额   : {_money(lf.money(u.get("accountRemainingSum")))}'
              f'（冻结 {_money(lf.money(u.get("freezeFee")))}）')
        o = lf.current_order(uid, str(cfg.get('open_id') or ''))
        if o:
            print(f'当前   : 充电中 订单 {lf.order_no(o)}')
        else:
            print('当前   : 没有在充订单')
        rules = load_rules(cfg)
        if rules.get('rates'):
            lo = min(r['cost'] for r in rules['rates'])
            hi = max(r['cost'] for r in rules['rates'])
            print(f'费率   : 电费 {rules["electricity"]:g} 元/度，服务费 {lo:g}~{hi:g} 元/时'
                  f'（{rules.get("name") or "站点规则"}）')
        return 0
    except lf.LfError as e:
        print(f'失败: {e}')
        return 1


def cmd_status(args, cfg: dict) -> int:
    uid = cfg.get('user_id')
    rules = load_rules(cfg)
    try:
        o = lf.current_order(uid, str(cfg.get('open_id') or ''))
        if o:
            s = lf.snapshot(uid, str(cfg.get('open_id') or ''), order=o, rules=rules)
        else:
            s = lf.snapshot(uid, str(cfg.get('open_id') or ''), rules=rules)
            if s.get('idle'):
                last = lf.last_order(uid)
                if last:
                    s = lf.snapshot(uid, str(cfg.get('open_id') or ''), order=last, rules=rules)
                    s['active'] = False
        print_snapshot(s)
        return 0
    except lf.LfError as e:
        print(f'失败: {e}')
        return 1


def cmd_fee(args, cfg: dict) -> int:
    uid = cfg.get('user_id')
    rules = load_rules(cfg)
    try:
        o = None
        if getattr(args, 'order_no', None):
            o = lf.order_status(args.order_no)
            if not o:
                print('查不到这个订单')
                return 1
        else:
            cur = lf.current_order(uid, str(cfg.get('open_id') or ''))
            o = cur or lf.last_order(uid)
        if not o:
            print('没有订单')
            return 1
        s = lf.snapshot(uid, str(cfg.get('open_id') or ''), order=o, rules=rules)
        print(f"订单 {s.get('orderNo')}  {s.get('station') or ''}")
        print(f"  时段 : {lf.fmt_ts(s.get('startTime'))} → {lf.fmt_ts(s.get('endTime')) or '…'}"
              f"（{s.get('minutes') or 0} 分钟 / {int(lf.elapsed_seconds(s))} 秒）")
        print(f"  电量 : {(s.get('quantity') or 0):.3f} 度   功率 {s.get('power') or 0:.1f}W")
        for line in fee_lines(s, rules):
            print('  ' + line)
        return 0
    except lf.LfError as e:
        print(f'失败: {e}')
        return 1


def cmd_orders(args, cfg: dict) -> int:
    try:
        for r in lf.orders(cfg.get('user_id'), str(cfg.get('open_id') or ''), page_size=10):
            print(f"{r.get('orderSerialNumber') or r.get('orderId')}  {lf.fmt_ts(r.get('startTime'))}"
                  f"  {(lf.money(r.get('actualMoney')) or 0):.2f} 元  "
                  f"{(lf.kwh(r) or 0):.3f} 度  {r.get('theChargingTime') or 0} 分  "
                  f"{lf.ORDER_STATUS.get(str(r.get('orderStatus')), r.get('orderStatus'))}")
        return 0
    except lf.LfError as e:
        print(f'失败: {e}')
        return 1


def cmd_stop(args, cfg: dict) -> int:
    uid = cfg.get('user_id')
    try:
        o = lf.current_order(uid, str(cfg.get('open_id') or ''))
        if not o:
            print('当前没有在充订单')
            return 0
        ono = lf.order_no(o)
        params = {
            'gatewayMac': o.get('gatewayMac') or cfg.get('gateway_mac') or '',
            'deviceNo': o.get('deviceNo') or cfg.get('device_no') or '',
            'deviceNumber': str(o.get('deviceNumber') or cfg.get('device_number') or '01'),
            'plugNumber': str(cfg.get('plug_number') or '00'),
            'plugSwitch': str(cfg.get('plug_switch') or '00'),
            'taskNo': ono,
        }
        print('结束充电参数：')
        for k, v in params.items():
            print(f'  {k}: {v}')
        if not args.confirm:
            print('（试运行：加 --confirm 才真的停）')
            return 0
        d = lf.stop_charge(**params)
        print(f"已发送停止：orderStatus={d.get('orderStatus')} endCode={d.get('endCode')}")
        time.sleep(3)
        chk = lf.order_status(ono)
        print('复查：' + ('已结束' if str(chk.get('orderStatus')) == '2' else '还没结束，下一轮再看'))
        return 0
    except lf.LfError as e:
        print(f'失败: {e}')
        return 1


def cmd_sim(args) -> int:
    """离线演示推送文案（不联网、不推送）"""
    rules = {'electricity': 0.8, 'settling': 0.1, 'name': '演示费率', 'rates': [
        {'start': 0, 'end': 40, 'cost': 0.2}, {'start': 41, 'end': 200, 'cost': 0.45},
        {'start': 201, 'end': 400, 'cost': 0.65}, {'start': 401, 'end': 600, 'cost': 0.8},
        {'start': 601, 'end': 1000, 'cost': 1.6}, {'start': 1001, 'end': 1500, 'cost': 2.3}]}
    t0 = int((time.time() - 3600) * 1000)
    start = {'orderNo': 'P-DEMO-0001', 'station': '演示站点', 'power': 748.0,
             'active': True, 'startTime': t0}
    print('— 开始充电\n' + start_text(start, rules))
    mid = dict(start, power=748.0, quantity=0.76, estCost=1.48, estElec=0.61,
               estService=0.87, estHourly=1.6)
    print('\n— 充电中 60 分钟\n' + progress_text(mid, 60))
    print('\n— 功率过 1500W\n' + over_power_text(dict(start, power=1580), 1500))
    done = {'orderNo': 'P-DEMO-0001', 'orderStatus': '2', 'startTime': t0, 'endTime': t0 + 7378000,
            'active': False, 'minutes': 123, 'quantity': 1.537, 'chargeCost': 1.22,
            'serviceFee': 3.28, 'actualMoney': 4.50, 'payMoney': 5.00,
            'endCode': '03', 'stopReasonText': lf.end_text({'endCode': '03'})}
    print('\n— 充电结束\n' + end_text(done))
    print('\n（以上只是文案演示，没有发送任何请求）')
    return 0


# ────────────────────────── watch ──────────────────────────

def cmd_watch(args, cfg: dict) -> int:
    uid = cfg.get('user_id')
    if not uid:
        print('配置缺 user_id（config/lfcharge.json）')
        return 2
    open_id = str(cfg.get('open_id') or '')
    rotate_csv_if_needed(args.csv, HEADER)
    paths.ensure_dirs()
    sink = CsvSink(args.csv, HEADER)
    st = LfState(args.state)
    auto_stop = not args.no_auto_stop

    print(f'===== {time.strftime("%Y-%m-%d %H:%M:%S")} 雷风充电监控启动 =====')
    print(f'解释器 : {sys.executable}')
    print(f'userId : {uid}（不需要 token，永久有效）')
    print(f'轮询   : 空闲 {args.interval}s / 充电中 {args.interval_active}s')
    caps = []
    if args.soc_cap:
        caps.append(f'电池 SOC ≥{args.soc_cap:g}%')
    if args.max_minutes:
        caps.append(f'时长 ≥{args.max_minutes:g} 分钟')
    if args.max_cost:
        caps.append(f'费用 ≥{_money(args.max_cost)}')
    print('自动停 : ' + ('已关闭（--no-auto-stop，只监听）' if not auto_stop
                         else (' / '.join(caps) if caps else '只在桩自己结束时通知')))
    print(f'进度   : 每 {args.progress_min} 分钟一条' if args.progress_min else '进度   : 不推送')
    print(f'推送   : {"钉钉" if (args.dingtalk or cfg.get("dingtalk_webhook")) else "未配置"}')
    print(f'CSV    : {os.path.abspath(args.csv)}')

    rules = load_rules(cfg)
    if rules.get('rates'):
        lo = min(r['cost'] for r in rules['rates'])
        hi = max(r['cost'] for r in rules['rates'])
        print(f'费率   : 电费 {rules["electricity"]:g} 元/度，服务费 {lo:g}~{hi:g} 元/时'
              f'（{rules.get("name") or "站点规则"}）')
    last_beat = time.time()
    last_progress = time.time()
    mode = None
    fail = 0
    stop_attempted: set[str] = set()

    while True:
        nap = args.interval
        try:
            snap = lf.snapshot(uid, open_id, rules=rules)
            now = time.time()

            if snap.get('idle'):
                if st.active and st.order_no:
                    # 刚结束：拿最终账单
                    final = fetch_final(uid, open_id, st.order_id, st.order_no, rules)
                    if final is not None:
                        print(f'{time.strftime("%H:%M:%S")}  · {end_text(final)}')
                        push(cfg, end_text(final), args)
                    st.active = False
                    st.last_end_no = st.order_no
                    st.order_no = st.order_id = None
                    st.save()
                elif st.active is None:
                    st.active = False
                    st.save()
                sink.write([int(time.time()), None, 0, None, None, None, None, None,
                            None, None, None])
                if mode != 'idle':
                    mode = 'idle'
                    print(f'{time.strftime("%H:%M:%S")}  · 空闲（没有在充订单）')
                nap = args.interval
                time.sleep(nap)
                continue

            # 在充
            ono = snap.get('orderNo') or ''
            oid = snap.get('orderId') or ''
            if ono != st.order_no:
                st.reset_round(ono, oid, snap['ts'])
                last_progress = now
                mode = 'charging'
                print(f'{time.strftime("%H:%M:%S")}  · 开始充电  订单 {ono}'
                      f'  {snap.get("station") or ""}')
                msg = start_text(snap, rules)
                print('   -> ' + msg)
                push(cfg, msg, args)
            st.active = True
            st.save()

            el = elapsed_minutes(snap, now)
            sink.write([int(time.time()), ono, 1, snap.get('orderStatus'), el,
                        snap.get('power'), snap.get('voltage'), snap.get('current'),
                        snap.get('quantity'), snap.get('estCost'), snap.get('actualMoney')])

            # 先算要不要自动停（SOC 读不到要响，不能静默）
            bat = _UNSET
            if auto_stop and args.soc_cap > 0:
                bat = read_battery(args.battery_csv, args.battery_max_age)
                if bat is None:
                    if not st.soc_warned and (now - (st.started_at or now)) >= args.noload_after:
                        st.soc_warned = True
                        msg = (f'{TAG}读不到最新电池 SOC（battery.csv 超过 {args.battery_max_age:g}s 没更新）——'
                               f'SOC 自动停暂时失效，只剩 --max-minutes/--max-cost 兜底（订单 {ono}）')
                        print('   ⚠️ ' + msg)
                        push(cfg, msg, args)
                elif st.soc_warned:
                    st.soc_warned = False
                    print('   · 电池 SOC 数据恢复')
            reason = stop_reason(snap, el, args, st, bat=bat)

            # 功率 0 太久（真没充上 / 桩没上电）；即将因满电自动停时不推，免得误报
            if (not reason and snap.get('power') is not None and (snap.get('power') or 0) <= 0
                    and not st.noload_alerted and st.started_at
                    and now - st.started_at >= args.noload_after):
                st.noload_alerted = True
                print('   → 功率一直 0W')
                push(cfg, idle_text(snap), args)

            # 功率过桩额定
            lim = float(rules.get('max_power') or args.max_power)
            if (snap.get('power') or 0) >= lim and not st.over_power_alerted:
                st.over_power_alerted = True
                print(f'   → 功率 {snap.get("power")}W ≥ 桩额定 {lim:g}W')
                push(cfg, over_power_text(snap, lim), args)

            if args.progress_min and now - last_progress >= args.progress_min * 60:
                last_progress = now
                msg = progress_text(snap, el)
                print(f'{time.strftime("%H:%M:%S")}  · {msg}')
                push(cfg, msg, args)

            if args.heartbeat and now - last_beat >= args.heartbeat * 60:
                last_beat = now
                print(f'{time.strftime("%H:%M:%S")}  · 心跳  充电中 {el} 分钟  '
                      f'{snap.get("power") or 0:.0f}W  {_money(snap.get("estCost") or 0)}')

            # 自动停：失败/没生效下一轮继续重试（单次失败不能等于永久放弃）
            if reason and ono not in stop_attempted:
                first_try = (st.stop_fail == 0)
                print(f'   → 自动结束{"：" if first_try else f"（第 {st.stop_fail + 1} 次重试）："}{reason}')
                try:
                    d = lf.stop_charge(
                        gateway_mac=snap.get('gatewayMac') or cfg.get('gateway_mac') or '',
                        device_no=snap.get('deviceNo') or cfg.get('device_no') or '',
                        device_number=str(snap.get('deviceNumber') or cfg.get('device_number') or '01'),
                        plug_number=str(cfg.get('plug_number') or '00'),
                        plug_switch=str(cfg.get('plug_switch') or '00'),
                        task_no=ono,
                    )
                    if first_try:
                        push(cfg, f'{TAG}自动结束充电：{reason}。订单 {ono}，'
                                  f'已充 {el} 分钟，{fee_bits(snap)}', args)
                    ok = str((d or {}).get('orderStatus')) == '2'
                    if not ok:
                        time.sleep(3)
                        try:
                            chk = lf.order_status(ono)
                            ok = str(chk.get('orderStatus')) == '2'
                        except lf.LfError as e2:
                            print(f'   复查接口报错：{e2}（停止指令已发出，下一轮再看）')
                    if ok:
                        stop_attempted.add(ono)
                        st.stop_fail = 0
                        print('   复查：已结束')
                    else:
                        st.stop_fail += 1
                        print(f'   复查：尚未结束（第 {st.stop_fail} 次），下一轮重试')
                        if st.stop_fail in (1, 3) or st.stop_fail % 5 == 0:
                            push(cfg, f'{TAG}自动结束未生效（第 {st.stop_fail} 次）：订单 {ono} '
                                      f'仍在充，下一轮继续重试（想立即停可手动在小程序点结束）', args)
                except lf.LfError as e:
                    st.stop_fail += 1
                    print(f'   停止失败（第 {st.stop_fail} 次）：{e}，下一轮重试')
                    if st.stop_fail in (1, 3) or st.stop_fail % 5 == 0:
                        push(cfg, f'{TAG}自动结束失败（第 {st.stop_fail} 次）：{e}（订单 {ono}）'
                                  f'，下一轮继续重试（想立即停可手动在小程序点结束）', args)
                st.save()

            nap = args.interval_active

        except lf.LfError as e:
            print(f'[{time.strftime("%H:%M:%S")}] 接口报错: {e}')
        except KeyboardInterrupt:
            print('\n已停止')
            return 0
        except Exception as e:  # noqa: BLE001
            fail += 1
            print(f'[{time.strftime("%H:%M:%S")}] 失败: {e}')
            print(f'   [net] 尝试过：{net_describe()}')
            nap = min(args.interval * (2 ** min(fail, 4)), 3600)
        try:
            time.sleep(nap)
        except KeyboardInterrupt:
            print('\n已停止')
            return 0


def fetch_final(uid, open_id: str, oid: str, ono: str, rules: dict | None = None) -> dict | None:
    """结束时拿最终订单：order_detail(orderId) → order_status(orderNo) → last_order → None"""
    o = None
    if oid:
        try:
            o = lf.order_detail(oid)
        except lf.LfError:
            o = None
    if not o and ono:
        try:
            o = lf.order_status(ono)
        except lf.LfError:
            o = None
    if not o:
        try:
            o = lf.last_order(uid)
        except lf.LfError:
            o = None
    if not o:
        return None
    s = lf.snapshot(uid, open_id, order=o, rules=rules)
    s['active'] = False
    s['stopReasonText'] = lf.end_text(o)
    return s


# ────────────────────────── main ──────────────────────────

def main() -> int:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(line_buffering=True)
        except Exception:
            pass

    ap = argparse.ArgumentParser()
    ap.add_argument('cmd', choices=['ping', 'status', 'orders', 'once', 'fee', 'watch', 'sim', 'stop'])
    ap.add_argument('--config', default=paths.config('lfcharge.json'))
    ap.add_argument('--fallback-session', default=paths.config('session.json'))
    ap.add_argument('--interval', type=int, default=300, help='空闲轮询间隔（秒）')
    ap.add_argument('--interval-active', type=int, default=60, help='充电中轮询间隔（秒）')
    ap.add_argument('--csv', default=paths.data('lfcharge.csv'))
    ap.add_argument('--state', default=paths.data('.lfcharge_state.json'))
    ap.add_argument('--heartbeat', type=int, default=30, help='每 N 分钟打一行心跳（0=关闭）')
    ap.add_argument('--progress-min', type=int, default=30, help='每 N 分钟推一条进度（0=不推）')
    ap.add_argument('--soc-cap', type=float, default=100,
                    help='电池 SOC 到 N%% 就停（默认 100=充满；0=关）。读 battery.csv')
    ap.add_argument('--battery-csv', default=paths.data('battery.csv'))
    ap.add_argument('--battery-max-age', type=float, default=300)
    ap.add_argument('--max-minutes', type=float, default=0, help='已充 N 分钟自动停（0=不限）')
    ap.add_argument('--max-cost', type=float, default=0, help='费用到 N 元自动停（0=不限）')
    ap.add_argument('--no-auto-stop', action='store_true', help='只监听，永不自动停')
    ap.add_argument('--noload-after', type=int, default=180, help='功率持续 0W 多少秒后告警')
    ap.add_argument('--max-power', type=float, default=DEFAULT_MAX_POWER,
                    help='桩额定功率（默认 1500W，费率表最高档）')
    ap.add_argument('--dingtalk')
    ap.add_argument('--dingtalk-secret')
    ap.add_argument('--webhook')
    ap.add_argument('--dry-run', action='store_true', help='只打印不推送')
    ap.add_argument('--order-no', help='fee 用：指定订单号（默认最近一单）')
    ap.add_argument('--confirm', action='store_true', help='stop 用：真的执行（不加只试运行）')
    args = ap.parse_args()

    if args.cmd == 'sim':
        return cmd_sim(args)

    cfg = load_config(args.config, args.fallback_session)

    if args.cmd == 'ping':
        return cmd_ping(args, cfg)
    if args.cmd == 'status':
        return cmd_status(args, cfg)
    if args.cmd == 'fee':
        return cmd_fee(args, cfg)
    if args.cmd == 'orders':
        return cmd_orders(args, cfg)
    if args.cmd == 'stop':
        return cmd_stop(args, cfg)
    if args.cmd == 'once':
        uid = cfg.get('user_id')
        try:
            rules = load_rules(cfg)
            s = lf.snapshot(uid, str(cfg.get('open_id') or ''), rules=rules)
            print(json.dumps(s, ensure_ascii=False, indent=2))
            return 0
        except lf.LfError as e:
            print(f'失败: {e}')
            return 1
    if args.cmd == 'watch':
        return cmd_watch(args, cfg)
    print('未知命令')
    return 2


if __name__ == '__main__':
    raise SystemExit(main())
