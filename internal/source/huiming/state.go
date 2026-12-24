package huiming

import (
	"encoding/json"
	"fmt"
	"os"
)

// HmState is a Go port of huiming_watch.HmState: "what has this order seen",
// persisted to JSON so a restart does not lose its progress.
type HmState struct {
	Path           string  `json:"-"`
	Active         bool    `json:"active"`
	OrderID        string  `json:"order_id"`
	PeakPower      float64 `json:"peak_power"`
	QuietSince     int64   `json:"quiet_since"`
	DroopSince     int64   `json:"droop_since"`
	NoloadAlerted  bool    `json:"noload_alerted"`
	LastEndID      string  `json:"last_end_id"`
	LastSOC        float64 `json:"last_soc"`
	ValueAnnounced bool    `json:"value_announced"`
	CheckedID      string  `json:"checked_id"`
}

func NewHmState(path string) *HmState {
	h := &HmState{Path: path}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, h)
		h.Path = path
	}
	return h
}
func (h *HmState) save() {
	if h.Path == "" {
		return
	}
	b, _ := json.Marshal(h)
	_ = os.WriteFile(h.Path, b, 0o644)
}

func (h *HmState) Feed(s *Snapshot) []string {
	var out []string
	if s == nil || s.Idle {
		h.Active = false
		h.save()
		return out
	}
	oid := s.OrderID
	if oid != "" && oid != h.OrderID {
		h.OrderID = oid
		h.PeakPower = 0
		h.QuietSince = 0
		h.DroopSince = 0
		h.NoloadAlerted = false
	}
	if s.Power > h.PeakPower {
		h.PeakPower = s.Power
	}
	if s.Active && !h.Active {
		out = append(out, fmt.Sprintf("【荟铭开始充电】订单 %s", oid))
	}
	if s.Active {
		h.Active = true
	} else if h.Active {
		h.Active = false
		if oid != "" && oid != h.LastEndID {
			h.LastEndID = oid
			out = append(out, fmt.Sprintf("【荟铭充电结束】订单 %s ¥%.2f %.2f度", oid, s.RealMoney, s.Energy))
		}
	}
	h.save()
	return out
}
