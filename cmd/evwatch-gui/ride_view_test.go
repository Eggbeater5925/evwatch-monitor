package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/core"
)

func TestRideViewDisplaysActiveAndHistoricalRides(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.snap.Set(testSnapshot())

	now := time.Now().Unix()
	a.rideActive.Set(core.RideState{
		Riding:     true,
		StartTS:    now - 420,
		LastMoveTS: now,
		StartSOC:   85,
		LastSOC:    78,
		StartVolt:  66.2,
		LastVolt:   65.1,
	})
	a.rideRecords.Set([]core.RideRecord{
		{
			ID:        1,
			StartTS:   now - 3600,
			EndTS:     now - 2400,
			Duration:  1200,
			StartSOC:  90,
			EndSOC:    75,
			StartVolt: 66.8,
			EndVolt:   64.9,
			UsedAh:    3.6,
			UsedKWh:   0.24,
		},
		{
			ID:        2,
			StartTS:   now - 40*24*3600,
			EndTS:     now - 40*24*3600 + 600,
			Duration:  600,
			StartSOC:  60,
			EndSOC:    52,
			StartVolt: 64.0,
			EndVolt:   63.2,
			UsedAh:    1.9,
			UsedKWh:   0.12,
		},
	})

	tt := ui.NewTester(a.view, 980, 760)
	if err := tt.Click("骑行记录"); err != nil {
		t.Fatal(err)
	}
	// selectTab 会重新读盘，测内存态时再注入一次并刷帧
	a.rideActive.Set(core.RideState{
		Riding:     true,
		StartTS:    now - 420,
		LastMoveTS: now,
		StartSOC:   85,
		LastSOC:    78,
		StartVolt:  66.2,
		LastVolt:   65.1,
	})
	a.rideRecords.Set([]core.RideRecord{
		{
			ID: 1, StartTS: now - 3600, EndTS: now - 2400, Duration: 1200,
			StartSOC: 90, EndSOC: 75, StartVolt: 66.8, EndVolt: 64.9, UsedAh: 3.6, UsedKWh: 0.24,
			BatteryNo: "8903318636",
		},
		{
			ID: 2, StartTS: now - 40*24*3600, EndTS: now - 40*24*3600 + 600, Duration: 600,
			StartSOC: 60, EndSOC: 52, StartVolt: 53.0, EndVolt: 52.2, UsedAh: 1.9, UsedKWh: 0.12,
			BatteryNo: "BT104805030AXXN260723107",
		},
	})
	tt.Frame()

	for _, want := range []string{"正在骑行中", "手动结束", "已静默", "行程统计", "2 次", "历史行程（2 条）", "3.60 Ah", "全部电池", "电池 8636", "电池 3107"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in ride view: %q", want, tt.Texts())
		}
	}

	// 切换到「电池 3107」，应只显示该电池的 1 条记录
	if err := tt.Click("电池 3107"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("历史行程（1 条）") {
		t.Errorf("expected 1 ride for battery 3107, got %q", tt.Texts())
	}
	if err := tt.Click("全部电池"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// 切换到「近 7 天」，40 天前的记录应被过滤掉
	if err := tt.Click("近 7 天"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("历史行程（1 条）") {
		t.Errorf("expected 1 ride in last 7 days, got %q", tt.Texts())
	}

	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals in ride view: %v", u)
	}
}
