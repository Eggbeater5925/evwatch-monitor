package main

import (
	"testing"

	"evwatch/internal/source/tower"
)

// 小哈 BMS 给出「充电中(1) → 未充电(0)」时，守卫要在连续 2 次确认后给出电池端停桩判定。
func TestTowerGuardAutoStopWhenXiaohaStopsCharging(t *testing.T) {
	g := newTowerGuard()
	sn := &tower.Snapshot{OrderNum: "ORD-1", ElapsedS: 600, Current: 16}

	if v := g.feed(sn, xiaohaBattSample(99, 1, 16)); v != nil {
		t.Fatalf("charging first: unexpected verdict %+v", v)
	}
	if v := g.feed(sn, xiaohaBattSample(100, 0, 0)); v != nil {
		t.Fatalf("first stopped sample: want nil (confirm=2), got %+v", v)
	}
	v := g.feed(sn, xiaohaBattSample(100, 0, 0))
	if v == nil || v.Source != "电池端" {
		t.Fatalf("second stopped sample: want 电池端 verdict, got %+v", v)
	}
	if g.feed(nil, nil) != nil {
		t.Fatal("nil snapshot must not produce a verdict")
	}
}
