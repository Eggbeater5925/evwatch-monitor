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
