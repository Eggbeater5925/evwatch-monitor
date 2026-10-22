"""
notify.py — 钉钉自定义机器人推送

两种安全模式都支持：
  * 关键词：消息正文里必须含关键词（这里是「电池」），否则钉钉返回 errcode=310000
  * 加签：如果机器人开了「加签」，用 --secret 传密钥，会自动拼 timestamp & sign

用法：
  from xiaoha.notify import dingtalk
  dingtalk('【电池】电量 18%', webhook=URL)
"""
from __future__ import annotations

import base64
import hashlib
import hmac
import json
import time
import urllib.parse
import urllib.request

from .net import urlopen as _urlopen

KEYWORD = '电池'


def _signed_url(url: str, secret: str) -> str:
    ts = str(round(time.time() * 1000))
    string_to_sign = f'{ts}\n{secret}'
    h = hmac.new(secret.encode(), string_to_sign.encode(), hashlib.sha256).digest()
    sign = urllib.parse.quote_plus(base64.b64encode(h))
    sep = '&' if '?' in url else '?'
    return f'{url}{sep}timestamp={ts}&sign={sign}'


def dingtalk(text: str, webhook: str | None = None, secret: str | None = None,
             at_all: bool = False) -> dict:
    """发一条文本消息；正文不含关键词时自动补上，避免被钉钉拒收"""
    if not webhook:
        raise ValueError('缺少钉钉 webhook')
    if KEYWORD not in text:
        text = f'【{KEYWORD}】{text}'

    body = {'msgtype': 'text', 'text': {'content': text}}
    if at_all:
        body['at'] = {'isAtAll': True}

    url = _signed_url(webhook, secret) if secret else webhook
    req = urllib.request.Request(
        url,
        data=json.dumps(body, ensure_ascii=False).encode('utf-8'),
        headers={'Content-Type': 'application/json; charset=utf-8'},
        method='POST',
    )
    with _urlopen(req, timeout=10) as r:
        res = json.loads(r.read().decode())
    if res.get('errcode') != 0:
        raise RuntimeError(f"钉钉拒收: errcode={res.get('errcode')} errmsg={res.get('errmsg')}")
    return res
