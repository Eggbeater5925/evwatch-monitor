"""
net.py — 带代理/TLS 自动降级探测的 urlopen

背景（本机实测结论）：
  * 这台机器出网靠本地代理（系统代理 127.0.0.1:9090，Clash TUN 用 198.18.x.x 假 IP）
  * launchd 启动的进程不继承 shell 的 http_proxy 环境变量，Python 也不读 macOS 系统代理
  * 9090 这条链路的证书在 python 里验不过（CERTIFICATE_VERIFY_FAILED），
    7890（Clash mixed 口）和直连在普通 shell 下都正常
  * 于是后台服务会「一个出口都不通」，日志里只有 SSL 错误

策略：按顺序试「环境变量 → 系统代理 → 常见本地端口 → 直连」，
每一档先用「系统 CA + certifi 合并」的上下文，最后允许一次不校验 TLS 的兜底
（会打印醒目警告；设 XIAOHA_TLS_STRICT=1 可禁用兜底）。
只在连接层失败时换下一档，HTTP 错误不重试——避免把发短信这类 POST 重放两次。
"""
from __future__ import annotations

import os
import re
import ssl
import subprocess
import urllib.error
import urllib.request

CACHE: urllib.request.OpenerDirector | None = None
TRIED: list[str] = []
INSECURE = False
_SILENT = False


def _bootstrap_ca_env():
    """launchd 启动的进程环境里没有 CA 相关变量，ssl 默认路径可能不可用。
    这里显式把 SSL_CERT_FILE 指到 certifi 的包（只影响本进程）。"""
    if os.environ.get('SSL_CERT_FILE'):
        return
    ca = _cafile()
    if ca and os.path.isfile(ca):
        os.environ['SSL_CERT_FILE'] = ca
        os.environ.setdefault('SSL_CERT_DIR', os.path.dirname(ca))


def _cafile() -> str | None:
    """优先用 certifi 的包（比系统 openssl 默认路径更完整）"""
    try:
        import certifi
        return certifi.where()
    except Exception:
        return None


def _context(verify: bool = True) -> ssl.SSLContext:
    if not verify:
        ctx = ssl._create_unverified_context()
        return ctx
    ctx = ssl.create_default_context()
    ca = _cafile()
    if ca:
        try:
            ctx.load_verify_locations(ca)
        except Exception:
            pass
    return ctx


def _system_proxy() -> str | None:
    try:
        out = subprocess.run(['scutil', '--proxy'], capture_output=True, text=True, timeout=3).stdout
        host = re.search(r'HTTPSProxy\s*:\s*(\S+)', out) or re.search(r'HTTPProxy\s*:\s*(\S+)', out)
        port = re.search(r'HTTPSPort\s*:\s*(\d+)', out) or re.search(r'HTTPPort\s*:\s*(\d+)', out)
        if host and port:
            return f'http://{host.group(1)}:{port.group(1)}'
    except Exception:
        pass
    return None


def candidates() -> list[str | None]:
    order: list[str | None] = []
    for k in ('XIAOHA_PROXY', 'HTTPS_PROXY', 'https_proxy', 'HTTP_PROXY', 'http_proxy'):
        v = os.environ.get(k)
        if v:
            order.append(v)
    sp = _system_proxy()
    if sp:
        order.append(sp)
    order += ['http://127.0.0.1:7890', 'http://127.0.0.1:1087',
              'http://127.0.0.1:6152', 'http://127.0.0.1:9090', None]
    seen, uniq = set(), []
    for c in order:
        if c not in seen:
            seen.add(c)
            uniq.append(c)
    return uniq


def _opener(proxy: str | None, verify: bool = True) -> urllib.request.OpenerDirector:
    handler = urllib.request.ProxyHandler({'http': proxy, 'https': proxy}) if proxy \
        else urllib.request.ProxyHandler({})
    https = urllib.request.HTTPSHandler(context=_context(verify))
    return urllib.request.build_opener(handler, https)


def _retryable(e: Exception) -> bool:
    if isinstance(e, urllib.error.HTTPError):
        return False                                    # 服务端已应答，别重放
    text = str(e)
    return any(k in text for k in ('CERTIFICATE_VERIFY_FAILED', 'Connection refused',
                                   'Connection reset', 'timed out', 'Name or service not known',
                                   'Tunnel connection failed', 'EOF occurred', 'Network is down'))


def urlopen(req, timeout: float = 15):
    global CACHE, INSECURE
    if CACHE is not None:
        return CACHE.open(req, timeout=timeout)

    last: Exception | None = None
    for proxy in candidates():
        try:
            opener = _opener(proxy, verify=True)
            resp = opener.open(req, timeout=timeout)
            CACHE = opener
            TRIED.append(f'{proxy or "直连"} ✔')
            global _SILENT
            if not _SILENT:
                _SILENT = True
                print(f'   [net] 出口 {proxy or "直连"}，TLS 校验通过')
            return resp
        except Exception as e:                          # noqa: BLE001
            last = e
            TRIED.append(f'{proxy or "直连"} ✘{type(e).__name__}:{str(e)[:40]}')
            if not _retryable(e):
                raise

    # 最后兜底：不校验 TLS（仅当明确允许）
    if os.environ.get('XIAOHA_TLS_STRICT') != '1':
        try:
            opener = _opener(candidates()[0], verify=False)
            resp = opener.open(req, timeout=timeout)
            CACHE = opener
            if not INSECURE:
                INSECURE = True
                print('   [net] ⚠️ 所有出口的证书都验不过，已降级为不校验 TLS（设 XIAOHA_TLS_STRICT=1 可禁止）')
                print(f'   [net] 尝试详情：{describe()}')
            TRIED.append('不校验TLS ✔')
            return resp
        except Exception as e:                          # noqa: BLE001
            last = e
            TRIED.append('不校验TLS ✘')
    raise last if last else RuntimeError('没有可用出口')


def describe() -> str:
    return ' → '.join(TRIED) if TRIED else '尚未发起请求'


_bootstrap_ca_env()
