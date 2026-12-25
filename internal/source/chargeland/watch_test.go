package chargeland

import (
	"strings"
	"testing"
)

func TestChargelandStopReasonAndRate(t *testing.T) {
	sn := &Snapshot{OrderNo: "CL1", Active: true, Power: 120, Current: 2, Cost: 0.5}
	opt := DefaultWatchOptions()
	if r := StopReason(sn, 10, opt, 50, true); r != "" {
		t.Fatalf("should not stop: %s", r)
	}
	if r := StopReason(sn, 10, opt, 100, true); !strings.Contains(r, "电池 SOC 100% ≥ 100%") {
		t.Fatalf("soc stop wrong: %q", r)
	}
	o2 := opt
	o2.SocCap = 0
	o2.MaxMinutes = 30
	if r := StopReason(sn, 30, o2, 0, false); !strings.Contains(r, "已充 30 分钟") {
		t.Fatalf("max minutes stop wrong: %q", r)
	}
	o3 := opt
	o3.SocCap = 0
	o3.MaxCost = 0.4
	if r := StopReason(sn, 5, o3, 0, false); !strings.Contains(r, "费用 ¥0.50 ≥ 上限 ¥0.40") {
		t.Fatalf("max cost stop wrong: %q", r)
	}
	o4 := opt
	o4.NoAutoStop = true
	if r := StopReason(sn, 999, o4, 100, true); r != "" {
		t.Fatal("NoAutoStop should disable")
	}
}

func TestChargelandParseRateAndElapsed(t *testing.T) {
	p := map[string]any{
		"rateTemplate": map[string]any{"freeLongtime": 60.0, "maxPower": 1200.0, "electricityFee": 1.3, "maxCost": 20.0, "templateName": "模板A"},
		"rates": []any{
			map[string]any{"startPower": 0.0, "endPower": 300.0, "cost": 0.5, "description": "0-300W"},
			map[string]any{"startPower": 900.0, "endPower": 1200.0, "cost": 1.4, "description": "900-1200W"},
		},
	}
	r := ParseRateInfo(p)
	if r.Free != 60 || r.MaxPower != 1200 || r.Electricity != 1.3 || r.MaxCost != 20 || len(r.Rates) != 2 {
		t.Fatalf("rate parse wrong: %+v", r)
	}
	if c, _ := HourlyRateFor(100, r.Rates); c != 0.5 {
		t.Fatalf("hourly 100W=%v", c)
	}
	if c, _ := HourlyRateFor(5000, r.Rates); c != 1.4 {
		t.Fatalf("hourly beyond high should use highest: %v", c)
	}
	sn := &Snapshot{StartTime: "2026-12-25 10:00:00", Active: true}
	if m := ElapsedMinutes(sn, 1766628000); m < 0 {
		t.Fatalf("elapsed invalid: %d", m)
	}
}
