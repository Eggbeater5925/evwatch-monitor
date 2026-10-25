"""
huiming_watch.py — 荟铭充电桩监听（第三个数据源，与电池 / 铁塔 / 麦希充并行）

它和 pile_watch.py 的分工一样：只监听「这一单在不在充」，判满就远程结束，
**不做开始充电**（下单要选插座、时长、支付方式，属于人做的决定）。

和麦希充的区别：
  * 荟铭给真实功率 charging_w 和电量 electrics → 判满主要靠功率
  * 状态只有 131 充电中 / 666 已结束，没有结束原因字典
  * token 是 UUID，没有 exp，也没有登录接口 → 只能 settoken 手动换

用法：
  python xiaoha/huiming_watch.py ping
  python xiaoha/huiming_watch.py status
  python xiaoha/huiming_watch.py once
  python xiaoha/huiming_watch.py watch --interval-active 60
  python xiaoha/huiming_watch.py watch --dry-run      # 只打印不推送、不停
  python xiaoha/huiming_watch.py sim                  # 离线演示判满
  python xiaoha/huiming_watch.py settoken "<token>"
  python xiaoha/huiming_watch.py stop                 # 试运行
  python xiaoha/huiming_watch.py stop --confirm       # 真的结束
"""
from __future__ import annotations

import argparse
import json
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from xiaoha import huiming as hm  # noqa: E402
from xiaoha.csvsink import CsvSink  # noqa: E402
from xiaoha.net import describe as net_describe  # noqa: E402
from xiaoha.notify import push as push_any  # noqa: E402

CSV_HEADER = ['ts', 'orderId', 'active', 'status', 'power', 'energy',
              'money', 'elapsed', 'socket']


# ────────────────────────── 配置与状态

def load_config(path: str, fallback: str | None = None) -> dict:
    """huiming.json 为主；session.json 只借钉钉配置，不借手机号（这家用不上）"""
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


def save_token(path: str, token: str, obtained_at: str) -> dict:
    """只写 huiming.json 自己的键，别把 session.json 的钉钉配置复制进来"""
    try:
        raw = json.load(open(path, encoding='utf-8')) if os.path.exists(path) else {}
    except Exception:
        raw = {}
    raw.setdefault('_说明', '荟铭充电 token：抓包 profile 响应里的 data.userinfo.token')
    raw['token'] = token
    raw['obtained_at'] = obtained_at
    with open(path, 'w', encoding='utf-8') as fh:
        json.dump(raw, fh, ensure_ascii=False, indent=2)
        fh.write('\n')
    return raw


def token_desc(cfg: dict) -> str:
    """UUID token 没有 exp，只能说到手多久"""
    t = cfg.get('obtained_at')
    if not t:
        return '未记录取得时间'
    try:
        t0 = time.mktime(time.strptime(t, '%Y-%m-%d %H:%M:%S'))
    except Exception:
        return t
    days = (time.time() - t0) / 86400
    return f'取得于 {t}（已用 {days:.1f} 天；UUID 无 exp，失效只能重新抓）'


class HmState:
    """只记「这一单见过什么」，进程重启不丢判满进度"""

    def __init__(self, path: str | None = None):
        self.path = path
        self.active = False
        self.order_id = None
        self.peak_power = 0.0
        self.quiet_since = None
        self.noload_alerted = False
        self.last_end_id = None
        self.load()

    def load(self):
        if not self.path or not os.path.exists(self.path):
            return
        try:
            d = json.load(open(self.path, encoding='utf-8'))
            self.active = bool(d.get('active'))
            self.order_id = d.get('order_id')
            self.peak_power = float(d.get('peak_power') or 0)
            self.quiet_since = d.get('quiet_since')
            self.noload_alerted = bool(d.get('noload_alerted'))
            self.last_end_id = d.get('last_end_id')
        except Exception:
            pass

    def save(self):
        if not self.path:
            return
        try:
            json.dump({'active': self.active, 'order_id': self.order_id,
                       'peak_power': self.peak_power, 'quiet_since': self.quiet_since,
                       'noload_alerted': self.noload_alerted,
                       'last_end_id': self.last_end_id},
                      open(self.path, 'w', encoding='utf-8'), ensure_ascii=False)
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

        if oid and oid != self.order_id:
            self.order_id = oid
            self.peak_power = 0.0
            self.quiet_since = None
            self.noload_alerted = False

        power = float(s.get('power') or 0)
        if power > self.peak_power:
            self.peak_power = power

        if now_active and not self.active:
            out.append(start_text(s))
        if now_active:
            self.active = True
        elif self.active:
            self.active = False
            if oid and oid != self.last_end_id:
                self.last_end_id = oid
                out.append(end_text(s))
                extra = short_money_hint(s)
                if extra:
                    out.append(extra)
        self.save()
        return out


# ────────────────────────── 文案

def _money(v) -> str:
    try:
        return f'¥{float(v):.2f}'
    except (TypeError, ValueError):
        return '¥?'


def _dur(sec) -> str:
    try:
        sec = int(sec or 0)
    except (TypeError, ValueError):
        return '?'
    if sec <= 0:
        return '0 分钟'
    h, m = divmod(sec // 60, 60)
    return f'{h} 小时 {m} 分钟' if h else f'{m} 分钟'


def _where(s: dict) -> str:
    title = s.get('title') or '未知站点'
    sock = s.get('socket')
    return f'{title} {sock} 号插座' if sock is not None else title


def start_text(s: dict) -> str:
    bits = [f'【充电桩·荟铭】开始充电', _where(s)]
    bits.append(f'功率 {s.get("power", 0):.0f}W · 已充 {s.get("energy", 0):.3f} 度 · '
                f'{_money(s.get("money"))}')
    price = hm.price_hint(s)
    if price:
        bits.append(price)
    return '\n'.join(bits)


def progress_text(s: dict) -> str:
    return (f'【充电桩·荟铭】充电中 {_dur(s.get("elapsed"))}\n'
            f'{_where(s)}\n'
            f'功率 {s.get("power", 0):.0f}W · {s.get("energy", 0):.3f} 度 · '
            f'{_money(s.get("money"))}')


def end_text(s: dict) -> str:
    return (f'【充电桩·荟铭】充电结束\n'
            f'{_where(s)}\n'
            f'时长 {_dur(s.get("elapsed"))} · {s.get("energy", 0):.3f} 度 · '
            f'{_money(s.get("money"))}\n'
            f'（{s.get("statusText") or "已结束"}）')


def short_money_hint(s: dict) -> str | None:
    """付了钱但一度电都没充进去 —— 和麦希充那单 ¥1 一样的坑"""
    try:
        money = float(s.get('money') or 0)
        energy = float(s.get('energy') or 0)
    except (TypeError, ValueError):
        return None
    if money > 0 and energy <= 0.001:
        return (f'【充电桩·荟铭】钱可能白花\n'
                f'{_where(s)} 扣了 {_money(money)}，电量 {energy:.3f} 度\n'
                f'建议先在 App 里确认这笔怎么算的。')
    return None


def noload_text(s: dict) -> str:
    return (f'【充电桩·荟铭】计费了但没充上\n'
            f'{_where(s)} 已经开始 {_dur(s.get("elapsed"))}，功率一直是 0W\n'
            f'检查车有没有插好，或者这个插座是不是坏了。')


# ────────────────────────── 判满

def full_reason(s: dict, st: HmState, args, now: float | None = None) -> str | None:
    """返回判满理由；None = 继续充。

    三档：
      1. 功率「有载 → 空载」持续 full_minutes（必须先见过 peak ≥ load_watts）
      2. 已到购买时长 hour
      3. 状态变成 666（由 feed 处理结束，这里不重复判）
    """
    now = now or time.time()
    if not s.get('active'):
        return None

    power = float(s.get('power') or 0)

    if args.full_minutes > 0 and st.peak_power >= args.load_watts:
        if power <= args.idle_watts:
            if st.quiet_since is None:
                st.quiet_since = now
            elif now - float(st.quiet_since) >= args.full_minutes * 60:
                return (f'功率从 {st.peak_power:.0f}W 掉到 {power:.0f}W '
                        f'已 {args.full_minutes:g} 分钟（判为充满或已拔车）')
        else:
            st.quiet_since = None

    elapsed = s.get('elapsed') or 0
    hour = s.get('hour') or 0
    if args.max_hours > 0 and elapsed >= args.max_hours * 3600:
        return f'已充 {args.max_hours:g} 小时（--max-hours 上限）'
    if hour and elapsed >= hour * 3600:
        return f'已到购买时长 {hour:g} 小时'

    return None


# ────────────────────────── 推送

def order_id_of(args, cfg: dict):
    """--order-id 优先，其次配置文件；都没有就交给 snapshot 自己找"""
    return args.order_id or (cfg.get('order_id') or '') or None


def push(cfg: dict, text: str, args) -> bool:
    if getattr(args, 'dry_run', False):
        print('   [dry-run] 不发送')
        return False
    return push_any(
        text,
        dingtalk_webhook=args.dingtalk or cfg.get('dingtalk_webhook'),
        dingtalk_secret=args.dingtalk_secret or cfg.get('dingtalk_secret'),
        wecom_webhook=args.webhook,
    )


# ────────────────────────── 命令

def print_snapshot(s: dict) -> None:
    if s.get('idle'):
        print('当前：没有订单')
        return
    print(f'订单  : {s.get("number")}（id={s.get("orderId")}）')
    print(f'站点  : {_where(s)}   {s.get("address") or ""}')
    print(f'状态  : {s.get("statusText")}'
          + (f'   已充 {_dur(s.get("elapsed"))}' if s.get('active') else ''))
    suffix = '' if s.get('active') else '（结束时最后记录）'
    print(f'功率  : {s.get("power", 0):.1f}W{suffix}')
    print(f'电量  : {s.get("energy", 0):.3f} 度')
    if s.get('active'):
        print(f'金额  : {_money(s.get("money"))}（充电中不累加，结束时结算）')
    else:
        print(f'金额  : {_money(s.get("money"))}（实付 {_money(s.get("realMoney"))}）')
    print(f'购买  : {s.get("hour") or 0:g} 小时')
    price = hm.price_hint(s)
    if price:
        print(f'电价  : {price}')


def cmd_sim(args) -> int:
    """离线演示：0W → 790W → 掉到 3W → 判满"""
    print('离线演示（不发请求、不推送）\n')
    st = HmState()          # 不传 path，不读本地状态
    fake = [
        (0, 0.0, 0.000, 0.00, '刚下单'),
        (30, 0.0, 0.000, 0.00, '还没插车'),
        (90, 790.0, 0.031, 0.05, '插上了'),
        (600, 812.0, 0.402, 0.62, '正常充电'),
        (1500, 800.0, 1.120, 1.71, '正常充电'),
        (3000, 3.0, 1.480, 2.26, '车快满了，功率掉下来'),
        (3300, 2.0, 1.483, 2.27, '空载第 5 分钟'),
        (3660, 2.0, 1.484, 2.27, '空载第 11 分钟'),
    ]
    for elapsed, power, energy, money, note in fake:
        s = {'active': True, 'orderId': 'demo-1', 'number': 'DEMO0001',
             'title': '演示站点', 'socket': 9, 'hour': 2,
             'power': power, 'energy': energy, 'money': money,
             'elapsed': elapsed, 'statusText': '充电中', 'elecPrice': {}}
        st.peak_power = max(st.peak_power, power)
        reason = full_reason(s, st, args, now=elapsed)
        print(f't={elapsed:5d}s  {power:6.0f}W  {energy:.3f} 度  {money:5.2f} 元  '
              f'→ {reason or "继续充"}   （{note}）')
    print('\n（以上只是判定过程，没有发送任何请求）')
    return 0


def cmd_ping(args, cfg: dict) -> int:
    token = cfg.get('token')
    print(f'token: {token_desc(cfg)}')
    p = hm.profile(token)
    u = p.get('userinfo') or {}
    mobile = str(u.get('mobile') or '')
    print(f'账号 : id={u.get("id")} 手机={mobile[:3]}****{mobile[-4:] if mobile else ""} '
          f'余额={_money(u.get("money"))}')
    has = hm.has_using(token)
    print(f'在充 : {"是" if has.get("has") else "否"}'
          + (f'  订单 {has.get("info", {}).get("order_id")}' if has.get('has') else ''))
    rows = hm.orders(token, pagesize=3)
    print(f'订单 : {len(rows)} 条（最近 3 条）')
    for r in rows[:3]:
        print(f'   {r.get("id")}  {hm.status_text(r.get("status"))}  '
              f'{_money(r.get("orders_money"))}  {r.get("area_name") or ""}')
    return 0


def cmd_status(args, cfg: dict) -> int:
    s = hm.snapshot(cfg['token'], order_id_of(args, cfg))
    print_snapshot(s)
    return 0


def cmd_orders(args, cfg: dict) -> int:
    rows = hm.orders(cfg['token'], pagesize=args.pagesize)
    for r in rows:
        print(f'{r.get("id"):>10}  {hm.status_text(r.get("status")):<6}  '
              f'{_money(r.get("orders_money")):>8}  {r.get("ctime")}  '
              f'{r.get("area_name") or ""}')
    print(f'共 {len(rows)} 条')
    return 0


def cmd_once(args, cfg: dict) -> int:
    s = hm.snapshot(cfg['token'], order_id_of(args, cfg))
    print_snapshot(s)
    return 0


def cmd_settoken(args, cfg: dict) -> int:
    tok = (args.token or args.value or '').strip().strip('"').strip("'")
    if not tok:
        print('用法：python xiaoha/huiming_watch.py settoken "<token>"')
        print('token 在哪：抓包里 profile 响应的 data.userinfo.token')
        return 2
    print('验证中…')
    try:
        p = hm.profile(tok)
        u = p.get('userinfo') or {}
        print(f'验证通过：账号 id={u.get("id")} 余额={_money(u.get("money"))}')
    except hm.HmError as e:
        print(f'验证失败：{e}')
        print('  没有写入。')
        return 1
    except Exception as e:
        print(f'网络异常：{e}')
        if not args.force:
            print('  没验成，但 token 格式没问题。加 --force 强制写入。')
            return 1
    issued = args.issued or time.strftime('%Y-%m-%d %H:%M:%S')
    raw = save_token(args.config, tok, issued)
    print(f'已写入 {args.config}')
    print(f'token: {token_desc(raw)}')
    return 0


def cmd_stop(args, cfg: dict) -> int:
    token = cfg['token']
    oid = args.order_id or cfg.get('order_id')
    if not oid:
        has = hm.has_using(token)
        if not has.get('has'):
            print('当前没有在充订单，无需停止')
            return 0
        oid = (has.get('info') or {}).get('order_id')
    if not args.confirm:
        print(f'[试运行] 将结束订单 {oid}')
        print('确认无误后加 --confirm 真执行')
        return 0
    print(f'结束订单 {oid}…')
    r = hm.close_charge(token, oid)
    print(f'接口返回：{r}')
    time.sleep(3)
    try:
        d = hm.details(token, oid)
        print(f'复查：{hm.status_text(d.get("status"))}')
    except hm.HmError as e:
        print(f'复查失败（不影响已发出的停止请求）：{e}')
    return 0


def cmd_watch(args, cfg: dict) -> int:
    token = cfg['token']
    st = HmState(args.state)
    sink = CsvSink(args.csv, CSV_HEADER)
    fail = 0
    last_progress = 0.0
    last_beat = time.time()
    noload_since = None
    stopped = False

    print(f'===== {time.strftime("%Y-%m-%d %H:%M:%S")} 荟铭充电桩监听启动 =====')
    print(f'token  : {token_desc(cfg)}')
    print(f'轮询   : 空闲 {args.interval}s / 充电中 {args.interval_active}s')
    print(f'自动停 : {"关闭（只监听）" if args.no_auto_stop else "开启"}'
          f'   判满：有载(≥{args.load_watts:g}W) → 空载(≤{args.idle_watts:g}W) '
          f'持续 {args.full_minutes:g} 分钟')
    print(f'推送   : {"钉钉" if (args.dingtalk or cfg.get("dingtalk_webhook")) else "未配置"}')
    print(f'CSV    : {os.path.abspath(args.csv)}')

    while True:
        try:
            s = hm.snapshot(token, cfg.get('order_id') or None)
            fail = 0
            now = time.time()

            for msg in st.feed(s):
                print('   -> ' + msg.replace('\n', ' / '))
                push(cfg, msg, args)

            if s.get('idle'):
                if args.heartbeat and now - last_beat >= args.heartbeat * 60:
                    print(f'{time.strftime("%H:%M:%S")}  · 空闲（没有订单）')
                    last_beat = now
                stopped = False
                noload_since = None
                time.sleep(args.interval)
                continue

            if s.get('active'):
                if stopped:
                    print(f'{time.strftime("%H:%M:%S")}  · 又检测到在充（可能换了一单）')
                    stopped = False

                print(f'[{time.strftime("%H:%M:%S")}] 充电中 {_dur(s.get("elapsed"))}  '
                      f'{s.get("power", 0):.0f}W  {s.get("energy", 0):.3f} 度  '
                      f'{_money(s.get("money"))}')

                sink.write([s['ts'], s.get('orderId'), 1, s.get('status'),
                            s.get('power'), s.get('energy'), s.get('money'),
                            s.get('elapsed'), s.get('socket')])

                # 计费了但功率一直 0
                if s.get('power', 0) <= 0.5 and (s.get('elapsed') or 0) >= args.noload_after:
                    if not st.noload_alerted:
                        st.noload_alerted = True
                        print('   -> 计费了但没充上（功率 0W）')
                        push(cfg, noload_text(s), args)

                # 进度
                if args.progress_min and now - last_progress >= args.progress_min * 60:
                    last_progress = now
                    push(cfg, progress_text(s), args)

                # 判满
                reason = full_reason(s, st, args, now)
                if reason and not args.no_auto_stop:
                    print(f'{time.strftime("%H:%M:%S")}  · 判满：{reason}')
                    if args.dry_run:
                        print('   [dry-run] 不发停止请求')
                    else:
                        try:
                            hm.close_charge(token, s['orderId'])
                            print('   → 已发送结束请求')
                            push(cfg, f'【充电桩·荟铭】已自动结束\n{_where(s)}\n{reason}\n'
                                      f'{_dur(s.get("elapsed"))} · {s.get("energy", 0):.3f} 度 · '
                                      f'{_money(s.get("money"))}', args)
                        except hm.HmError as e:
                            print(f'   → 结束失败：{e}')
                            push(cfg, f'【充电桩·荟铭】自动结束失败：{e}\n请手动处理', args)
                    stopped = True

                nap = args.interval_active
            else:
                # 已结束
                sink.write([s['ts'], s.get('orderId'), 0, s.get('status'),
                            s.get('power'), s.get('energy'), s.get('money'),
                            s.get('elapsed'), s.get('socket')])
                noload_since = None
                nap = args.interval

            if args.heartbeat and now - last_beat >= args.heartbeat * 60:
                print(f'{time.strftime("%H:%M:%S")}  · 心跳  {"在充" if s.get("active") else "已结束"}')
                last_beat = now

        except hm.HmError as e:
            if hm.token_invalid(e):
                print(f'[{time.strftime("%H:%M:%S")}] token 疑似失效：{e}')
                push(cfg, '【充电桩·荟铭】token 失效，监控中断；需重新抓包后 settoken', args)
                time.sleep(max(args.interval, 900))
                continue
            print(f'[{time.strftime("%H:%M:%S")}] 接口报错：{e}')
            nap = args.interval
        except KeyboardInterrupt:
            print('\n已停止')
            return 0
        except Exception as e:
            fail += 1
            print(f'[{time.strftime("%H:%M:%S")}] 失败：{e}')
            print(f'   [net] 尝试过：{net_describe()}')
            nap = min(args.interval * (2 ** min(fail, 4)), 3600)

        try:
            time.sleep(nap)
        except KeyboardInterrupt:
            print('\n已停止')
            return 0


def main() -> int:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(line_buffering=True)
        except Exception:
            pass

    ap = argparse.ArgumentParser()
    ap.add_argument('cmd', choices=['ping', 'status', 'orders', 'once', 'watch',
                                    'sim', 'settoken', 'stop'])
    ap.add_argument('value', nargs='?', help='settoken 用：新 token')
    ap.add_argument('--config', default='huiming.json')
    ap.add_argument('--fallback-session', default='session.json',
                    help='只从这里借 dingtalk_webhook / dingtalk_secret')
    ap.add_argument('--csv', default='huiming.csv')
    ap.add_argument('--state', default='.huiming_state.json')
    ap.add_argument('--order-id', help='盯死某一单（调试用）')
    ap.add_argument('--interval', type=int, default=300, help='空闲轮询（秒）')
    ap.add_argument('--interval-active', type=int, default=60, help='充电中轮询（秒）')
    ap.add_argument('--heartbeat', type=int, default=30, help='每 N 分钟一行心跳（0=关）')
    ap.add_argument('--progress-min', type=int, default=30, help='每 N 分钟推一条进度（0=不推）')
    ap.add_argument('--noload-after', type=int, default=180, help='开始 N 秒后功率仍 0W 就告警')
    ap.add_argument('--load-watts', type=float, default=20, help='有载判定：≥N 瓦算在充')
    ap.add_argument('--idle-watts', type=float, default=8, help='空载判定：≤N 瓦算没充')
    ap.add_argument('--full-minutes', type=float, default=10, help='空载持续 N 分钟判满（0=关）')
    ap.add_argument('--max-hours', type=float, default=0, help='超过 N 小时强制停（0=不限）')
    ap.add_argument('--no-auto-stop', action='store_true', help='只监听，永不自动停')
    ap.add_argument('--dry-run', action='store_true', help='不推送、不发停止请求')
    ap.add_argument('--dingtalk')
    ap.add_argument('--dingtalk-secret')
    ap.add_argument('--webhook')
    ap.add_argument('--token', help='settoken 用')
    ap.add_argument('--issued', help='settoken 用：token 取得时间')
    ap.add_argument('--force', action='store_true', help='settoken 网络验不过也写入')
    ap.add_argument('--pagesize', type=int, default=10)
    ap.add_argument('--confirm', action='store_true', help='stop 用：真执行')
    args = ap.parse_args()

    if args.cmd == 'sim':
        return cmd_sim(args)

    cfg = load_config(args.config, args.fallback_session)

    if args.cmd == 'settoken':
        return cmd_settoken(args, cfg)

    token = cfg.get('token')
    if not token:
        print(f'找不到 token。先抓包，然后：')
        print(f'  python xiaoha/huiming_watch.py settoken "<profile 响应里的 data.userinfo.token>"')
        return 2

    if args.cmd == 'ping':
        return cmd_ping(args, cfg)
    if args.cmd == 'status':
        return cmd_status(args, cfg)
    if args.cmd == 'orders':
        return cmd_orders(args, cfg)
    if args.cmd == 'once':
        return cmd_once(args, cfg)
    if args.cmd == 'stop':
        return cmd_stop(args, cfg)
    if args.cmd == 'watch':
        return cmd_watch(args, cfg)
    return 2


if __name__ == '__main__':
    raise SystemExit(main())
