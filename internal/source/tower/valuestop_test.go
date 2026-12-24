package tower

import "testing"

func TestValueStopBadRate(t *testing.T) {
	v := NewValueStop()
	v.MinMinutes = 5
	v.Confirm = 1
	b := &BattSample{SOC: 97, HasSOC: true}
	s := ValueSnap{OrderNum: "o", ElapsedS: 600, Cost: 1}
	if x := v.Feed(s, b); x != nil {
		t.Fatal("first sample no")
	}
	s.ElapsedS = 1200
	s.Cost = 2
	x := v.Feed(s, b)
	if x == nil || x.Source != "价值判停" {
		t.Fatalf("want value stop: %+v", x)
	}
}

func TestValueStopLowSOC(t *testing.T) {
	v := NewValueStop()
	v.MinMinutes = 0
	v.Confirm = 1
	b := &BattSample{SOC: 50, HasSOC: true}
	v.Feed(ValueSnap{OrderNum: "o", ElapsedS: 600, Cost: 1}, b)
	if x := v.Feed(ValueSnap{OrderNum: "o", ElapsedS: 1200, Cost: 2}, b); x != nil {
		t.Fatal("below min_soc must not stop")
	}
}
