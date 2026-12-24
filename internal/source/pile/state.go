package pile

import (
	"encoding/json"
	"fmt"
	"os"
)

// PileState is a Go port of pile_watch.PileState: feed snapshots → notification texts, persisted.
type PileState struct {
	Active        bool    `json:"active"`
	OrderID       string  `json:"order_id"`
	StartedAt     int64   `json:"started_at"`
	NoloadAlerted bool    `json:"noload_alerted"`
	LastEndID     string  `json:"last_end_id"`
	PeakPower     float64 `json:"peak_power"`
	QuietSince    int64   `json:"quiet_since"`
	StatePath     string  `json:"-"`
	NoloadAfter   int64   `json:"-"`
}

func NewPileState(path string, noloadAfter int64) *PileState {
	if noloadAfter == 0 {
		noloadAfter = 180
	}
	p := &PileState{StatePath: path, NoloadAfter: noloadAfter}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, p)
		p.StatePath = path
		p.NoloadAfter = noloadAfter
	}
	return p
}

func (p *PileState) save() {
	if p.StatePath == "" {
		return
	}
	b, _ := json.Marshal(p)
	_ = os.WriteFile(p.StatePath, b, 0o644)
}

func (p *PileState) Feed(s *Snapshot) []string {
	var out []string
	if s == nil || s.Idle {
		p.Active = false
		p.save()
		return out
	}
	oid := s.OrderID
	if oid != "" && oid != p.OrderID {
		p.OrderID = oid
		if s.Active {
			p.StartedAt = s.TS
		} else {
			p.StartedAt = 0
		}
		p.NoloadAlerted = false
		p.PeakPower = 0
		p.QuietSince = 0
	}
	if s.Active && !p.Active && oid != p.LastEndID {
		p.StartedAt = s.TS
		p.NoloadAlerted = false
		out = append(out, fmt.Sprintf("【麦希充开始充电】订单 %s", oid))
	}
	if s.Active && !p.NoloadAlerted {
		base := p.StartedAt
		if base == 0 {
			base = s.TS
		}
		if s.Power <= 0 && s.TS-base >= p.NoloadAfter {
			out = append(out, fmt.Sprintf("【麦希充】已计费 %d 秒但功率仍为 0（可能没插好）", s.TS-base))
			p.NoloadAlerted = true
		}
	}
	if !s.Active && oid != "" && oid != p.LastEndID {
		if p.Active {
			out = append(out, fmt.Sprintf("【麦希充充电结束】订单 %s %s ¥%.2f", oid, s.EndText, s.RealPrice))
		}
		p.LastEndID = oid
	}
	if s.Active {
		if s.Power > p.PeakPower {
			p.PeakPower = s.Power
		}
	} else {
		p.PeakPower = 0
		p.QuietSince = 0
	}
	p.Active = s.Active
	p.save()
	return out
}

// TrackPower updates peak power and quiet-since from one active snapshot.
func (p *PileState) TrackPower(s *Snapshot, loadWatts, idleWatts float64, now int64) {
	if s == nil {
		return
	}
	if s.Power >= loadWatts {
		if s.Power > p.PeakPower {
			p.PeakPower = s.Power
		}
		p.QuietSince = 0
	} else if p.PeakPower > 0 && s.Power <= idleWatts {
		if p.QuietSince == 0 {
			p.QuietSince = now
		}
	} else if s.Power > idleWatts {
		p.QuietSince = 0
	}
}

type PileStopOptions struct {
	NoAutoStop  bool
	FullMinutes float64
	IdleWatts   float64
	LoadWatts   float64
	SocCap      float64
	MaxMoney    float64
	MaxHours    float64
	BatterySOC  int
	HasBattery  bool
}

func (p *PileState) StopReason(s *Snapshot, elapsedS int64, o PileStopOptions, now int64) string {
	if o.NoAutoStop || s == nil || !s.Active {
		return ""
	}
	if s.EndType == "06" || s.EndType == "15" || s.EndType == "30" || s.EndType == "31" {
		return "桩报「" + s.EndText + "」"
	}
	if p.PeakPower > 0 && p.QuietSince > 0 && o.FullMinutes > 0 && float64(now-p.QuietSince) >= o.FullMinutes*60 {
		return fmt.Sprintf("功率从 %.0fW 掉到 ≤%gW 已 %.0f 分钟（判为充满或已拔车）", p.PeakPower, o.IdleWatts, float64(now-p.QuietSince)/60)
	}
	if o.SocCap > 0 && o.HasBattery && float64(o.BatterySOC) >= o.SocCap {
		return fmt.Sprintf("电池 SOC %d%% ≥ %g%%", o.BatterySOC, o.SocCap)
	}
	if o.MaxMoney > 0 && s.TotalPrice >= o.MaxMoney {
		return fmt.Sprintf("累计金额 ¥%.2f 到上限", s.TotalPrice)
	}
	if o.MaxHours > 0 && elapsedS > 0 && float64(elapsedS)/3600 >= o.MaxHours {
		return fmt.Sprintf("已充 %.2f 小时到上限", float64(elapsedS)/3600)
	}
	return ""
}
