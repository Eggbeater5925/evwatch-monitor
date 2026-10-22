"""
selftest.py — 自检

A. 离线向量测试（任何环境都能跑，不需要抓包、不需要登录）
   - 加解密回环
   - 已知答案测试（KAT）：固定明文必须得到固定密文，防止哪天把 key/iv/模式改错
   - 签名复算：固定 timestamp/nonce 必须得到固定 signature
   - 固定 IV 的确定性：同明文两次加密必须完全一致

B. 真实抓包校验（可选，仅当目录下有 `[NNN] request_switchpowerapi...` 抓包时）
   - 所有密文都能解出 JSON
   - 所有请求的 signature 都能复算一致

抓包文件含个人数据，不随仓库分发；没有样本时自动跳过 B。
"""
import glob
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from xiaoha.xh_crypto import decrypt, encrypt, parse_capture, sign, verify_sign  # noqa: E402

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

# ---- 已知答案向量（由本实现生成后固化，用于回归）----
KAT_PLAIN = '{"a":1}'
KAT_CIPHER = 'gmfbQGxM28F8S4asUlyctQ=='
KAT_TS = '1700000000000'
KAT_NONCE = '123456'
KAT_SIGN = 'd71984e2e89302738b794ef821b8bf32e69f7c8c'


def part_a() -> bool:
    ok = True

    if decrypt(encrypt(KAT_PLAIN)) != KAT_PLAIN:
        print('  ✗ 加解密回环失败')
        ok = False

    if encrypt(KAT_PLAIN) != KAT_CIPHER:
        print(f'  ✗ KAT 密文不匹配，期望 {KAT_CIPHER}')
        ok = False

    if encrypt(KAT_PLAIN) != encrypt(KAT_PLAIN):
        print('  ✗ 加密不确定（IV 应该是固定的）')
        ok = False

    sig, ts, nonce = sign(KAT_PLAIN, ts=KAT_TS, nonce=KAT_NONCE)
    if sig != KAT_SIGN:
        print(f'  ✗ 签名不匹配，期望 {KAT_SIGN}')
        ok = False
    if not verify_sign(KAT_PLAIN, ts, nonce, sig):
        print('  ✗ verify_sign 复核失败')
        ok = False
    if len(sig) != 40:
        print('  ✗ 签名长度不是 40')
        ok = False

    print(f'  离线向量：{"OK" if ok else "FAIL"}，签名 {sig[:12]}…')
    return ok


def part_b() -> bool:
    reqs = sorted(glob.glob(os.path.join(ROOT, '[[]*request_switchpower*')))
    resps = sorted(glob.glob(os.path.join(ROOT, '[[]*response_switchpower*')))
    if not reqs and not resps:
        print('  未找到抓包样本，跳过真实数据校验（正常）')
        return True

    ok_dec = ok_sign = 0
    for f in reqs:
        cap = parse_capture(f)
        try:
            plain = decrypt(cap.body)
            json.loads(plain)
            ok_dec += 1
        except Exception as e:
            print(f'  ✗ 解密失败 {os.path.basename(f)}: {e}')
            continue
        if verify_sign(plain, cap.headers.get('timestamp', ''), cap.headers.get('nonce', ''),
                       cap.headers.get('signature', '')):
            ok_sign += 1
        else:
            print(f'  ✗ 签名不符 {os.path.basename(f)}')

    for f in resps:
        cap = parse_capture(f)
        try:
            json.loads(decrypt(cap.body))
            ok_dec += 1
        except Exception as e:
            print(f'  ✗ 解密失败 {os.path.basename(f)}: {e}')

    total = len(reqs) + len(resps)
    print(f'  真实抓包：解密 {ok_dec}/{total}，签名 {ok_sign}/{len(reqs)}')
    return ok_dec == total and ok_sign == len(reqs)


def main() -> int:
    print('A. 离线向量测试')
    ok_a = part_a()
    print('B. 真实抓包校验')
    ok_b = part_b()
    good = ok_a and ok_b
    print('结果:', 'PASS' if good else 'FAIL')
    return 0 if good else 1


if __name__ == '__main__':
    raise SystemExit(main())
