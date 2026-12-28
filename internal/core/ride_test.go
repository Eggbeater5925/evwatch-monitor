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
	tr := NewRideTracker(path, RideConfig{Enabled: true, RideCurrent: 2.0, Silence: 600, ChargeEndHold: 180})
	tr.Feed(RideSample{TS: 100, Current: -5, SOC: 30, Cap: 10, Volt: 64}, false)
	// 短暂 charging=true（如动能回收）不立刻结束骑行
	if got := tr.Feed(RideSample{TS: 130, Current: 3, SOC: 30, Cap: 10, Volt: 64}, true); len(got) != 0 {
		t.Fatalf("short charging should not end ride: %v", got)
	}
	// 连续充电满 180 秒且无放电，确认停车插枪充电并结束骑行
	got := tr.Feed(RideSample{TS: 310, Current: 8, SOC: 31, Cap: 10.2, Volt: 65}, true)
	if len(got) != 1 || !strings.Contains(got[0], "本次行驶") {
		t.Fatalf("sustained charging should end ride: %v", got)
	}
	// 关闭功能：无消息、无状态
	off := NewRideTracker(dir+"/ride2.json", RideConfig{Enabled: false, RideCurrent: 2, Silence: 600})
	if got := off.Feed(RideSample{TS: 100, Current: -10, SOC: 30}, false); got != nil {
		t.Fatalf("disabled tracker should be silent: %v", got)
	}
}

func TestRideTrackerContinuesAcrossRegen(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/ride_state.json"
	tr := NewRideTracker(path, RideConfig{Enabled: true, RideCurrent: 2.0, Silence: 600, ChargeEndHold: 180})

	// 1. 起步放电
	if msgs, rec := tr.FeedResult(RideSample{TS: 1000, Current: -8, SOC: 80, Cap: 20.0, Volt: 66}, false); len(msgs) != 0 || rec != nil {
		t.Fatalf("start should not end: %v %+v", msgs, rec)
	}
	// 2. 途中动能回收（正电流 + charging=true）持续 80 秒，不应打断骑行
	if msgs, rec := tr.FeedResult(RideSample{TS: 1120, Current: 6, SOC: 80, Cap: 20.0, Volt: 66.2}, true); len(msgs) != 0 || rec != nil {
		t.Fatalf("regen start should not end: %v %+v", msgs, rec)
	}
	if msgs, rec := tr.FeedResult(RideSample{TS: 1200, Current: 12, SOC: 81, Cap: 20.2, Volt: 66.5}, true); len(msgs) != 0 || rec != nil {
		t.Fatalf("regen mid should not end: %v %+v", msgs, rec)
	}
	// 3. 恢复放电，无缝续接同一段骑行
	if msgs, rec := tr.FeedResult(RideSample{TS: 1260, Current: -7, SOC: 78, Cap: 19.5, Volt: 65.4}, false); len(msgs) != 0 || rec != nil {
		t.Fatalf("resume discharge should not end: %v %+v", msgs, rec)
	}
	if st := rideLoad(path); !st.Riding || st.StartTS != 1000 || st.ChargeSince != 0 {
		t.Fatalf("expected continuous ride with cleared ChargeSince, got %+v", st)
	}
	// 4. 停车插枪充电持续满 180 秒，结算为完整的一段骑行（EndTS 取最后一次放电点 1260）
	if msgs, rec := tr.FeedResult(RideSample{TS: 1500, Current: 10, SOC: 78, Cap: 19.5, Volt: 66.0}, true); len(msgs) != 0 || rec != nil {
		t.Fatalf("charge start should wait hold window: %v %+v", msgs, rec)
	}
	msgs, rec := tr.FeedResult(RideSample{TS: 1680, Current: 10, SOC: 79, Cap: 19.8, Volt: 66.2}, true)
	if len(msgs) != 1 || rec == nil {
		t.Fatalf("expected single ride end after sustained charge, got msgs=%v rec=%+v", msgs, rec)
	}
	if rec.StartTS != 1000 || rec.EndTS != 1260 || rec.Duration != 260 {
		t.Fatalf("unexpected merged ride record: %+v", rec)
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
		{Sample: RideSample{TS: base + 2300, Current: 8, SOC: 75, Cap: 18.4, Volt: 65.5}, Charging: true},
	}
	got := ExtractRidesFromSamples(samples, cfg)
	if len(got) != 2 {
		t.Fatalf("expected 2 extracted rides, got %d: %+v", len(got), got)
	}
	if got[0].Duration != 300 || got[1].StartTS != base+2000 {
		t.Fatalf("extracted rides mismatch: %+v", got)
	}
}

func TestRideTrackerFinishIfIdleAndFinishNow(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/ride_state.json"
	cfg := RideConfig{Enabled: true, RideCurrent: 2.0, Silence: 600}
	tr := NewRideTracker(path, cfg)

	base := int64(1700000000)
	tr.FeedResult(RideSample{TS: base, Current: -6, SOC: 90, Cap: 20, Volt: 66}, false)
	tr.FeedResult(RideSample{TS: base + 300, Current: -7, SOC: 85, Cap: 18.8, Volt: 65}, false)

	// 未满静默阈值时不结算
	if msgs, rec := tr.FinishIfIdle(base + 800); len(msgs) != 0 || rec != nil {
		t.Fatalf("should not finish before silence threshold: msgs=%v rec=%+v", msgs, rec)
	}
	// 超过静默阈值（即使无新采样）应按 LastMoveTS 结算并重置状态
	msgs, rec := tr.FinishIfIdle(base + 900)
	if len(msgs) != 1 || rec == nil {
		t.Fatalf("expected FinishIfIdle to settle ride: msgs=%v rec=%+v", msgs, rec)
	}
	if rec.StartTS != base || rec.EndTS != base+300 || rec.Duration != 300 {
		t.Fatalf("unexpected settled record: %+v", rec)
	}
	if st := rideLoad(path); st.Riding {
		t.Fatalf("expected reset after FinishIfIdle, got %+v", st)
	}

	// 手动结束当前骑行
	tr.FeedResult(RideSample{TS: base + 2000, Current: -5, SOC: 80, Cap: 17.5, Volt: 64.5}, false)
	tr.FeedResult(RideSample{TS: base + 2120, Current: -6, SOC: 78, Cap: 17.0, Volt: 64.2}, false)
	msgs, rec = tr.FinishNow()
	if len(msgs) != 1 || rec == nil || rec.Duration != 120 {
		t.Fatalf("expected FinishNow to settle ride: msgs=%v rec=%+v", msgs, rec)
	}
	if st := rideLoad(path); st.Riding {
		t.Fatalf("expected reset after FinishNow, got %+v", st)
	}
}

func TestRideTrackerStartsOnSOCDropDuringLowCurrentPoll(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/ride_state.json"
	tr := NewRideTracker(path, RideConfig{Enabled: true, RideCurrent: 2.0, Silence: 600})

	base := int64(1700000000)
	// 8:37 静止基线 98%
	if msgs, _ := tr.FeedResult(RideSample{TS: base, Current: -0.17, SOC: 98, Cap: 24.0, Volt: 66.2}, false); len(msgs) != 0 {
		t.Fatalf("idle should not push")
	}
	// 正常待机 -0.17A 掉 1%（或 0.2Ah）：不应误判为骑行
	tr.FeedResult(RideSample{TS: base + 120, Current: -0.17, SOC: 97, Cap: 23.8, Volt: 66.0}, false)
	if st := rideLoad(path); st.Riding {
		t.Fatalf("standby 1%% drop must not start ride: %+v", st)
	}
	// 8:40 轮询时刚好滑行/等灯电流只有 -0.8A（未达 -2A），但电量已降到 96% → 应识别出骑行并回溯到基线点
	tr.FeedResult(RideSample{TS: base + 180, Current: -0.8, SOC: 96, Cap: 23.5, Volt: 65.5}, false)
	st := rideLoad(path)
	if !st.Riding {
		t.Fatalf("expected riding on SOC drop, got %+v", st)
	}
	if st.StartTS != base || st.StartSOC != 98 {
		t.Fatalf("expected StartTS anchored to ref (%d, 98%%), got StartTS=%d StartSOC=%.0f", base, st.StartTS, st.StartSOC)
	}
}
