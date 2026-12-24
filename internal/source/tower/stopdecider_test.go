package tower

import "testing"

func TestStopDeciderBatteryStatus(t *testing.T) {
	d := NewStopDecider()
	p := PileSample{OrderNum: "o1", Current: 5, HasCurrent: true, ElapsedS: 300}
	b := &BattSample{SOC: 60, HasSOC: true, Status: "1", ReportTS: 1}
	if v := d.Feed(p, b); v != nil {
		t.Fatalf("charged should keep going: %+v", v)
	}
	b2 := &BattSample{SOC: 65, HasSOC: true, Status: "0", ReportTS: 2}
	if v := d.Feed(p, b2); v != nil {
		t.Fatal("one sample should not confirm")
	}
	v := d.Feed(p, &BattSample{SOC: 65, HasSOC: true, Status: "0", ReportTS: 3})
	if v == nil || v.Source != "电池端" {
		t.Fatalf("want stop: %+v", v)
	}
}

func TestStopDeciderWarmup(t *testing.T) {
	d := NewStopDecider()
	p := PileSample{OrderNum: "o2", Current: 5, HasCurrent: true, ElapsedS: 30}
	b := &BattSample{SOC: 100, HasSOC: true, Status: "0", ReportTS: 1}
	if v := d.Feed(p, b); v != nil {
		t.Fatal("warmup should block")
	}
}
