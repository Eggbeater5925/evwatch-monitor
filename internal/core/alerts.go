package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// AlertState is the persistent state of the charging alert state machine
// (ported from cmd/evwatch-gui/alerts.go / xiaoha-evwatch evaluateAlerts).
type AlertState struct {
	HasPrev     bool  `json:"has_prev"`
	Charging    bool  `json:"charging"`
	LastSoc     int   `json:"last_soc"`
	ChargeStart int64 `json:"charge_start"`
	Fired       []int `json:"fired_milestones,omitempty"`
	LowFired    bool  `json:"low_fired"`
}

type AlertEngine struct {
	State      AlertState
	Path       string
	Milestones []int
	LowPercent int
	Now        func() time.Time
}

func NewAlertEngine(path string, milestones []int, lowPercent int) *AlertEngine {
	e := &AlertEngine{Path: path, Milestones: milestones, LowPercent: lowPercent, Now: time.Now}
	if e.LowPercent == 0 {
		e.LowPercent = 20
	}
	if len(e.Milestones) == 0 {
		e.Milestones = []int{80, 90, 100}
	}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &e.State)
	}
	if e.State.LastSoc == 0 {
		e.State.LastSoc = -1
	}
	return e
}

func (e *AlertEngine) save() {
	if e.Path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(e.Path), 0o755)
	if b, err := json.Marshal(e.State); err == nil {
		_ = os.WriteFile(e.Path, b, 0o644)
	}
}

// Evaluate updates state and returns alert messages (may be nil).
func (e *AlertEngine) Evaluate(batteryNo string, soc int, charging bool) []string {
	st := &e.State
	now := e.Now().UnixMilli()
	var msgs []string

	if !st.HasPrev && charging {
		st.ChargeStart = now
	}
	if st.HasPrev && st.Charging != charging {
		if charging {
			msgs = append(msgs, fmt.Sprintf("【电池开始充电】电池 %s 当前 %d%%", batteryNo, soc))
			st.ChargeStart = now
			st.Fired = nil
		} else {
			extra := ""
			if st.ChargeStart > 0 {
				extra = fmt.Sprintf("，本次充电约 %d 分钟", (now-st.ChargeStart)/60000)
			}
			if st.LastSoc >= 0 {
				msgs = append(msgs, fmt.Sprintf("【电池充电结束】电池 %s 从 %d%% 到 %d%%%s", batteryNo, st.LastSoc, soc, extra))
			} else {
				msgs = append(msgs, fmt.Sprintf("【电池充电结束】电池 %s 当前 %d%%%s", batteryNo, soc, extra))
			}
			st.LowFired = false
		}
	}

	fired := map[int]bool{}
	for _, m := range st.Fired {
		fired[m] = true
	}
	var newly []int
	for _, m := range e.Milestones {
		if soc >= m && !fired[m] {
			newly = append(newly, m)
		}
	}
	if len(newly) > 0 && charging {
		m := newly[len(newly)-1]
		msgs = append(msgs, fmt.Sprintf("【电池电量提醒】电池 %s 已充到 %d%%（达成 %d%%）", batteryNo, soc, m))
		st.Fired = append(st.Fired, newly...)
	}
	if !st.LowFired && !charging && soc <= e.LowPercent {
		msgs = append(msgs, fmt.Sprintf("【电池低电量】电池 %s 电量 %d%%，低于 %d%%", batteryNo, soc, e.LowPercent))
		st.LowFired = true
	} else if st.LowFired && soc > e.LowPercent+5 {
		st.LowFired = false
	}
	st.Charging, st.HasPrev, st.LastSoc = charging, true, soc
	e.save()
	return msgs
}
