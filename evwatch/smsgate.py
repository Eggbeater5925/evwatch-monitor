"""smsgate.py — 短信验证码「发码闸门」

为什么需要它（2026-12-10 实盘教训）：
  电池端 watch 因为一个 AttributeError 崩溃 → launchd KeepAlive 每 30 秒重启 →
  每次重启都发一条验证码 → 8 分钟内发了七八条 → 平台直接回 `code=105 获取太频繁啦`。
  风控是按**手机号**算的，而且哈啰/铁塔两家短信落到同一个号码，
  所以闸门必须是「按号码 + 跨进程 + 跨数据源」的，不能只是某个脚本里的内存变量。

规则：
  - 同一号码两次发码至少隔 GAP 秒（默认 10 分钟）
  - 被平台限流后额外静默 BLOCK 秒（默认 30 分钟）
  - 状态存在 data/.sms_gate.json，进程重启照样生效
  - 手动调试确需立刻再发：调用方传 force=True（CLI 上是 --force）
"""
from __future__ import annotations

import json
import time

from evwatch import paths

GAP = 600          # 两次发码最小间隔（秒）
BLOCK = 1800       # 撞到限流后的静默期（秒）


def _path() -> str:
    return paths.data('.sms_gate.json')


def _load() -> dict:
    try:
        return json.load(open(_path(), encoding='utf-8'))
    except Exception:
        return {}


def _save(d: dict) -> None:
    try:
        with open(_path(), 'w', encoding='utf-8') as fh:
            json.dump(d, fh, ensure_ascii=False)
    except OSError:
        pass


def _key(mobile: str) -> str:
    """只留后 8 位：够区分号码，也不必把整号再落一份盘"""
    m = ''.join(ch for ch in (mobile or '') if ch.isdigit())
    return m[-8:] if len(m) >= 8 else m


def remaining(mobile: str) -> int:
    """还要等多少秒才能再发（0 = 现在就能发）"""
    rec = _load().get(_key(mobile)) or {}
    until = max(float(rec.get('sent_at') or 0) + GAP,
                float(rec.get('blocked_until') or 0))
    left = until - time.time()
    return int(left) + 1 if left > 0 else 0


def allow(mobile: str) -> tuple[bool, int]:
    left = remaining(mobile)
    return left == 0, left


def record(mobile: str) -> None:
    """确认发出去了一条，开始计时"""
    d = _load()
    k = _key(mobile)
    rec = d.get(k) or {}
    rec['sent_at'] = time.time()
    rec['count'] = int(rec.get('count') or 0) + 1
    d[k] = rec
    _save(d)


def block(mobile: str, seconds: int = BLOCK, reason: str = '平台限流') -> None:
    """被限流了，退避一段时间。跨数据源生效（哈啰限流后铁塔也别急着发）"""
    d = _load()
    k = _key(mobile)
    rec = d.get(k) or {}
    rec['blocked_until'] = time.time() + seconds
    rec['reason'] = reason
    d[k] = rec
    _save(d)


def status(mobile: str) -> str:
    rec = _load().get(_key(mobile)) or {}
    bits = []
    if rec.get('sent_at'):
        bits.append(f"上次发码 {time.strftime('%m-%d %H:%M:%S', time.localtime(rec['sent_at']))}")
    if rec.get('count'):
        bits.append(f"累计 {rec['count']} 次")
    if rec.get('blocked_until'):
        bits.append(f"限流至 {time.strftime('%m-%d %H:%M:%S', time.localtime(rec['blocked_until']))}")
    left = remaining(mobile)
    if left:
        bits.append(f"还需等 {left // 60} 分 {left % 60} 秒")
    return '，'.join(bits) or '无记录'
