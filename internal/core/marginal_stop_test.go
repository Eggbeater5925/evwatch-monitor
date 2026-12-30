package core

import "testing"

func TestMarginalStopTracker(t *testing.T) {
	tr := NewMarginalStopTracker()
	cfg := MarginalStopConfig{Enabled: true, MinSOC: 90, MaxMinPerPct: 3.0}

	// 首次建立基线
	if stop, _, _ := tr.Feed("acc1", "ord1", 89, 1000, cfg); stop {
		t.Fatal("first sample should not stop")
	}
	// 低于门槛 90%，即使停了很久也不触发
	if stop, _, _ := tr.Feed("acc1", "ord1", 89, 1000+600, cfg); stop {
		t.Fatal("below MinSOC should not stop")
	}
	// 涨到 92% 刷新基线
	if stop, _, _ := tr.Feed("acc1", "ord1", 92, 1600, cfg); stop {
		t.Fatal("rising SOC should reset timer")
	}
	// 停留 2 分钟未超过 3 分钟阈值
	if stop, _, _ := tr.Feed("acc1", "ord1", 92, 1600+120, cfg); stop {
		t.Fatal("within threshold should not stop")
	}
	// 停留 3.5 分钟超过阈值 → 触发停单
	stop, mins, reason := tr.Feed("acc1", "ord1", 92, 1600+210, cfg)
	if !stop || mins < 3.4 || reason == "" {
		t.Fatalf("expected marginal stop, got stop=%v mins=%.2f reason=%q", stop, mins, reason)
	}
	// 切新订单应重置计时
	if stop, _, _ := tr.Feed("acc1", "ord2", 95, 2000, cfg); stop {
		t.Fatal("new order must reset baseline")
	}
	// 关闭开关绝不触发
	cfgOff := cfg
	cfgOff.Enabled = false
	if stop, _, _ := tr.Feed("acc1", "ord2", 95, 5000, cfgOff); stop {
		t.Fatal("disabled marginal stop must never trigger")
	}
}
