"""
tailg_watch.py — 台铃（TAILG）电压轮询 + 充电阶段判定

这个数据源只给一路电压（外加一个未必可信的电量百分比），
所以充电阶段全部交给 `evwatch/charge_state.py`：靠电压序列的「形状」判断，
不依赖任何写死的伏特阈值。

用法：
  python evwatch/tailg_watch.py once                     # 取一次并打印判定
  python evwatch/tailg_watch.py watch --interval 300     # 持续轮询（默认 5 分钟）
  python evwatch/tailg_watch.py spec                     # 用历史峰值反推体系/串数

产物：
  data/tailg.csv                     每次采样的原始值与判定
  data/charge_<pack>-<hash>.json     该电池的自标定档案（峰值、体系）

判满会推送（钉钉，配置从 config/tailg.json 或 config/session.json 借）。
"""
from __future__ import annotations

import argparse
import json
import os
import sys
import time
import traceback

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from evwatch import paths  # noqa: E402
from evwatch.tailg import ApiError, fetch, load_session, normalize  # noqa: E402
from evwatch.charge_state import (  # noqa: E402
    ChargeTracker, FULL, IDLE, derive_cells, guess_spec, load_profile, save_profile,
)
from evwatch.csvsink import CsvSink  # noqa: E402
from evwatch.notify import push as push_any  # noqa: E402

CSV_NAME = 'tailg.csv'
CSV_HEADER = ['ts', 'voltage', 'soc', 'capacity_ah', 'spec', 'state', 'k', 'drop', 'reason']


def pack_id(cfg: dict, info: dict) -> str:
    """每块电池一份档案。接口不返回电池序列号，用「标称+绑定日期」当指纹。"""
    if cfg.get('pack_id'):
        return str(cfg['pack_id'])
    return f"tailg-{info.get('spec') or 'unknown'}-{info.get('bind_date') or ''}".strip('-')


def tracker_for(cfg: dict, info: dict) -> ChargeTracker:
    prof = load_profile(pack_id(cfg, info))
    if cfg.get('chemistry'):
        prof.chemistry = cfg['chemistry']
    if cfg.get('cells'):
        prof.cells = int(cfg['cells'])
    return ChargeTracker(prof)


def dingtalk(cfg: dict) -> tuple:
    """推送配置优先取本家配置，其次借用 session.json（和其他 watcher 一致）"""
    hook = cfg.get('dingtalk_webhook')
    secret = cfg.get('dingtalk_secret')
    if hook:
        return hook, secret
    p = paths.config('session.json')
    if os.path.exists(p):
        try:
            with open(p, encoding='utf-8') as f:
                s = json.load(f)
            return s.get('dingtalk_webhook'), s.get('dingtalk_secret')
        except (OSError, ValueError):
            pass
    return None, None


def sample(cfg: dict, tr: ChargeTracker, sink: CsvSink, info: dict | None = None) -> tuple:
    """取一次、记一行。返回 (reading, info)。已取过的可以传进来少打一次请求。"""
    if info is None:
        info = normalize(fetch(load_session()))
    v = info['voltage']
    if not v:
        raise RuntimeError('响应里没有 voltage')
    r = tr.update(time.time(), v)
    if sink.write([time.strftime('%Y-%m-%d %H:%M:%S'), v, info['soc'], info['capacity_ah'],
                   info['spec'], r.state, f'{r.k:.4f}' if r.k else '', f'{r.drop:.4f}',
                   r.reason]):
        print('   CSV 被外部替换，已重新打开')
    save_profile(tr.p)
    return r, info


def show(r, info: dict) -> None:
    print(f"  {time.strftime('%H:%M:%S')}  {r.text()}")
    if info.get('soc') is not None:
        print(f"     电量 {info['soc']:.0f}%   容量 {info['capacity_ah']}Ah   "
              f"{info['spec']}   ← 都是 app 里手选的型号，不可信")


def write_cfg(patch: dict) -> dict:
    """把校准结果写回 config/tailg.json（保留 authorization 等其它键）"""
    p = paths.config('tailg.json')
    cfg = {}
    if os.path.exists(p):
        try:
            with open(p, encoding='utf-8') as f:
                cfg = json.load(f)
        except (OSError, ValueError):
            cfg = {}
    cfg.update(patch)
    with open(p, 'w', encoding='utf-8') as f:
        json.dump(cfg, f, ensure_ascii=False, indent=1)
    return cfg


def calibrate(a, cfg: dict, info: dict) -> int:
    """脚本侧校准：app 里选不到你的型号时，在这里声明真实规格。"""
    r = derive_cells(a.chem or cfg.get('chemistry') or '',
                     a.nominal or cfg.get('nominal_v') or 0,
                     a.full or 0, a.cells or 0)
    if not r['ok']:
        print(f"  ✗ {r['error']}")
        return 2

    print(f"  {r['label']} · {r['cells']} 串")
    print(f"    标称 {r['nominal']}V    满充 {r['cv']}V    充满后回落约 {r['drop_at_full'] * 100:.1f}%")
    for w in r['warnings']:
        print(f'  ⚠️  {w}')

    # 和已观测到的峰值对一下：峰值远低于满充点，说明还没跑过完整充电
    prof = load_profile(pack_id(cfg, info))
    peak = prof.v_peak_hist
    if peak > 0:
        ratio = peak / r['cv']
        if ratio < 0.90:
            print(f"  ℹ️  目前观测峰值只有 {peak:.1f}V（满充点的 {ratio * 100:.0f}%），"
                  f"还没充到顶，别用峰值反推串数")
        elif ratio > 1.03:
            print(f"  ⚠️  观测峰值 {peak:.1f}V 已经超过满充点 {r['cv']}V —— "
                  f"串数或体系可能有误，再核一次")
        else:
            print(f"  ✓ 观测峰值 {peak:.1f}V 与满充点 {r['cv']}V 对得上")
    else:
        print('  ℹ️  还没有峰值数据，等一次完整充电后再跑 `spec` 复核')

    if a.dry:
        print('  （--dry：只算不写）')
        return 0

    patch = {'chemistry': r['chem'], 'cells': r['cells']}
    if a.nominal:
        patch['nominal_v'] = a.nominal
    if a.ah:
        patch['capacity_ah'] = a.ah
    if a.pack_id:
        patch['pack_id'] = a.pack_id
    newcfg = write_cfg(patch)
    prof = load_profile(pack_id(newcfg, info))
    prof.chemistry, prof.cells = r['chem'], r['cells']
    save_profile(prof)
    print(f'  已写入 config/tailg.json；档案 {pack_id(newcfg, info)} 同步更新')
    return 0


def main(argv: list) -> int:
    ap = argparse.ArgumentParser(description='台铃电压轮询与充电判定')
    sub = ap.add_subparsers(dest='cmd')
    sub.add_parser('once')
    p_w = sub.add_parser('watch')
    p_w.add_argument('--interval', type=float, default=300, help='秒，默认 300')
    p_w.add_argument('--quiet', action='store_true', help='状态没变就不打印')
    p_w.add_argument('--count', type=int, default=0, help='采够这么多次就退出，0=一直跑')
    sub.add_parser('spec')
    p_c = sub.add_parser('calibrate', help='脚本侧校准：声明真实体系/串数')
    p_c.add_argument('--chem', help='lead_acid / nmc / lfp')
    p_c.add_argument('--nominal', type=float, default=0, help='标称电压，如 64')
    p_c.add_argument('--full', type=float, default=0, help='充电器满充电压，如 73')
    p_c.add_argument('--cells', type=int, default=0, help='直接给串数')
    p_c.add_argument('--ah', type=float, default=0, help='容量，只用于显示')
    p_c.add_argument('--pack-id', help='固定档案名（换电池时才改）')
    p_c.add_argument('--dry', action='store_true', help='只算不写')
    a = ap.parse_args(argv)

    cfg = load_session()

    if a.cmd == 'calibrate':
        try:
            info0 = normalize(fetch(cfg))
        except Exception as e:  # noqa: BLE001
            print(f'  ℹ️  实时接口不可用（{type(e).__name__}），只按配置里的量推算')
            info0 = {}
        return calibrate(a, cfg, info0)

    info0 = normalize(fetch(cfg))     # 先取一次，拿到规格指纹
    tr = tracker_for(cfg, info0)

    if a.cmd == 'spec':
        peak = tr.p.v_peak_hist
        print(f'  历史峰值 {peak:.2f}V' if peak else '  还没有峰值数据，先跑 watch 攒几次')
        if tr.p.chem:
            per = {'lead_acid': 2.0, 'nmc': 3.7, 'lfp': 3.2}[tr.p.chemistry]
            print(f"  已校准 {tr.p.chem.label} {tr.p.cells} 串 → 标称 {tr.p.cells * per:.1f}V，"
                  f"满充 {tr.p.cells * tr.p.chem.cv:.1f}V")
        if info0.get('nominal_v'):
            print(f"  app 里手选的是 {info0['nominal_v']}V / {info0['spec_ah']}Ah"
                  f"（{info0['spec']}），不可信")
        for c in guess_spec(peak, tr.p.chemistry if tr.p.chem else '',
                            info0.get('nominal_v') or 0):
            off = '  ⚠️ 与标称差很远' if c['nominal_off'] else ''
            print(f"  候选 {c['label']} {c['cells']} 串 —— 满充 {c['peak_at_full']}V，"
                  f"标称 {c['nominal']}V，误差 {c['err'] * 100:.1f}%{off}")
        return 0

    if a.cmd in (None, 'once'):
        sink = CsvSink(paths.data(CSV_NAME), CSV_HEADER)
        r, info = sample(cfg, tr, sink, info0)
        show(r, info)
        peak = tr.p.v_peak_hist
        print(f'  档案峰值 {peak:.2f}V，样本 {tr.p.samples}')
        return 0

    # watch
    paths.ensure_dirs()
    sink = CsvSink(paths.data(CSV_NAME), CSV_HEADER)
    hook, secret = dingtalk(cfg)
    interval = a.interval
    print(f'开始轮询，间隔 {interval:.0f}s；档案 {pack_id(cfg, info0)}')
    last = None
    n = 0
    while a.count <= 0 or n < a.count:
        n += 1
        t0 = time.time()
        try:
            r, info = sample(cfg, tr, sink)
            if not a.quiet or r.state != last:
                show(r, info)
            if r.state == FULL and last != FULL and hook:
                push_any(f"台铃已充满：{info['voltage']}V（{r.reason}）",
                         dingtalk_webhook=hook, dingtalk_secret=secret)
            if r.state == IDLE and last == FULL:
                print('   已断开充电')
            last = r.state
        except ApiError as e:
            print(f'  ✗ 接口报错 {e.msg}（code={e.code}）—— 令牌多半失效了：'
                  f'先在台铃 App 里点「获取验证码」拿 6 位短信码，再跑 '
                  f'`python evwatch/tailg_login.py login --code 123456`')
            if e.code in (401, 403):
                return 2
        except Exception as e:  # noqa: BLE001
            print(f'  ✗ 本次失败：{type(e).__name__}: {e}')
            if os.environ.get('EVWATCH_DEBUG'):
                traceback.print_exc()
        if a.count > 0 and n >= a.count:
            break
        time.sleep(max(5.0, interval - (time.time() - t0)))
    print(f'已采 {n} 次，退出')


if __name__ == '__main__':
    raise SystemExit(main(sys.argv[1:]))
