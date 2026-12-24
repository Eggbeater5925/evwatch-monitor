package tower

import (
	"fmt"
	"math"
)

// ValueStop is a Go port of evwatch/tower.py ValueStop: "is the next hour
// worth it?" — stop early when the projected gain is tiny or cost/% is high.
type ValueStop struct {
	MinSOC     float64
	MinGain    float64
	MaxPerPct  float64
	Lookahead  float64
	Confirm    int
	MinMinutes float64
	WindowMin  float64
	BlockUnit  int
	PreStop    float64

	order        string
	hist         []valueSample
	streak       int
	lastCost     float64
	hasLastCost  bool
	jumps        []valueJump
	unit         int
	blockCost    float64
	hasBlockCost bool
	LastInfo     ValueInfo
}

type valueSample struct{ min, soc, cost float64 }
type valueJump struct{ min, delta float64 }

type ValueInfo struct {
	SOC, Gain, Spend, PerPct, SOCRate, Window, Lookahead float64
	Mode                                                 string
	Unit                                                 int
	Left                                                 float64
}

func NewValueStop() *ValueStop {
	return &ValueStop{MinSOC: 95, MinGain: 2, MaxPerPct: 0.15, Lookahead: 60, Confirm: 2, MinMinutes: 30, WindowMin: 15, PreStop: 5}
}

func (v *ValueStop) reset(order string) {
	v.order = order
	v.hist = nil
	v.streak = 0
	v.jumps = nil
	v.lastCost = 0
	v.hasLastCost = false
	v.unit = v.BlockUnit
	v.hasBlockCost = false
}
func (v *ValueStop) hasHist() bool { return len(v.hist) >= 2 }
func (v *ValueStop) rate() (socRate, costRate, span float64, ok bool) {
	if len(v.hist) < 2 {
		return
	}
	a, z := v.hist[0], v.hist[len(v.hist)-1]
	span = z.min - a.min
	if span < 5 {
		return
	}
	return (z.soc - a.soc) / span, (z.cost - a.cost) / span, span, true
}

func (v *ValueStop) detectBlock() {
	if v.unit != 0 || len(v.jumps) < 2 {
		return
	}
	a, b := v.jumps[len(v.jumps)-2], v.jumps[len(v.jumps)-1]
	gap := b.min - a.min
	for _, u := range []float64{30, 60} {
		if math.Abs(gap-u) <= 3 && a.delta > 0 && math.Abs(a.delta-b.delta) <= math.Max(0.25, 0.25*a.delta) {
			v.unit = int(u)
			v.blockCost = (a.delta + b.delta) / 2
			v.hasBlockCost = true
			return
		}
	}
}

type ValueSnap struct {
	OrderNum       string
	ElapsedS, Cost float64
}

// Feed like ValueStop.feed. Returns a verdict when the streak confirms.
func (v *ValueStop) Feed(s ValueSnap, b *BattSample) *StopVerdict {
	if s.OrderNum != v.order {
		v.reset(s.OrderNum)
	}
	if b == nil || !b.HasSOC {
		return nil
	}
	soc := float64(b.SOC)
	mins := s.ElapsedS / 60
	cost := s.Cost
	if v.hasLastCost && cost > v.lastCost+0.005 {
		v.jumps = append(v.jumps, valueJump{mins, cost - v.lastCost})
		v.detectBlock()
	}
	v.lastCost, v.hasLastCost = cost, true
	v.hist = append(v.hist, valueSample{mins, soc, cost})
	for len(v.hist) > 0 && mins-v.hist[0].min > v.WindowMin {
		v.hist = v.hist[1:]
	}
	socRate, costRate, span, ok := v.rate()
	if mins < v.MinMinutes || !ok {
		return nil
	}
	var need float64
	haveNeed := false
	if socRate > 0.01 {
		need = (100 - soc) / socRate
		haveNeed = true
	}
	var left, window, gain, spend float64
	left = -1
	if v.unit != 0 {
		left = float64(v.unit) - math.Mod(mins, float64(v.unit))
		if haveNeed && need <= left {
			v.streak = 0
			return nil
		}
		gain = 100 - soc
		if v.hasBlockCost {
			spend = v.blockCost
		} else {
			spend = math.Max(0, costRate) * float64(v.unit)
		}
		window = left
	} else {
		window = v.Lookahead
		if haveNeed && need < window {
			window = need
		}
		gain = math.Max(0, socRate) * window
		spend = math.Max(0, costRate) * window
	}
	perPct := -1.0
	if gain > 0.05 {
		perPct = spend / gain
	}
	v.LastInfo = ValueInfo{SOC: soc, Gain: gain, Spend: spend, PerPct: perPct, SOCRate: socRate, Window: span, Lookahead: window, Mode: map[bool]string{true: "block", false: "live"}[v.unit != 0], Unit: v.unit, Left: left}
	if soc >= 100 {
		v.streak = 0
		return nil
	}
	if v.unit != 0 && left > v.PreStop {
		v.streak = 0
		return nil
	}
	if soc < v.MinSOC {
		v.streak = 0
		return nil
	}
	bad := gain < v.MinGain || (perPct >= 0 && perPct > v.MaxPerPct)
	if !bad {
		v.streak = 0
		return nil
	}
	v.streak++
	if v.streak < v.Confirm {
		return nil
	}
	why := fmt.Sprintf("按近 %.0f 分钟的速度，剩下的 %.1f%% 还要 %.0f 分钟（约 ¥%.2f）", span, gain, window, spend)
	if perPct >= 0 {
		why += fmt.Sprintf("，%.2f 元/%%", perPct)
	}
	return &StopVerdict{Source: "价值判停", Reason: why + fmt.Sprintf("；当前已经 %.0f%%，不值", soc)}
}
