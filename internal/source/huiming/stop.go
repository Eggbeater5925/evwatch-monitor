package huiming

import "fmt"

// HmStopOptions are the (simplified) huiming_watch full_reason knobs.
type HmStopOptions struct {
	LoadWatts, IdleWatts               float64
	FullMinutes, DroopRatio, DroopHold float64
	MaxHours, Hour                     float64
	StopBeforeEnd                      float64
	SOC, SOCComp                       float64 // 提供 SOC 时可用 cap/target
}

// StopReason is a simplified Go port of huiming_watch.full_reason:
// power quiet after load, droop, elapsed/hour limits. Returns "" = keep charging.
func (h *HmState) StopReason(s *Snapshot, o HmStopOptions, now int64) string {
	if s == nil || !s.Active {
		return ""
	}
	if o.SOC > 0 && o.SOCComp > 0 && o.SOC >= o.SOCComp {
		return fmt.Sprintf("SOC %.0f%% ≥ 上限 %g%%", o.SOC, o.SOCComp)
	}
	if o.DroopRatio > 0 && h.PeakPower >= o.LoadWatts && s.Power > 0 {
		if s.Power <= h.PeakPower*o.DroopRatio {
			if h.DroopSince == 0 {
				h.DroopSince = now
			} else if float64(now-h.DroopSince) >= o.DroopHold*60 {
				return fmt.Sprintf("功率从 %.0fW 降到 %.0fW，已持续 %g 分钟 —— 进入降压段", h.PeakPower, s.Power, o.DroopHold)
			}
		} else {
			h.DroopSince = 0
		}
	}
	if o.FullMinutes > 0 && h.PeakPower >= o.LoadWatts {
		if s.Power <= o.IdleWatts {
			if h.QuietSince == 0 {
				h.QuietSince = now
			} else if float64(now-h.QuietSince) >= o.FullMinutes*60 {
				return fmt.Sprintf("功率从 %.0fW 掉到 %.0fW 已 %g 分钟（判为充满或已拔车）", h.PeakPower, s.Power, o.FullMinutes)
			}
		} else {
			h.QuietSince = 0
		}
	}
	elapsed := float64(s.TS - s.StartTime)
	if s.StartTime == 0 {
		elapsed = 0
	}
	if o.MaxHours > 0 && elapsed >= o.MaxHours*3600 {
		return fmt.Sprintf("已充 %g 小时（--max-hours 上限）", o.MaxHours)
	}
	if o.Hour > 0 && elapsed >= o.Hour*3600-o.StopBeforeEnd {
		return fmt.Sprintf("购买 %g 小时即将到期", o.Hour)
	}
	return ""
}
