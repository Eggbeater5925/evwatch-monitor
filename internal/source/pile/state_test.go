package pile

import "testing"

func TestPileStateFeed(t *testing.T) {
	p := NewPileState("", 180)
	s1 := &Snapshot{TS: 100, OrderID: "o1", Active: true, Power: 100}
	if out := p.Feed(s1); len(out) != 1 {
		t.Fatalf("start msg %v", out)
	}
	s2 := &Snapshot{TS: 200, OrderID: "o1", Active: false, EndType: "06"}
	if out := p.Feed(s2); len(out) != 1 {
		t.Fatalf("end msg %v", out)
	}
}
