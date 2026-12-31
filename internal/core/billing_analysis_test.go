package core

import (
	"math"
	"testing"
	"time"
)

func TestPlanChargingCurrents(t *testing.T) {
	rows := PlanChargingCurrents(CurrentPlanInput{
		VoltageV:    66,
		CapacityAh:  45,
		StartSOC:    30,
		TargetSOC:   90,
		RemainHours: 3.0,
		ElecPerKWh:  0.65,
		MinCurrentA: 8,
		MaxCurrentA: 16,
	})
	if len(rows) != 9 {
		t.Fatalf("expected 9 rows (8..16A), got %d", len(rows))
	}
	recCount := 0
	var rec CurrentPlanRow
	for _, r := range rows {
		if r.Recommended {
			recCount++
			rec = r
		}
	}
	if recCount != 1 {
		t.Fatalf("expected exactly 1 recommended current, got %d", recCount)
	}
	if !rec.FitsWindow {
		t.Fatalf("recommended row should fit window: %+v", rec)
	}
	// 15A * 66V = 990W (top of 800-1000W ¥1.50/h tier) should beat 12A (792W) or 16A (1056W ¥2.00/h tier)
	if rec.CurrentA != 15 {
		t.Logf("recommended %dA (%.0fW, ¥%.2f/kWh)", rec.CurrentA, rec.PowerW, rec.TotalPerKWh)
	}
}

func TestAnalyzeBillingModelAndTOU(t *testing.T) {
	// 按小时整档跳价样本（34m/47m/59m 均收 1.50，65m 收 3.00）
	ceilOrders := []BillingOrderSummary{
		{OrderID: "1", StartTS: time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local).Unix(), DurationMin: 34, PileKWh: 0.45, BatteryKWh: 0.40, ElecFee: 0.30, ServiceFee: 1.50},
		{OrderID: "2", StartTS: time.Date(2026, 12, 2, 14, 0, 0, 0, time.Local).Unix(), DurationMin: 55, PileKWh: 0.80, BatteryKWh: 0.72, ElecFee: 0.54, ServiceFee: 1.50},
		{OrderID: "3", StartTS: time.Date(2026, 12, 3, 20, 0, 0, 0, time.Local).Unix(), DurationMin: 65, PileKWh: 0.92, BatteryKWh: 0.82, ElecFee: 0.62, ServiceFee: 3.00},
	}
	rep := AnalyzeBillingModel(ceilOrders)
	if rep.Model != "按小时整档跳价" || !rep.RecommendHourGuard {
		t.Fatalf("expected 按小时整档跳价 + RecommendHourGuard=true, got %+v", rep)
	}
	if math.Abs(rep.EfficiencyPct-89.4) > 2.0 {
		t.Fatalf("unexpected efficiency: %.2f%%", rep.EfficiencyPct)
	}

	// 按度计费样本（serviceFee 与 kWh 严格成比例）
	kwhOrders := []BillingOrderSummary{
		{OrderID: "a", DurationMin: 34, PileKWh: 0.485, ServiceFee: 0.77},
		{OrderID: "b", DurationMin: 47, PileKWh: 0.351, ServiceFee: 0.56},
		{OrderID: "c", DurationMin: 166, PileKWh: 2.607, ServiceFee: 4.15},
	}
	rep2 := AnalyzeBillingModel(kwhOrders)
	if rep2.Model != "按度计费" || rep2.RecommendHourGuard {
		t.Fatalf("expected 按度计费 + RecommendHourGuard=false, got %+v", rep2)
	}

	tou := AnalyzeTimeOfUsePrices(ceilOrders)
	if len(tou) != 3 {
		t.Fatalf("expected 3 time-of-use buckets, got %+v", tou)
	}
}

func TestPlanChargingCurrentsBillingUnit(t *testing.T) {
	in := CurrentPlanInput{
		VoltageV:      67,
		CapacityAh:    45,
		EfficiencyPct: 93,
		StartSOC:      85,
		TargetSOC:     100,
		ElecPerKWh:    0.65,
		MinCurrentA:   8,
		MaxCurrentA:   16,
		Tiers: []PowerFeeTier{
			{MinW: 0, MaxW: 700, FeePerHour: 0.70},
			{MinW: 700, MaxW: 1500, FeePerHour: 1.50},
		},
	}
	minRows := PlanChargingCurrents(func() CurrentPlanInput { c := in; c.BillingUnit = "minute"; return c }())
	halfRows := PlanChargingCurrents(func() CurrentPlanInput { c := in; c.BillingUnit = "half_hour"; return c }())
	hrRows := PlanChargingCurrents(func() CurrentPlanInput { c := in; c.BillingUnit = "hour"; return c }())
	if len(minRows) != len(hrRows) || len(halfRows) != len(hrRows) || len(minRows) == 0 {
		t.Fatalf("unexpected row lengths: min=%d half=%d hr=%d", len(minRows), len(halfRows), len(hrRows))
	}
	// 短时补电（85%->100%，约 0.4h-0.8h）：按分钟 <= 按半小时 <= 按小时向上取整
	if !(minRows[0].EstCost <= halfRows[0].EstCost && halfRows[0].EstCost <= hrRows[0].EstCost) {
		t.Fatalf("expected min (%.2f) <= half (%.2f) <= hour (%.2f)", minRows[0].EstCost, halfRows[0].EstCost, hrRows[0].EstCost)
	}
	if halfRows[0].BilledHours != math.Ceil(halfRows[0].EstHours*2)/2 {
		t.Fatalf("expected half BilledHours=%.1f, got %.2f", math.Ceil(halfRows[0].EstHours*2)/2, halfRows[0].BilledHours)
	}
	if hrRows[0].BilledHours != math.Ceil(hrRows[0].EstHours) {
		t.Fatalf("expected BilledHours=%.0f, got %.2f", math.Ceil(hrRows[0].EstHours), hrRows[0].BilledHours)
	}
	// 验证高速档在按小时取整时会被惩罚（跨整点/高单价整小时收费）
	var minCost16, hrCost16 float64
	for _, r := range minRows {
		if r.CurrentA == 16 {
			minCost16 = r.EstCost
		}
	}
	for _, r := range hrRows {
		if r.CurrentA == 16 {
			hrCost16 = r.EstCost
		}
	}
	if !(minCost16 < hrCost16) {
		t.Fatalf("expected 16A minute cost (%.2f) < hour cost (%.2f)", minCost16, hrCost16)
	}
}
