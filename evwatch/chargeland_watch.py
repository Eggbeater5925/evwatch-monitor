"""
chargeland_watch.py — 充电啦充电桩监控（第三家充电平台，独立进程）

盯的是「这一单有没有在充、充了多少、花了多少」，并且在到点后自动结束。
与麦希充 / 荟铭同一套推送、CSV、状态文件约定。

值得知道的三条规则（都来自桩的 rateTemplate 与 3 笔实测订单）：
  * 电费 1.3 元/度
  * 服务费按功率档、以「元/小时」计：0-300W 0.5 / 300-500 0.7 / 500-700 0.8 /
    700-900 1.0 / 900-1200 1.4
  * **首 60 分钟免服务费**（freeLongtime=60）：15/17 分钟那两单服务费为 0，
    63 分钟那单收 1 小时 1.4 元
  * 桩 maxPower=1200W，超过会被「充电过流」掐断（11-12 三单全是这么结束的）

用法：
  python evwatch/chargeland_watch.py ping               # 验 token + 余额 + 当前订单
  python evwatch/chargeland_watch.py status             # 在充就看实时数据，不在就看最近一单
  python evwatch/chargeland_watch.py orders             # 最近订单
  python evwatch/chargeland_watch.py once               # 一份完整快照（JSON）
  python evwatch/chargeland_watch.py fee [--order-no X] # 费用拆分（电费/服务费/合计）
  python evwatch/chargeland_watch.py stop [--confirm]   # 结束当前充电（不加 --confirm 只试运行）
  python evwatch/chargeland_watch.py login              # 用 openid/unionid + 手机号换新 token
  python evwatch/chargeland_watch.py settoken "<jwt>"   # 手动贴一份新 token
  python evwatch/chargeland_watch.py watch --interval 300 --interval-active 60
  python evwatch/chargeland_watch.py sim                # 离线看消息文案，不联网
"""
from __future__ import annotations

import argparse
import json
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from evwatch import chargeland as cl  # noqa: E402
from evwatch import paths  # noqa: E402
from evwatch import redact  # noqa: E402
from evwatch.csvsink import CsvSink  # noqa: E402
from evwatch.net import describe as net_describe  # noqa: E402
from evwatch.notify import push as push_any  # noqa: E402

HEADER = ['ts', 'orderNo', 'active', 'chargeStatus', 'elapsed_min',
          'power', 'voltage', 'current', 'quantity', 'cost', 'totalAmount']

TAG = '【电池充电桩·充电啦】'

DEFAULT_FREE_MIN = 60.0
DEFAULT_MAX_POWER = 1200.0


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
    """已充分钟数：用订单的 startTime 算；已结束用 endTime，进行中用 now"""
    st = s.get('startTime')
    if not st:
        return None
    try:
        t0 = time.mktime(time.strptime(st, '%Y-%m-%d %H:%M:%S'))
    except ValueError:
        return None
    end = None
    if not s.get('active') and s.get('endTime'):
        try:
            end = time.mktime(time.strptime(s['endTime'], '%Y-%m-%d %H:%M:%S'))
        except ValueError:
            end = None
    t = end if end is not None else (now if now is not None else time.time())
    return max(0, int((t - t0) // 60))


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

def load_rate(token: str, charge_code: str, cfg: dict) -> dict:
    """取桩的费率模板，取不到就用实测默认值兜底。"""
    out = {'free': float(cfg.get('free_minutes') or DEFAULT_FREE_MIN),
           'max_power': float(cfg.get('max_power') or DEFAULT_MAX_POWER),
           'electricity': 1.3, 'rates': [], 'max_cost': None}
    code = charge_code or cfg.get('charge_code') or ''
    if not code:
        return out
    try:
        p = cl.pile_info(token, code)
    except Exception:
        return out
    rt = p.get('rateTemplate') or {}
    if rt.get('freeLongtime') is not None:
        out['free'] = float(rt.get('freeLongtime') or 0)
    if rt.get('maxPower'):
        out['max_power'] = float(rt['maxPower'])
    if rt.get('electricityFee') is not None:
        out['electricity'] = float(rt['electricityFee'])
    if rt.get('maxCost') is not None:
        out['max_cost'] = float(rt['maxCost'])
    out['rates'] = p.get('rates') or []
    out['template'] = rt.get('templateName') or ''
    return out


def hourly_rate_for(power, rates: list) -> tuple[float | None, str]:
    """按功率查档位小时价（超出最高档按最高档算）"""
    if not power or not rates:
        return None, ''
    try:
        p = float(power)
    except (TypeError, ValueError):
        return None, ''
    best = None
    for r in rates:
        try:
            lo, hi, cost = float(r.get('startPower')), float(r.get('endPower')), float(r.get('cost'))
        except (TypeError, ValueError):
            continue
        if lo <= p < hi:
            return cost, str(r.get('description') or '')
        best = (cost, str(r.get('description') or ''))
    return best if best else (None, '')


def fee_bits(s: dict) -> str:
    ca, sa, ta = s.get('chargeAmount'), s.get('serviceAmount'), s.get('totalAmount')
    parts = []
    if ca is not None:
        parts.append(f'电费 {_money(ca)}')
    if sa is not None:
        parts.append(f'服务费 {_money(sa)}')
    total = ta if ta is not None else ((ca or 0) + (sa or 0))
    return f'合计 {_money(total)}' + ('（' + ' + '.join(parts) + '）' if parts else '')


def start_text(s: dict, rate: dict) -> str:
    bits = [f"订单 {s.get('orderNo')}"]
    if s.get('station'):
        bits.append(str(s['station']))
    if s.get('gun'):
        bits.append(f"{s['gun']} 号枪")
    if s.get('power') is not None:
        bits.append(f"当前 {s['power']:.0f}W")
    free = rate.get('free') or 0
    tail = (f'前 {free:g} 分钟免服务费，之后按功率档 0.5~1.4 元/时；'
            f'电费 {rate.get("electricity", 1.3):g} 元/度') if free else \
        f'电费 {rate.get("electricity", 1.3):g} 元/度 + 服务费按功率档'
    return f"{TAG}开始充电：{'，'.join(bits)}。{tail}"


def end_text(s: dict) -> str:
    bad = str(s.get('stopReason')) in {str(x) for x in cl.BAD_REASONS}
    head = f'{TAG}充电异常结束' if bad else f'{TAG}充电结束'
    bits = [f"订单 {s.get('orderNo')}"]
    reason = s.get('stopReasonText') or ''
    bits.append(f"原因：{reason or '未知'}")
    m = elapsed_minutes(s)
    if m is not None:
        bits.append(f"时长 {m} 分")
    if s.get('chargeQuantity') is not None:
        bits.append(f"用电 {s['chargeQuantity']:.3f} 度")
    bits.append(fee_bits(s))
    return head + '：' + '，'.join(bits)


def progress_text(s: dict, el: int | None) -> str:
    extra = f"{s['power']:.0f}W，" if s.get('power') is not None else ''
    q = s.get('quantity') if s.get('quantity') is not None else s.get('chargeQuantity')
    cost = s.get('cost') if s.get('cost') is not None else s.get('totalAmount')
    return (f"{TAG}充电中 {el if el is not None else 0} 分钟，{extra}"
            f"已充 {(q or 0):.3f} 度，{_money(cost or 0)}（订单 {s.get('orderNo')}）")


def over_power_text(s: dict, limit: float) -> str:
    return (f"{TAG}功率 {s.get('power') or 0:.0f}W 达到桩额定 {limit:.0f}W —— "
            f"实测超过会触发「充电过流」直接断电（11-12 三单都是这么结束的）。"
            f"把充电器电流降一档（订单 {s.get('orderNo')}）")


def idle_text(s: dict) -> str:
    return (f"{TAG}已计费但没充上电：订单 {s.get('orderNo')} 功率 0W，"
            f"已过 {elapsed_minutes(s) or 0} 分钟。检查充电器有没有插好/被拔，"
            f"否则白占着订单")


def free_end_text(s: dict, free: float) -> str:
    return (f"{TAG}免费 {free:g} 分钟已过：之后服务费按功率档计（当前 "
            f"{s.get('power') or 0:.0f}W，约 1.0~1.4 元/时）。订单 {s.get('orderNo')}")


# ────────────────────────── 状态 ──────────────────────────

class ClState:
    """喂快照，吐该推什么。状态落盘，重启不重推。"""

    def __init__(self, state_path: str | None = None):
        self.active: bool | None = None
        self.order_no: str | None = None
        self.order_id: str | None = None
        self.started_at: int | None = None
        self.noload_alerted = False
        self.over_power_alerted = False
        self.free_warned = False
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
            self.free_warned = bool(d.get('free_warned'))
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
                       'free_warned': self.free_warned, 'last_end_no': self.last_end_no},
                      open(self.state_path, 'w', encoding='utf-8'), ensure_ascii=False)
        except Exception:
            pass

    def reset_round(self, no: str | None, oid: str | None, ts: int):
        self.order_no, self.order_id = no, oid
        self.started_at = ts
        self.noload_alerted = self.over_power_alerted = self.free_warned = False


def stop_reason(s: dict, el: int | None, args, st: ClState | None = None) -> str | None:
    """要不要自动停。返回原因；None = 继续充"""
    if getattr(args, 'no_auto_stop', False):
        return None
    soc_cap = getattr(args, 'soc_cap', 0) or 0
    if soc_cap > 0:
        bat = read_battery(getattr(args, 'battery_csv', ''), getattr(args, 'battery_max_age', 300))
        if bat and bat['soc'] >= soc_cap:
            return (f"电池 SOC {bat['soc']}% ≥ {soc_cap:g}%"
                    f"（{bat['current']:.1f}A；桩端 {(s.get('power') or 0):.0f}W）")
    mm = getattr(args, 'max_minutes', 0) or 0
    if mm and el is not None and el >= mm:
        return f"已充 {el} 分钟 ≥ 上限 {mm:g} 分钟"
    mc = getattr(args, 'max_cost', 0) or 0
    if mc and (s.get('cost') or 0) >= mc:
        return f"费用 {_money(s.get('cost'))} ≥ 上限 {_money(mc)}"
    return None


# ────────────────────────── 配置 / token ──────────────────────────

def load_config(path: str, fallback: str | None = None) -> dict:
    """主配置 config/chargeland.json；fallback（session.json）提供钉钉 + 手机号。"""
    cfg: dict = {}
    src = ''
    if fallback and os.path.exists(fallback):
        try:
            sess = json.load(open(fallback, encoding='utf-8'))
        except Exception as e:
            print(f'{fallback} 读不了：{e}')
        else:
            cfg.update({k: v for k, v in sess.items() if k.startswith('dingtalk')})
            mobile = str(sess.get('mobile') or '').strip()
            if mobile:
                cfg['phone'] = mobile
                src = f'{os.path.basename(fallback)} 的 mobile'
    if os.path.exists(path):
        try:
            own = json.load(open(path, encoding='utf-8'))
        except Exception as e:
            print(f'{path} 读不了：{e}')
        else:
            if str(own.get('phone') or '').strip():
                src = f'{os.path.basename(path)} 的 phone（旧配置，建议挪到 session.json）'
            cfg.update(own)
    env_phone = os.environ.get('EVWATCH_PHONE', '').strip()
    if env_phone:
        cfg['phone'] = env_phone
        src = '环境变量 EVWATCH_PHONE'
    if src:
        cfg['_phone_from'] = src
    return cfg


def token_desc(cfg: dict) -> str:
    exp = cl.token_exp(cfg.get('token') or '')
    if not exp:
        return '取得 ' + str(cfg.get('obtained_at') or '未知') + '（有效期未知）'
    left = exp - time.time()
    end = time.strftime('%Y-%m-%d %H:%M', time.localtime(exp))
    if left <= 0:
        return f'{end} 已过期（{-left / 3600:.1f} 小时前），要重新抓包或 login'
    return f'{end} 到期，还剩 {left / 86400:.2f} 天'


def save_token(path: str, token: str, issued: str) -> dict:
    """只写 chargeland.json 自己的键（别把 session 的钉钉配置复制进来）"""
    raw = {}
    if os.path.exists(path):
        try:
            raw = json.load(open(path, encoding='utf-8'))
        except Exception:
            raw = {}
    raw.setdefault('_说明', '充电啦（wx.chargeland.cn）token（JWT，10 天）+ openid/unionid')
    raw['token'] = token
    raw['obtained_at'] = issued
    with open(path, 'w', encoding='utf-8') as fh:
        json.dump(raw, fh, ensure_ascii=False, indent=2)
        fh.write('\n')
    return raw


def log_token_expiry(cfg: dict) -> None:
    t = cfg.get('obtained_at')
    if not t:
        return
    try:
        t0 = time.mktime(time.strptime(t, '%Y-%m-%d %H:%M:%S'))
    except Exception:
        return
    try:
        paths.ensure_dirs()
        with open(paths.log('chargeland_token.log'), 'a', encoding='utf-8') as fh:
            fh.write(f"{time.strftime('%Y-%m-%d %H:%M:%S')},issued={t},"
                     f"lived_h={(time.time() - t0) / 3600:.2f}\n")
    except Exception:
        pass


# ────────────────────────── 输出 ──────────────────────────

def print_snapshot(s: dict) -> None:
    if s.get('idle'):
        print('当前没有在充订单')
        return
    state = '充电中' if s.get('active') else '已结束'
    print(f"订单 {s.get('orderNo')}  {state}")
    if s.get('station'):
        print(f"  站点   : {s.get('station')}  {s.get('gun')} 号枪")
    if s.get('startTime'):
        print(f"  时段   : {s.get('startTime')} → {s.get('endTime') or '…'}")
    m = elapsed_minutes(s)
    if m is not None:
        print(f"  已充   : {m} 分钟")
    if s.get('power') is not None:
        extra = ''
        if s.get('voltage') is not None:
            extra += f"  电压 {s['voltage']:.0f}V"
        if s.get('current') is not None:
            extra += f"  电流 {s['current']:.1f}A"
        if s.get('temperature') is not None:
            extra += f"  温度 {s['temperature']:.0f}℃"
        print(f"  功率   : {s['power']:.0f}W{extra}")
    q = s.get('quantity') if s.get('quantity') is not None else s.get('chargeQuantity')
    if q is not None:
        print(f"  电量   : {q:.3f} 度")
    amt = s.get('cost') if s.get('cost') is not None else s.get('totalAmount')
    if amt is not None:
        print(f"  费用   : {_money(amt)}"
              + (f"（电费 {_money(s.get('chargeAmount'))} + 服务费 {_money(s.get('serviceAmount'))}）"
                 if s.get('chargeAmount') is not None else ''))
    if not s.get('active'):
        print(f"  结束   : {s.get('stopReasonText') or '未知'}（{s.get('stopReason')}）")


def fee_lines(s: dict, rate: dict | None) -> list[str]:
    """把电费/服务费拆成几行，能反算单价就反算"""
    out = []
    q = s.get('chargeQuantity')
    ca, sa, ta = s.get('chargeAmount'), s.get('serviceAmount'), s.get('totalAmount')
    total = ta if ta is not None else ((ca or 0) + (sa or 0))
    if ca is not None:
        line = f"电费   {_money(ca)}"
        if q:
            line += f"（{q:.3f} 度 × {ca / q:.3f} 元/度）"
        out.append(line)
    if sa is not None:
        line = f"服务费 {_money(sa)}"
        el = elapsed_minutes(s)
        rt = (rate or {}).get('rates') or []
        hourly, _desc = hourly_rate_for(s.get('chargePower'), rt)
        free = (rate or {}).get('free')
        if sa == 0 and el is not None and free is not None and el <= free + 1:
            line += f"（{el} 分钟在免费 {free:g} 分钟内）"
        elif hourly and el is not None and free is not None:
            bill_min = max(0, el - free)
            hours = (bill_min + 59) // 60 if bill_min > 0 else 0
            line += (f"（超出免费 {free:g} 分钟的部分 {bill_min} 分钟 → {hours} 小时 × "
                     f"{hourly:.2f} 元/时）")
        out.append(line)
    out.append(f"合计   {_money(total)}")
    return out


def cmd_fee(args, cfg: dict) -> int:
    tok = cfg['token']
    order_no = getattr(args, 'order_no', None)
    s = None
    if order_no:
        for r in cl.my_orders(tok, size=20):
            if r.get('orderNo') == order_no:
                s = dict(r)
                break
        if s is None:
            print(f'没找到订单 {order_no}')
            return 1
        try:
            d = cl.order_info(tok, s.get('id'), order_no)
            if d:
                s = d
        except cl.ClError:
            pass
    else:
        rows = cl.my_orders(tok, size=3)
        if not rows:
            print('没有订单')
            return 0
        s = rows[0]
        try:
            d = cl.order_info(tok, s.get('id'), s.get('orderNo'))
            if d:
                s = d
        except cl.ClError:
            pass
    snap = {
        'orderNo': s.get('orderNo'), 'station': s.get('electricName'),
        'gun': s.get('chargeGum'), 'startTime': s.get('startTime'),
        'endTime': s.get('endTime'), 'active': cl.order_active(s),
        'chargePower': _f(s.get('chargePower')), 'chargeQuantity': _f(s.get('chargeQuantity')),
        'chargeAmount': _f(s.get('chargeAmount')), 'serviceAmount': _f(s.get('serviceAmount')),
        'totalAmount': _f(s.get('totalAmount')), 'stopReason': s.get('stopReason'),
        'stopReasonText': cl.stop_text(s),
    }
    rate = load_rate(tok, s.get('chargepileNo') or cfg.get('charge_code') or '', cfg)
    print(f"订单   : {snap['orderNo']}")
    print(f"站点   : {snap['station'] or ''}  {snap['gun']} 号枪")
    if snap['startTime']:
        print(f"时段   : {snap['startTime']} → {snap['endTime'] or '…'}（{elapsed_minutes(snap)} 分）")
    if snap['chargePower'] is not None:
        print(f"功率   : {snap['chargePower']:.0f}W")
    if snap['chargeQuantity'] is not None:
        print(f"电量   : {snap['chargeQuantity']:.3f} 度")
    for line in fee_lines(snap, rate):
        print(line)
    print(f"结束   : {snap['stopReasonText'] or '未知'}（{snap['stopReason']}）")
    if rate.get('rates'):
        print(f"费率模板: {rate.get('template') or ''} ｜ 电费 {rate.get('electricity', 1.3):g} 元/度"
              f" ｜ 首 {rate.get('free', 60):g} 分钟免服务费 ｜ 桩额定 {rate.get('max_power', 1200):g}W")
    return 0


# ────────────────────────── 命令 ──────────────────────────

def cmd_status(args, cfg: dict) -> int:
    tok = cfg['token']
    snap = cl.snapshot(tok)
    if not snap.get('idle'):
        print_snapshot(snap)
        rate = load_rate(tok, snap.get('chargeCode') or '', cfg)
        el = elapsed_minutes(snap) or 0
        free = rate.get('free') or 60
        if snap.get('active'):
            left = max(0, free - el)
            print(f"  免费   : 首 {free:g} 分钟免服务费（已过 {el} 分钟，还剩 {left:.0f} 分钟）")
            hourly, desc = hourly_rate_for(snap.get('power') or snap.get('chargePower'),
                                           rate.get('rates') or [])
            if hourly:
                print(f"  档位   : {desc} → {hourly:.2f} 元/时")
        return 0
    print('进行中订单：无')
    rows = cl.my_orders(tok, size=3)
    if rows:
        r = rows[0]
        snap2 = {**r, 'active': False}
        print(f"最近一单  {r.get('orderNo')}  {r.get('electricName') or ''}")
        print(f"          合计 {_money(_f(r.get('totalAmount')))} · "
              f"用电 {(_f(r.get('chargeQuantity')) or 0):.3f} 度 · "
              f"结果 {cl.stop_text(r) or r.get('stopReason')}")
        for line in fee_lines(snap2, None):
            print(f"          {line}")
    return 0


def cmd_ping(args, cfg: dict) -> int:
    tok = cfg['token']
    print(f'token: {token_desc(cfg)}')
    try:
        u = cl.user_info(tok)
    except cl.ClError as e:
        print(f'token 无效：{e}')
        if cl.is_token_error(e):
            print('  处理：login（openid/unionid + session.json 的 mobile）或 settoken 换一份')
        return 1
    print(f"账号   : id={u.get('id')}  余额 {_money(u.get('balance'))}")
    print('token  : 有效')
    snap = cl.snapshot(tok)
    if snap.get('idle'):
        print('当前   : 没有在充订单')
    else:
        print_snapshot(snap)
    return 0


def cmd_login(args, cfg: dict) -> int:
    phone = (args.phone or cfg.get('phone') or '').strip()
    openid = str(cfg.get('openid') or '').strip()
    unionid = str(cfg.get('unionid') or '').strip()
    if not phone:
        print('缺少手机号：session.json 里写 "mobile" 或加 --phone')
        return 2
    if not openid or not unionid:
        print('缺少 openid / unionid：这两个在 config/chargeland.json 里（来自 wxlogin 请求体）')
        return 2
    print(f'登录中（{phone[:3]}****{phone[-4:]}）…')
    try:
        tok = cl.login(phone, openid, unionid)
    except cl.ClError as e:
        print(f'登录失败：{e}')
        return 1
    raw = save_token(args.config, tok, time.strftime('%Y-%m-%d %H:%M:%S'))
    print(f'已写入 {args.config}')
    print('token:', token_desc(raw))
    return 0


def cmd_settoken(args, cfg: dict) -> int:
    tok = (args.token or args.value or '').strip().strip('"').strip("'")
    if not tok:
        print('用法：python evwatch/chargeland_watch.py settoken "<JWT>"')
        print('token 在哪：抓包任一请求的 wxtoken 请求头（eyJ... 整串）')
        return 2
    if tok.count('.') != 2:
        print(f'⚠️  这不像 JWT（点号 {tok.count(".")} 个），仍会尝试写入')
    print('验证中…')
    try:
        u = cl.user_info(tok)
        print(f"验证通过：id={u.get('id')}  余额 {_money(u.get('balance'))}")
    except cl.ClError as e:
        print(f'验证失败：{e}')
        if not args.force:
            print('  没有写入。确认 token 没贴错，或加 --force 强制写。')
            return 1
    issued = args.issued or time.strftime('%Y-%m-%d %H:%M:%S')
    raw = save_token(args.config, tok, issued)
    print(f'已写入 {args.config}（obtained_at={issued}）')
    print('token:', token_desc(raw))
    return 0


def cmd_stop(args, cfg: dict) -> int:
    tok = cfg['token']
    o = cl.current_order(tok)
    if not o:
        print('当前没有在充订单，无需停止')
        return 0
    ono = str(o.get('orderNo') or '')
    oid = str(o.get('id') or '')
    gun = int(o.get('chargeGum') or cfg.get('gun') or 1)
    cc = str(o.get('chargepileNo') or cfg.get('charge_code') or '')
    cp = int(cfg.get('charge_pile') or 1)
    print(f'订单   : {ono}')
    print(f'站点   : {o.get("electricName") or ""}  枪 {gun}')
    print(f'参数   : chargeCode={cc} chargePile={cp}')
    if not args.confirm:
        print('试运行：以上参数将调 stopcharge（加 --confirm 才真的停）')
        return 0
    try:
        cl.stop_charge(tok, ono, cc, gun, cp)
        print('已发送停止请求，3 秒后复查')
    except cl.ClError as e:
        print(f'停止失败：{e}')
        return 1
    time.sleep(3)
    try:
        d = cl.order_info(tok, oid, ono)
        if d and not cl.order_active(d):
            print(f"复查：已结束（{cl.stop_text(d) or d.get('stopReason')}），"
                  f"合计 {_money(_f(d.get('totalAmount')))}")
        else:
            print('复查：还没结束（订单仍在进行中）')
    except cl.ClError as e:
        print(f'复查失败：{e}')
    return 0


# ────────────────────────── sim ──────────────────────────

def cmd_sim(args) -> int:
    """离线演示推送文案（不联网、不推送）"""
    rate = {'free': 60.0, 'max_power': 1200.0, 'electricity': 1.3, 'rates': [
        {'startPower': 0, 'endPower': 300, 'cost': 0.5, 'description': '0W-300W (0.5元/小时)'},
        {'startPower': 300, 'endPower': 500, 'cost': 0.7, 'description': '300W-500W (0.7元/小时)'},
        {'startPower': 500, 'endPower': 700, 'cost': 0.8, 'description': '500W-700W (0.8元/小时)'},
        {'startPower': 700, 'endPower': 900, 'cost': 1.0, 'description': '700W-900W (1元/小时)'},
        {'startPower': 900, 'endPower': 1200, 'cost': 1.4, 'description': '900W-1200W (1.4元/小时)'}],
        'template': '演示费率'}
    t0 = time.strftime('%Y-%m-%d %H:%M:%S', time.localtime(time.time() - 3600))
    start = {'orderNo': 'DEMO-0001', 'station': '演示充电站', 'gun': 1, 'power': 0,
             'active': True, 'startTime': t0}
    print('— 开始充电\n' + start_text(start, rate))
    mid = dict(start, power=1150, quantity=0.42, cost=0.55, chargeTime=20)
    print('\n— 充电中 / 满 60 分钟\n' + progress_text(mid, 60))
    print('\n— 功率过 1200W\n' + over_power_text(dict(start, power=1287), 1200))
    print('\n— 免费时段结束\n' + free_end_text(dict(start, power=1150), 60))
    done = {'orderNo': 'DEMO-0001', 'stopReason': 40, 'stopReasonText': '远程APP停止',
            'startTime': t0, 'endTime': time.strftime('%Y-%m-%d %H:%M:%S'),
            'active': False, 'chargeQuantity': 1.324, 'chargeAmount': 1.72,
            'serviceAmount': 1.40, 'totalAmount': 3.12}
    print('\n— 充电结束\n' + end_text(done))
    print('\n（以上只是文案演示，没有发送任何请求）')
    return 0


# ────────────────────────── watch ──────────────────────────

def cmd_watch(args, cfg: dict) -> int:
    token = cfg['token']
    rotate_csv_if_needed(args.csv, HEADER)
    paths.ensure_dirs()
    sink = CsvSink(args.csv, HEADER)
    st = ClState(args.state)
    auto_stop = not args.no_auto_stop

    print(f'===== {time.strftime("%Y-%m-%d %H:%M:%S")} 充电啦监控启动 =====')
    print(f'解释器 : {sys.executable}')
    print(f'token  : {token_desc(cfg)}')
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
    _p = str(cfg.get('phone') or '').strip()
    if _p:
        print(f'续期   : {cfg.get("_phone_from") or "配置"} → {redact.phone(_p)}（token 失效自动重登）')
    else:
        print('续期   : 未配手机号（session.json 的 mobile），token 失效不会自动重登')
    print(f'CSV    : {os.path.abspath(args.csv)}')

    try:
        cfg_mtime = os.path.getmtime(args.config)
    except OSError:
        cfg_mtime = 0
    last_beat = time.time()
    last_progress = time.time()
    mode = None
    rate: dict = load_rate(token, cfg.get('charge_code') or '', cfg)
    fail = 0
    stop_attempted: set[str] = set()
    expiry_warned = False
    left = cl.token_left(cfg.get('token') or '')
    if left is not None and left < 86400:
        expiry_warned = True
        print(f'   ⚠️ token 剩余不足 1 天（{left / 3600:.1f} 小时）')
        push(cfg, f'{TAG}token 将在 {left / 3600:.1f} 小时后过期，之后监控中断（重新抓包或 login）',
             args)

    while True:
        nap = args.interval
        try:
            # 热加载：login / settoken 改了 chargeland.json 就切新 token
            try:
                m = os.path.getmtime(args.config)
                if m != cfg_mtime:
                    cfg_mtime = m
                    fresh = load_config(args.config, args.fallback_session)
                    if fresh.get('token') and fresh['token'] != token:
                        token = fresh['token']
                        cfg['token'] = token
                        cfg['obtained_at'] = fresh.get('obtained_at')
                        expiry_warned = False
                        print(f"{time.strftime('%H:%M:%S')}  · chargeland.json 已更新，切到新 token"
                              f"（{token_desc(cfg)}）")
                        push(cfg, f'{TAG}token 已热更新，监控继续', args)
            except OSError:
                pass

            snap = cl.snapshot(token)
            fail = 0
            now = time.time()

            if not snap.get('active'):
                if st.active and st.order_no:
                    # 刚结束：拿最终账单
                    final = fetch_final(token, st.order_id, st.order_no, snap)
                    if final is not None:
                        print(f'{time.strftime("%H:%M:%S")}  · {end_text(final)}')
                        push(cfg, end_text(final), args)
                        rate = load_rate(token, final.get('chargeCode') or '', cfg)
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
                time.sleep(nap)        # continue 会跳过循环尾部的 sleep，这里要自己等
                continue

            # 在充
            ono = snap.get('orderNo') or ''
            oid = snap.get('orderId') or ''
            if ono != st.order_no:
                st.reset_round(ono, oid, snap['ts'])
                last_progress = now
                rate = load_rate(token, snap.get('chargeCode') or cfg.get('charge_code') or '', cfg)
                mode = 'charging'
                print(f'{time.strftime("%H:%M:%S")}  · 开始充电  订单 {ono}'
                      f'  {snap.get("station") or ""}')
                msg = start_text(snap, rate)
                print('   -> ' + msg)
                push(cfg, msg, args)
            st.active = True
            st.save()

            el = elapsed_minutes(snap, now)
            sink.write([int(time.time()), ono, 1, snap.get('chargeStatus'), el,
                        snap.get('power'), snap.get('voltage'), snap.get('current'),
                        snap.get('quantity'), snap.get('cost'), snap.get('totalAmount')])

            # 功率 0 太久（真没充上 / 桩没上电）
            if (snap.get('power') is not None and (snap.get('power') or 0) <= 0
                    and not st.noload_alerted and st.started_at
                    and now - st.started_at >= args.noload_after):
                st.noload_alerted = True
                print('   → 功率一直 0W')
                push(cfg, idle_text(snap), args)

            # 功率过桩额定 → 会被「充电过流」掐断
            lim = float(rate.get('max_power') or args.max_power)
            if (snap.get('power') or 0) >= lim and not st.over_power_alerted:
                st.over_power_alerted = True
                print(f'   → 功率 {snap.get("power")}W ≥ 桩额定 {lim:g}W')
                push(cfg, over_power_text(snap, lim), args)

            # 免费时段结束提醒
            free = float(rate.get('free') or 0)
            if free and el is not None and el >= free and not st.free_warned:
                st.free_warned = True
                print(f'   → 免费 {free:g} 分钟已过')
                push(cfg, free_end_text(snap, free), args)

            if args.progress_min and now - last_progress >= args.progress_min * 60:
                last_progress = now
                msg = progress_text(snap, el)
                print(f'{time.strftime("%H:%M:%S")}  · {msg}')
                push(cfg, msg, args)

            if args.heartbeat and now - last_beat >= args.heartbeat * 60:
                last_beat = now
                print(f'{time.strftime("%H:%M:%S")}  · 心跳  充电中 {el} 分钟  '
                      f'{snap.get("power") or 0:.0f}W  {_money(snap.get("cost") or 0)}')

            reason = stop_reason(snap, el, args, st)
            if reason and ono not in stop_attempted:
                stop_attempted.add(ono)
                print(f'   → 自动结束：{reason}')
                try:
                    cl.stop_charge(token, ono, snap.get('chargeCode') or cfg.get('charge_code') or '',
                                   int(snap.get('gun') or cfg.get('gun') or 1),
                                   int(cfg.get('charge_pile') or 1))
                    push(cfg, f'{TAG}自动结束充电：{reason}。订单 {ono}，'
                              f'已充 {el} 分钟，{fee_bits(snap)}', args)
                    time.sleep(3)
                    try:
                        d = cl.order_info(token, oid, ono)
                        ok = bool(d) and not cl.order_active(d)
                        print('   复查：' + ('已结束' if ok else '尚未结束，下一轮再看'))
                    except cl.ClError as e2:
                        print(f'   复查失败：{e2}')
                except cl.ClError as e:
                    print(f'   停止失败：{e}')
                    push(cfg, f'{TAG}自动结束失败：{e}（订单 {ono}）', args)

            nap = args.interval_active

            if not expiry_warned:
                left = cl.token_left(cfg.get('token') or '')
                if left is not None and left < 86400:
                    expiry_warned = True
                    print(f'   ⚠️ token 剩余不足 1 天（{left / 3600:.1f} 小时）')
                    push(cfg, f'{TAG}token 将在 {left / 3600:.1f} 小时后过期，之后监控中断', args)

        except cl.ClError as e:
            if cl.is_token_error(e):
                print(f'[{time.strftime("%H:%M:%S")}] token 失效 ({e})')
                log_token_expiry(cfg)
                phone = str(cfg.get('phone') or '').strip()
                openid = str(cfg.get('openid') or '').strip()
                unionid = str(cfg.get('unionid') or '').strip()
                if phone and openid and unionid:
                    try:
                        token = cl.login(phone, openid, unionid)
                        save_token(args.config, token, time.strftime('%Y-%m-%d %H:%M:%S'))
                        cfg['token'] = token
                        print(f'{time.strftime("%H:%M:%S")}  · 已用手机号自动续期'
                              f'（{token_desc(cfg)}）')
                        continue
                    except Exception as e2:
                        print(f'   自动续期失败：{e2}')
                push(cfg, f'{TAG}监控中断：token 已失效，自动续期也没成功'
                          f'（检查 chargeland.json 的 openid/unionid + session.json 的 mobile）', args)
                time.sleep(max(args.interval, 900))
                continue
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


def fetch_final(token: str, oid: str, ono: str, snap: dict | None = None) -> dict | None:
    """结束时拿最终订单（金额/度数/结束原因）。order_info 失败退回 order_result。"""
    o = None
    try:
        if oid and ono:
            o = cl.order_info(token, oid, ono)
    except cl.ClError:
        o = None
    if not o:
        try:
            o = cl.order_result(token, ono)
        except cl.ClError:
            o = None
    if not o:
        if snap and not snap.get('idle'):
            return {
                'orderNo': ono, 'stopReason': snap.get('stopReason'),
                'stopReasonText': snap.get('stopReasonText'),
                'startTime': snap.get('startTime'), 'endTime': snap.get('endTime'),
                'active': False, 'chargeQuantity': snap.get('chargeQuantity'),
                'chargeAmount': snap.get('chargeAmount'),
                'serviceAmount': snap.get('serviceAmount'),
                'totalAmount': snap.get('totalAmount'),
            }
        return None
    return {
        'orderNo': str(o.get('orderNo') or ono),
        'orderId': str(o.get('id') or oid),
        'station': o.get('electricName') or '',
        'gun': o.get('chargeGum') or 1,
        'chargeCode': o.get('chargepileNo') or '',
        'startTime': o.get('startTime'), 'endTime': o.get('endTime'),
        'active': cl.order_active(o),
        'chargeQuantity': _f(o.get('chargeQuantity')),
        'chargeAmount': _f(o.get('chargeAmount')),
        'serviceAmount': _f(o.get('serviceAmount')),
        'totalAmount': _f(o.get('totalAmount')),
        'stopReason': o.get('stopReason'),
        'stopReasonText': cl.stop_text(o),
    }


# ────────────────────────── main ──────────────────────────

def main() -> int:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(line_buffering=True)
        except Exception:
            pass

    ap = argparse.ArgumentParser()
    ap.add_argument('cmd', choices=['ping', 'status', 'orders', 'once', 'fee', 'watch', 'sim',
                                    'settoken', 'login', 'stop'])
    ap.add_argument('value', nargs='?', help='settoken 用：新 token')
    ap.add_argument('--config', default=paths.config('chargeland.json'))
    ap.add_argument('--fallback-session', default=paths.config('session.json'))
    ap.add_argument('--interval', type=int, default=300, help='空闲轮询间隔（秒）')
    ap.add_argument('--interval-active', type=int, default=60, help='充电中轮询间隔（秒）')
    ap.add_argument('--csv', default=paths.data('chargeland.csv'))
    ap.add_argument('--state', default=paths.data('.chargeland_state.json'))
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
                    help='桩额定功率（默认 1200W，超过会「充电过流」断电）')
    ap.add_argument('--dingtalk')
    ap.add_argument('--dingtalk-secret')
    ap.add_argument('--webhook')
    ap.add_argument('--dry-run', action='store_true', help='只打印不推送')
    ap.add_argument('--token', help='settoken 用：新 token')
    ap.add_argument('--issued', help='settoken 用：签发时间，默认现在')
    ap.add_argument('--force', action='store_true', help='settoken 用：验证不过也强制写入')
    ap.add_argument('--phone', help='login 用：手机号（默认 session.json 的 mobile）')
    ap.add_argument('--order-no', help='fee 用：指定订单号（默认最近一单）')
    ap.add_argument('--confirm', action='store_true', help='stop 用：真的执行（不加只试运行）')
    args = ap.parse_args()

    if args.cmd == 'sim':
        return cmd_sim(args)

    cfg = load_config(args.config, args.fallback_session)

    if args.cmd == 'settoken':
        return cmd_settoken(args, cfg)
    if args.cmd == 'login':
        return cmd_login(args, cfg)

    token = cfg.get('token')
    if not token:
        print(f'找不到 token。要么 login 拿一份，要么建 {args.config}：')
        print('  {"token": "<抓包任一请求的 wxtoken 头>"}')
        return 2

    if args.cmd == 'ping':
        return cmd_ping(args, cfg)
    if args.cmd == 'status':
        return cmd_status(args, cfg)
    if args.cmd == 'fee':
        return cmd_fee(args, cfg)
    if args.cmd == 'stop':
        return cmd_stop(args, cfg)
    if args.cmd == 'orders':
        try:
            for r in cl.my_orders(token, size=10):
                print(json.dumps(r, ensure_ascii=False))
        except cl.ClError as e:
            print(f'失败: {e}')
            return 1
        return 0
    if args.cmd == 'once':
        try:
            print(json.dumps(cl.snapshot(token), ensure_ascii=False, indent=2))
        except cl.ClError as e:
            print(f'失败: {e}')
            return 1
        return 0

    if args.cmd == 'watch':
        return cmd_watch(args, cfg)
    print('未知命令')
    return 2


if __name__ == '__main__':
    raise SystemExit(main())
