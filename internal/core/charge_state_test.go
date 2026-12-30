package core

import "testing"

func TestChargeTrackerRises(t *testing.T) {
	p := &PackProfile{PackID: "p", Chemistry: "lfp", Cells: 20}
	tr := NewChargeTracker(p, nil)
	var r Reading
	for i := 0; i <= 40; i++ {
		r = tr.Update(float64(i*60), 50+float64(i)*0.1)
	}
	if r.State != StateCharging {
		t.Fatalf("want charging got %+v", r)
	}
}

func TestChargeTrackerSaneBound(t *testing.T) {
	p := &PackProfile{PackID: "p", Chemistry: "lfp"}
	tr := NewChargeTracker(p, nil)
	tr.Update(0, 50)
	if r := tr.Update(1, 999); r.State != StateUnknown {
		t.Fatalf("out-of-range should unknown: %+v", r)
	}
}

func TestGuessSpecAndDerive(t *testing.T) {
	g := GuessSpec(65.9, "", 0, 0.03)
	if len(g) == 0 {
		t.Fatal("no guess")
	}
	d := DeriveCells("lfp", 64, 0, 20)
	if !d.OK || d.Cells != 20 {
		t.Fatalf("%+v", d)
	}
	if e := DeriveCells("nope", 0, 0, 0); e.OK {
		t.Fatal("bad should fail")
	}
}

func TestChargeTrackerLFPFullDrop(t *testing.T) {
	p := &PackProfile{PackID: "p", Chemistry: "lfp", Cells: 20}
	tr := NewChargeTracker(p, DefaultChargeCfg())
	var r Reading
	// 从 67.8V 充电上升到 68.8V，再停充回落到 67.8V (约 1.45% 回落)
	for i := 0; i <= 10; i++ {
		r = tr.Update(float64(i*60), 67.8+float64(i)*0.1)
	}
	if r.State != StateCharging {
		t.Fatalf("want charging got %s (%s)", r.State, r.Reason)
	}
	for i := 11; i <= 15; i++ {
		r = tr.Update(float64(i*60), 67.8)
	}
	if r.State != StateFull {
		t.Fatalf("want full after 1.45%% LFP drop, got %s (%s, drop=%.4f)", r.State, r.Reason, r.Drop)
	}
}

func TestChargeTrackerFullDoesNotLatchForHours(t *testing.T) {
	p := &PackProfile{PackID: "p", Chemistry: "lfp", Cells: 20}
	tr := NewChargeTracker(p, DefaultChargeCfg())
	var r Reading
	for i := 0; i <= 10; i++ {
		r = tr.Update(float64(i*60), 67.8+float64(i)*0.1)
	}
	for i := 11; i <= 15; i++ {
		r = tr.Update(float64(i*60), 67.8)
	}
	if r.State != StateFull {
		t.Fatalf("want full, got %s (%s)", r.State, r.Reason)
	}
	// 充满后持续平坦，不再按旧的 6 小时锁存；超过默认 30 分钟应回到未充电。
	for i := 16; i <= 46; i++ {
		r = tr.Update(float64(i*60), 67.8)
	}
	if r.State != StateIdle {
		t.Fatalf("full should release after 30min flat hold, got %s (%s)", r.State, r.Reason)
	}
}
