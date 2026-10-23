"""
pile_watch.py — 麦希充充电桩监控（第二数据源，与小哈电池监控并行）

它盯的是「这一单到底有没有在充」，而不是电池电量 —— 充电桩接口不给你 SOC，
但给你实时功率。所以判据是功率，不是百分比。

三种值得推的情况（都来自实盘踩坑）：
  1. 开始充电         —— 带当前功率、档位、单价
  2. 功率长时间为 0   —— 桩已计费但没接负载（2026-10-23 实测：¥1 白花、0 度电）
  3. 充电结束         —— 结束原因（28 条字典全解析）+ 用电量 + 实付；故障类原因单独标注

用法：
  python xiaoha/pile_watch.py ping                 # 验 token + 最近一单
  python xiaoha/pile_watch.py orders               # 订单列表
  python xiaoha/pile_watch.py once                 # 一份完整快照
  python xiaoha/pile_watch.py watch --interval 300 --interval-active 60
  python xiaoha/pile_watch.py sim                  # 离线演示状态机，不联网
"""
from __future__ import annotations

import argparse
import json
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from xiaoha import pile  # noqa: E402
from xiaoha.csvsink import CsvSink  # noqa: E402
from xiaoha.net import describe as net_describe  # noqa: E402
from xiaoha.notify import push as push_any  # noqa: E402
from xiaoha.net import urlopen as _urlopen  # noqa: E402
import urllib.request  # noqa: E402

HEADER = ['ts', 'orderId', 'active', 'power', 'region', 'usedTime',
          'usedElectric', 'totalPrice', 'realPrice', 'endType']


# ────────────────────────── 推送 ──────────────────────────
def push(session: dict, text: str, args) -> bool:
    """推送：钉钉优先，其次企业微信（与 battery_watch 同一实现）"""
    if getattr(args, 'dry_run', False):
        print('   [dry-run] 不发送')
        return False
    return push_any(
        text,
        dingtalk_webhook=args.dingtalk or session.get('dingtalk_webhook'),
        dingtalk_secret=args.dingtalk_secret or session.get('dingtalk_secret'),
        wecom_webhook=args.webhook,
    )


# ────────────────────────── 文案 ──────────────────────────
def _money(v) -> str:
    return f'¥{v:.2f}' if isinstance(v, (int, float)) else '未知'


def start_text(s: dict) -> str:
    bits = [f"订单 {s['orderId']}"]
    if s.get('deviceName'):
        bits.append(s['deviceName'])
    tail = []
    if s.get('power') is not None:
        tail.append(f'当前 {s["power"]:.0f}W')
    if s.get('region'):
        tail.append(s['region'])
    if s.get('priceHint'):
        tail.append(s['priceHint'])
    return '【电池充电桩】开始充电：' + '，'.join(bits) + ('（' + '，'.join(tail) + '）' if tail else '')


def idle_power_text(s: dict) -> str:
    return (f"【电池充电桩】已计费但没充上电：订单 {s['orderId']} 功率 0W，"
            f"已过 {pile.fmt_dur(s.get('usedTime'))}。检查充电器是否插好/是否被拔，"
            f"否则会像 10-23 那单一样 ¥1 换 0 度电。")


def end_text(s: dict) -> str:
    head = '【电池充电桩】充电结束'
    if (s.get('endType') or '') in pile.BAD_ENDS:
        head = '【电池充电桩】充电异常结束'
    bits = [f"订单 {s['orderId']}", f"原因：{s.get('endText') or '未知'}"]
    if s.get('usedTime') is not None:
        bits.append(f"时长 {pile.fmt_dur(s['usedTime'])}")
    if s.get('usedElectric') is not None:
        bits.append(f"用电 {s['usedElectric']:.2f} 度")
    bits.append(f"订单金额 {_money(s.get('totalPrice'))}")
    if s.get('realPrice') is not None:
        bits.append(f"实扣 {_money(s['realPrice'])}")
    return head + '：' + '，'.join(bits)


def refund_hint(s: dict) -> str | None:
    """付了钱但一度电没充到 —— 值得单独提醒一句去核退款"""
    total, used = s.get('totalPrice'), s.get('usedElectric')
    if total and total > 0 and used is not None and used <= 0 and s.get('refundStatus') == 0:
        return (f"【电池充电桩】钱可能白花：订单 {s['orderId']} 付了 {_money(total)}，"
                f"用电 0 度，退款状态 0（未退）。去小程序「我的-订单」申请退款或找客服。")
    return None


# ────────────────────────── 状态机 ──────────────────────────
class PileState:
    """喂快照，吐该推什么。状态落盘，重启不重推。"""

    def __init__(self, state_path: str | None = None, noload_after: int = 180):
        self.active: bool | None = None
        self.order_id: str | None = None
        self.started_at: int | None = None
        self.noload_alerted = False
        self.last_end_id: str | None = None
        self.state_path = state_path
        self.noload_after = noload_after
        self._load()

    def _load(self):
        if not self.state_path or not os.path.exists(self.state_path):
            return
        try:
            d = json.load(open(self.state_path, encoding='utf-8'))
            self.active = d.get('active')
            self.order_id = d.get('order_id')
            self.started_at = d.get('started_at')
            self.noload_alerted = bool(d.get('noload_alerted'))
            self.last_end_id = d.get('last_end_id')
        except Exception:
            pass

    def save(self):
        if not self.state_path:
            return
        try:
            json.dump({'active': self.active, 'order_id': self.order_id,
                       'started_at': self.started_at, 'noload_alerted': self.noload_alerted,
                       'last_end_id': self.last_end_id},
                      open(self.state_path, 'w', encoding='utf-8'), ensure_ascii=False)
        except Exception:
            pass

    def feed(self, s: dict) -> list[str]:
        out: list[str] = []

        if s.get('idle'):
            self.active = False
            self.save()
            return out

        now_active = bool(s.get('active'))
        oid = s.get('orderId')

        # 换了一单（新订单）→ 重置本轮标志
        if oid and oid != self.order_id:
            self.order_id = oid
            self.started_at = s['ts'] if now_active else None
            self.noload_alerted = False

        # 开始充电
        if now_active and not self.active and oid != self.last_end_id:
            self.started_at = s['ts']
            self.noload_alerted = False
            out.append(start_text(s))

        # 计费了但功率长期为 0
        if now_active and not self.noload_alerted:
            power = s.get('power')
            base = self.started_at or s['ts']
            if power is not None and power <= 0 and s['ts'] - base >= self.noload_after:
                out.append(idle_power_text(s))
                self.noload_alerted = True

        # 充电结束
        if not now_active and oid and oid != self.last_end_id:
            if self.active:
                # 正常跳变：结束通知 + 可能的退款提示
                out.append(end_text(s))
                hint = refund_hint(s)
                if hint:
                    out.append(hint)
            else:
                # 启动时这一单就已经结束了：不刷结束通知，但「钱花了没充上」值得补一条
                hint = refund_hint(s)
                if hint:
                    out.append(hint)
            self.last_end_id = oid

        self.active = now_active
        self.save()
        return out


# ────────────────────────── 主程序 ──────────────────────────
def load_config(path: str, fallback: str | None = None) -> dict:
    """主配置 pile.json；fallback 只借钉钉那两个键，避免把小哈的 token 误当充电桩 token"""
    cfg: dict = {}
    if fallback and os.path.exists(fallback):
        try:
            sess = json.load(open(fallback, encoding='utf-8'))
            cfg.update({k: v for k, v in sess.items() if k.startswith('dingtalk')})
        except Exception as e:
            print(f'{fallback} 读不了：{e}')
    if os.path.exists(path):
        try:
            cfg.update(json.load(open(path, encoding='utf-8')))
        except Exception as e:
            print(f'{path} 读不了：{e}')
    return cfg


def token_age(cfg: dict) -> str:
    t = cfg.get('obtained_at')
    if not t:
        return '未记录'
    try:
        ts = time.mktime(time.strptime(t, '%Y-%m-%d %H:%M:%S'))
        return f'{t}（已用 {(time.time() - ts) / 86400:.1f} 天）'
    except Exception:
        return str(t)


def token_desc(cfg: dict) -> str:
    """token 还剩多久 —— JWT 里写着 exp，不用猜"""
    exp = pile.token_exp(cfg.get('token') or '')
    if not exp:
        return f'取得 {token_age(cfg)}（有效期未知）'
    left = exp - time.time()
    end = time.strftime('%Y-%m-%d %H:%M', time.localtime(exp))
    if left <= 0:
        return f'{end} 已过期（{-left / 3600:.1f} 小时前），要重新抓包'
    return f'{end} 到期，还剩 {left / 86400:.2f} 天'


def log_token_expiry(cfg: dict) -> None:
    """失效时记一笔，积累真实寿命（和 battery 的 ticket_expiry.log 一个思路）"""
    t = cfg.get('obtained_at')
    if not t:
        return
    try:
        t0 = time.mktime(time.strptime(t, '%Y-%m-%d %H:%M:%S'))
    except Exception:
        return
    try:
        os.makedirs('logs', exist_ok=True)
        with open('logs/pile_token.log', 'a', encoding='utf-8') as fh:
            fh.write(f"{time.strftime('%Y-%m-%d %H:%M:%S')},issued={t},"
                     f"lived_h={(time.time() - t0) / 3600:.2f}\n")
    except Exception:
        pass


def print_snapshot(s: dict) -> None:
    if s.get('idle'):
        print('当前没有订单')
        return
    print(f"订单 {s['orderId']}  {'充电中' if s.get('active') else '已结束'}")
    if s.get('deviceName'):
        print(f"  设备   : {s['deviceName']}  {s.get('deviceAddress') or ''}")
    if s.get('power') is not None:
        print(f"  功率   : {s['power']:.0f}W  {s.get('region') or ''}")
    if s.get('priceHint'):
        print(f"  单价   : {s['priceHint']}")
    print(f"  时长   : {pile.fmt_dur(s.get('usedTime'))}")
    if s.get('usedElectric') is not None:
        print(f"  用电   : {s['usedElectric']:.2f} 度")
    print(f"  金额   : {_money(s.get('totalPrice'))}" +
          (f"  实扣 {_money(s.get('realPrice'))}" if s.get('realPrice') is not None else ''))
    if not s.get('active'):
        print(f"  结束   : {s.get('endText') or '未知'}  ({s.get('endType')})")


def cmd_sim(args) -> int:
    st = PileState(None, noload_after=args.noload_after)
    t0 = int(time.time()) - 900
    seq = [
        {'ts': t0, 'orderId': None, 'idle': True},
        {'ts': t0 + 60, 'orderId': 'DEMO0001', 'active': True, 'power': 0, 'region': '0-150W',
         'usedTime': 60, 'totalPrice': 1.0, 'priceHint': '电费 1.108 元/度 + 服务费 0.34 元/度'},
        {'ts': t0 + 300, 'orderId': 'DEMO0001', 'active': True, 'power': 0, 'region': '0-150W',
         'usedTime': 300, 'totalPrice': 1.0},
        {'ts': t0 + 480, 'orderId': 'DEMO0001', 'active': False, 'power': 0,
         'usedTime': 720, 'usedElectric': 0.0, 'totalPrice': 1.0, 'realPrice': 0.0,
         'endType': '0c', 'endText': '没接负载', 'refundStatus': 0},
        {'ts': t0 + 900, 'orderId': 'DEMO0002', 'active': True, 'power': 132, 'region': '0-150W',
         'usedTime': 90, 'totalPrice': 2.0},
        {'ts': t0 + 3000, 'orderId': 'DEMO0002', 'active': False, 'power': 0,
         'usedTime': 2100, 'usedElectric': 0.78, 'totalPrice': 2.0, 'realPrice': 1.94,
         'endType': '06', 'endText': '充满自停', 'refundStatus': 0},
    ]
    for s in seq:
        for msg in st.feed(s):
            print(msg)
            if args.send:
                push({}, msg, args)
    print('\n（模拟结束：以上是实际会推送的消息，未发送）' if not args.send else '\n（已真实发送）')
    return 0


def save_token(path: str, token: str, issued: str, phone: str | None = None) -> dict:
    """只把 token / obtained_at / phone 写回 pile.json，不动其它键"""
    try:
        raw = json.load(open(path, encoding='utf-8')) if os.path.exists(path) else {}
    except Exception:
        raw = {}
    raw.setdefault('_说明', '麦希充 token：抓包 checkPhoneNumber 响应里的 data.token')
    raw['token'] = token
    raw['obtained_at'] = issued
    if phone:
        raw['phone'] = phone
    with open(path, 'w', encoding='utf-8') as fh:
        json.dump(raw, fh, ensure_ascii=False, indent=2)
        fh.write('\n')
    return raw


def require_typed_confirm(action: str) -> bool:
    """写操作要人在终端里逐字打 CONFIRM —— 和下单一个规矩"""
    if not sys.stdin.isatty():
        print('非交互环境，拒绝执行写操作。请在终端里手动跑并输入 CONFIRM。')
        return False
    print(f'\n⚠️  {action} 会真的操作设备并产生费用。确认请输入 CONFIRM：')
    try:
        return input('> ').strip() == 'CONFIRM'
    except (EOFError, KeyboardInterrupt):
        print('\n已取消')
        return False


def cmd_login(args, cfg: dict) -> int:
    """用手机号换一份新 token（小程序自身的登录接口，无验证码）"""
    phone = (args.phone or cfg.get('phone') or '').strip()
    if not phone:
        print('用法：pile_watch.py login --phone 13800138000')
        print('这是小程序自己的登录接口，只能换你自己手机号的 token。')
        return 2
    if not args.phone:
        print(f'用 pile.json 里记的手机号 {phone[:3]}****{phone[-4:]}')
    print('登录中…')
    d = pile.login(phone)
    tok = d['token']
    raw = save_token(args.config, tok, time.strftime('%Y-%m-%d %H:%M:%S'), phone)
    print(f'已写入 {args.config}')
    print('token:', token_desc(raw))
    return 0


def cmd_status(args, cfg: dict) -> int:
    """现在在不在充 / 这一单什么状态"""
    tok = cfg['token']
    olist = pile.using_orders(tok)
    if not olist:
        print('进行中订单：无')
        rows = pile.orders(tok, page_size=3)
        if rows:
            r = rows[0]
            end = pile.END_TYPES.get(str(r.get('endType') or ''), r.get('endType'))
            print(f"最近一单  {r.get('orderId')}  {_money(r.get('totalPrice'))}  {end}")
        return 0
    for o in olist:
        oid = o.get('orderId')
        print(f'在充订单 {oid}')
        for k, v in o.items():
            if k not in ('params', 'tableNames'):
                print(f'  {k}: {v}')
        code, msg = pile.order_status(tok, oid)
        tail = '（已结束）' if code == pile.ORDER_ENDED else ''
        print(f'  getOrderStatus: {code} {msg}{tail}')
    return 0


def cmd_stop(args, cfg: dict) -> int:
    """远程结束充电"""
    tok = cfg['token']
    oid = args.order_id
    if not oid:
        olist = pile.using_orders(tok)
        if not olist:
            print('当前没有在充订单，无需停止。')
            return 0
        oid = olist[0].get('orderId')
    code, msg = pile.order_status(tok, oid)
    print(f'订单 {oid}   状态 {code} {msg}')
    if code == pile.ORDER_ENDED:
        print('这单已经结束了。')
        return 0
    print('将要执行：POST /app/business/stopOrder  →  远程结束这单')
    if not args.confirm:
        print('\n（试运行，没有发送。确认要停就加 --confirm）')
        return 0
    d = pile.stop_order(tok, oid)
    print('已下发：' + json.dumps(d, ensure_ascii=False))
    time.sleep(3)
    code2, msg2 = pile.order_status(tok, oid)
    print(f'复查：{code2} {msg2}' + ('  → 已停止' if code2 == pile.ORDER_ENDED else '  → 还没结束，等一轮再看'))
    return 0


def cmd_start(args, cfg: dict) -> int:
    """开始充电：先预检，确认后预下单（最后一步仍要在微信里点确认）"""
    tok = cfg['token']
    unit = (args.unit or cfg.get('unit') or '').strip()
    phone = (args.phone or cfg.get('phone') or '').strip()
    if not unit:
        print('用法：pile_watch.py start --unit 0119070000XX02 --hours 3 [--confirm]')
        print('unit 是插座号：getUnitInfo 能列出这个设备下所有插座')
        return 2
    info = pile.qr_info(tok, unit, phone)
    dev = info.get('device') or {}
    prod = info.get('product') or {}
    print(f"插座   : {unit}   {dev.get('deviceName') or ''} {dev.get('deviceAddress') or ''}")
    print(f"电费   : {prod.get('timePrice')} 元/度   最短 {prod.get('minUsetime')} 小时")
    print(f"状态   : {'正在充电' if info.get('isCharging') else '空闲'}   "
          f"信用付 {'支持' if info.get('supportCreditPay') else '不支持'}   余额可用 {info.get('useWallet')}")
    if info.get('isCharging'):
        print('这个插座已经在充，换一个插座。')
        return 1
    parent = (info.get('order') or {}).get('orderId')
    if not parent:
        print('拿不到父订单号，无法预下单（通常得先在小程序里扫码进入该插座页面）。')
        return 1
    print(f'父订单 : {parent}')
    print(f'计划   : 充 {args.hours} 小时')
    if not args.confirm:
        print('\n（预检模式，没有下单。确认要开始就加 --confirm）')
        return 0
    if not require_typed_confirm(f'开始充电：插座 {unit}，{args.hours} 小时'):
        return 1
    d = pile.create_credit_order(tok, unit, args.hours, parent)
    extra = d.get('extraData') or {}
    o = d.get('order') or {}
    print('子订单 :', o.get('orderId'))
    print('微信支付参数 :', json.dumps({k: extra.get(k) for k in
                                   ('mch_id', 'out_order_no', 'timestamp', 'nonce_str', 'sign_type')},
                                  ensure_ascii=False))
    print('\n⚠️ 设备还没启动：最后一步是微信支付分确认（wx.requestPayment），只能在手机小程序里点。')
    print('   脚本到「预下单」为止，剩下的请在微信里完成。')
    return 0


def cmd_settoken(args, cfg: dict) -> int:
    """把新抓的 token 写进 pile.json，并立刻验一次。

    每 7 天续一次用这个，比手动编辑 JSON 少踩两个坑：
      * 自动填 obtained_at（不然剩余天数算不准）
      * 写完立刻打一发 getPersonalInfo，token 贴错当场就知道
    """
    tok = (args.token or args.value or '').strip().strip('"').strip("'")
    if not tok:
        print('用法：python xiaoha/pile_watch.py settoken "<token>"')
        print('token 在哪：抓包里 checkPhoneNumber 响应的 data.token 字段')
        return 2
    if tok.count('.') != 2:
        print(f'⚠️  这不像 JWT（点号 {tok.count(".")} 个），仍会尝试写入')
    exp = pile.token_exp(tok)
    if exp:
        import datetime
        print('新 token 到期：' + datetime.datetime.fromtimestamp(exp).strftime('%Y-%m-%d %H:%M:%S'))

    print('验证中…')
    try:
        rows = pile.orders(tok)
        print(f'验证通过：订单 {len(rows)} 条')
    except pile.PileError as e:
        print(f'验证失败：{e}')
        print('  没有写入。token 可能贴错、或已经过期。')
        return 1
    except Exception as e:
        print(f'网络异常：{e}')
        print('  没验成，但 token 语法没问题。加 --force 强制写入。')
        if not args.force:
            return 1

    issued = args.issued or time.strftime('%Y-%m-%d %H:%M:%S')
    # 只写回 pile.json 自己的键：load_config 把 session.json 的钉钉配置也并进来了，
    # 原样写回会把 webhook/secret 复制一份到这个文件里（踩过一次）
    try:
        raw = json.load(open(args.config, encoding='utf-8')) if os.path.exists(args.config) else {}
    except Exception:
        raw = {}
    raw.setdefault('_说明', '麦希充 token：抓包 checkPhoneNumber 响应里的 data.token')
    raw['token'] = tok
    raw['obtained_at'] = issued
    try:
        with open(args.config, 'w', encoding='utf-8') as fh:
            json.dump(raw, fh, ensure_ascii=False, indent=2)
            fh.write('\n')
    except Exception as e:
        print(f'写 {args.config} 失败：{e}')
        return 1
    print(f'已写入 {args.config}（obtained_at={issued}）')
    print(f'token: {token_desc(raw)}')
    return 0


def main() -> int:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(line_buffering=True)
        except Exception:
            pass

    ap = argparse.ArgumentParser()
    ap.add_argument('cmd', choices=['ping', 'orders', 'once', 'watch', 'sim', 'settoken',
                                    'login', 'status', 'stop', 'start'])
    ap.add_argument('value', nargs='?', help='settoken 用：新 token（也可以写成 --token）')
    ap.add_argument('--config', default='pile.json')
    ap.add_argument('--fallback-session', default='session.json',
                    help='pile.json 没配钉钉时，从这里读 dingtalk_webhook / dingtalk_secret')
    ap.add_argument('--interval', type=int, default=300, help='空闲轮询间隔（秒）')
    ap.add_argument('--interval-active', type=int, default=60, help='充电中轮询间隔（秒）')
    ap.add_argument('--noload-after', type=int, default=180, help='功率持续 0W 多少秒后告警')
    ap.add_argument('--csv', default='pile.csv')
    ap.add_argument('--state', default='.pile_state.json')
    ap.add_argument('--heartbeat', type=int, default=30, help='每 N 分钟打一行心跳（0=关闭）')
    ap.add_argument('--dingtalk')
    ap.add_argument('--dingtalk-secret')
    ap.add_argument('--webhook')
    ap.add_argument('--send', action='store_true')
    ap.add_argument('--dry-run', action='store_true', help='只打印不推送（调试用，避免手滑发群）')
    ap.add_argument('--token', help='settoken 用：新的 token（也可以直接用位置参数）')
    ap.add_argument('--issued', help='settoken 用：token 的签发时间，默认现在（格式 2026-10-23 17:20:50）')
    ap.add_argument('--force', action='store_true', help='settoken 用：网络验不过也强制写入')
    ap.add_argument('--phone', help='login / start 用：手机号（默认读 pile.json 的 phone）')
    ap.add_argument('--unit', help='start 用：插座号，如 0119070000XX02')
    ap.add_argument('--hours', type=float, default=3.0, help='start 用：充几小时（默认 3）')
    ap.add_argument('--order-id', help='stop 用：指定订单号（默认自动取在充订单）')
    ap.add_argument('--confirm', action='store_true', help='stop/start 用：真的执行（不加只试运行）')
    args = ap.parse_args()

    if args.cmd == 'sim':
        return cmd_sim(args)

    cfg = load_config(args.config, args.fallback_session)
    token = cfg.get('token')
    if not token:
        print(f'找不到 token。要么 login 拿一份，要么建 {args.config}：')
        print('  {"token": "<抓包 checkPhoneNumber 响应里的 data.token>", '
              '"obtained_at": "2026-10-23 17:20:50"}')
        return 2

    if args.cmd == 'settoken':
        return cmd_settoken(args, cfg)

    if args.cmd == 'login':
        return cmd_login(args, cfg)

    if args.cmd == 'status':
        return cmd_status(args, cfg)

    if args.cmd == 'stop':
        return cmd_stop(args, cfg)

    if args.cmd == 'start':
        return cmd_start(args, cfg)

    if args.cmd == 'ping':
        print(f'token: {token_desc(cfg)}')
        try:
            rows = pile.orders(token)
            print(f'token: 有效；订单 {len(rows)} 条')
            if rows:
                r = pile.pick_order(rows)
                s = pile.snapshot(token, r.get('orderId'), order_row=r)
                print_snapshot(s)
            else:
                print('  还没有订单')
            w = pile.wallet(token)
            print(f"钱包: 余额 {_money(w.get('money'))}  累计支付 {_money(w.get('totalPay'))}")
        except pile.PileError as e:
            if pile.token_invalid(e):
                print(f'token: 已失效 ({e})')
                print('  处理：手机重开小程序，抓 checkPhoneNumber 的响应，把 data.token 换进 pile.json')
            else:
                print(f'失败: {e}')
            return 1
        return 0

    if args.cmd == 'orders':
        try:
            for r in pile.orders(token):
                print(json.dumps(r, ensure_ascii=False))
        except pile.PileError as e:
            print(f'失败: {e}')
            return 1
        return 0

    if args.cmd == 'once':
        try:
            print(json.dumps(pile.snapshot(token, cfg.get('order_id') or None),
                             ensure_ascii=False, indent=2))
        except pile.PileError as e:
            print(f'失败: {e}')
            return 1
        return 0

    # watch
    st = PileState(args.state, noload_after=args.noload_after)
    sink = CsvSink(args.csv, HEADER)
    print(f'===== {time.strftime("%Y-%m-%d %H:%M:%S")} 充电桩监控启动 =====')
    print(f'解释器 : {sys.executable}')
    print(f'token  : {token_desc(cfg)}')
    print(f'轮询   : 空闲 {args.interval}s / 充电 {args.interval_active}s   '
          f'0W 告警: {args.noload_after}s')
    print(f'推送   : {"钉钉" if (args.dingtalk or cfg.get("dingtalk_webhook")) else "未配置"}')
    print(f'CSV    : {os.path.abspath(args.csv)}')
    print('        （续 token 只需 settoken 写 pile.json，进程会自动热加载，不用重启）')

    try:
        cfg_mtime = os.path.getmtime(args.config)
    except OSError:
        cfg_mtime = 0
    last_print = None
    last_beat = time.time()
    login_alerted = False
    expiry_warned = False
    left = pile.token_left(cfg.get('token') or '')
    if left is not None and left < 86400:
        expiry_warned = True
        print(f'   ⚠️ token 剩余不足 1 天（{left / 3600:.1f} 小时），记得重新抓包')
        push(cfg, f'【电池充电桩】token 将于 {time.strftime("%m-%d %H:%M", time.localtime(time.time() + left))} '
                  f'过期，之后监控会中断，需重新抓包更新 pile.json', args)
    fail = 0
    while True:
        nap = args.interval
        try:
            # 热加载：settoken 改了 pile.json 就切过去，不用重启服务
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
                        print(f"{time.strftime('%H:%M:%S')}  · pile.json 已更新，切到新 token"
                              f"（{token_desc(cfg)}）")
                        push(cfg, '【电池充电桩】token 已热更新，监控继续', args)
            except OSError:
                pass

            s = pile.snapshot(token, cfg.get('order_id') or None)
            login_alerted = False
            fail = 0
            if sink.write([s['ts'], s.get('orderId'), int(bool(s.get('active'))), s.get('power'),
                           s.get('region'), s.get('usedTime'), s.get('usedElectric'),
                           s.get('totalPrice'), s.get('realPrice'), s.get('endType')]):
                print(f'{time.strftime("%H:%M:%S")}  · CSV 被外部替换，已重开（数据不再丢）')
                push(cfg, '【电池充电桩】CSV 文件被外部替换，已自动重开，数据未丢', args)

            key = (s.get('orderId'), s.get('active'), s.get('power'))
            if key != last_print:
                print(f"{time.strftime('%H:%M:%S')}  "
                      + (f"订单 {s['orderId']}  " + ('充电中' if s.get('active') else '已结束')
                         + (f"  {s['power']:.0f}W" if s.get('power') is not None else '')
                         if not s.get('idle') else '空闲'))
                last_print = key

            if args.heartbeat and time.time() - last_beat >= args.heartbeat * 60:
                last_beat = time.time()
                print(f"{time.strftime('%H:%M:%S')}  · 心跳  "
                      + ('充电中 ' + f"{s.get('power') or 0:.0f}W" if s.get('active') else '空闲'))

            for msg in st.feed(s):
                print('   -> ' + msg)
                push(cfg, msg, args)

            if not expiry_warned:
                left = pile.token_left(cfg.get('token') or '')
                if left is not None and left < 86400:
                    expiry_warned = True
                    print(f'   ⚠️ token 剩余不足 1 天（{left / 3600:.1f} 小时）')
                    push(cfg, f'【电池充电桩】token 将在 {left / 3600:.1f} 小时后过期，'
                              f'之后监控中断，需重新抓包更新 pile.json', args)

            nap = args.interval_active if s.get('active') else args.interval
        except pile.PileError as e:
            if pile.token_invalid(e):
                print(f'[{time.strftime("%H:%M:%S")}] token 失效 ({e})')
                log_token_expiry(cfg)
                phone = (cfg.get('phone') or '').strip()
                if phone:
                    try:
                        d = pile.login(phone)
                        token = d['token']
                        save_token(args.config, token, time.strftime('%Y-%m-%d %H:%M:%S'), phone)
                        cfg['token'] = token
                        login_alerted = False
                        print(f"{time.strftime('%H:%M:%S')}  · 已用手机号自动续期（{token_desc(cfg)}）")
                        continue
                    except Exception as e2:
                        print(f'   自动续期失败：{e2}')
                if not login_alerted:
                    push(cfg, '【电池充电桩】监控中断：token 已失效，需重新抓包更新 pile.json', args)
                    login_alerted = True
                time.sleep(max(args.interval, 900))
                continue
            print(f'[{time.strftime("%H:%M:%S")}] 接口报错: {e}')
        except KeyboardInterrupt:
            print('\n已停止')
            return 0
        except Exception as e:
            fail += 1
            print(f'[{time.strftime("%H:%M:%S")}] 失败: {e}')
            print(f'   [net] 尝试过：{net_describe()}')
            nap = min(args.interval * (2 ** min(fail, 4)), 3600)
        try:
            time.sleep(nap)
        except KeyboardInterrupt:
            print('\n已停止')
            return 0


if __name__ == '__main__':
    raise SystemExit(main())
