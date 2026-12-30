// charge_state.go is a Go port of evwatch/charge_state.py: classify charging
// state from the voltage series alone (no pack-specific voltage constants).
package core

import (
	"math"
	"sort"
)

const (
	StateIdle     = "idle"
	StateCharging = "charging"
	StateAtPeak   = "at_peak"
	StateFull     = "full"
	StateUnknown  = "unknown"
)

var StateLabel = map[string]string{StateIdle: "未充电", StateCharging: "充电中", StateAtPeak: "已到顶", StateFull: "已充满", StateUnknown: "不确定"}

type Chem struct {
	Key, Label             string
	CV, RestFull, FullDrop float64
}

var Chems = map[string]Chem{
	"lead_acid": {"lead_acid", "铅酸", 2.44, 2.13, 0.070},
	"nmc":       {"nmc", "三元锂", 4.20, 4.16, 0.012},
	"lfp":       {"lfp", "磷酸铁锂", 3.65, 3.40, 0.018},
}

func NormChem(s string) string {
	switch s {
	case "lead", "leadacid", "lead_acid", "pb", "铅酸":
		return "lead_acid"
	case "三元", "三元锂", "ncm", "nmc":
		return "nmc"
	case "铁锂", "磷酸铁锂", "lifepo4", "lfp":
		return "lfp"
	}
	return "unknown"
}

type ChargeCfg struct {
	SlopeWindowMin, RiseWindowMin, SlopeMinSpan                               float64
	SlopeMinSamples                                                           int
	Rising, FlatConfirmMin, HoldMinutes                                       float64
	AllowHoldUnknown                                                          bool
	HoldMinutesUnknown, FullDropUnknown, DropTol, FullHoldMaxH, SessionGapMin float64
	AtPeakK                                                                   float64
	AtPeakMaxMin                                                              float64 // 到顶后最长停留分钟，超时 endSession 归为未充电（0=不超时）
	KeepPeaks                                                                 int
}

func DefaultChargeCfg() *ChargeCfg {
	return &ChargeCfg{SlopeWindowMin: 15, RiseWindowMin: 45, SlopeMinSpan: 5, SlopeMinSamples: 4, Rising: 1.5e-4, FlatConfirmMin: 8, HoldMinutes: 25, HoldMinutesUnknown: 90, FullDropUnknown: 0.05, DropTol: 0.8, FullHoldMaxH: 0.5, SessionGapMin: 30, AtPeakK: 0.985, AtPeakMaxMin: 30, KeepPeaks: 30}
}

type PackProfile struct {
	PackID, Chemistry    string
	Cells                int
	Peaks                []float64
	CurPeak              float64
	Suggest, SuggestConf string
	Samples              int
}

func (p *PackProfile) Chem() *Chem {
	if c, ok := Chems[p.Chemistry]; ok {
		return &c
	}
	return nil
}
func (p *PackProfile) PeakHist() float64 {
	m := p.CurPeak
	for _, v := range p.Peaks {
		if v > m {
			m = v
		}
	}
	if m < 0 {
		return 0
	}
	return m
}

type Reading struct {
	TS, Volt                              float64
	State, Confidence, Reason             string
	RelSlope, K                           float64
	HasK                                  bool
	Drop, SessionPeak, VPeakHist, FlatMin float64
}

func (r Reading) Label() string { return StateLabel[r.State] }

type ChargeTracker struct {
	P                                  *PackProfile
	Cfg                                *ChargeCfg
	raw                                [][2]float64
	sessionPeak                        float64
	sawRise                            bool
	inSession                          bool
	flatRun                            int
	flatSince, noRiseSince, toppedAt   float64
	hasFlatSince, hasNoRise, hasTopped bool
	wasCharging, full                  bool
	fullConf                           string
	lastRiseTS                         float64
	hasLastRise                        bool
	lastTS, lastV                      float64
	hasLast, hasLastV                  bool
	q                                  float64
}

func NewChargeTracker(p *PackProfile, cfg *ChargeCfg) *ChargeTracker {
	if cfg == nil {
		cfg = DefaultChargeCfg()
	}
	return &ChargeTracker{P: p, Cfg: cfg}
}

func median(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return 0.5 * (s[n/2-1] + s[n/2])
}
func theilSen(pts [][2]float64) float64 {
	var sl []float64
	for i := 0; i < len(pts); i++ {
		for j := i + 1; j < len(pts); j++ {
			dt := pts[j][0] - pts[i][0]
			if dt > 0 {
				sl = append(sl, (pts[j][1]-pts[i][1])/dt)
			}
		}
	}
	return median(sl)
}

func (t *ChargeTracker) sane(v float64) bool {
	if math.IsNaN(v) || v < 1 || v > 200 {
		return false
	}
	if t.hasLastV && t.lastV != 0 && math.Abs(v-t.lastV)/t.lastV > 0.30 {
		return false
	}
	if len(t.raw) >= 5 {
		var xs []float64
		for _, x := range t.raw[len(t.raw)-5:] {
			xs = append(xs, x[1])
		}
		m := median(xs)
		if m != 0 && math.Abs(v-m)/m > 0.25 {
			return false
		}
	}
	return true
}
func (t *ChargeTracker) slope(now float64) (float64, bool) {
	lo := now - t.Cfg.SlopeWindowMin*60
	var pts [][2]float64
	for _, x := range t.raw {
		if x[0] >= lo {
			pts = append(pts, x)
		}
	}
	if len(pts) < t.Cfg.SlopeMinSamples || pts[len(pts)-1][0]-pts[0][0] < t.Cfg.SlopeMinSpan*60 {
		return 0, false
	}
	vref := t.sessionPeak
	if vref <= 0 {
		vref = t.P.PeakHist()
	}
	if vref <= 0 {
		vref = pts[len(pts)-1][1]
	}
	if vref <= 0 {
		return 0, false
	}
	var mpts [][2]float64
	for _, x := range pts {
		mpts = append(mpts, [2]float64{x[0] / 60, x[1]})
	}
	return theilSen(mpts) / vref, true
}
func (t *ChargeTracker) quantum() float64 {
	vals := []float64{}
	for i := len(t.raw) - 40; i < len(t.raw); i++ {
		if i >= 0 {
			vals = append(vals, t.raw[i][1])
		}
	}
	minDiff := 0.0
	for i := 1; i < len(vals); i++ {
		d := math.Abs(vals[i] - vals[i-1])
		if d > 1e-6 && (minDiff == 0 || d < minDiff) {
			minDiff = d
		}
	}
	if minDiff > 0 {
		if minDiff > 1 {
			minDiff = 1
		}
		t.q = minDiff
	}
	return t.q
}
func (t *ChargeTracker) rising(now float64, rel float64, hasRel bool) bool {
	if len(t.raw) < 3 {
		return false
	}
	vnow := t.raw[len(t.raw)-1][1]
	// 3×量化步长（不是2×）：实测 0.1V 量化的台铃数据会 45 分钟里从 66.8 漂到 66.9（median 差 0.2=2步），
	// 会被 2× 判成「充电中」；3× 仍能认出真正的爬升（19:47 差1.2、21:16 差0.3 均过）。
	need := math.Max(3*t.quantum(), 0.002*vnow)
	if t.hasTopped && vnow < t.toppedAt+need {
		return false
	}
	// 防静置回升误判：骑行负载拉低电压后停车静置，开路电压会自然回弹，但通常不会超过跌落前的基线。
	// 若 2 小时窗口内最低点之前存在 ≥3 点的较高基线（回落幅度 ≥ need），且当前尚未反超该基线 + need，则视为回弹而非充电。
	if !t.sawRise && len(t.raw) >= 6 {
		minIdx := 0
		for i := 1; i < len(t.raw); i++ {
			if t.raw[i][1] < t.raw[minIdx][1] {
				minIdx = i
			}
		}
		if minIdx >= 3 {
			prePeak := 0.0
			for i := 0; i+3 <= minIdx; i++ {
				m := median([]float64{t.raw[i][1], t.raw[i+1][1], t.raw[i+2][1]})
				if m > prePeak {
					prePeak = m
				}
			}
			if prePeak-t.raw[minIdx][1] >= need && vnow < prePeak+need {
				return false
			}
		}
	}
	for _, w := range []float64{t.Cfg.SlopeWindowMin, t.Cfg.RiseWindowMin} {
		var pts []float64
		for _, x := range t.raw {
			if x[0] >= now-w*60 {
				pts = append(pts, x[1])
			}
		}
		if len(pts) < 6 {
			continue
		}
		if median(pts[len(pts)-3:])-median(pts[:3]) >= need {
			// 再加一道相对斜率门槛：0.1V 量化噪声常能凑出 2~3 个步长的窗口差（例 11:19 的 66.7→66.8），
			// 但 15 分钟 theil-sen 斜率只有 0.00012/min，低于 Cfg.Rising=0.00015 → 不是充电。
			if hasRel && rel < t.Cfg.Rising && !t.sawRise {
				continue
			}
			return true
		}
	}
	return false
}
func (t *ChargeTracker) drop(v float64) float64 {
	if v == 0 || t.sessionPeak <= 0 {
		return 0
	}
	d := (t.sessionPeak - v) / t.sessionPeak
	if d < 0 {
		return 0
	}
	return d
}
func (t *ChargeTracker) fullDropThr() float64 {
	if c := t.P.Chem(); c != nil {
		x := c.FullDrop * t.Cfg.DropTol
		if x < 0.008 {
			x = 0.008
		}
		return x
	}
	return t.Cfg.FullDropUnknown
}

func (t *ChargeTracker) beginSession(v float64) {
	if t.P.CurPeak > 0 {
		t.P.Peaks = append(t.P.Peaks, t.P.CurPeak)
		if len(t.P.Peaks) > t.Cfg.KeepPeaks {
			t.P.Peaks = t.P.Peaks[len(t.P.Peaks)-t.Cfg.KeepPeaks:]
		}
	}
	t.P.CurPeak = v
	t.sessionPeak = v
	t.inSession = true
	t.sawRise = false
	t.full = false
	t.fullConf = "none"
	t.hasFlatSince = false
	t.hasNoRise = false
	t.hasTopped = false
	t.wasCharging = false
	t.flatRun = 0
}
func (t *ChargeTracker) endSession() {
	if t.inSession && t.P.CurPeak > 0 {
		t.P.Peaks = append(t.P.Peaks, t.P.CurPeak)
		if len(t.P.Peaks) > t.Cfg.KeepPeaks {
			t.P.Peaks = t.P.Peaks[len(t.P.Peaks)-t.Cfg.KeepPeaks:]
		}
	}
	t.P.CurPeak = 0
	t.inSession = false
	t.full = false
	t.fullConf = "none"
	t.sawRise = false
	t.hasFlatSince = false
	t.hasNoRise = false
	t.hasTopped = false
	t.wasCharging = false
	t.flatRun = 0
}

func (t *ChargeTracker) Update(ts, volt float64) Reading {
	c := t.Cfg
	gap := 0.0
	if t.hasLast {
		gap = ts - t.lastTS
	}
	t.lastTS, t.hasLast = ts, true
	if !t.sane(volt) {
		return Reading{TS: ts, Volt: t.lastV, State: StateUnknown, Confidence: "none", Reason: "读数越界或跳变，已丢弃", Drop: t.drop(t.lastV)}
	}
	if gap > c.SessionGapMin*60 {
		t.endSession()
		t.raw = nil
	}
	t.lastV, t.hasLastV = volt, true
	t.P.Samples++
	t.raw = append(t.raw, [2]float64{ts, volt})
	cut := ts - 7200
	i := 0
	for i < len(t.raw) && t.raw[i][0] < cut {
		i++
	}
	t.raw = t.raw[i:]
	rel, hasRel := t.slope(ts)
	if t.sessionPeak <= 0 || volt > t.sessionPeak {
		t.sessionPeak = volt
	}
	if t.inSession && volt > t.P.CurPeak {
		t.P.CurPeak = volt
	}
	d := t.drop(volt)
	vph := t.P.PeakHist()
	k := 0.0
	hasK := false
	if vph > 0 {
		k = volt / vph
		hasK = true
	}
	if len(t.raw) < 3 || t.raw[len(t.raw)-1][0]-t.raw[0][0] < c.SlopeMinSpan*60 {
		return Reading{TS: ts, Volt: volt, State: StateUnknown, Confidence: "none", Reason: "样本不足，等待更多点", K: k, HasK: hasK, Drop: d, SessionPeak: t.sessionPeak, VPeakHist: vph}
	}
	rising := t.rising(ts, rel, hasRel)
	if rising {
		t.wasCharging = true
		t.hasNoRise = false
	} else {
		if !t.hasNoRise {
			t.noRiseSince = ts
			t.hasNoRise = true
		}
		if t.wasCharging && d <= 0.005 && (ts-t.noRiseSince)/60 < c.FlatConfirmMin {
			rising = true
		} else {
			t.wasCharging = false
		}
	}
	if rising {
		if !t.inSession {
			t.beginSession(volt)
		}
		t.full = false
		t.sawRise = true
		t.lastRiseTS = ts
		t.hasLastRise = true
		t.flatRun = 0
		t.hasFlatSince = false
		r := Reading{TS: ts, Volt: volt, State: StateCharging, Confidence: "high", Reason: "电压在涨", RelSlope: rel, K: k, HasK: hasK, Drop: d, SessionPeak: t.sessionPeak, VPeakHist: vph}
		if !hasRel {
			r.RelSlope = 0
		}
		return r
	}
	t.flatRun++
	if !t.hasFlatSince {
		t.flatSince = ts
		t.hasFlatSince = true
	}
	flatMin := (ts - t.flatSince) / 60
	idleAt := 0.18
	if ch := t.P.Chem(); ch != nil {
		idleAt = (1 - ch.RestFull/ch.CV) + 0.03
	}
	if t.full {
		age := 0.0
		if t.hasLastRise {
			age = (ts - t.lastRiseTS) / 3600
		}
		if d >= idleAt {
			t.full = false
			t.endSession()
		} else if age > c.FullHoldMaxH {
			return Reading{TS: ts, Volt: volt, State: StateIdle, Confidence: "high", Reason: "满电静置，不再判为在充", Drop: d, K: k, HasK: hasK, SessionPeak: t.sessionPeak, VPeakHist: vph, FlatMin: flatMin}
		} else {
			return Reading{TS: ts, Volt: volt, State: StateFull, Confidence: t.fullConf, Reason: "已判满，顶部持平", Drop: d, K: k, HasK: hasK, SessionPeak: t.sessionPeak, VPeakHist: vph, FlatMin: flatMin}
		}
	}
	thr := t.fullDropThr()
	var r *Reading
	if t.sawRise && d >= thr {
		conf := "low"
		if t.P.Chem() != nil {
			conf = "high"
		}
		rr := Reading{TS: ts, Volt: volt, State: StateFull, Confidence: conf, Reason: "自峰值回落超过阈值", Drop: d, K: k, HasK: hasK, SessionPeak: t.sessionPeak, VPeakHist: vph, FlatMin: flatMin}
		r = &rr
	}
	hold := 0.0
	if t.P.Chemistry == "nmc" {
		hold = c.HoldMinutes
	} else if t.P.Chemistry == "unknown" && c.AllowHoldUnknown {
		hold = c.HoldMinutesUnknown
	}
	if r == nil && t.sawRise {
		if hold > 0 && d <= 0.02 && flatMin >= hold && (!hasK || k >= c.AtPeakK) {
			conf := "low"
			if t.P.Chem() != nil {
				conf = "high"
			}
			rr := Reading{TS: ts, Volt: volt, State: StateFull, Confidence: conf, Reason: "顶部持平", Drop: d, K: k, HasK: hasK, SessionPeak: t.sessionPeak, VPeakHist: vph, FlatMin: flatMin}
			r = &rr
		}
	}
	if r != nil {
		t.full = true
		t.fullConf = r.Confidence
		return *r
	}
	if t.sawRise && (!hasK || k >= c.AtPeakK) && flatMin >= 2 {
		limit := c.AtPeakMaxMin
		if hold > limit {
			limit = hold
		}
		if limit > 0 && flatMin >= limit {
			t.endSession()
			return Reading{TS: ts, Volt: volt, State: StateIdle, Confidence: "high", Reason: "到顶后长时间没再上升，按未充电归档", Drop: d, K: k, HasK: hasK, SessionPeak: t.sessionPeak, VPeakHist: vph, FlatMin: flatMin}
		}
		t.toppedAt = t.sessionPeak
		t.hasTopped = true
		return Reading{TS: ts, Volt: volt, State: StateAtPeak, Confidence: "high", Reason: "已到顶，等回落", Drop: d, K: k, HasK: hasK, SessionPeak: t.sessionPeak, VPeakHist: vph, FlatMin: flatMin}
	}
	if !t.sawRise {
		if ts-t.raw[0][0] < c.RiseWindowMin*60 {
			return Reading{TS: ts, Volt: volt, State: StateUnknown, Confidence: "none", Reason: "观察中，暂未出现上升", Drop: d, K: k, HasK: hasK, SessionPeak: t.sessionPeak, VPeakHist: vph, FlatMin: flatMin}
		}
		return Reading{TS: ts, Volt: volt, State: StateIdle, Confidence: "high", Reason: "没有上升迹象", Drop: d, K: k, HasK: hasK, SessionPeak: t.sessionPeak, VPeakHist: vph, FlatMin: flatMin}
	}
	if d >= idleAt {
		t.endSession()
		return Reading{TS: ts, Volt: volt, State: StateIdle, Confidence: "high", Reason: "已低于满电静置水平", Drop: d, K: k, HasK: hasK, SessionPeak: t.sessionPeak, VPeakHist: vph, FlatMin: flatMin}
	}
	t.toppedAt = t.sessionPeak
	t.hasTopped = true
	return Reading{TS: ts, Volt: volt, State: StateAtPeak, Confidence: "low", Reason: "停止上升但幅度不足以判定充满", Drop: d, K: k, HasK: hasK, SessionPeak: t.sessionPeak, VPeakHist: vph, FlatMin: flatMin}
}

// InferChem suggests a chemistry from the drop; only a suggestion, never applied.
func (t *ChargeTracker) InferChem() (chem, conf string) {
	d := t.drop(t.lastV)
	if !t.sawRise {
		return "", ""
	}
	if d >= 0.050 {
		return "lead_acid|lfp", "low"
	}
	if d >= 0.008 && d <= 0.030 {
		return "nmc", "medium"
	}
	if d >= 0.030 {
		return "", "low"
	}
	return "", ""
}

var NominalPerCell = map[string]float64{"lead_acid": 2.0, "nmc": 3.7, "lfp": 3.2}

type SpecGuess struct {
	Chem, Label              string
	Cells                    int
	PeakAtFull, Err, Nominal float64
	NominalOff               bool
}

// GuessSpec back-calculates chemistry+cells from an observed peak voltage.
func GuessSpec(vPeak float64, chemistry string, nominalHint, maxErr float64) []SpecGuess {
	var out []SpecGuess
	if vPeak <= 0 {
		return out
	}
	if maxErr == 0 {
		maxErr = 0.03
	}
	keys := []string{"lead_acid", "nmc", "lfp"}
	if _, ok := Chems[chemistry]; ok {
		keys = []string{chemistry}
	}
	for _, k := range keys {
		c := Chems[k]
		var cells int
		if k == "lead_acid" {
			cells = int(math.Round(vPeak/c.CV/6)) * 6
			if cells < 6 {
				cells = 6
			}
		} else {
			cells = int(math.Round(vPeak / c.CV))
			if cells < 1 {
				cells = 1
			}
		}
		err := math.Abs(float64(cells)*c.CV-vPeak) / vPeak
		if err > maxErr {
			continue
		}
		nom := float64(cells) * NominalPerCell[k]
		out = append(out, SpecGuess{k, c.Label, cells, math.Round(float64(cells)*c.CV*100) / 100, math.Round(err*10000) / 10000, math.Round(nom*10) / 10, nominalHint != 0 && math.Abs(nom/nominalHint-1) > 0.20})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Err < out[j].Err })
	return out
}

type DeriveResult struct {
	OK                      bool
	Error, Chem, Label      string
	Cells                   int
	Nominal, CV, DropAtFull float64
	Warnings                []string
}

func DeriveCells(chemistry string, nominalV, fullV float64, cells int) DeriveResult {
	chem := NormChem(chemistry)
	c, ok := Chems[chem]
	if !ok {
		return DeriveResult{Error: "未知体系 " + chemistry}
	}
	per := NominalPerCell[chem]
	var n int
	if cells > 0 {
		n = cells
	} else if fullV > 0 {
		n = int(math.Round(fullV / c.CV))
	} else if nominalV > 0 {
		n = int(math.Round(nominalV / per))
	} else {
		return DeriveResult{Error: "至少给一个：cells / full_v / nominal_v"}
	}
	ws := []string{}
	if chem == "lead_acid" {
		n = int(math.Round(float64(n)/6)) * 6
		if n < 6 {
			n = 6
		}
		if fullV > 0 && math.Abs(float64(n)*c.CV-fullV)/fullV > 0.05 {
			ws = append(ws, "串数满充点与给定 full_v 差得较多")
		}
	}
	if n < 1 {
		return DeriveResult{Error: "推出来的串数不合理"}
	}
	nom := float64(n) * per
	cv := float64(n) * c.CV
	if nominalV > 0 && math.Abs(nom-nominalV)/nominalV > 0.10 {
		ws = append(ws, "标称电压差 >10%")
	}
	return DeriveResult{OK: true, Chem: chem, Label: c.Label, Cells: n, Nominal: nom, CV: cv, DropAtFull: c.FullDrop, Warnings: ws}
}
