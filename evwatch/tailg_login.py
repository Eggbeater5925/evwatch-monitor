"""
tailg_login.py — 台铃（TAILG）手机短信验证码登录，换一份新的 authorization

为什么要有它
------------
`docs/台铃-接口分析.md` 原来以为 authorization 是「服务端加密的不透明令牌，本地解不开
也无法续期，只能重新抓包」。**从 3.5.6 版 App（砸壳 IPA）里把登录链路翻出来了**：

  1) 滑块验证   POST /v1/api/app/captcha/slider/verify
                {"ticket": "...", "randstr": "..."}  → data.captchaPassToken
  2) 发短信     POST /v1/api/app/sms/loginCode?phone=<手机号>&captchaPassToken=<上一步的 token>
                → code=0，短信收到 6 位验证码
  3) 登录       POST /v1/api/app/login
                {"smsCode": "123456", "phone": "13800138000", "autoCompleteUserDetail": true,
                 "macCode": "<设备码>"}
                → 成功时**响应头 Authorization** 就是新的 authorization（和请求头里那串
                  800 字节密文是同一个东西，percent-encode 后存 config/tailg.json 即可）
                → data 里还有 uid / phone / userId / pushDeviceToken 等（脚本只留 uid/phone）

⚠️ 第 1 步的滑块是阿里云「AlicomCaptcha4」拼图（App 内 WebView），要人手拖动；
   脚本没法自动过。所以发码这一步只能在 App 里做，或者把 App 抓到的 captchaPassToken
   传给 `--captcha-pass-token`。拿到验证码之后的 `login` 是全自动的。

用法
----
  # App 里点「获取验证码」收到 6 位验证码后，直接登录并写回 config/tailg.json
  python evwatch/tailg_login.py login --code 123456

  # 已有滑块通过后的 captchaPassToken：发码 → 等码 → 登录，一条命令
  python evwatch/tailg_login.py relogin --captcha-pass-token <token>

  # 只看当前登录态还能不能用（顺带打印电压）
  python evwatch/tailg_login.py whoami
  python evwatch/tailg_login.py slider-verify --ticket <ticket> --randstr <randstr>
"""
from __future__ import annotations

import argparse
import gzip
import json
import os
import sys
import time
import urllib.parse
import urllib.request

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from evwatch import paths  # noqa: E402
from evwatch import redact  # noqa: E402
from evwatch import smsgate  # noqa: E402
from evwatch.net import urlopen as _urlopen  # noqa: E402
from evwatch.tailg import HOST, UA, normalize  # noqa: E402

BASE = f'https://{HOST}/v1/api/'

ICLOUD_DIR = os.path.expanduser('~/Library/Mobile Documents/com~apple~CloudDocs/evwatch')
CODE_FILE = os.path.join(ICLOUD_DIR, 'code.txt')


class TailgLoginError(Exception):
    def __init__(self, code, msg):
        self.code = code
        self.msg = msg
        super().__init__(f'code={code} msg={msg}')


def _decode(raw: bytes, headers) -> dict:
    enc = (headers.get('content-encoding') or '').lower() if headers else ''
    if 'gzip' in enc or raw[:2] == b'\x1f\x8b':
        raw = gzip.decompress(raw)
    try:
        return json.loads(raw.decode('utf-8', 'replace'))
    except ValueError:
        return {}


def _request(path: str, payload: dict | None = None, timeout: float = 15):
    """发一个 v1 接口请求，返回 (json, response)。

    和 App 的 WXDataService 一样：content-type application/json、只宣告 gzip
    （标准库没有 brotli，照抓包带 br 会解不开），带 language / UA。
    """
    url = BASE + path
    data = None
    if payload is not None:
        data = json.dumps(payload, ensure_ascii=False, separators=(',', ':')).encode()
    req = urllib.request.Request(url, data=data, method='POST')
    req.add_header('content-type', 'application/json')
    req.add_header('accept', '*/*')
    req.add_header('accept-encoding', 'gzip')
    req.add_header('accept-language', 'zh-Hans-US;q=1')
    req.add_header('language', 'zh_CN')
    req.add_header('user-agent', UA)
    resp = _urlopen(req, timeout=timeout, stale_retry=False)
    raw = resp.read()
    obj = _decode(raw, resp.headers)
    return obj, resp


def _ok(obj: dict) -> bool:
    """成功判定：台铃所有 v1 接口都是 code == 0（失败会带 success:false / 非 0 code）。"""
    return obj.get('code') == 0


# ── 三个接口 ────────────────────────────────────────────────────────────
def slider_verify(ticket: str, randstr: str) -> str:
    """滑块验证通过后，拿 ticket + randstr 换 captchaPassToken。"""
    obj, _ = _request('app/captcha/slider/verify', {'ticket': ticket, 'randstr': randstr})
    if not _ok(obj):
        raise TailgLoginError(obj.get('code'), obj.get('msg'))
    data = obj.get('data') or {}
    tok = data.get('captchaPassToken') or ''
    if not tok:
        raise TailgLoginError(obj.get('code'), '滑块验证通过但没有返回 captchaPassToken')
    return tok


def send_code(mobile: str, captcha_pass_token: str, force: bool = False) -> dict:
    """发短信验证码。captchaPassToken 是必填的（缺了服务端直接回 100 缺少参数）。"""
    if not captcha_pass_token:
        raise TailgLoginError(100, '缺少参数 captchaPassToken —— 必须先过 App 里的滑块验证')
    if not force:
        ok, left = smsgate.allow(mobile)
        if not ok:
            raise TailgLoginError(429, f'发码太频繁，还要等 {left} 秒（防平台风控；手动调试可加 --force）')
    qs = urllib.parse.urlencode({'phone': mobile, 'captchaPassToken': captcha_pass_token})
    obj, _ = _request('app/sms/loginCode?' + qs)
    if not _ok(obj):
        msg = str(obj.get('msg') or '')
        if '频繁' in msg:
            smsgate.block(mobile, reason=msg)
        raise TailgLoginError(obj.get('code'), obj.get('msg'))
    smsgate.record(mobile)
    return obj


def build_login_payload(mobile: str, code: str, mac_code: str = '') -> dict:
    """app/login 的请求体（字段来自 TLEnterVerificationCodeViewController loginWithCode:）。

    - smsCode           6 位短信验证码
    - phone             手机号（明文）
    - autoCompleteUserDetail  客户端固定 true
    - macCode           设备码；App 是 MyUUIDManager 给的，服务端不校验，可传空/固定值
    """
    return {'smsCode': str(code), 'phone': str(mobile),
            'autoCompleteUserDetail': True, 'macCode': str(mac_code or '')}


def _header_token(resp) -> str | None:
    """从登录响应头里抠 Authorization —— 这就是要的 authorization。"""
    for k in ('Authorization', 'authorization'):
        v = resp.headers.get(k)
        if v:
            v = v.strip()
            if v.lower().startswith('bearer '):
                v = v[7:].strip()
            return v or None
    return None


def login_with_code(mobile: str, code: str, mac_code: str = '') -> tuple[str, dict]:
    """用短信验证码登录，返回 (新 authorization, response data)。"""
    obj, resp = _request('app/login', build_login_payload(mobile, code, mac_code))
    if not _ok(obj):
        raise TailgLoginError(obj.get('code'), obj.get('msg'))
    token = _header_token(resp)
    data = obj.get('data') or {}
    if not token:
        # 兜底：个别版本可能放 body 里（正常是响应头）
        token = data.get('token') or data.get('authorization') or ''
    if not token:
        raise TailgLoginError(obj.get('code'), '登录成功但响应里没有 Authorization')
    return token, data


# ── session ─────────────────────────────────────────────────────────────
def load_cfg(path: str) -> dict:
    try:
        return json.load(open(path, encoding='utf-8'))
    except Exception:
        return {}


def save_cfg(path: str, token: str, data: dict | None = None, mobile: str = '') -> dict:
    """写回 config/tailg.json：只动登录态相关字段，chemistry/cells 等校准值保留。"""
    cfg = load_cfg(path)
    cfg['authorization'] = token
    cfg['obtained_at'] = time.strftime('%Y-%m-%d %H:%M:%S')
    if mobile:
        cfg['mobile'] = mobile
    d = data or {}
    if d.get('uid') is not None:
        cfg['uid'] = str(d.get('uid'))
    with open(path, 'w', encoding='utf-8') as fh:
        json.dump(cfg, fh, ensure_ascii=False, indent=1)
    return cfg


def _verify(cfg: dict) -> tuple[bool, dict | None, str]:
    """用 batteryInfo 验一下这份 authorization 还能不能用。"""
    from evwatch.tailg import fetch  # 延迟导入，防循环
    try:
        return True, normalize(fetch(cfg)), ''
    except Exception as e:  # noqa: BLE001
        return False, None, f'{type(e).__name__}: {e}'


# ── CLI ─────────────────────────────────────────────────────────────────
def _code_args(args):
    """把 tailg_login 的 argv 适配成 login.wait_code 认识的形状。"""
    class NS:
        pass
    ns = NS()
    ns.code = getattr(args, 'code', None)
    ns.code_file = getattr(args, 'code_file', None)
    ns.code_dir = getattr(args, 'code_dir', None)
    ns.code_cmd = getattr(args, 'code_cmd', None)
    ns.timeout = getattr(args, 'timeout', 300) or 300
    ns.code_skip = None
    if not (ns.code or ns.code_file or ns.code_dir or ns.code_cmd):
        if os.path.exists(CODE_FILE):
            ns.code_file = CODE_FILE
        elif os.path.isdir(ICLOUD_DIR):
            ns.code_dir = ICLOUD_DIR
    return ns


def cmd_whoami(args, cfg: dict) -> int:
    if not cfg.get('authorization'):
        print('config/tailg.json 里没有 authorization，先跑 tailg_login.py login / relogin')
        return 2
    ok, info, err = _verify(cfg)
    print(f"authorization：{redact.token(cfg.get('authorization'))}  "
          f"（取得于 {cfg.get('obtained_at') or '?'}）")
    if ok and info:
        print(f"接口验证：OK（电压 {info.get('voltage')} V，{info.get('spec') or '未校准'}）")
        return 0
    print(f'接口验证：失败 {err}')
    return 1


def main() -> int:
    for stream in (sys.stdout, sys.stderr):
        try:
            stream.reconfigure(line_buffering=True)
        except Exception:
            pass

    ap = argparse.ArgumentParser(description='台铃（TAILG）短信验证码登录：换一份新的 authorization')
    ap.add_argument('cmd', choices=['send-code', 'login', 'relogin', 'whoami', 'slider-verify'])
    ap.add_argument('--mobile', help='手机号（默认取 config/tailg.json 的 mobile）')
    ap.add_argument('--code', help='短信验证码（6 位）')
    ap.add_argument('--captcha-pass-token', help='滑块验证通过后的 captchaPassToken（发码必需）')
    ap.add_argument('--ticket', help='slider-verify：滑块 ticket')
    ap.add_argument('--randstr', help='slider-verify：滑块 randstr')
    ap.add_argument('--mac-code', default='', help='macCode（可选；默认取 config 里的 mac_code）')
    ap.add_argument('--code-file', help='验证码落地文件')
    ap.add_argument('--code-dir', help='验证码目录')
    ap.add_argument('--code-cmd', help='执行命令取验证码')
    ap.add_argument('--timeout', type=int, default=300, help='等验证码的超时（秒）')
    ap.add_argument('--force', action='store_true', help='无视发码闸门（同号码 10 分钟一条）')
    ap.add_argument('--session', default=paths.config('tailg.json'))
    args = ap.parse_args()

    cfg = load_cfg(args.session)

    try:
        if args.cmd == 'slider-verify':
            if not args.ticket or not args.randstr:
                print('需要 --ticket 和 --randstr')
                return 2
            print(f'captchaPassToken: {slider_verify(args.ticket, args.randstr)}')
            return 0

        if args.cmd == 'whoami':
            return cmd_whoami(args, cfg)

        mobile = args.mobile or cfg.get('mobile') or ''
        if not mobile:
            print('需要 --mobile（或先在 config/tailg.json 里写好 mobile）')
            return 2
        mac_code = args.mac_code or cfg.get('mac_code') or ''

        if args.cmd == 'send-code':
            tok = args.captcha_pass_token or ''
            if not tok:
                print('缺少 --captcha-pass-token：台铃发码必须先过 App 里的滑块验证（AlicomCaptcha4），'
                      '脚本过不了。先在 App 里点「获取验证码」；或把滑块通过后的 token 传进来。')
                return 2
            print(f'向 {redact.phone(mobile)} 发送验证码…')
            send_code(mobile, tok, force=args.force)
            print('  已发送（code=0）')
            return 0

        if args.cmd == 'login':
            if not args.code:
                try:
                    args.code = input('输入手机收到的 6 位短信验证码: ').strip()
                except EOFError:
                    args.code = ''
            if not args.code:
                print('缺少 --code（也可以什么都不带，直接运行本命令后手输验证码）')
                return 2
            token, data = login_with_code(mobile, args.code, mac_code)
            cfg = save_cfg(args.session, token, data, mobile)
            print(f'登录成功：uid={data.get("uid") or cfg.get("uid") or "?"}  '
                  f'authorization={redact.token(token)}')
            print(f'已写入 {args.session}')
            ok, info, err = _verify(cfg)
            print('接口验证：' + (f"OK（电压 {info.get('voltage')} V）" if ok else f'失败 {err}'))
            return 0 if ok else 1

        # relogin：发码 → 等码 → 登录
        tok = args.captcha_pass_token or ''
        if not tok:
            print('缺少 --captcha-pass-token：发码要先过 App 里的滑块验证；'
                  '也可以直接在 App 里点「获取验证码」，再用 `tailg_login.py login --code 123456`。')
            return 2
        print(f'向 {redact.phone(mobile)} 发送验证码…')
        send_code(mobile, tok, force=args.force)
        print('  已发送。')
        from evwatch.login import wait_code
        code = wait_code(_code_args(args), time.time())
        if not code:
            print('没拿到验证码，放弃。')
            return 1
        token, data = login_with_code(mobile, code, mac_code)
        cfg = save_cfg(args.session, token, data, mobile)
        print(f'登录成功：uid={data.get("uid") or cfg.get("uid") or "?"}  '
              f'authorization={redact.token(token)}  已写入 {args.session}')
        ok, info, err = _verify(cfg)
        print('接口验证：' + (f"OK（电压 {info.get('voltage')} V）" if ok else f'失败 {err}'))
        return 0 if ok else 1
    except TailgLoginError as e:
        print(f'接口报错：{e}')
        return 1
    except KeyboardInterrupt:
        print('\n已取消')
        return 0


if __name__ == '__main__':
    raise SystemExit(main())
