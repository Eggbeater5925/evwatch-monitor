"""
tailg.py — 台铃（TAILG）车辆电池信息

接口（抓包 207）
----------------
    POST https://www.tailgdd.com/v1/api/app/mine/batteryInfo
    authorization: <登录后下发的令牌；800 字节 AES 密文，整串 percent-encode>
    content-type: application/json
    body: {}

响应字段（gzip 压缩的 JSON）：

    code / success / msg
    data.voltage            实时电压（0.1V 分辨率，本机实测 65.2）
    data.dumpEnergyPercent  剩余电量百分比
    data.capacitance        容量 Ah
    data.batteryTypeId      int，2 = 锂电
    data.batteryTypeLabel   "锂电电池"
    data.batterySpecLabel   "锂电电池48V48AH" ← 标称规格，只能当提示
    data.batteryScore / loopCount / remainingMileage / mileage / batteryBindDate

**这个接口没有充电状态标志，也没有电流**，只有一路电压。所以充电阶段交给
`evwatch/charge_state.py` 从电压序列里推。

注意 `batterySpecLabel` 只是标称，别拿它当判据：本机抓到的这台标着 48V48AH，
实际读到 65.2V —— 48V 级的 13 串锂电满充才 54.6V，物理上不可能。
真实串数只能由观察到的峰值反推（见 charge_state.guess_spec）。

用法
----
    python evwatch/tailg.py once                    # 打一次真实请求
    python evwatch/tailg.py replay <抓包响应文件>    # 离线解一条抓包，不联网
    python evwatch/tailg.py raw                     # 原样打印解析后的 data

前置：把抓包里的 authorization 粘进 config/tailg.json（见 examples/tailg.example.json）
失效了：python evwatch/tailg_login.py login --code 123456（短信登录，见 tailg_login.py）
"""
from __future__ import annotations

import argparse
import gzip
import json
import os
import re
import sys
import urllib.parse
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from evwatch import paths  # noqa: E402
from evwatch.net import urlopen as _urlopen  # noqa: E402

HOST = 'www.tailgdd.com'
PATH = '/v1/api/app/mine/batteryInfo'
UA = 'TLSmartBike/3.5.4 (iPhone; iOS 26.6.1; Scale/3.00)'

# 只宣告 gzip：抓包里客户端还带 br，但标准库没有 brotli，带上了也解不开
ACCEPT_ENCODING = 'gzip'

class ApiError(Exception):
    def __init__(self, code, msg):
        self.code = code
        self.msg = msg
        super().__init__(f'code={code} msg={msg}')


# ── 令牌 ────────────────────────────────────────────────────────────────
def token_header(tok: str) -> str:
    """令牌在请求头里是整串 percent-encode 的。

    配置里存解码后的 base64 或原始编码串都能吃：先 unquote（不含 % 时是空操作），
    再整体 quote，得到跟抓包一模一样的形式。
    """
    t = urllib.parse.unquote((tok or '').strip())
    return urllib.parse.quote(t, safe='')


def load_session() -> dict:
    p = paths.config('tailg.json')
    if not os.path.exists(p):
        raise SystemExit(f'缺少 {p}，先照 examples/tailg.example.json 填一份')
    with open(p, encoding='utf-8') as f:
        s = json.load(f)
    if not s.get('authorization'):
        raise SystemExit(f'{p} 里的 authorization 是空的')
    return s


# ── 传输 ────────────────────────────────────────────────────────────────
def build_request(session: dict) -> urllib.request.Request:
    req = urllib.request.Request(f'https://{HOST}{PATH}', data=b'{}', method='POST')
    req.add_header('content-type', 'application/json')
    req.add_header('accept', '*/*')
    req.add_header('authorization', token_header(session['authorization']))
    req.add_header('accept-encoding', ACCEPT_ENCODING)
    req.add_header('accept-language', 'zh-Hans-US;q=1')
    req.add_header('language', session.get('language', 'zh_CN'))
    req.add_header('user-agent', session.get('user_agent', UA))
    return req


def decode_body(raw: bytes, encoding: str = '') -> bytes:
    enc = (encoding or '').lower()
    if 'gzip' in enc or (not enc and raw[:2] == b'\x1f\x8b'):
        return gzip.decompress(raw)
    return raw


def fetch(session: dict, timeout: float = 15) -> dict:
    req = build_request(session)
    resp = _urlopen(req, timeout=timeout)
    raw = resp.read()
    body = decode_body(raw, resp.headers.get('content-encoding', ''))
    obj = json.loads(body.decode('utf-8'))
    if obj.get('code') not in (0, None):
        raise ApiError(obj.get('code'), obj.get('msg'))
    return obj


# ── 抓包回放（离线，不需要联网，也不需要有效令牌）──────────────────────
def parse_capture(path: str) -> dict:
    """解一条 Proxyman 存的原始响应 txt，返回 JSON。"""
    with open(path, 'rb') as f:
        raw = f.read()
    sep = raw.find(b'\r\n\r\n')
    if sep < 0:
        raise ValueError('不是 HTTP 报文（找不到空行分隔）')
    head = raw[:sep].decode('utf-8', 'replace')
    body = raw[sep + 4:]
    enc = ''
    for line in head.splitlines():
        if line.lower().startswith('content-encoding:'):
            enc = line.split(':', 1)[1].strip()
    return json.loads(decode_body(body, enc).decode('utf-8'))


# ── 归一化 ──────────────────────────────────────────────────────────────
def normalize(obj: dict) -> dict:
    d = obj.get('data') or {}
    spec = d.get('batterySpecLabel') or ''
    nominal, ah = parse_spec(spec)
    return {
        'voltage': _num(d.get('voltage')),
        'soc': _num(d.get('dumpEnergyPercent')),
        'capacity_ah': _num(d.get('capacitance')),
        'chem_label': d.get('batteryTypeLabel') or '',
        'chem_id': d.get('batteryTypeId'),
        'spec': spec,
        'nominal_v': nominal,
        'spec_ah': ah,
        'score': _num(d.get('batteryScore')),
        'loops': _num(d.get('loopCount')),
        'bind_date': d.get('batteryBindDate') or '',
    }


def parse_spec(label: str) -> tuple[float | None, float | None]:
    """"锂电电池48V48AH" → (48.0, 48.0)。取不到就返回 (None, None)。"""
    s = (label or '').upper().replace(' ', '')
    v = re.search(r'(\d+(?:\.\d+)?)V', s)
    a = re.search(r'(\d+(?:\.\d+)?)AH', s)
    return (float(v.group(1)) if v else None,
            float(a.group(1)) if a else None)


def _num(x):
    try:
        return float(x)
    except (TypeError, ValueError):
        return None


# ── CLI ─────────────────────────────────────────────────────────────────
def main(argv: list) -> int:
    ap = argparse.ArgumentParser(description='台铃 TAILG 电池信息')
    sub = ap.add_subparsers(dest='cmd')
    sub.add_parser('once', help='打一次真实请求')
    p_rep = sub.add_parser('replay', help='离线解一条抓包响应')
    p_rep.add_argument('file')
    sub.add_parser('raw', help='原样打印 data')
    a = ap.parse_args(argv)

    sess = {}
    if a.cmd == 'replay':
        obj = parse_capture(a.file)
    else:
        sess = load_session()
        obj = fetch(sess)

    if a.cmd == 'raw':
        print(json.dumps(obj.get('data'), ensure_ascii=False, indent=1))
        return 0

    n = normalize(obj)
    print(f"  电压      {n['voltage']} V")
    print(f"  电量      {n['soc']} %")
    print(f"  容量      {n['capacity_ah']} Ah")
    print(f"  体系      {n['chem_label']}（typeId={n['chem_id']}）")
    print(f"  标称      {n['spec']}  →  {n['nominal_v']}V / {n['spec_ah']}Ah")
    print(f"  绑定于    {n['bind_date']}  循环 {n['loops']}  健康 {n['score']}")

    # 标称是用户在 app 里手选的型号，可能根本不对（选不到自己的型号就只能瞎选），
    # 所以只有「没在脚本侧校准过」时才拿它当异常提示。
    v, nom = n['voltage'], n['nominal_v']
    if sess.get('cells'):
        print(f"\n  已校准：{sess.get('chemistry', '?')} {sess['cells']} 串，"
              f"app 里的「{n['spec']}」和电量百分比一律忽略")
    elif v and nom and v > nom * 1.15:
        print(f'\n  ⚠️  实测 {v}V 比标称 {nom}V 高 {(v / nom - 1) * 100:.0f}%：'
              f'app 里的标称是手选的、可能不对。跑 '
              f'`tailg_watch.py calibrate --chem ... --nominal ...` 校准一次')
    return 0


if __name__ == '__main__':
    raise SystemExit(main(sys.argv[1:]))
