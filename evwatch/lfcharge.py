"""
lfcharge.py — 雷风充电（user.lfcharge.com，微信小程序「户外充电」）充电桩数据源

已接入的四家平台对比：

  * 麦希充：明文 form POST，token 在 body（JWT 7 天），先用后付（额度/实扣）
  * 荟铭  ：明文 form POST，token 是 UUID，电费按度 + 服务费按小时（2.5 分钟免额）
  * 充电啦：form/json POST，token 在请求头 wxtoken（JWT 10 天），首 60 分钟免服务费
  * 雷风  ：统一 POST /cfs/service.json，serviceId 区分接口，**不用 token，只认 userId**
            （抓包里 137 个请求的 token 字段全是空字符串），余额预付 + 结算多退少补

接口全部来自 2026-12-24 抓包（详见 docs/雷风-接口分析.md）。明文 JSON，无加密无签名
（只有「开始充电」RechargeService_new 的 data 是 AES 密文，本工具不自动开始充电）。

计费模型（用 6 笔实测订单反推，全部吻合到 0.01 元）：
  * 电费 = 度数 × 0.8 元/度
  * 服务费 = 功率档小时价 × 实际秒数 / 3600
    档位（该站点）：0-40W 0.2 / 41-200W 0.45 / 201-400W 0.65 / 401-600W 0.8 /
                    601-1000W 1.6 / 1001-1500W 2.3 元/小时
  * 没有免费时长（4.5 分钟那单也收了 0.2 元）
  * 合计四舍五入到 settlingVolume（站点配置 10 分 = 0.1 元）

⚠️ 只读查询 + 远程结束（stop_charge）。不提供「开始充电」——那是 AES 加密接口，
   而且小程序里点一下就行。
"""
from __future__ import annotations

import gzip
import json
import math
import time
import urllib.request

from .net import urlopen as _urlopen

BASE = 'https://user.lfcharge.com'
PATH = '/cfs/service.json'
APPID = 'wxdb54f13546a7d91a'
MP_VERSION = '414'
UA = ('Mozilla/5.0 (iPhone; CPU iPhone OS 27_0_1 like Mac OS X) AppleWebKit/605.1.15 '
      '(KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.81(0x18005132) '
      'NetType/WIFI Language/zh_CN')

# 实测：大部分接口 resultCode=1，也有 1000 表示成功（QuerySateService / QueryUserInfoByIdService）
OK_CODES = (1, 1000)

# 结束原因（抓包只见过两个，其余保留原文）
END_CODES = {'0E': '远程/手动停止', '03': '充电器充满或设备停止'}
END_SOURCES = {'01': '用户端', '02': '设备端'}

# 订单状态（orderStatus）：1=进行中，2=已结束
ORDER_STATUS = {'1': '充电中', '2': '已结束'}


class LfError(Exception):
    def __init__(self, code, msg):
        self.code = code
        self.msg = msg
        super().__init__(f'resultCode={code} message={msg}')


def _unwrap(v):
    """有的 data 是 JSON 字符串（甚至套两层，如 StopReChargeService），逐层拆开。"""
    for _ in range(3):
        if isinstance(v, str) and v.strip().startswith(('{', '[')):
            try:
                v = json.loads(v)
            except json.JSONDecodeError:
                break
        else:
            break
    return v


def call(service_id: str, data: dict | None = None, timeout: float = 15):
    """统一入口：POST /cfs/service.json，返回拆好的 data。

    请求体固定为 {serviceId, requestSource, data(JSON 字符串), signature:"", token:""}。
    token 实测永远是空字符串 —— 鉴权只靠 data 里的 userId。
    """
    payload = {
        'serviceId': service_id,
        'requestSource': '0',
        'data': json.dumps(data or {}, ensure_ascii=False, separators=(',', ':')),
        'signature': '',
        'token': '',
    }
    body = json.dumps(payload, ensure_ascii=False, separators=(',', ':')).encode('utf-8')
    headers = {
        'User-Agent': UA,
        'Referer': f'https://servicewechat.com/{APPID}/{MP_VERSION}/page-frame.html',
        'content-type': 'application/json',
        # 只声明 gzip：服务器认 br（抓包里 Content-Encoding: br），标准库解不了
        'Accept-Encoding': 'gzip, deflate',
    }
    req = urllib.request.Request(f'{BASE}{PATH}', data=body, method='POST', headers=headers)
    with _urlopen(req, timeout=timeout) as r:
        raw = r.read()
        enc = (r.headers.get('Content-Encoding') or '').lower()
        if enc == 'gzip':
            raw = gzip.decompress(raw)
        elif enc == 'deflate':
            import zlib
            raw = zlib.decompress(raw)
    txt = raw.decode('utf-8', 'replace').strip()
    try:
        obj = json.loads(txt)
    except json.JSONDecodeError:
        raise LfError(-1, f'响应不是 JSON：{txt[:120]}')
    code = obj.get('resultCode')
    if code not in OK_CODES:
        raise LfError(code, obj.get('message') or obj.get('errorDesc') or '')
    return _unwrap(obj.get('data'))


# ────────────────────────── 接口 ──────────────────────────

def user_info(user_id, open_id: str = '') -> dict:
    """账号信息：accountRemainingSum / freezeFee（单位：分）"""
    d = {'userId': user_id}
    if open_id:
        d['openId'] = open_id
    return call('QueryUserInfoByIdService', d) or {}


def order_ing(user_id) -> dict:
    """进行中的订单。没有在充时抓包返回 {}（空 dict）。"""
    d = call('userOrderIngCheck', {'userId': user_id})
    if isinstance(d, list):
        d = d[0] if d else {}
    return d if isinstance(d, dict) else {}


def order_status(order_no: str) -> dict:
    """按订单号查实时状态：plugPower/plugVoltage/plugCurrent 数组、时长、费用、orderStatus。"""
    d = call('queryTbOrderChargeByOrderNoStatus', {'orderNo': order_no})
    return d if isinstance(d, dict) else {}


def order_detail(order_id) -> dict:
    """订单详情（全字段，含费用拆分 serviceFee / chargeCost / actualMoney）"""
    d = call('QueryOrderChargeByIdService', {'orderId': str(order_id)})
    return d if isinstance(d, dict) else {}


def last_order(user_id) -> dict:
    """最近一单（含费用拆分）"""
    d = call('queryLastOrder', {'userId': user_id})
    return d if isinstance(d, dict) else {}


def orders(user_id, open_id: str = '', page_no: int = 0, page_size: int = 10) -> list[dict]:
    """我的充电订单（分页，最新的在前）"""
    d = {'userId': user_id, 'pageNo': page_no, 'pageSize': page_size}
    if open_id:
        d['openId'] = open_id
    out = call('QueryOrderChargeService', d)
    return [x for x in out if isinstance(x, dict)] if isinstance(out, list) else []


def site_info(device_qr_no: str) -> dict:
    """站点信息 + 计费规则（chargingRulesVO.chargingComponentList）"""
    d = call('QuerySateService', {'deviceQrNo': device_qr_no})
    return d if isinstance(d, dict) else {}


def plug_info(device_qr_no: str) -> list[dict]:
    """桩的插孔列表（id=00 左 / 01 右，isOnline / isFault / plugPower）"""
    d = call('QueryPlugInfoService', {'deviceQrNo': device_qr_no})
    return [x for x in d if isinstance(x, dict)] if isinstance(d, list) else []


def stop_charge(gateway_mac: str, device_no: str, device_number: str,
                plug_number: str, plug_switch: str, task_no: str) -> dict:
    """远程结束充电。task_no 是订单号（orderSerialNumber，P 开头）。"""
    d = call('StopReChargeService', {
        'gatewayMac': gateway_mac,
        'deviceNumber': str(device_number),
        'deviceNo': device_no,
        'plugNumber': str(plug_number),
        'plugSwitch': str(plug_switch),
        'taskNo': task_no,
    })
    return d if isinstance(d, dict) else {}


# ────────────────────────── 字段解析 ──────────────────────────

def _f(v):
    try:
        return float(v)
    except (TypeError, ValueError):
        return None


def _last_num(arr):
    """plugPower / plugVoltage / plugCurrent 是 JSON 字符串数组，最后一项是当前值。"""
    v = _unwrap(arr)
    if isinstance(v, list) and v:
        return _f(v[-1])
    return _f(v)


def power_w(o: dict) -> float | None:
    """当前功率（W）。优先 plugPower 最后一项，退回 chargingPower/10。"""
    p = _last_num(o.get('plugPower'))
    if p is None and o.get('chargingPower') not in (None, ''):
        c = _f(o.get('chargingPower'))
        if c is not None:
            p = c / 10.0
    return p


def voltage_v(o: dict) -> float | None:
    """输入侧电压（V）：plugVoltage 是 0.1V（2325 → 232.5V）"""
    v = _last_num(o.get('plugVoltage'))
    return None if v is None else v / 10.0


def current_a(o: dict) -> float | None:
    """电池侧电流（A）：plugCurrent 是 mA（5249 → 5.249A，× 144V ≈ 756W）"""
    c = _last_num(o.get('plugCurrent'))
    return None if c is None else c / 1000.0


def kwh(o: dict) -> float | None:
    """已充电量（度）：kwh 是千分位字符串（1537 → 1.537 度）"""
    v = _f(o.get('kwh'))
    return None if v is None else v / 1000.0


def money(v) -> float | None:
    """金额：接口单位是分（450 → 4.50 元）"""
    f = _f(v)
    return None if f is None else round(f / 100.0, 2)


def minutes(o: dict) -> int | None:
    """已充分钟（theChargingTime，整数分钟）"""
    v = _f(o.get('theChargingTime'))
    return None if v is None else int(v)


def order_no(o: dict) -> str:
    """订单号：优先 orderSerialNumber（P 开头），兼容其它命名"""
    for k in ('orderSerialNumber', 'orderNo', 'taskNo', 'orderId'):
        if o.get(k):
            return str(o[k])
    return ''


def order_active(o: dict | None) -> bool:
    """还在充 / 还没结束：orderStatus=2 是已结束，其余（1）算进行中。"""
    if not o:
        return False
    return str(o.get('orderStatus')) != '2'


def end_text(o: dict) -> str:
    """结束原因中文：endCode/endSource 都是代码，映射不到就原样返回"""
    code = str(o.get('endCode') or '')
    src = str(o.get('endSource') or '')
    reason = END_CODES.get(code, '')
    if not reason and src:
        reason = END_SOURCES.get(src, '')
    return reason


def current_order(user_id, open_id: str = '') -> dict | None:
    """当前进行中的订单。

    先问 userOrderIngCheck（在充时返回订单对象，抓包当时没在充所以是 {}）；
    没货再看最近一单是不是 orderStatus=1（防 ing 接口滞后）。
    """
    try:
        o = order_ing(user_id)
    except LfError:
        o = {}
    if o:
        return o
    try:
        last = last_order(user_id)
    except LfError:
        return None
    if last and order_active(last):
        return last
    return None


def parse_rules(site: dict) -> dict:
    """把 QuerySateService 的 chargingRulesVO 解析成 {电费单价, 功率档列表, 结算精度}

    chargingComponentList 里：
      chargeStrategy=10 → 电费（price 80.0 表示 0.80 元/度，单位是分）
      chargeStrategy=9  → 服务费功率档（start/ending 是 W，price 20.0 表示 0.20 元/时）
    """
    cr = (site or {}).get('chargingRulesVO') or {}
    elec = None
    rates: list[dict] = []
    for c in cr.get('chargingComponentList') or []:
        price = _f(c.get('price'))
        if price is None:
            continue
        if str(c.get('chargeStrategy')) == '10':
            elec = price / 100.0
        elif str(c.get('chargeStrategy')) == '9':
            try:
                lo = float(c.get('start'))
                hi = float(c.get('ending'))
            except (TypeError, ValueError):
                continue
            rates.append({'start': lo, 'end': hi, 'cost': round(price / 100.0, 4)})
    rates.sort(key=lambda r: r['start'])
    settling = _f(cr.get('settlingVolume'))
    return {
        'electricity': elec if elec is not None else 0.8,
        'rates': rates,
        'settling': (settling if settling else 10.0) / 100.0,   # 10 分 → 0.1 元
        'name': str(cr.get('chargingRulesName') or ''),
        'rules_id': cr.get('chargingRulesId'),
    }


def hourly_rate_for(power, rates: list[dict]) -> tuple[float | None, str]:
    """按功率落服务费档位（start <= p <= end，超出最高档按最高档）"""
    if power is None or not rates:
        return None, ''
    try:
        p = float(power)
    except (TypeError, ValueError):
        return None, ''
    best = None
    for r in rates:
        lo, hi, cost = r.get('start'), r.get('end'), r.get('cost')
        if lo is None or hi is None or cost is None:
            continue
        if lo <= p <= hi:
            return cost, f'{lo:g}-{hi:g}W {cost:g}元/时'
        best = (cost, f'{lo:g}-{hi:g}W {cost:g}元/时')
    return best if best else (None, '')


def elapsed_seconds(o: dict, now: float | None = None) -> float:
    """实际秒数：结束用 endTime-startTime，在充用 now-startTime（时间戳是毫秒）"""
    st = _f(o.get('startTime'))
    if not st:
        return 0.0
    t0 = st / 1000.0
    en = _f(o.get('endTime'))
    t1 = (en / 1000.0) if (en and str(o.get('orderStatus')) == '2') else (now or time.time())
    return max(0.0, t1 - t0)


def estimate_fee(o: dict, rules: dict, now: float | None = None) -> dict:
    """按实测模型估算费用（接口没给实时费用时用）。

    电费 = 度 × 单价；服务费 = 档位小时价 × 秒数 / 3600；
    合计四舍五入到 settling（0.1 元）。
    """
    q = kwh(o) or 0.0
    elec = q * rules.get('electricity', 0.8)
    secs = elapsed_seconds(o, now)
    hourly, desc = hourly_rate_for(power_w(o), rules.get('rates') or [])
    svc = (hourly or 0.0) * secs / 3600.0
    step = rules.get('settling') or 0.1
    raw = elec + svc
    total = round(round(raw / step) * step, 2) if raw > 0 else 0.0
    return {'elec': round(elec, 4), 'service': round(svc, 4), 'raw': round(raw, 4),
            'total': total, 'hourly': hourly, 'rate_desc': desc, 'seconds': int(secs)}


def snapshot(user_id, open_id: str = '', order: dict | None = None,
             rules: dict | None = None) -> dict:
    """一次快照：在充就带上 queryTbOrderChargeByOrderNoStatus 的实时数据。

    在充时 userOrderIngCheck 返回的订单对象字段可能不全，用实时接口覆盖；
    结束后只有订单字段（金额/度数/结束原因）。
    """
    ts = int(time.time())
    o = order or current_order(user_id, open_id)
    if not o:
        return {'ts': ts, 'idle': True, 'active': False, 'orderId': None, 'orderNo': None}
    active = order_active(o)
    ono = order_no(o)
    rt: dict = {}
    if active and ono:
        try:
            rt = order_status(ono)
        except LfError:
            rt = {}
    src = dict(o)
    if rt:
        src.update({k: v for k, v in rt.items() if v not in (None, '')})
    out = {
        'ts': ts, 'idle': False, 'active': active,
        'orderId': str(src.get('orderId') or o.get('orderId') or ''),
        'orderNo': ono,
        'orderStatus': str(src.get('orderStatus') or ''),
        'status': str(src.get('status') or ''),
        'station': src.get('siteName') or '',
        'startTime': src.get('startTime'),
        'endTime': src.get('endTime'),
        'power': power_w(src),
        'voltage': voltage_v(src),
        'current': current_a(src),
        'quantity': kwh(src),
        'chargeCost': money(src.get('chargeCost')),
        'serviceFee': money(src.get('serviceFee')),
        'actualMoney': money(src.get('actualMoney')),
        'payMoney': money(src.get('payMoney')),
        'minutes': minutes(src),
        'plugState': src.get('plugState'),
        'endCode': src.get('endCode'),
        'endSource': src.get('endSource'),
        'stopReasonText': end_text(src),
        'gatewayMac': src.get('gatewayMac') or '',
        'deviceNo': src.get('deviceNo') or '',
        'deviceNumber': str(src.get('deviceNumber') or ''),
    }
    if rules:
        est = estimate_fee(src, rules)
        out['estCost'] = est['total']
        out['estElec'] = est['elec']
        out['estService'] = est['service']
        out['estHourly'] = est['hourly']
        out['estSeconds'] = est['seconds']
    if out.get('minutes') is None:
        out['minutes'] = int(elapsed_seconds(src) // 60)
    return out


def fmt_ts(ms) -> str:
    """毫秒时间戳 → 'YYYY-MM-DD HH:MM:SS'"""
    v = _f(ms)
    if not v:
        return ''
    return time.strftime('%Y-%m-%d %H:%M:%S', time.localtime(v / 1000.0))
