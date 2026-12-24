"""
chargeland.py — 充电啦（wx.chargeland.cn）充电桩数据源

和已经接进来的两家充电平台对比：

  * 麦希充：明文 form POST，token 在 body（JWT 7 天），先用后付（额度/实扣）
  * 荟铭  ：明文 form POST，token 是 UUID，电费按度 + 服务费按小时（有 2.5 分钟免额）
  * 充电啦：form/json POST，token 在**请求头** `wxtoken`（JWT HS512，10 天），余额扣款；
            电费 1.3 元/度 + 服务费按功率档（元/小时，**首 60 分钟免费**）

接口全部来自 2026-12-24 抓包（详见 docs/充电啦-接口分析.md）。明文 JSON，无加密无签名。

⚠️ 只读查询 + 远程结束（stopcharge）。`start_charge()` 仅在本机显式调用时才发，
   不作为自动行为。

token 失效时服务端返回 `code=405 errmsg=token无效或已过期`（见 is_token_error）。
"""
from __future__ import annotations

import base64
import gzip
import json
import time
import urllib.parse
import urllib.request

from .net import urlopen as _urlopen

BASE = 'https://wx.chargeland.cn'
APPID = 'wx67a648540f799426'
MP_VERSION = '110'
OEM_CODE = 'xiaolan'
UA = ('Mozilla/5.0 (iPhone; CPU iPhone OS 27_0_1 like Mac OS X) AppleWebKit/605.1.15 '
      '(KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.81(0x18005132) '
      'NetType/WIFI Language/zh_CN')

# 抓包实测到的结束原因（stopReasonstr 有中文时优先用它，这里只做兜底）
STOP_REASONS = {11: '充电过流', 40: '远程APP停止'}

# 故障类原因：单独标「异常结束」，不和正常结束混
BAD_REASONS = {11}

# chargeStatus 三种取值（实测）：startcharge 立刻返回 -1；stopcharge 返回 0；结束后 1
CHARGE_STATUS = {-1: '启动中', 0: '进行中', 1: '已结束'}


class ClError(Exception):
    def __init__(self, code, msg):
        self.code = code
        self.msg = msg
        super().__init__(f'code={code} errmsg={msg}')


def is_token_error(e: Exception) -> bool:
    """登录态失效的判定。响应里没有专门的 tokenState 字段，只能看 code 和文案。"""
    if not isinstance(e, ClError):
        return False
    if e.code in (401, 403, 405):
        return True
    msg = str(e.msg or '').lower()
    return ('token' in msg or '登录' in msg or '失效' in msg or '过期' in msg)


def _request(path: str, fields: dict | None = None, token: str | None = None,
             json_body: bool = False, ok=(0,), timeout: float = 15) -> dict:
    """发一次 POST，解 JSON。code 不在 ok 里就抛 ClError（默认只认 code=0）。"""
    fields = fields or {}
    if json_body:
        body = json.dumps(fields, ensure_ascii=False, separators=(',', ':')).encode()
        ctype = 'application/json'
    else:
        body = urllib.parse.urlencode({k: v for k, v in fields.items() if v is not None}).encode()
        ctype = 'application/x-www-form-urlencoded'
    headers = {
        'User-Agent': UA,
        'Referer': f'https://servicewechat.com/{APPID}/{MP_VERSION}/page-frame.html',
        'content-type': ctype,
        'Lang': 'zh',
        'CLIENT-PLATFORM': 'MP-WEIXIN',
        'CLIENT-VERSION': '3.0',
        'oemCode': OEM_CODE,
        'Accept-Encoding': 'gzip,compress,br,deflate',
    }
    if token:
        headers['wxtoken'] = token
    req = urllib.request.Request(f'{BASE}{path}', data=body, method='POST', headers=headers)
    with _urlopen(req, timeout=timeout) as r:
        raw = r.read()
        if r.headers.get('Content-Encoding') == 'gzip':
            raw = gzip.decompress(raw)
    txt = raw.decode('utf-8', 'replace').strip()
    try:
        obj = json.loads(txt)
    except json.JSONDecodeError:
        raise ClError(-1, f'响应不是 JSON：{txt[:120]}')
    code = obj.get('code')
    if code not in ok:
        raise ClError(code, obj.get('errmsg') or obj.get('msg') or '')
    return obj


def login(phone: str, openid: str = '', unionid: str = '') -> str:
    """换 token：POST /wx/wxlogin {openid, unionid, phone} → data 就是 JWT。

    ⚠️ **没有验证码**（见分析文档「安全」一节）。本函数只在显式给本人手机号时调用。
    """
    obj = _request('/wx/wxlogin', {'openid': openid, 'unionid': unionid, 'phone': phone},
                   json_body=True)
    tok = obj.get('data')
    if not isinstance(tok, str) or not tok:
        raise ClError(-1, '登录响应里没有 token')
    return tok


def user_info(token: str) -> dict:
    """账号信息（含余额 balance）"""
    return _request('/wx/center/wxIndex', {}, token).get('data') or {}


def charging_order(token: str) -> list[dict]:
    """「充电中订单」。抓包当时没在充，返回 []；有货时按记录列表处理。"""
    d = _request('/wx/center/wxChargingOrder', {'devType': 1}, token).get('data')
    if isinstance(d, list):
        return [x for x in d if isinstance(x, dict)]
    if isinstance(d, dict):
        return d.get('records') or []
    return []


def my_orders(token: str, order_type: int = 1, page: int = 1, size: int = 10) -> list[dict]:
    """我的订单列表（orderType=1 充电订单；2 抓包里是空的）。请求体是 JSON 不是表单。"""
    obj = _request('/wx/center/wxMyOrder',
                   {'total': 0, 'size': size, 'page': page, 'searchCount': True,
                    'pages': 2, 'orderType': order_type},
                   token, json_body=True)
    d = obj.get('data') or {}
    inner = d.get('data') if isinstance(d, dict) else None
    recs = inner.get('records') if isinstance(inner, dict) else None
    return recs or []


def order_info(token: str, order_id, order_no: str) -> dict:
    """订单详情（金额、度数、结束原因、站点）"""
    return _request('/wx/center/getWxMyOrderInfo',
                    {'id': order_id, 'orderNo': order_no}, token).get('data') or {}


def order_result(token: str, order_no: str) -> dict:
    """结算结果（订单结束后）"""
    return _request('/wx/center/wxOrderResult', {'orderNo': order_no}, token).get('data') or {}


def real_data(token: str, order_no: str, charge_code: str, gun: int = 1) -> dict:
    """充电中实时数据：出线电压/电流/功率/电量/费用/温度。"""
    return _request('/wx/wxchargestation/getRealData',
                    {'orderNo': order_no, 'gun': gun, 'chargeCode': charge_code},
                    token).get('data') or {}


def bike_ordering(token: str, charge_code: str, order_no: str) -> tuple[int, str]:
    """还在充吗？实测 code=1 + errmsg=充电中 表示充电中（0 表示没有）"""
    obj = _request('/wx/wxchargestation/getBikeOrdering',
                   {'chargeCode': charge_code, 'orderNo': order_no}, token, ok=(0, 1))
    return int(obj.get('code') or 0), str(obj.get('errmsg') or '')


def pile_info(token: str, charge_code: str) -> dict:
    """桩信息 + 费率模板：electricityFee / freeLongtime / maxPower / maxCost / rates"""
    d = _request('/wx/wxchargestation/getChargepileInfo', {'code': charge_code}, token).get('data') or {}
    if isinstance(d, dict) and isinstance(d.get('data'), dict):
        return d['data']
    return d


def station_info(token: str, sid) -> dict:
    """站点信息（含 minimumStartAmount / 枪数）"""
    return _request('/wx/wxchargestation/getChargeStionInfo', {'id': sid}, token).get('data') or {}


def start_charge(token: str, charge_code: str, gun: int = 1, charge_pile: int = 1,
                 minutes: int = 180, charge_type: int = 1) -> dict:
    """开始充电。chargeParam 是购买时长（分钟）。"""
    return _request('/wx/wxchargestation/startcharge',
                    {'chargeType': charge_type, 'chargeParam': minutes, 'gun': gun,
                     'chargeCode': charge_code, 'chargePile': charge_pile, 'rechargeId': 0},
                    token).get('data') or {}


def stop_charge(token: str, order_no: str, charge_code: str, gun: int = 1,
                charge_pile: int = 1) -> dict:
    """远程结束充电（抓包实测：10 秒内成功，stopReason=40 远程APP停止）"""
    return _request('/wx/wxchargestation/stopcharge',
                    {'gun': gun, 'chargeCode': charge_code, 'chargePile': charge_pile,
                     'orderNo': order_no}, token).get('data') or {}


# ────────────────────────── 订单状态 ──────────────────────────

def order_active(o: dict | None) -> bool:
    """还在充 / 还没结算。

    实测：结束后 `payStatus=1` 且 `chargeStatus=1`；
    startcharge 返回中间态 chargeStatus=-1 / payStatus=0；
    stopcharge 返回中间态 chargeStatus=0 / payStatus=0。
    所以「payStatus 不是 1」就是进行中。
    """
    if not o:
        return False
    if o.get('payStatus') is not None:
        return str(o.get('payStatus')) != '1'
    return str(o.get('chargeStatus')) != '1'


def stop_text(o: dict) -> str:
    """结束原因中文：优先接口自带的 stopReasonstr"""
    s = str(o.get('stopReasonstr') or '').strip()
    if s:
        return s
    try:
        return STOP_REASONS.get(int(o.get('stopReason')), '')
    except (TypeError, ValueError):
        return ''


def current_order(token: str) -> dict | None:
    """当前进行中的订单。

    先问「充电中订单」接口；它没货（抓包当时就没在充）就翻最近 5 单里未结算的那条。
    """
    try:
        rows = charging_order(token)
    except ClError:
        rows = []
    for r in rows:
        if r.get('orderNo'):
            return r
    for r in my_orders(token, order_type=1, page=1, size=5):
        if order_active(r):
            return r
    return None


def _f(v):
    try:
        return float(v)
    except (TypeError, ValueError):
        return None


def snapshot(token: str, order: dict | None = None) -> dict:
    """一次快照：在充带实时数据；结束后只有订单字段（金额/度数/原因）。"""
    ts = int(time.time())
    o = order or current_order(token)
    if not o:
        return {'ts': ts, 'idle': True, 'active': False, 'orderId': None, 'orderNo': None}
    active = order_active(o)
    out = {
        'ts': ts, 'idle': False, 'active': active,
        'orderId': str(o.get('id') or ''),
        'orderNo': str(o.get('orderNo') or ''),
        'chargeStatus': o.get('chargeStatus'),
        'payStatus': o.get('payStatus'),
        'sid': o.get('sid'),
        'station': o.get('electricName') or '',
        'gun': o.get('chargeGum') or 1,
        'chargeCode': o.get('chargepileNo') or '',
        'startTime': o.get('startTime'),
        'endTime': o.get('endTime'),
        'chargePower': _f(o.get('chargePower')),
        'chargeQuantity': _f(o.get('chargeQuantity')),
        'chargeLongtime': _f(o.get('chargeLongtime')),
        'chargeAmount': _f(o.get('chargeAmount')),
        'serviceAmount': _f(o.get('serviceAmount')),
        'totalAmount': _f(o.get('totalAmount')),
        'stopReason': o.get('stopReason'),
        'stopReasonText': stop_text(o),
    }
    if active:
        try:
            rd = real_data(token, out['orderNo'], out['chargeCode'], int(out['gun'] or 1))
            out.update({
                'power': _f(rd.get('chargePower')),
                'voltage': _f(rd.get('outPutVoltage')),
                'current': _f(rd.get('current')),
                'quantity': _f(rd.get('chargeQuantity')),
                'cost': _f(rd.get('chargeCost')),
                'temperature': _f(rd.get('temperature')),
                'chargeTime': _f(rd.get('chargeTime')),
                'statu': rd.get('statu'),
            })
        except ClError as e:
            out['realError'] = str(e)
    if out.get('power') is None:
        out['power'] = out.get('chargePower')
    return out


# ────────────────────────── JWT ──────────────────────────

def jwt_payload(token: str) -> dict:
    try:
        seg = token.split('.')[1]
        seg += '=' * (-len(seg) % 4)
        return json.loads(base64.urlsafe_b64decode(seg))
    except Exception:
        return {}


def token_exp(token: str) -> int | None:
    try:
        return int(jwt_payload(token).get('exp'))
    except (TypeError, ValueError):
        return None


def token_left(token: str) -> float | None:
    exp = token_exp(token)
    return None if exp is None else exp - time.time()
