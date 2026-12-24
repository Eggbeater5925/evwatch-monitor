package tower

import "fmt"

// StopDecider is a Go port of evwatch/tower.py's StopDecider: decide when to
// end the pile-side order because the battery (authoritative) says it stopped.
type StopDecider struct {
	Confirm       int
	WarmupMin     float64
	FullCurrent   float64
	MinCurrent    float64
	PeakRatio     float64
	ActiveCurrent float64
	PileFallback  bool
	TargetSOC     float64
	ColdSOC       float64

	order        string
	peak         float64
	pileActive   bool
	seenCharging bool
	stopStreak   int
	pileStreak   int
	lastReport   int64
	samples      int
}

func NewStopDecider() *StopDecider {
	return &StopDecider{Confirm: 2, WarmupMin: 3, FullCurrent: 0.5, MinCurrent: 0.3,
		PeakRatio: 0.25, ActiveCurrent: 1.0, PileFallback: true, ColdSOC: 98}
}

type PileSample struct {
	OrderNum   string
	Current    float64
	HasCurrent bool
	ElapsedS   float64
}

type BattSample struct {
	SOC        int
	HasSOC     bool
	Status     string
	Current    float64
	HasCurrent bool
	ReportTS   int64
	AgeS       float64
	HasAge     bool
}

type StopVerdict struct {
	Source string
	Reason string
}

func (d *StopDecider) reset(order string) {
	d.order, d.peak, d.pileActive, d.seenCharging = order, 0, false, false
	d.stopStreak, d.pileStreak, d.lastReport, d.samples = 0, 0, 0, 0
}

func (d *StopDecider) PileThreshold() float64 {
	t := d.peak * d.PeakRatio
	if d.MinCurrent > t {
		return d.MinCurrent
	}
	return t
}

// Feed one pair of samples; nil means keep going.
func (d *StopDecider) Feed(p PileSample, b *BattSample) *StopVerdict {
	if p.OrderNum != d.order {
		d.reset(p.OrderNum)
	}
	d.samples++
	elapsedMin := p.ElapsedS / 60.0
	if p.HasCurrent {
		if p.Current >= d.ActiveCurrent {
			d.pileActive = true
			if p.Current > d.peak {
				d.peak = p.Current
			}
		}
		if d.pileActive && p.Current <= d.PileThreshold() {
			d.pileStreak++
		} else {
			d.pileStreak = 0
		}
	}
	if b != nil && b.HasSOC {
		status := b.Status
		ts := b.ReportTS
		fresh := d.lastReport == 0 || ts != d.lastReport
		if ts != 0 {
			d.lastReport = ts
		}
		if status == "1" {
			d.seenCharging = true
		}
		if elapsedMin >= d.WarmupMin {
			cold := !d.seenCharging && (status == "0" || status == "-1") && b.SOC >= int(d.ColdSOC)
			stoppedByStatus := d.seenCharging && (status == "0" || status == "-1")
			stoppedBySOC := d.seenCharging && b.SOC >= 100 && b.HasCurrent && absf(b.Current) <= d.FullCurrent
			hitTarget := d.TargetSOC > 0 && float64(b.SOC) >= d.TargetSOC
			strong := (status == "0" || status == "-1") && b.SOC >= int(d.ColdSOC) && b.HasAge && b.AgeS <= 180
			if (stoppedByStatus || stoppedBySOC || hitTarget) && (fresh || strong) {
				d.stopStreak++
			} else {
				d.stopStreak = 0
			}
			if d.stopStreak >= d.Confirm {
				why := ""
				if hitTarget && !(stoppedByStatus || stoppedBySOC) {
					why = fmt.Sprintf("已充到目标电量 %d%%（--target-soc %g，连续 %d 次）", b.SOC, d.TargetSOC, d.stopStreak)
				} else if cold && !d.seenCharging {
					label := "未充电"
					if status == "-1" {
						label = "已断电"
					}
					why = fmt.Sprintf("重启/断网恢复后首次读到电池已是「%s」且电量 %d%%（连续 %d 次）", label, b.SOC, d.stopStreak)
				} else if stoppedByStatus {
					label := "未充电"
					if status == "-1" {
						label = "已断电"
					}
					why = fmt.Sprintf("电池 chargeStatus 已从「充电中」变为「%s」（连续 %d 次）", label, d.stopStreak)
				} else {
					why = fmt.Sprintf("电池 SOC %d%%、电流 %.2fA 已接近 0（连续 %d 次）", b.SOC, b.Current, d.stopStreak)
				}
				return &StopVerdict{Source: "电池端", Reason: fmt.Sprintf("%s；桩侧还在 %.2fA 继续计时，已结束桩侧订单", why, p.Current)}
			}
		}
	}
	if d.PileFallback && elapsedMin >= d.WarmupMin && d.pileActive && p.HasCurrent && p.Current <= d.PileThreshold() && d.pileStreak >= maxi(d.Confirm, 2) {
		return &StopVerdict{Source: "桩侧兜底", Reason: fmt.Sprintf("电池端没给出「已停充」信号，退回桩侧判据：电流降至 %.2fA（峰值 %.2fA，阈值 %.2fA），连续 %d 次", p.Current, d.peak, d.PileThreshold(), d.pileStreak)}
	}
	return nil
}

func absf(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
func maxi(a, b int) int {
	if a > b {
		return a
	}
	return b
}
