package huiming

import "testing"

func TestHmStateFeed(t *testing.T) {
	h := NewHmState("")
	out := h.Feed(&Snapshot{TS: 1, OrderID: "a", Active: true, Power: 100})
	if len(out) != 1 || !h.Active {
		t.Fatalf("start %v %+v", out, h)
	}
	out = h.Feed(&Snapshot{TS: 2, OrderID: "a", Active: false, RealMoney: 1.2, Energy: 0.5})
	if len(out) != 1 || h.Active || h.LastEndID != "a" {
		t.Fatalf("end %v %+v", out, h)
	}
}
