package core

import (
	"strings"
	"testing"
	"time"

	"evwatch/internal/config"
)

func TestRideTrackerFlow(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/ride_state.json"
	cfg := RideConfig{Enabled: true, RideCurrent: 2.0, Silence: 600}
	tr := NewRideTracker(path, cfg)
	base := int64(1700000000)

	// 静止 0A：无事
	if got := tr.Feed(RideSample{TS: base, Current: 0, SOC: 50, Cap: 17, Volt: 65}, false); len(got) != 0 {
		t.Fatalf("idle should not push: %v", got)
	}
	// 待机 -0.17A 不算车启动
	if got := tr.Feed(RideSample{TS: base + 10, Current: -0.17, SOC: 50, Cap: 17, Volt: 65}, false); len(got) != 0 {
		t.Fatalf("standby should not start ride: %v", got)
	}
	// 放电 -6A → 车启动，不推
	if got := tr.Feed(RideSample{TS: base + 60, Current: -6, SOC: 50, Cap: 17, Volt: 65}, false); len(got) != 0 {
		t.Fatalf("ride start should not push: %v", got)
	}
	if st := rideLoad(path); !st.Riding || st.StartTS != base+60 || st.StartSOC != 50 {
		t.Fatalf("ride state wrong: %+v", st)
	}
	// 中间继续放电，电量变化
	if got := tr.Feed(RideSample{TS: base + 600, Current: -8, SOC: 46, Cap: 15.5, Volt: 63.5}, false); len(got) != 0 {
		t.Fatalf("mid ride should not push: %v", got)
	}
	// 停 300 秒 < 600：还没结束
	if got := tr.Feed(RideSample{TS: base + 900, Current: 0, SOC: 46, Cap: 15.5, Volt: 63.5}, false); len(got) != 0 {
		t.Fatalf("short silence should not end: %v", got)
	}
	// 静默满 600 秒 → 推汇总
	got := tr.Feed(RideSample{TS: base + 1210, Current: 0, SOC: 46, Cap: 15.5, Volt: 63.5}, false)
	if len(got) != 1 {
		t.Fatalf("expected ride end message, got %v", got)
	}
	for _, w := range []string{"【电池】本次行驶", "共 ", "电量 50% → 46%（耗 4%）", "耗电 1.50Ah", "度"} {
		if !strings.Contains(got[0], w) {
			t.Errorf("ride end missing %q:\n%s", w, got[0])
		}
	}
	if st := rideLoad(path); st.Riding {
		t.Fatalf("should reset after end: %+v", st)
	}
}

func TestRideTrackerEndsOnChargingConfirmAndDisabled(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/ride_state.json"
	tr := NewRideTracker(path, RideConfig{Enabled: true, RideCurrent: 2.0, Silence: 600})
	tr.Feed(RideSample{TS: 100, Current: -5, SOC: 30, Cap: 10, Volt: 64}, false)
	// charging=true 也立刻判车关闭
	got := tr.Feed(RideSample{TS: 130, Current: 3, SOC: 30, Cap: 10, Volt: 64}, true)
	if len(got) != 1 || !strings.Contains(got[0], "本次行驶") {
		t.Fatalf("charging should end ride: %v", got)
	}
	// 关闭功能：无消息、无状态
	off := NewRideTracker(dir+"/ride2.json", RideConfig{Enabled: false, RideCurrent: 2, Silence: 600})
	if got := off.Feed(RideSample{TS: 100, Current: -10, SOC: 30}, false); got != nil {
		t.Fatalf("disabled tracker should be silent: %v", got)
	}
}

func TestRideConfigDefaults(t *testing.T) {
	rc := RideConfigFromConfig(config.Default())
	if !rc.Enabled || rc.RideCurrent != 2.0 || rc.Silence != 600 {
		t.Fatalf("defaults wrong: %+v", rc)
	}
	c := config.Default()
	c.Watch.RideSilence = 300
	if rc := RideConfigFromConfig(c); rc.Silence != 300 {
		t.Fatalf("override ignored: %+v", rc)
	}
	_ = time.Now
}

func TestFeedResultAndExtractRidesFromSamples(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/ride_state.json"
	cfg := RideConfig{Enabled: true, RideCurrent: 2.0, Silence: 600}
	tr := NewRideTracker(path, cfg)

	base := int64(1700000000)
	if msgs, rec := tr.FeedResult(RideSample{TS: base, Current: -5, SOC: 80, Cap: 20, Volt: 66}, false); len(msgs) != 0 || rec != nil {
		t.Fatalf("start should not emit record: %v %+v", msgs, rec)
	}
	if msgs, rec := tr.FeedResult(RideSample{TS: base + 300, Current: -7, SOC: 75, Cap: 18.5, Volt: 65}, false); len(msgs) != 0 || rec != nil {
		t.Fatalf("mid should not emit record: %v %+v", msgs, rec)
	}
	msgs, rec := tr.FeedResult(RideSample{TS: base + 1000, Current: 0, SOC: 75, Cap: 18.5, Volt: 65}, false)
	if len(msgs) != 1 || rec == nil {
		t.Fatalf("expected end msg and record, got msgs=%v rec=%+v", msgs, rec)
	}
	if rec.StartTS != base || rec.EndTS != base+300 || rec.Duration != 300 || rec.UsedAh != 1.5 {
		t.Fatalf("unexpected record: %+v", rec)
	}

	samples := []RideHistorySample{
		{Sample: RideSample{TS: base, Current: -5, SOC: 80, Cap: 20, Volt: 66}},
		{Sample: RideSample{TS: base + 300, Current: -7, SOC: 75, Cap: 18.5, Volt: 65}},
		{Sample: RideSample{TS: base + 1000, Current: 0, SOC: 75, Cap: 18.5, Volt: 65}},
		{Sample: RideSample{TS: base + 2000, Current: -4, SOC: 74, Cap: 18.2, Volt: 64.8}},
		{Sample: RideSample{TS: base + 2120, Current: 3, SOC: 74, Cap: 18.2, Volt: 65.2}, Charging: true},
	}
	got := ExtractRidesFromSamples(samples, cfg)
	if len(got) != 2 {
		t.Fatalf("expected 2 extracted rides, got %d: %+v", len(got), got)
	}
	if got[0].Duration != 300 || got[1].StartTS != base+2000 {
		t.Fatalf("extracted rides mismatch: %+v", got)
	}
}
