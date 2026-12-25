package lfcharge

import (
	"strings"
	"testing"
)

func TestLfchargeParseRulesAndEstimate(t *testing.T) {
	site := map[string]any{"chargingRulesVO": map[string]any{
		"settlingVolume": 10.0, "chargingRulesName": "标准",
		"chargingComponentList": []any{
			map[string]any{"chargeStrategy": "10", "price": 80.0},
			map[string]any{"chargeStrategy": "9", "start": 0.0, "ending": 40.0, "price": 20.0},
			map[string]any{"chargeStrategy": "9", "start": 41.0, "ending": 200.0, "price": 45.0},
		},
	}}
	r := ParseRules(site)
	if r.Electricity != 0.8 || len(r.Rates) != 2 || r.Settling != 0.1 {
		t.Fatalf("rules wrong: %+v", r)
	}
	sn := &Snapshot{Active: true, Power: 100, Quantity: 1.0, StartTime: 1766628000000}
	est := EstimateFee(sn, r, 1766628000+3600)
	if est.Elec != 0.8 {
		t.Fatalf("elec %v", est.Elec)
	}
	if est.Hourly != 0.45 {
		t.Fatalf("hourly %v", est.Hourly)
	}
	if est.Service <= 0.4 || est.Service > 0.46 {
		t.Fatalf("service %v", est.Service)
	}
}

func TestLfchargeStopReason(t *testing.T) {
	sn := &Snapshot{OrderNo: "P1", Active: true, Power: 100, Actual: 0.6, Quantity: 1}
	o := DefaultWatchOptions()
	if r := StopReason(sn, 10, o, 50, true, nil); r != "" {
		t.Fatalf("should not stop: %s", r)
	}
	if r := StopReason(sn, 10, o, 100, true, nil); !strings.Contains(r, "电池 SOC") {
		t.Fatalf("soc stop: %q", r)
	}
	o2 := o
	o2.SocCap = 0
	o2.MaxCost = 0.5
	if r := StopReason(sn, 10, o2, 0, false, &EstFee{Total: sn.Actual}); !strings.Contains(r, "费用") {
		t.Fatalf("cost stop: %q", r)
	}
}
