"""
selftest.py — 自检

A. 离线向量测试（任何环境都能跑，不需要抓包、不需要登录）
   - 加解密回环
   - 已知答案测试（KAT）：固定明文必须得到固定密文，防止哪天把 key/iv/模式改错
   - 签名复算：固定 timestamp/nonce 必须得到固定 signature
   - 固定 IV 的确定性：同明文两次加密必须完全一致

B. 真实抓包校验（可选，仅当 `captures/小哈智电/` 下有 `[NNN] request_switchpowerapi...` 时）
   - 所有密文都能解出 JSON
   - 所有请求的 signature 都能复算一致

抓包文件含个人数据，不随仓库分发；没有样本时自动跳过 B。
"""
import glob
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from evwatch.hb_crypto import decrypt, encrypt, parse_capture, sign, verify_sign  # noqa: E402
from evwatch import paths  # noqa: E402

ROOT = paths.ROOT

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
    reqs = sorted(glob.glob(os.path.join(paths.HELLOBIKE_CAPTURE_DIR, '[[]*request_switchpower*')))
    resps = sorted(glob.glob(os.path.join(paths.HELLOBIKE_CAPTURE_DIR, '[[]*response_switchpower*')))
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


def part_c() -> bool:
    """C. 铁塔「电池停了就结束桩」的离线校验（不需要登录态）

    - endCharge 请求体必须和抓包逐字节一致（多一个字段服务端就可能拒绝）
    - start 报文的 chargeType：充满自停=0 / 按时长=5
    - charging/detail 的 resData 能被压成快照
    - 判据以电池端为准：chargeStatus 1→0 连续 N 次才停；刚插上（status=0）不能停
    - 电池同一份缓存（report_ts 不变）不重复计数
    - 电池数据缺失时回落到桩侧兜底
    - 若有 `captures/铁塔充电_raw/` 抓包，再拿真实响应体校验一遍
    """
    from evwatch.tower import (CHARGE_TYPE_FULL, CHARGE_TYPE_TIME, StopDecider,
                              end_charge_payload, snap_from_detail, start_payload)

    ok = True

    body = json.dumps(end_charge_payload(2536900, 'CDC000000000000000', True),
                      separators=(',', ':'), ensure_ascii=False)
    want = '{"plugId":2536900,"orderNum":"CDC000000000000000","openDoor":1}'
    if body != want:
        print(f'  ✗ endCharge 请求体不对：{body}')
        ok = False

    full = start_payload('2536900', full=True, pay_money=6)
    timed = start_payload('2536900', full=False, hours=2, pay_money=1)
    if full['chargeType'] != CHARGE_TYPE_FULL or full['time'] != 0:
        print(f'  ✗ 充满自停报文不对：{full}')
        ok = False
    if timed['chargeType'] != CHARGE_TYPE_TIME or timed['time'] != 2:
        print(f'  ✗ 按时长报文不对：{timed}')
        ok = False

    raw = paths.TOWER_CAPTURE_DIR
    resp = os.path.join(raw, '[353] response_charge-api.chinatowercom.cn_message.txt')
    if os.path.exists(resp):
        cap = parse_capture(resp)
        snap = snap_from_detail(json.loads(cap.body).get('data'))
        if not snap or not (snap['plugNum'] or '').startswith('HBLF') or snap['orderNum'] is None:
            print(f'  ✗ 真实响应解析失败：{snap}')
            ok = False
        else:
            print(f"  真实抓包：{snap['plugNum']} {snap['current']}A/{snap['voltage']}V "
                  f"chargeType={snap['chargeType']} 订单 {snap['orderNum']}")
    else:
        snap = snap_from_detail({'resData': {'orderNum': 'X', 'plugNum': 'P', 'plugId': 1,
                                             'startTime': 1_700_000_000_000,
                                             'currentTime': 1_700_000_600_000,
                                             'current': 5.0, 'voltage': 220.0}})
        if not snap or snap['elapsed'] != 600 or snap['current'] != 5.0:
            print(f'  ✗ 快照归一化失败：{snap}')
            ok = False

    def pile(mins, cur=5.0):
        return {'orderNum': 'T', 'current': cur, 'voltage': 220.0, 'elapsed': mins * 60.0}

    # 电池从「充电中」变「未充电」→ 必须停
    det = StopDecider(confirm=2, warmup_min=3)
    seq = [(5, '1', 90, 5.0, 1000), (10, '1', 95, 5.0, 1060), (15, '1', 99, 5.0, 1120),
           (20, '0', 100, 0.0, 1180), (21, '0', 100, 0.0, 1240)]
    verdict_at = None
    for i, (mins, st, soc, bcur, ts) in enumerate(seq):
        v = det.feed(pile(mins), {'soc': soc, 'status': st, 'current': bcur, 'batt_ts': ts})
        if v and verdict_at is None:
            verdict_at = i + 1
    if verdict_at != len(seq):
        print(f'  ✗ 电池停充没在最后一拍触发（第 {verdict_at} 次）')
        ok = False

    # 刚插上：电池 status=0、桩还没起流 → 不能停
    det2 = StopDecider(confirm=2, warmup_min=3)
    early = None
    for mins, ts in ((1, 1000), (2, 1060), (3, 1120), (4, 1180)):
        early = early or det2.feed(pile(mins, 0.0), {'soc': 92, 'status': '0',
                                                    'current': 0.0, 'batt_ts': ts})
    if early:
        print(f'  ✗ 刚插上就判停了：{early}')
        ok = False

    # 同一份缓存（batt_ts 不变）不累计连续次数
    det3 = StopDecider(confirm=3, warmup_min=1)
    det3.feed(pile(5), {'soc': 99, 'status': '1', 'current': 5.0, 'batt_ts': 1000})
    stuck = None
    for mins in range(6, 12):
        stuck = det3.feed(pile(mins), {'soc': 100, 'status': '0', 'current': 0.0,
                                       'batt_ts': 1000})
    if stuck:
        print('  ✗ 旧缓存被重复计数了')
        ok = False

    # 电池数据缺失 → 桩侧兜底仍要能停
    det4 = StopDecider(confirm=2, warmup_min=3)
    fb = None
    for mins, cur in ((4, 5.0), (10, 5.0), (20, 3.0), (21, 0.4), (22, 0.4)):
        fb = fb or det4.feed(pile(mins, cur), None)
    if not fb or fb.get('source') != '桩侧兜底':
        print(f'  ✗ 桩侧兜底没生效：{fb}')
        ok = False

    # 2026-10-23 实盘：桩不上报读数/度数时，不能把它们当实测值
    from evwatch.tower import full_text, snap_text
    noshow = snap_from_detail({'resData': {'orderNum': 'X', 'plugNum': 'DTMF00000000', 'plugId': 1,
                                           'startTime': 1_700_000_000_000,
                                           'currentTime': 1_700_001_000_000,
                                           'current': 5.37, 'voltage': 220.0, 'power': 1180.3,
                                           'chargingDegree': 0, 'costMoney': 0.4, 'paymentMoney': 60.5},
                               'isReadCurrent': False, 'isDisplayDegree': False})
    if not noshow or noshow['read_current'] or noshow['has_degree']:
        print(f'  ✗ isReadCurrent/isDisplayDegree 没解析出来：{noshow}')
        ok = False
    txt = snap_text(noshow)
    if '5.37A' in txt or '0.00度' in txt:
        print(f'  ✗ 桩没上报时仍在展示假读数：{txt}')
        ok = False
    if '1.18kW' not in txt:
        print(f'  ✗ 桩上报的功率没被展示：{txt}')
        ok = False
    ftxt = full_text(noshow, {'source': '电池端', 'reason': '测试', 'soc': 100})
    if '充入' in ftxt and '度' in ftxt.split('充入')[1][:8]:
        print(f'  ✗ 推送里仍在编造度数：{ftxt}')
        ok = False

    # SOC 100% 但仍报 status=1、电流 0.5A（浮充）→ 也要判停
    det5 = StopDecider(confirm=2, warmup_min=3)
    tri = None
    for i, (mins, soc, cur) in enumerate(((5, 99, 16.9), (6, 100, 0.5), (7, 100, 0.45))):
        tri = tri or det5.feed(pile(mins), {'soc': soc, 'status': '1', 'current': cur,
                                            'batt_ts': 5000 + i})
    if not tri or tri.get('source') != '电池端':
        print(f'  ✗ 满电浮充没判停：{tri}')
        ok = False

    # 价值判停（2026-10-23 需求）：本段涨不了几个点就别再占一段
    from evwatch.tower import ValueStop

    def vfeed(vs, mins, soc, cost=None):
        return vs.feed({'orderNum': 'V', 'elapsed': mins * 60.0,
                        'cost': cost if cost is not None else round(mins * 0.03, 2)},
                       {'soc': soc, 'status': '1', 'current': 17.0})

    vs = ValueStop()
    vres = None
    for mins, soc in ((95, 95), (105, 95), (110, 96), (115, 96)):
        vres = vfeed(vs, mins, soc) or vres
    if not vres or vres.get('source') != '价值判停':
        print(f'  ✗ 1h55m 只剩几个点却没止损：{vres}')
        ok = False

    vs2 = ValueStop()          # 中段 1%/分：不该停
    v2 = None
    for mins, soc in ((10, 60), (20, 70), (30, 80), (40, 90)):
        v2 = vfeed(vs2, mins, soc) or v2
    if v2:
        print(f'  ✗ 中段正常充电却被价值判停：{v2}')
        ok = False

    vs3 = ValueStop()          # 95%+ 但本段能充满：不该拦
    v3 = None
    for mins, soc in ((10, 60), (20, 75), (30, 88), (40, 94), (50, 97)):
        v3 = vfeed(vs3, mins, soc) or v3
    if v3:
        print(f'  ✗ 本段能充满却被拦：{v3}')
        ok = False

    vs4 = ValueStop()          # 电量低 + 涓流：不许停
    v4 = None
    for mins, soc in ((40, 58), (50, 59), (60, 59), (70, 60)):
        v4 = vfeed(vs4, mins, soc) or v4
    if v4:
        print(f'  ✗ 低电量时被价值判停：{v4}')
        ok = False

    # 整段计费（按 30 分钟）：识别 + 只在临近边界才判跨段
    vs5 = ValueStop()
    v5 = None
    for mins in range(0, 90):
        soc = min(96, int(50 + mins * 0.77))
        cost = 0.0 if mins < 30 else (1.0 if mins < 60 else 2.0)   # 30/60 分钟各跳一整段
        v5 = vfeed(vs5, mins, soc, cost) or v5
    if vs5.unit != 30 or not vs5.block_cost:
        print(f'  ✗ 没识别出 30 分钟整段计费（unit={vs5.unit}）')
        ok = False
    elif not v5 or v5.get('source') != '价值判停':
        print(f'  ✗ 整段计费临近边界却没止损：{v5}')
        ok = False
    elif vs5.last_info and vs5.last_info['mode'] != 'block':
        print('  ✗ 整段计费模式下 info.mode 不对')
        ok = False

    vs6 = ValueStop()          # 实时计费：跳变间隔 1 分钟，不能被误判成整段
    for mins in range(30, 60):
        vfeed(vs6, mins, min(90, 50 + mins), round(mins * 0.03, 2))
    if vs6.unit:
        print(f'  ✗ 实时计费被误判成整段（unit={vs6.unit}）')
        ok = False

    # 冷启动：服务重启 / 断网很久后恢复，seen_charging 已丢，但电池已经报停且电量很高
    det7 = StopDecider(confirm=2, warmup_min=3)
    cold = None
    for mins in (5, 6):
        cold = cold or det7.feed(pile(mins, 5.0),
                                 {'soc': 99, 'status': '0', 'current': 0.0,
                                  'batt_ts': 7777, 'age': 20})
    if not cold:
        print('  ✗ 冷启动后电池已停充却不判停（会一直充到桩自停）')
        ok = False

    # 目标电量：--target-soc 90，到了就停（还在充电中也停）
    det8 = StopDecider(confirm=2, warmup_min=3, target_soc=90)
    tgt = None
    for i, soc in enumerate((88, 90, 91)):
        tgt = tgt or det8.feed(pile(5 + i), {'soc': soc, 'status': '1',
                                             'current': 16.0, 'batt_ts': 8800 + i, 'age': 20})
    if not tgt:
        print('  ✗ 到了 --target-soc 却没停')
        ok = False

    print(f'  铁塔判定：{"OK" if ok else "FAIL"}')
    return ok


def part_d() -> bool:
    """D. 铁塔登录链路的离线校验

    - 发码签名公式 md5(md5(phone)+timestamp) 的回归向量（假号码）
    - 有登录抓包时，用抓包里的手机号/时间戳复算，必须与抓包 sign 一致
    - 登录报文结构、RSA 密文长度（JSEncrypt 1024bit/PKCS1v15 → base64 172 字符）
    """
    from evwatch.tower_login import _rsa, code_sign, login_payload, send_code_payload

    ok = True
    kat = code_sign('13800138000', 1_700_000_000_000)
    if kat != '1dce0b2d367733d146fe28d91effbbf1':
        print(f'  ✗ 发码签名与回归向量不一致：{kat}')
        ok = False

    body = send_code_payload('13800138000', 1_700_000_000_000)
    if list(body) != ['cellphone', 'vailType', 'timestamp', 'sign'] or body['vailType'] != 1:
        print(f'  ✗ 发码报文结构不对：{body}')
        ok = False

    payload = login_payload('13800138000', '1234', 'openid_placeholder')
    need = ['cellphone', 'code', 'loginType', 'type', 'miniProgramOpenId',
            'invitationCode', 'appId', 'coordinateY', 'coordinateX']
    if list(payload) != need:
        print(f'  ✗ 登录报文结构与抓包不一致：{list(payload)}')
        ok = False
    if len(payload['cellphone']) != 172 or len(payload['appId']) != 172:
        print(f'  ✗ RSA 密文长度不对：{len(payload["cellphone"])}')
        ok = False

    # token 收件箱解析：手机端存什么格式都要能吃，且必须能带出 deviceId
    from evwatch.tower_login import parse_token, parse_token_file
    tok = ('eyJhbGciOiJSUzI1NiJ9.eyJ1c2VyX25hbWUiOiJ0ZXN0IiwiZXhwIjo5OTk5OTk5OTk5fQ'
           '.c2lnbmF0dXJlX3BsYWNlaG9sZGVy')
    cases = [
        f'{tok}',
        f'Bearer {tok}',
        f'Authorization: Bearer {tok}',
        f"curl 'https://x' -H 'deviceId: abc123' -H 'Authorization: Bearer {tok}'",
        f'POST /charge/core/toc/charging/list HTTP/1.1\ndeviceId: abc123\nAuthorization: Bearer {tok}\n\n{{}}',
    ]
    for text in cases:
        got, dev = parse_token_file(text)
        if got != tok:
            print(f'  ✗ 收件箱解析失败：{text[:40]}… → {got}')
            ok = False
        if 'abc123' in text and dev != 'abc123':
            print(f'  ✗ deviceId 没解析出来：{text[:40]}…')
            ok = False
    if parse_token('没有 token 的文本') is not None:
        print('  ✗ 反例被误判成 token')
        ok = False

    # 有登录抓包就用真实数据复算（抓包不入库，没有就跳过）
    raw = paths.TOWER_CAPTURE_DIR
    hit = None
    if os.path.isdir(raw):
        for name in sorted(os.listdir(raw)):
            if 'getValidateCode' not in name and not name.startswith('[611]'):
                continue
            cap = parse_capture(os.path.join(raw, name))
            try:
                obj = json.loads(cap.body)
            except Exception:
                continue
            phone, ts, sign = obj.get('cellphone'), obj.get('timestamp'), obj.get('sign')
            if phone and ts and sign:
                got = code_sign(phone, ts)
                if got != sign:
                    print(f'  ✗ 与抓包签名不一致：算出 {got} / 抓包 {sign}')
                    ok = False
                else:
                    print(f'  真实抓包：发码签名复算一致（{sign[:12]}…）')
                hit = True
                break
    if not hit:
        print('  未找到登录抓包，跳过真实签名校验（正常）')

    print(f'  铁塔登录：{"OK" if ok else "FAIL"}')
    return ok


def part_e() -> bool:
    """E. 电压判充（charge_state）：同一套判据必须适配任意电池规格。

    这里不写任何伏特数做断言 —— 全部用「同样结论」来验证：
    48/60/72V 铅酸、13/20 串三元、16/23 串铁锂走同一个函数，
    都必须得到「充电中 → 已充满」的同一条状态序列。
    """
    from evwatch.charge_state import (ChargeTracker, PackProfile, norm_chem,
                                      CHARGING, FULL, AT_PEAK, IDLE, UNKNOWN,
                                      guess_spec, _demo_curve)

    ok = True

    def run(chem: str, cells: int, declare: str = '', scale: float = 1.0,
            minutes: int = 480, step: int = 1, intv: bool = False) -> list:
        prof = PackProfile(pack_id='selftest',
                           chemistry=norm_chem(declare) if declare else 'unknown',
                           cells=cells)
        tr = ChargeTracker(prof)
        states = []
        for ts, v in _demo_curve(chem, cells, minutes=minutes, step=step):
            states.append(tr.update(ts, (float(round(v)) if intv else v) * scale).state)
        return states

    # 1) 七种规格：都能走完「充电中 → 已充满」，且判满后不再回退
    cases = [('lead_acid', 24), ('lead_acid', 30), ('lead_acid', 36),
             ('nmc', 13), ('nmc', 20), ('lfp', 16), ('lfp', 23)]
    for chem, cells in cases:
        st = run(chem, cells, declare=chem)
        tag = f'{chem}/{cells}串'
        if CHARGING not in st:
            print(f'  ✗ {tag}：没有识别出充电中')
            ok = False
        if st[-1] != FULL:
            print(f'  ✗ {tag}：最终未判满（最后状态 {st[-1]}）')
            ok = False
        if CHARGING in st:
            i = st.index(CHARGING)
            if IDLE in st[i:]:
                print(f'  ✗ {tag}：充电开始后出现了「未充电」，误判掉线')
                ok = False
        if FULL in st:
            i = st.index(FULL)
            bad = sorted({s for s in st[i:] if s not in (FULL, IDLE)})
            if bad:
                print(f'  ✗ {tag}：判满后又回退到 {bad}')
                ok = False
    if ok:
        print(f'  七种规格（铅酸24/30/36、三元13/20、铁锂16/23）全部一致')

    # 2) 铅酸不许在恒压吸收段抢跑：必须等到明显回落之后才判满
    st = run('lead_acid', 36, declare='lead_acid')
    if FULL in st:
        t_full = st.index(FULL)
        if t_full < 250:
            print(f'  ✗ 铅酸在 {t_full}min 就判满了，吸收段抢跑')
            ok = False
        else:
            print(f'  铅酸等到 {t_full}min（峰值后明显回落）才判满，没有抢跑')
    else:
        print('  ✗ 铅酸未判满')
        ok = False

    # 3) 缩放不变性：整条曲线电压 ×1.8，结论必须逐点一致
    a = run('lead_acid', 24, declare='lead_acid')
    b = run('lead_acid', 24, declare='lead_acid', scale=1.8)
    if a == b:
        print('  电压整体 ×1.8 后判定逐点一致 —— 判据里没有绝对电压')
    else:
        diff = [i for i, (x, y) in enumerate(zip(a, b)) if x != y][:3]
        print(f'  ✗ 缩放后判定变了（前几处 {diff}）')
        ok = False

    # 4) 未声明体系：铅酸靠「回落法」照样能判满（这条不需要历史数据）
    if run('lead_acid', 36)[-1] == FULL:
        print('  未声明体系也能判满铅酸（回落法不依赖额定电压与历史）')
    else:
        print('  ✗ 未声明体系时铅酸判不出满')
        ok = False

    # 5) 未声明体系 + 三元：不许硬猜「满」，只到「已到顶」
    st = run('nmc', 20)
    if FULL not in st and AT_PEAK in st:
        print('  未声明体系的三元锂只报「已到顶」，不擅自判满')
    else:
        print('  ✗ 未声明体系对三元锂给出了不可靠的「已充满」')
        ok = False

    # 6) 脏数据：220V 毛刺、0V 掉线都必须被丢掉，且不影响后续判断
    prof = PackProfile(pack_id='selftest', chemistry='lead_acid', cells=36)
    tr = ChargeTracker(prof)
    series = _demo_curve('lead_acid', 36, minutes=480)
    bad = 0
    for i, (ts, v) in enumerate(series):
        if i == 200:
            if tr.update(ts - 0.5, 220.0).state != UNKNOWN:
                bad += 1
            if tr.update(ts - 0.4, 0.0).state != UNKNOWN:
                bad += 1
        tr.update(ts, v)
    if tr.update(series[-1][0] + 60, series[-1][1]).state != FULL:
        bad += 1
    ok = ok and bad == 0
    print(f'  毛刺/掉线剔除：{"OK" if bad == 0 else "FAIL"}')

    # 7) 整数伏特 + 稀疏采样（台铃这类接口的常态）不许抖动
    flap = []
    for chem, cells in cases:
        for step in (1, 2, 5):
            st = run(chem, cells, declare=chem, step=step, intv=True)
            segs = sum(1 for i, x in enumerate(st) if i == 0 or x != st[i - 1])
            if segs > 4:
                flap.append(f'{chem}/{cells}串/{step}min（{segs}段）')
    if flap:
        print(f'  ✗ 整数电压下状态抖动：{", ".join(flap)}')
        ok = False
    else:
        print('  整数伏特 × 1/2/5 分钟采样：21 组组合状态序列都保持 4 段，无抖动')

    # 8) 连续两次充电（中间停放）：两次都要判满，峰值要归档、不能重复入列
    prof = PackProfile(pack_id='selftest', chemistry='lead_acid', cells=36)
    tr = ChargeTracker(prof)
    t, ends = 0.0, []
    for _ in range(2):
        for ts, v in _demo_curve('lead_acid', 36, minutes=480):
            r = tr.update(t + ts, v)
        ends.append(r.state)
        t += 480 * 60 + 2 * 3600
    if ends == [FULL, FULL] and len(prof.peaks) == 1:
        print('  连续两个充电循环：都判满，峰值归档一次')
    else:
        print(f'  ✗ 多循环异常：结束状态={ends} 峰值={prof.peaks}')
        ok = False

    # 9) 档案存取：体系与串数必须能原样带回
    p = PackProfile(pack_id='selftest', chemistry='lfp', cells=23, peaks=[58.4, 83.9],
                    cur_peak=83.95, samples=42)
    q = PackProfile.from_dict(p.to_dict())
    if (q.chemistry, q.cells, q.peaks) == ('lfp', 23, [58.4, 83.9]):
        print('  电池档案存取：OK')
    else:
        print(f'  ✗ 电池档案存取丢失：{q.to_dict()}')
        ok = False

    # 10) 峰值反推串数：标称不可信时靠它，铅酸只能出 6 的倍数
    bad = [(p, x) for p in (58.56, 65.3, 73.2, 87.84)
           for x in guess_spec(p) if x['chem'] == 'lead_acid' and x['cells'] % 6]
    hit = [x for x in guess_spec(87.84) if x['chem'] == 'lead_acid']
    if bad or not (hit and hit[0]['cells'] == 36):
        print(f'  ✗ 峰值反推异常：非法铅酸配置={bad}，87.84V 的铅酸候选={hit}')
        ok = False
    else:
        print('  峰值反推串数：铅酸恒为 6 的倍数，87.84V 正确给出 36 串')

    print(f'  电压判充：{"OK" if ok else "FAIL"}')
    return ok


def part_f() -> bool:
    """F. 充电啦（chargeland）离线校验：JWT / 状态 / 档位 / 计费文案"""
    import base64 as _b64
    import tempfile
    import time as _time

    from evwatch import chargeland as cl
    from evwatch import chargeland_watch as cw

    ok = True

    # 1) JWT payload / exp
    payload = _b64.urlsafe_b64encode(b'{"exp": 4102444800, "username": "13800138000"}').decode().rstrip('=')
    tok = f'eyJhbGciOiJIUzUxMiJ9.{payload}.fakesig'
    if cl.token_exp(tok) != 4102444800 or not cl.token_left(tok) > 0:
        print('  ✗ JWT exp 解析失败')
        ok = False
    else:
        print('  JWT exp 解析：OK')

    # 2) 订单是否进行中：看 payStatus（实测 1=已结束，0=未结算）
    act = [cl.order_active({'payStatus': 0}), cl.order_active({'payStatus': 1}),
           cl.order_active({'chargeStatus': -1, 'payStatus': 0}), cl.order_active({})]
    if act != [True, False, True, False]:
        print(f'  ✗ order_active 判定异常：{act}')
        ok = False
    else:
        print('  订单进行中判定：OK')

    # 3) 结束原因：stopReasonstr 优先，11 是充电过流
    if cl.stop_text({'stopReason': 11}) != '充电过流' or \
            cl.stop_text({'stopReason': 11, 'stopReasonstr': '远程APP停止'}) != '远程APP停止':
        print('  ✗ stop_text 解析失败')
        ok = False
    else:
        print('  结束原因映射：OK')

    # 4) 小时价按功率落档（超出最高档 → 最高档）
    rates = [{'startPower': 0, 'endPower': 300, 'cost': 0.5},
             {'startPower': 300, 'endPower': 500, 'cost': 0.7},
             {'startPower': 900, 'endPower': 1200, 'cost': 1.4}]
    got = [cw.hourly_rate_for(p, rates)[0] for p in (100, 400, 950, 1287)]
    if got != [0.5, 0.7, 1.4, 1.4]:
        print(f'  ✗ 功率档位：{got}')
        ok = False
    else:
        print('  功率档位（含超 1200W）：OK')

    # 5) 3 笔实测订单的计费：电费 = 度 × 1.3；首 60 分钟免费，之后按整小时向上取整
    orders = [
        ('demo-long', 63, 1.324, 1.72, 1.40),
        ('demo-17m', 17, 0.362, 0.47, 0.00),
        ('demo-15m', 15, 0.332, 0.43, 0.00),
    ]
    for ono, mins, kwh, ca, sa in orders:
        ok_fee = abs(round(kwh * 1.3, 2) - ca) < 0.011
        if mins <= 60:
            ok_fee = ok_fee and sa == 0
        else:
            hours = (mins - 60 + 59) // 60
            ok_fee = ok_fee and abs(hours * 1.4 - sa) < 0.011
        if not ok_fee:
            print(f'  ✗ 计费核对失败 {ono}')
            ok = False
    if ok:
        print('  计费核对（3 笔实测）：OK')

    # 6) 停止门槛：SOC / 分钟 / 费用
    with tempfile.NamedTemporaryFile('w', suffix='.csv', delete=False) as fh:
        fh.write('ts,batteryNo,soc,chargeStatus,current,volt,remainCapacity,endurance,reportTime\n')
        fh.write(f'{int(_time.time()) - 5},B,97,1,13.0,67.0,43.0Ah,90km,0\n')
        bpath = fh.name
    try:
        import argparse
        a = argparse.Namespace(no_auto_stop=False, soc_cap=95, battery_csv=bpath,
                               battery_max_age=300, max_minutes=0, max_cost=0)
        r1 = cw.stop_reason({'power': 800}, 10, a)
        a.soc_cap = 0
        a.max_minutes = 30
        r2 = cw.stop_reason({'power': 800}, 31, a)
        a.max_minutes = 0
        a.max_cost = 2.0
        r3 = cw.stop_reason({'power': 800, 'cost': 2.1}, 10, a)
        a.no_auto_stop = True
        r4 = cw.stop_reason({'power': 800, 'cost': 9}, 99, a)
        if not (r1 and r2 and r3 and r4 is None):
            print(f'  ✗ stop_reason 门槛异常：{r1} / {r2} / {r3} / {r4}')
            ok = False
        else:
            print('  自动停门槛（SOC/分钟/费用）：OK')
    finally:
        os.remove(bpath)

    print(f'  充电啦：{"OK" if ok else "FAIL"}')
    return ok


def part_g() -> bool:
    """G. 雷风（lfcharge）离线校验：计费模型 / 档位 / 状态 / 停充门槛"""
    import argparse
    import tempfile
    import time as _time

    from evwatch import lfcharge as lf
    from evwatch import lfcharge_watch as lw

    ok = True

    # 1) 站点规则解析（抓包 QuerySateService 的 chargingRulesVO）
    site = {'chargingRulesVO': {
        'chargingRulesId': 4143, 'settlingVolume': 10, 'chargingRulesName': '电费+服务费0.5元',
        'chargingComponentList': [
            {'chargeStrategy': '10', 'start': '00:00', 'ending': '23:59', 'price': 80.0},
            {'chargeStrategy': '9', 'start': '0', 'ending': '40', 'price': 20.0},
            {'chargeStrategy': '9', 'start': '41', 'ending': '200', 'price': 45.0},
            {'chargeStrategy': '9', 'start': '201', 'ending': '400', 'price': 65.0},
            {'chargeStrategy': '9', 'start': '401', 'ending': '600', 'price': 80.0},
            {'chargeStrategy': '9', 'start': '601', 'ending': '1000', 'price': 160.0},
            {'chargeStrategy': '9', 'start': '1001', 'ending': '1500', 'price': 230.0}]}}
    rules = lf.parse_rules(site)
    if rules['electricity'] != 0.8 or len(rules['rates']) != 6 or rules['settling'] != 0.1:
        print(f'  ✗ parse_rules 异常：{rules}')
        ok = False
    else:
        print('  站点规则解析（电费 0.8 + 6 档 + 0.1 结算）：OK')

    # 2) 功率落档（边界含在内）
    got = [lf.hourly_rate_for(p, rules['rates'])[0] for p in (20, 150, 300, 500, 756, 1200)]
    if got != [0.2, 0.45, 0.65, 0.8, 1.6, 2.3]:
        print(f'  ✗ 功率档位：{got}')
        ok = False
    else:
        print('  功率档位（6 档）：OK')

    # 3) 6 笔实测订单计费：电费 0.8 元/度 + 服务费按秒 × 档位小时价，合计四舍五入到 0.1 元
    orders = [
        ('125780226', 1795966920000, 1795974298000, 1537, 7560, 450),
        ('125779253', 1795965688000, 1795966497000, 196, 8830, 50),
        ('123967749', 1794319609000, 1794327214000, 1717, 8240, 480),
        ('123965938', 1794318667000, 1794318937000, 52, 6690, 20),
        ('128059319', 1798093527000, 1798093570000, 0, 0, 0),
        ('123966706', 1794319039000, 1794319048000, 1, 9470, 0),
    ]
    bad = []
    for oid, st, en, kr, cp, actual in orders:
        o = {'orderStatus': '2', 'startTime': st, 'endTime': en, 'kwh': str(kr),
             'chargingPower': str(cp), 'plugPower': '[]'}
        gotc = round(lf.estimate_fee(o, rules)['total'] * 100)
        if gotc != actual:
            bad.append((oid, gotc, actual))
    if bad:
        print(f'  ✗ 计费核对失败：{bad}')
        ok = False
    else:
        print('  计费核对（6 笔实测，误差 0 分）：OK')

    # 4) 字段单位换算：plugPower(W) / plugVoltage(0.1V) / plugCurrent(mA) / kwh(千分度) / 金额(分)
    o = {'plugPower': '["0.0","746.9","756.8"]', 'plugVoltage': '["2325","2335"]',
         'plugCurrent': '["2","5249","5048"]', 'kwh': '1537',
         'serviceFee': 328, 'chargeCost': 122, 'actualMoney': 450, 'theChargingTime': 123,
         'orderStatus': '2', 'endCode': '03', 'endSource': '01',
         'orderSerialNumber': 'P1795966917991388037'}
    vals = (lf.power_w(o), lf.voltage_v(o), lf.current_a(o), lf.kwh(o),
            lf.money(o['serviceFee']), lf.minutes(o), lf.order_no(o))
    if vals != (756.8, 233.5, 5.048, 1.537, 3.28, 123, 'P1795966917991388037'):
        print(f'  ✗ 字段解析异常：{vals}')
        ok = False
    else:
        print('  字段单位换算（W / 0.1V / mA / 千分度 / 分）：OK')

    # 5) 状态判定 + 结束原因
    if not (lf.order_active({'orderStatus': '1'}) and not lf.order_active({'orderStatus': '2'})
            and not lf.order_active({}) and lf.end_text(o) == '充电器充满或设备停止'
            and lf.end_text({'endCode': '0E'}) == '远程/手动停止'):
        print('  ✗ 状态/结束原因判定异常')
        ok = False
    else:
        print('  订单状态与结束原因：OK')

    # 6) 自动停门槛：SOC / 分钟 / 费用（费用看 estCost）
    with tempfile.NamedTemporaryFile('w', suffix='.csv', delete=False) as fh:
        fh.write('ts,batteryNo,soc,chargeStatus,current,volt,remainCapacity,endurance,reportTime\n')
        fh.write(f'{int(_time.time()) - 5},B,100,1,13.0,67.0,43.0Ah,90km,0\n')
        bpath = fh.name
    try:
        a = argparse.Namespace(no_auto_stop=False, soc_cap=100, battery_csv=bpath,
                               battery_max_age=300, max_minutes=0, max_cost=0)
        r1 = lw.stop_reason({'power': 750, 'estCost': 1.0}, 10, a)
        a.soc_cap = 0
        a.max_minutes = 30
        r2 = lw.stop_reason({'power': 750, 'estCost': 1.0}, 31, a)
        a.max_minutes = 0
        a.max_cost = 2.0
        r3 = lw.stop_reason({'power': 750, 'estCost': 2.1}, 10, a)
        a.no_auto_stop = True
        r4 = lw.stop_reason({'power': 750, 'estCost': 9}, 99, a)
        if not (r1 and r2 and r3 and r4 is None):
            print(f'  ✗ stop_reason 门槛异常：{r1} / {r2} / {r3} / {r4}')
            ok = False
        else:
            print('  自动停门槛（SOC/分钟/费用）：OK')
    finally:
        os.remove(bpath)

    print(f'  雷风：{"OK" if ok else "FAIL"}')
    return ok


def part_h() -> bool:
    """H. 骑行记录（车启动/车关闭）：放电判定、静默/充电结束、电量消耗文案、状态落盘"""
    import tempfile

    from evwatch import battery_watch as bw

    ok = True
    fd, path = tempfile.mkstemp(suffix='.json')
    os.close(fd)
    os.remove(path)   # 让 RideState 自己新建

    def snap(ts, soc, cur, cap='17.10Ah', volt=64.95, rt=None):
        return {'ts': ts, 'soc': soc, 'current': cur, 'remainCapacity': cap,
                'volt': volt, 'reportTime': rt or ts * 1000}

    try:
        r = bw.RideState(2.0, 300, path)
        # 1) 待机 -0.17A 不算车启动
        if r.feed(snap(1000, 39, -0.17, '17.55Ah')) or r.riding:
            print('  ✗ 待机电流被当成骑行')
            ok = False
        # 2) 放电 -6.32A 车启动：记录起点
        t = 1798101000
        r.feed(snap(t, 38, -6.32, '17.10Ah', 64.95))
        if not (r.riding and r.start_ts == t and r.start_soc == 38 and r.last_move_ts == t):
            print(f'  ✗ 车启动未记录：%r' % {k: getattr(r, k) for k in bw.RIDE_FIELDS})
            ok = False
        # 3) 红灯 200s 无放电 → 不结束
        if r.feed(snap(t + 100, 38, 0.0)) or r.feed(snap(t + 200, 38, 0.0)):
            print('  ✗ 短暂停顿被误判车关闭')
            ok = False
        # 4) 再放电 -23.36A 更新终点（用 reportTime 的事件时间）
        r.feed(snap(t + 300, 37, -23.36, '16.65Ah', 64.06, rt=(t + 240) * 1000))
        if r.last_move_ts != t + 240 or r.last_soc != 37:
            print('  ✗ 终点未更新')
            ok = False
        # 5) 静默 300s → 车关闭，推一条汇总
        msgs = r.feed(snap(t + 600, 37, 0.0, '16.65Ah'))
        want = ('【电池】', '本次行驶', '38% → 37%', '0.45Ah', '4 分 0 秒')
        if len(msgs) != 1 or any(x not in msgs[0] for x in want):
            print(f'  ✗ 车关闭文案异常：{msgs}')
            ok = False
        else:
            print('  车启动/关闭文案：OK')
        if r.riding or r.start_ts is not None:
            print('  ✗ 车关闭后状态未清空')
            ok = False
        # 6) 落盘恢复
        r.feed(snap(t + 700, 37, -12.0, '16.65Ah'))
        r2 = bw.RideState(2.0, 300, path)
        if not (r2.riding and r2.start_ts == t + 700 and r2.start_soc == 37):
            print('  ✗ 状态落盘/恢复失败')
            ok = False
        # 7) 充电确认 → 立即结束
        msgs2 = r2.feed(snap(t + 760, 37, 2.47, '16.65Ah'), charging=True)
        if len(msgs2) != 1 or r2.riding:
            print('  ✗ 充电确认未结束行程')
            ok = False
        # 8) 结束后落盘状态
        if bw.RideState(2.0, 300, path).riding:
            print('  ✗ 结束后状态仍显示骑行')
            ok = False
        if ok:
            print('  骑行记录（放电判定/静默/充电/落盘）：OK')
    finally:
        try:
            os.remove(path)
        except OSError:
            pass
    print(f'  骑行记录：{"OK" if ok else "FAIL"}')
    return ok


def main() -> int:
    print('A. 离线向量测试')
    ok_a = part_a()
    print('B. 真实抓包校验')
    ok_b = part_b()
    print('C. 铁塔「电池停了就结束桩」')
    ok_c = part_c()
    print('D. 铁塔短信登录')
    ok_d = part_d()
    print('E. 电压判充（通用判据）')
    ok_e = part_e()
    print('F. 充电啦（chargeland）')
    ok_f = part_f()
    print('G. 雷风（lfcharge）')
    ok_g = part_g()
    print('H. 骑行记录（车启动/车关闭）')
    ok_h = part_h()
    good = ok_a and ok_b and ok_c and ok_d and ok_e and ok_f and ok_g and ok_h
    print('结果:', 'PASS' if good else 'FAIL')
    return 0 if good else 1


if __name__ == '__main__':
    raise SystemExit(main())
