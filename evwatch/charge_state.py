"""
charge_state.py — 只凭电压序列判断「在充 / 到顶 / 充满」，不假设电池规格

为什么要写成这样
----------------
每个人的电池电压都不一样，任何写死的伏特数都只对一种车成立：

    48V 铅酸 = 24 个 2V 单体，峰值约 58.6V
    60V 铅酸 = 30 个单体，峰值约 73.2V
    72V 铅酸 = 36 个单体，峰值约 88.6V
    60V 铁锂 = 16 串，峰值约 58.4V
    72V 三元 = 20 串，峰值 84.0V
    72V 铁锂 = 23 串，峰值 84.0V   ← 和上一个撞车

所以本模块的判定逻辑里 **没有任何一个常量是伏特**。判定只用无量纲量，
它们与串数、与标的电压完全无关（1~200V 只是读数合理性边界，不参与判定）：

    drop = (会话峰值 - V) / 会话峰值      —— 从自己峰值的相对回落
    k    = V / 历史峰值                   —— 走到了峰值的多少
    rise = 窗口内抬升量 / 读数步长         —— 还在不在往上爬

    drop 的来源（每单体，是化学常数）：
        铅酸  吸收 2.44V → 浮充 2.27V   ⇒ 7.0%
        铁锂  3.65V → 静置 3.40V        ⇒ 6.8%
        三元  4.20V → 静置 4.16V        ⇒ 1.2%

副产品：温度漂移不用单独补偿了。历史峰值取「最近 N 次会话的最大值」，
夏天标定的 88V 冬天会被新峰值自然替换，不会永远够不着。

判断规则（全部无量纲）
----------------------
上升   窗口内抬升 ≥ 2 个读数步长（模拟量由 0.2% 兜底）  → 充电中
A 回落 drop ≥ 化学阈值（铅酸 5.6%、铁锂 5.4%、三元 1.0%）
                                     → 充满。看的是「相对自己的峰值掉了多少」，
                                       所以不需要历史数据，第一个循环就能用。
B 持平 贴在峰值附近不动 ≥25 分钟      → 充满。只有三元锂走这条 —— 它充满后
                                       几乎不回落，A 规则会拖很久。

未声明化学体系时只走 A（阈值 5%），能覆盖铅酸和铁锂；三元锂会停在「已到顶」，
并在 infer_chem() 里给出 nmc 的建议。这是故意的：A 和 B 在电压上无法区分
「铅酸的恒压吸收段」和「锂电的充满平台」，猜错会让铅酸少充 5~10%。
想要零配置也能判三元锂，把 Cfg.allow_hold_unknown 打开（会引入这个风险）。

已知的边界
----------
1. 铅酸恒压吸收段和锂电充满平台在电压上长得一样，这是物理上的不可分。
   所以 B 规则排除 lead_acid，未声明体系时默认也不走 B。
2. 接口只给整数伏特（分辨率 1V）时，十几分钟的窗口里根本分辨不出爬升。
   判据因此改成「窗口内抬升 ≥ 2 个步长」，代价是「已到顶」会判晚一些，
   好处是台阶噪声凑不出这个幅度，状态不会来回翻 —— 自检里 21 组
   「整数电压 × 1/2/5 分钟采样」都要求状态序列保持稳定。
3. 三元锂 20~80% 那段电压几乎是平的，所以本模块不给 SoC，只给充电阶段。
"""
from __future__ import annotations

import hashlib
import json
import os
import re
import sys
from dataclasses import dataclass, field
from typing import Optional

sys.path.insert(0, os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
from evwatch import paths  # noqa: E402

# ── 状态 ────────────────────────────────────────────────────────────────
IDLE = 'idle'          # 没在充（停放 / 骑行后）
CHARGING = 'charging'  # 电压在涨
AT_PEAK = 'at_peak'    # 到顶了，但还不能断言充满
FULL = 'full'          # 充满（含充满后的涓流/浮充）
UNKNOWN = 'unknown'    # 样本不够，或读数异常

STATE_LABEL = {
    IDLE: '未充电',
    CHARGING: '充电中',
    AT_PEAK: '已到顶',
    FULL: '已充满',
    UNKNOWN: '不确定',
}


# ── 化学体系：全部是「每单体」，乘串数才得到整包 ──────────────────────
@dataclass(frozen=True)
class Chem:
    key: str
    label: str
    cv: float          # 恒压/吸收段单体电压
    rest_full: float   # 满电静置单体电压
    full_drop: float   # 峰值 → 稳定台的相对回落（= 1 - float/cv）

    @property
    def rest_drop(self) -> float:
        return 1.0 - self.rest_full / self.cv


CHEMS = {
    'lead_acid': Chem('lead_acid', '铅酸', cv=2.44, rest_full=2.13, full_drop=0.070),
    'nmc': Chem('nmc', '三元锂', cv=4.20, rest_full=4.16, full_drop=0.012),
    'lfp': Chem('lfp', '磷酸铁锂', cv=3.65, rest_full=3.40, full_drop=0.068),
}

CHEM_ALIAS = {
    'lead': 'lead_acid', 'leadacid': 'lead_acid', 'lead_acid': 'lead_acid',
    'pb': 'lead_acid', '铅酸': 'lead_acid',
    '三元': 'nmc', '三元锂': 'nmc', 'ncm': 'nmc', 'nmc': 'nmc',
    '铁锂': 'lfp', '磷酸铁锂': 'lfp', 'lifepo4': 'lfp', 'lfp': 'lfp',
    '': 'unknown', 'unknown': 'unknown', 'auto': 'unknown',
}


def norm_chem(s: str) -> str:
    return CHEM_ALIAS.get((s or '').strip().lower(), 'unknown')


# ── 可调参数：全部无量纲，改这些不会让本模块只适配某种电池 ─────────────
@dataclass
class Cfg:
    slope_window_min: float = 15.0   # 短窗口：模拟量数据靠它快速响应
    rise_window_min: float = 45.0    # 长窗口：整数伏特数据靠它才看得出在涨
    slope_min_span: float = 5.0      # 窗口至少要跨这么久才算得出斜率
    slope_min_samples: int = 4

    rising: float = 1.5e-4           # 1/min，约 0.9%/h。仅用于展示相对斜率
    flat_confirm_min: float = 8.0    # 离开「充电中」前，要连续多久没涨
    hold_minutes: float = 25.0       # 已知锂电持平多久认 B 规则
    allow_hold_unknown: bool = False  # 未声明体系时是否也允许用 B 规则（默认关，见 docstring）
    hold_minutes_unknown: float = 90.0   # 上面打开后用的时长，要比铅酸吸收段长
    full_drop_unknown: float = 0.050  # 未知化学体系时 A 规则的回落阈值
    drop_tol: float = 0.80            # 已知体系：实际阈值 = full_drop × 这个
    full_hold_max_h: float = 6.0      # 「已充满」的有效期，过了降级为静置
    session_gap_min: float = 30.0     # 中间断了这么久，算上一次充电已结束
    at_peak_k: float = 0.985          # k 高于此值才算「在顶部附近」
    keep_peaks: int = 30              # 记住最近多少次会话峰值


# ── 电池档案：每块电池（或每台车）一份，自标定 ────────────────────────
@dataclass
class PackProfile:
    pack_id: str
    chemistry: str = 'unknown'       # lead_acid / nmc / lfp / unknown
    cells: int = 0                   # 串数；0 = 未知（只用于显示，不参与判定）
    peaks: list = field(default_factory=list)   # 已结束会话的峰值，新→旧无所谓
    cur_peak: float = 0.0            # 当前会话峰值
    suggest: str = ''                # 自动推断出的化学体系（只建议，不生效）
    suggest_conf: str = ''
    samples: int = 0

    @property
    def chem(self) -> Optional[Chem]:
        return CHEMS.get(self.chemistry)

    @property
    def v_peak_hist(self) -> float:
        cand = [p for p in self.peaks if p > 0]
        if self.cur_peak > 0:
            cand.append(self.cur_peak)
        return max(cand) if cand else 0.0

    def nominal(self) -> Optional[float]:
        """标称电压 = 串数 × 单体标称，仅用于显示/日志。"""
        if not self.cells or not self.chem:
            return None
        per = {'lead_acid': 2.0, 'nmc': 3.7, 'lfp': 3.2}[self.chemistry]
        return self.cells * per

    def to_dict(self) -> dict:
        return {
            'pack_id': self.pack_id, 'chemistry': self.chemistry, 'cells': self.cells,
            'peaks': [round(p, 3) for p in self.peaks[-30:]],
            'cur_peak': round(self.cur_peak, 3),
            'suggest': self.suggest, 'suggest_conf': self.suggest_conf,
            'samples': self.samples,
        }

    @classmethod
    def from_dict(cls, d: dict) -> 'PackProfile':
        return cls(
            pack_id=d.get('pack_id', ''),
            chemistry=norm_chem(d.get('chemistry', 'unknown')),
            cells=int(d.get('cells') or 0),
            peaks=[float(x) for x in d.get('peaks', [])],
            cur_peak=float(d.get('cur_peak') or 0.0),
            suggest=d.get('suggest', ''), suggest_conf=d.get('suggest_conf', ''),
            samples=int(d.get('samples') or 0),
        )


def _safe(name: str) -> str:
    """文件名消毒。中文会被替换成下划线，所以再拼一段哈希防撞
    —— 否则「台铃 车1」和「小牛 车1」会落到同一个档案文件上。"""
    raw = name or 'pack'
    base = re.sub(r'[^0-9A-Za-z_.-]', '_', raw)[:60]
    return f'{base}-{hashlib.sha1(raw.encode("utf-8")).hexdigest()[:8]}'


def profile_path(pack_id: str) -> str:
    return paths.data(f'charge_{_safe(pack_id)}.json')


def load_profile(pack_id: str) -> PackProfile:
    p = profile_path(pack_id)
    if os.path.exists(p):
        try:
            with open(p, encoding='utf-8') as f:
                return PackProfile.from_dict(json.load(f))
        except (OSError, ValueError):
            pass
    return PackProfile(pack_id=pack_id)


def save_profile(prof: PackProfile) -> str:
    paths.ensure_dirs()
    p = profile_path(prof.pack_id)
    tmp = p + '.tmp'
    with open(tmp, 'w', encoding='utf-8') as f:
        json.dump(prof.to_dict(), f, ensure_ascii=False, indent=1)
    os.replace(tmp, p)
    return p


# ── 读数 ────────────────────────────────────────────────────────────────
@dataclass
class Reading:
    ts: float
    volt: float
    state: str
    confidence: str          # high / low / none
    reason: str
    rel_slope: Optional[float] = None    # 1/min
    k: Optional[float] = None            # V / 历史峰值
    drop: float = 0.0                    # 相对会话峰值回落
    session_peak: float = 0.0
    v_peak_hist: float = 0.0
    flat_min: float = 0.0

    @property
    def label(self) -> str:
        return STATE_LABEL.get(self.state, self.state)

    def text(self) -> str:
        bits = [f'{self.volt:g}V', self.label]
        if self.k is not None:
            bits.append(f'峰值{self.v_peak_hist:g}V 的{self.k * 100:.1f}%')
        if self.drop >= 0.002:
            bits.append(f'已回落{self.drop * 100:.1f}%')
        if self.rel_slope is not None:
            bits.append(f'斜率{self.rel_slope * 1e4:+.1f}e-4/min')
        bits.append(f'[{self.confidence}] {self.reason}')
        return '  '.join(bits)


# ── 工具函数 ────────────────────────────────────────────────────────────
def _median(xs: list) -> float:
    s = sorted(xs)
    n = len(s)
    if not n:
        return 0.0
    return s[n // 2] if n % 2 else 0.5 * (s[n // 2 - 1] + s[n // 2])


def _theil_sen(pts: list) -> float:
    """中位数斜率：对个别跳变点免疫，比最小二乘适合 API 数据。"""
    slopes = []
    n = len(pts)
    for i in range(n):
        ti, vi = pts[i]
        for j in range(i + 1, n):
            dt = pts[j][0] - ti
            if dt > 0:
                slopes.append((pts[j][1] - vi) / dt)
    return _median(slopes) if slopes else 0.0


# ── 主体 ────────────────────────────────────────────────────────────────
class ChargeTracker:
    """逐个喂样本的充电状态跟踪器。无网络、无副作用，纯逻辑。

        prof = load_profile('tailg-001')
        prof.chemistry, prof.cells = 'lead_acid', 36
        tr = ChargeTracker(prof)
        for ts, v in samples:
            r = tr.update(ts, v)
            print(r.text())
        save_profile(prof)
    """

    def __init__(self, profile: PackProfile, cfg: Optional[Cfg] = None):
        self.p = profile
        self.cfg = cfg or Cfg()
        self._raw: list = []             # [(ts_s, volt)]，只保留最近 2 小时
        self.session_peak = 0.0
        self.saw_rise = False
        self.in_session = False
        self.flat_run = 0
        self.flat_since: Optional[float] = None
        self.no_rise_since: Optional[float] = None
        self.topped_at: Optional[float] = None
        self.was_charging = False
        self.full = False
        self.full_conf = 'none'
        self.last_rise_ts: Optional[float] = None
        self.last_ts: Optional[float] = None
        self.last_v: Optional[float] = None
        self._q = 0.0
        self._t0 = None
        self._q = 0.0

    # ---- 输入校验 ----
    def _sane(self, v: float) -> bool:
        if not isinstance(v, (int, float)) or v != v:   # NaN
            return False
        if not (1.0 <= v <= 200.0):
            return False
        if self.last_v and abs(v - self.last_v) / self.last_v > 0.30:
            return False
        if len(self._raw) >= 5:
            med = _median([x[1] for x in self._raw[-5:]])
            if abs(v - med) / med > 0.25:
                return False
        return True

    def _slope(self, now_s: float) -> Optional[float]:
        lo = now_s - self.cfg.slope_window_min * 60
        pts = [(t, v) for t, v in self._raw if t >= lo]
        if len(pts) < self.cfg.slope_min_samples:
            return None
        if pts[-1][0] - pts[0][0] < self.cfg.slope_min_span * 60:
            return None
        v_ref = self.session_peak or self.p.v_peak_hist or pts[-1][1]
        if v_ref <= 0:
            return None
        return _theil_sen([(t / 60.0, v) for t, v in pts]) / v_ref

    def _quantum(self) -> float:
        """估计读数分辨率。整数伏特的接口会得到 1.0，模拟量得到 0.01 量级。

        必须记住历史：平台期电压可能一整个小时都不动，这时窗口里没有任何差值，
        若就此把步长当成 0，need 会退化到 0.2% 那一档，单个 1V 台阶就能骗过判据。
        """
        vals = [v for _, v in self._raw[-40:]]
        diffs = [abs(b - a) for a, b in zip(vals, vals[1:]) if abs(b - a) > 1e-6]
        if diffs:
            self._q = min(min(diffs), 1.0)
        return self._q

    def _rising(self, now_s: float) -> bool:
        """是否在涨 —— 用「窗口内抬升量」判断，不用瞬时斜率。

        这是整模块最关键的一处工程妥协：接口只给整数伏特时（分辨率 1V），
        15 分钟里电压会在两个整数之间来回跳，瞬时斜率会在 0 和 +0.07V/min
        之间闪，判据就会疯狂抖动。改成「窗口两端的差 ≥ 2 个量化步长」后，
        台阶噪声不可能凑出这个幅度，而真实的爬升一定凑得出。
        """
        if len(self._raw) < 3:
            return False
        v_now = self._raw[-1][1]
        # 至少两个量化步长，否则台阶噪声能凑出来；模拟量数据则由 0.2% 兜底
        need = max(2.0 * self._quantum(), 0.002 * v_now)
        # 已经报过「到顶」之后，必须先创出新高才能再说「充电中」。
        # 否则整数电压下，长窗口的滞后会让状态在到顶与充电中之间来回翻。
        if self.topped_at is not None and v_now < self.topped_at + need:
            return False
        for win in (self.cfg.slope_window_min, self.cfg.rise_window_min):
            pts = [v for t, v in self._raw if t >= now_s - win * 60]
            if len(pts) < 6:
                continue
            if _median(pts[-3:]) - _median(pts[:3]) >= need:
                return True
        return False

    # ---- 主入口 ----
    def update(self, ts: float, volt: float) -> Reading:
        c = self.cfg
        if self._t0 is None:
            self._t0 = ts
        gap = (ts - self.last_ts) if self.last_ts is not None else 0.0
        self.last_ts = ts

        if not self._sane(volt):
            return Reading(ts, self.last_v or 0.0, UNKNOWN, 'none', '读数越界或跳变，已丢弃',
                           drop=self._drop(self.last_v))

        # 断了很久再拿到数据（车骑走、设备休眠）：上一次充电已经结束，
        # 必须归档峰值并清掉「已充满/已到顶」这些会话内的临时状态。
        if gap > c.session_gap_min * 60:
            self._end_session()
            self._raw.clear()

        self.last_v = float(volt)
        self.p.samples += 1
        self._raw.append((ts, float(volt)))
        # 只留最近 2 小时的原始点
        cut = ts - 7200
        while self._raw and self._raw[0][0] < cut:
            self._raw.pop(0)

        rel_slope = self._slope(ts)

        # 会话峰值（每次新充电压进来就抬高）
        if self.session_peak <= 0 or volt > self.session_peak:
            self.session_peak = float(volt)
        if self.in_session:
            self.p.cur_peak = max(self.p.cur_peak, float(volt))

        drop = self._drop(volt)
        vph = self.p.v_peak_hist
        k = (volt / vph) if vph > 0 else None

        if len(self._raw) < 3 or self._raw[-1][0] - self._raw[0][0] < c.slope_min_span * 60:
            return Reading(ts, float(volt), UNKNOWN, 'none', '样本不足，等待更多点',
                           k=k, drop=drop, session_peak=self.session_peak, v_peak_hist=vph)

        rising = self._rising(ts)
        if rising:
            self.was_charging = True
            self.no_rise_since = None
        else:
            if self.no_rise_since is None:
                self.no_rise_since = ts
            # 确认窗口内还维持「充电中」：量化台阶会让单次读数反复抖动，
            # 一次抖动不该翻转状态。已明显回落（drop>0.5%）时不保留。
            if (self.was_charging and drop <= 0.005
                    and (ts - self.no_rise_since) / 60 < c.flat_confirm_min):
                rising = True
            else:
                self.was_charging = False

        # ---- 上升 ----
        if rising:
            if not self.in_session:
                self._begin_session(volt)
            self.full = False           # 又在涨了，之前的「满」不成立
            self.saw_rise = True
            self.last_rise_ts = ts
            self.flat_run = 0
            self.flat_since = None
            return Reading(ts, float(volt), CHARGING, 'high', '电压在涨',
                           rel_slope, k, drop, self.session_peak, vph, 0.0)

        # ---- 不涨了：先判断是不是已经充满 ----
        self.flat_run += 1
        if self.flat_since is None:
            self.flat_since = ts
        flat_min = (ts - self.flat_since) / 60.0
        idle_at = (self.p.chem.rest_drop + 0.03) if self.p.chem else 0.18

        # 已判满就锁存，否则会出现 FULL → AT_PEAK → FULL 的来回跳。
        # 退出只有两条路：明显掉电（回落超过化学静置水平），或满了很久（有效期）。
        if self.full:
            age_h = (ts - self.last_rise_ts) / 3600.0 if self.last_rise_ts else 0.0
            if drop >= idle_at:
                self.full = False
                self._end_session()
            elif age_h > c.full_hold_max_h:
                return Reading(ts, float(volt), IDLE, 'high',
                               f'满电静置 {age_h:.0f} 小时，不再判为在充',
                               rel_slope, k, drop, self.session_peak, vph, flat_min)
            else:
                return Reading(ts, float(volt), FULL, self.full_conf,
                               f'已判满，当前回落 {drop * 100:.1f}%、顶部持平 {flat_min:.0f} 分钟',
                               rel_slope, k, drop, self.session_peak, vph, flat_min)

        thr = self._full_drop_thr()
        r: Optional[Reading] = None

        # A 回落法：最硬。只看自己峰值的相对回落，不需要历史、不需要知道串数。
        if self.saw_rise and drop >= thr:
            conf = 'high' if self.p.chem else 'low'
            r = Reading(ts, float(volt), FULL, conf,
                        f'自峰值回落 {drop * 100:.1f}%，阈值 {thr * 100:.1f}%',
                        rel_slope, k, drop, self.session_peak, vph, flat_min)

        # B 持平法：只有三元锂需要 —— 它充满后几乎不回落，A 规则会等很久。
        # 铅酸必须排除（吸收段长得一样，早判满会少充 5~10%）；
        # 铁锂有 7% 的明显回落，走 A 更准，不必用 B 抢跑。
        if r is None and self.saw_rise:
            if self.p.chemistry == 'nmc':
                hold: Optional[float] = c.hold_minutes
            elif self.p.chemistry == 'unknown' and c.allow_hold_unknown:
                hold = c.hold_minutes_unknown
            else:
                hold = None
            if (hold is not None and drop <= 0.02
                    and flat_min >= hold and (k is None or k >= c.at_peak_k)):
                conf = 'high' if self.p.chem else 'low'
                r = Reading(ts, float(volt), FULL, conf,
                            f'顶部持平 {flat_min:.0f} 分钟（阈值 {hold:.0f}）',
                            rel_slope, k, drop, self.session_peak, vph, flat_min)

        if r is not None:
            self.full, self.full_conf = True, r.confidence
            return r

        # ---- 到顶但还不敢判满 ----
        if self.saw_rise and (k is None or k >= c.at_peak_k) and flat_min >= 2:
            hint = ('已到顶，等回落' if self.p.chem
                    else '已到顶；若为锂电，声明体系后可直接判满')
            self.topped_at = self.session_peak
            return Reading(ts, float(volt), AT_PEAK, 'high',
                           f'{hint}（持平 {flat_min:.0f} 分钟）',
                           rel_slope, k, drop, self.session_peak, vph, flat_min)

        # ---- 没在充 ----
        if not self.saw_rise:
            if ts - self._raw[0][0] < c.rise_window_min * 60:
                return Reading(ts, float(volt), UNKNOWN, 'none', '观察中，暂未出现上升',
                               rel_slope, k, drop, self.session_peak, vph, flat_min)
            return Reading(ts, float(volt), IDLE, 'high', '没有上升迹象',
                           rel_slope, k, drop, self.session_peak, vph, flat_min)
        if drop >= idle_at:
            self._end_session()
            return Reading(ts, float(volt), IDLE, 'high', f'已低于满电静置水平（回落 {drop * 100:.1f}%）',
                           rel_slope, k, drop, self.session_peak, vph, flat_min)

        self.topped_at = self.session_peak
        return Reading(ts, float(volt), AT_PEAK, 'low', '停止上升但幅度不足以判定充满',
                       rel_slope, k, drop, self.session_peak, vph, flat_min)

    # ---- 内部 ----

    def _drop(self, v: Optional[float]) -> float:
        if not v or self.session_peak <= 0:
            return 0.0
        return max(0.0, (self.session_peak - v) / self.session_peak)

    def _full_drop_thr(self) -> float:
        if self.p.chem:
            return max(self.p.chem.full_drop * self.cfg.drop_tol, 0.008)
        return self.cfg.full_drop_unknown

    def _begin_session(self, v: float) -> None:
        if self.p.cur_peak > 0:
            self.p.peaks.append(round(self.p.cur_peak, 2))
            self.p.peaks = self.p.peaks[-self.cfg.keep_peaks:]
        self.p.cur_peak = float(v)
        self.session_peak = float(v)
        self.in_session = True
        self.saw_rise = False
        self.full = False
        self.full_conf = 'none'
        self.flat_since = None
        self.no_rise_since = None
        self.topped_at = None
        self.was_charging = False
        self.flat_run = 0

    def _end_session(self) -> None:
        """会话结束：峰值归档，下次重新开始爬升时就是新一次充电。"""
        if self.in_session and self.p.cur_peak > 0:
            self.p.peaks.append(round(self.p.cur_peak, 2))
            self.p.peaks = self.p.peaks[-self.cfg.keep_peaks:]
        self.p.cur_peak = 0.0       # 已归档，别在下次开始时重复入列
        self.in_session = False
        self.full = False
        self.full_conf = 'none'
        self.saw_rise = False
        self.flat_since = None
        self.no_rise_since = None
        self.topped_at = None
        self.was_charging = False
        self.flat_run = 0

    # ---- 化学体系推断（只给建议，不擅自生效）----
    def infer_chem(self) -> tuple:
        """用本次会话的回落幅度给一个建议，返回 (chemistry, confidence)。

        铅酸/铁锂在比值上撞车（7% vs 6.8%），靠静置电压才能分开，
        所以只能给到 lfp 或 lead_acid 的「二选一」，且标 low。
        """
        d = self._drop(self.last_v)
        if not self.saw_rise:
            return ('', '')
        if d >= 0.050:
            return ('lead_acid|lfp', 'low')     # 都可能是，靠静置电压再分
        if 0.008 <= d <= 0.030:
            return ('nmc', 'medium')
        if d >= 0.030:
            return ('', 'low')
        return ('', '')


# ── 由实测峰值反推串数 / 体系 ─────────────────────────────────────────
NOMINAL_PER_CELL = {'lead_acid': 2.0, 'nmc': 3.7, 'lfp': 3.2}


def guess_spec(v_peak: float, chemistry: str = '', nominal_hint: float = 0.0,
               max_err: float = 0.03) -> list:
    """用观察到的峰值反推「体系 + 串数」的候选，按贴合度排序。

    为什么非做不可：厂商标称经常不准。本机实测一台标着「48V48AH」的锂电，
    实际读到 65.3V —— 48V 级的 13 串满充才 54.6V，物理上不可能。
    峰值除以每单体恒压点就是串数，哪个体系能对上用哪个。

    铅酸的串数强制取 6 的倍数（12V 一块，6 个 2V 单体），
    否则 27 串这种不存在的配置会误入候选。
    """
    out = []
    if not v_peak or v_peak <= 0:
        return out
    keys = [chemistry] if chemistry in CHEMS else list(CHEMS)
    for k in keys:
        c = CHEMS[k]
        if k == 'lead_acid':
            cells = max(6, int(round(v_peak / c.cv / 6)) * 6)
        else:
            cells = max(1, int(round(v_peak / c.cv)))
        err = abs(cells * c.cv - v_peak) / v_peak
        if err > max_err:
            continue
        nom = cells * NOMINAL_PER_CELL[k]
        out.append({
            'chem': k, 'label': c.label, 'cells': cells,
            'peak_at_full': round(cells * c.cv, 2),
            'err': round(err, 4), 'nominal': round(nom, 1),
            'nominal_off': bool(nominal_hint and abs(nom / nominal_hint - 1) > 0.20),
        })
    out.sort(key=lambda x: x['err'])
    return out


# ── 由用户已知的量推串数（脚本侧校准）────────────────────────────────
def derive_cells(chemistry: str, nominal_v: float = 0.0, full_v: float = 0.0,
                 cells: int = 0) -> dict:
    """用「标称电压 / 充电器输出电压 / 直接给串数」中任意一个推串数。

    为什么需要：车厂 app 里可能根本没有你的电池型号，用户只能在 app 里
    随便选一个（比如把 64V 的包选成 48V 好让电量一直显示 100%）。
    那种情况下 app 返回的标称、容量、电量百分比全是假的，只能靠用户在
    脚本侧声明真实规格。

    优先级：串数 > 充电器满充电压 > 标称电压。返回带 warnings 的 dict。
    """
    chem = norm_chem(chemistry)
    if chem not in CHEMS:
        return {'ok': False, 'error': f'未知体系 {chemistry!r}，可选 {"/".join(CHEMS)}'}
    c = CHEMS[chem]
    per_nom = NOMINAL_PER_CELL[chem]
    warn = []

    if cells:
        n = int(cells)
    elif full_v:
        n = int(round(full_v / c.cv))
    elif nominal_v:
        n = int(round(nominal_v / per_nom))
    else:
        return {'ok': False, 'error': '至少给一个：cells / full_v / nominal_v'}

    if chem == 'lead_acid':
        n = max(6, int(round(n / 6)) * 6)      # 12V 一块，6 个单体
        if full_v and abs(n * c.cv - full_v) / full_v > 0.05:
            warn.append(f'{n} 串的满充点 {n * c.cv:.1f}V 与你给的 {full_v}V 差得较多')
    if n < 1:
        return {'ok': False, 'error': f'推出来的串数是 {n}，不合理'}

    nom = n * per_nom
    cv = n * c.cv
    if nominal_v and abs(nom - nominal_v) / nominal_v > 0.10:
        warn.append(f'{n} 串的标称是 {nom:.1f}V，与 {nominal_v}V 差 '
                    f'{abs(nom - nominal_v) / nominal_v * 100:.0f}%')
    return {'ok': True, 'chem': chem, 'label': c.label, 'cells': n,
            'nominal': round(nom, 2), 'cv': round(cv, 2),
            'drop_at_full': round(c.full_drop, 4), 'warnings': warn}


# ── CLI：拿一段 CSV 回放，或者跑自带的示意曲线 ───────────────────────

def _demo_curve(chem: str, cells: int, minutes: int = 420, step: int = 1):
    """造一条示意曲线：爬升 → 到顶 → 持平 → 回落。仅用于自检/演示。"""
    c = CHEMS[chem]
    peak = c.cv * cells
    start = peak * 0.86
    out = []
    t1, t2, t3, t4 = 100, 60, 40, 140
    for m in range(0, minutes, step):
        if m < t1:
            v = start + (peak * 0.962 - start) * (m / t1)
        elif m < t1 + t2:
            x = (m - t1) / t2
            v = peak * 0.962 + peak * 0.038 * (1 - (1 - x) ** 2)
        elif m < t1 + t2 + t3:
            v = peak
        elif m < t1 + t2 + t3 + t4:
            x = (m - t1 - t2 - t3) / t4
            v = peak - peak * c.full_drop * x
        else:
            v = peak * (1 - c.full_drop)
        out.append((m * 60.0, round(v, 2)))
    return out


def main(argv: list) -> int:
    import argparse
    ap = argparse.ArgumentParser(description='只凭电压判断充电状态')
    ap.add_argument('--chem', default='unknown', help='lead_acid / nmc / lfp / unknown')
    ap.add_argument('--cells', type=int, default=0, help='串数（只用于显示）')
    ap.add_argument('--pack', default='demo')
    ap.add_argument('--csv', help='回放 CSV（ts,volt 两列）')
    ap.add_argument('--demo', help='跑示意曲线：lead_acid/24 这种写法')
    a = ap.parse_args(argv)

    prof = PackProfile(pack_id=a.pack, chemistry=norm_chem(a.chem), cells=a.cells)
    tr = ChargeTracker(prof)

    if a.demo:
        chem, cells = a.demo.split('/')
        series = _demo_curve(norm_chem(chem) or 'lead_acid', int(cells))
    elif a.csv:
        series = []
        with open(a.csv, encoding='utf-8') as f:
            for line in f:
                parts = line.strip().split(',')
                if len(parts) >= 2:
                    try:
                        series.append((float(parts[0]), float(parts[1])))
                    except ValueError:
                        continue
    else:
        ap.error('需要 --demo 或 --csv')

    print(f'电池 {a.pack}  体系={a.chem}  串数={a.cells or "未知"}')
    last = ''
    for ts, v in series:
        r = tr.update(ts, v)
        if r.state != last:
            print(f'  t={ts / 60:6.0f}min  {r.text()}')
            last = r.state
    sug, conf = tr.infer_chem()
    print(f'  建议体系：{sug or "—"}（{conf or "—"}）')
    return 0


if __name__ == '__main__':
    raise SystemExit(main(sys.argv[1:]))
