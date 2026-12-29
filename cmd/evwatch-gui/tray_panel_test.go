package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
	"evwatch/internal/core"
)

func TestTrayPanelViewShowsSnapshotAndActions(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.snap.Set(testSnapshot())
	tt := ui.NewTester(a.trayPanelView, trayPanelW, 500)
	for _, want := range []string{
		"evwatch 电巡", "小哈锂电 6445", "54%", "65.81 V", "未充电",
		"我的电池", "打开主窗口", "立即刷新", "退出",
	} {
		if !tt.HasText(want) {
			t.Errorf("tray panel missing %q: %q", want, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("tray panel signals read outside a binding: %v", u)
	}
	tt.SetVibrancy(true)
	if img := tt.Image(); img.Pix[img.PixOffset(4, 4)+3] != 0 {
		t.Error("over the macOS popover material the panel should not draw an opaque background")
	}
}

func TestTrayPanelViewEmptySnapshot(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.snap.Set(snapshot{})
	tt := ui.NewTester(a.trayPanelView, trayPanelW, 300)
	if !tt.HasText("还没有电池数据，点「立即刷新」获取") {
		t.Errorf("empty tray panel missing hint: %q", tt.Texts())
	}
}

func TestTrayPanelTailgSummaryUsesTailgVoltageNotXiaohaSnapshot(t *testing.T) {
	c := sampleSourcesConfig()
	c.Batteries = append(c.Batteries, config.Battery{ID: "b-2", Name: "电池 2", Source: "tailg"})
	seedTempSourcesConfig(t, c)
	a := newApp()
	a.snap.Set(testSnapshot())
	a.dashBattID.Set("b-2")
	a.tgDash.Set(tgDashSummary{Has: true, R: core.Reading{State: core.StateIdle, Reason: "没有上升迹象"}})
	tt := ui.NewTester(a.trayPanelView, trayPanelW, 500)
	for _, want := range []string{"台铃电压 · 电池 2", "65.90", "充电阶段", "未充电"} {
		if !tt.HasText(want) {
			t.Errorf("tailg tray summary missing %q: %q", want, tt.Texts())
		}
	}
	// 列表里两块电池各自的读数都直接显示，不必先切换。
	for _, want := range []string{"小哈 · SOC 54% · 65.81 V", "台铃 · 65.90 V"} {
		if !tt.HasText(want) {
			t.Errorf("battery list should show every battery's own reading: missing %q: %q", want, tt.Texts())
		}
	}
	// 台铃摘要本身不能带小哈的字段。
	stt := ui.NewTester(func() { ui.Dynamic(func() { a.trayPanelTailgSummary(testSnapshot(), "电池 2") }) }, trayPanelW, 400)
	for _, forbid := range []string{"54%", "65.81", "BMS 报告", "剩余容量", "预估续航"} {
		if stt.HasText(forbid) {
			t.Errorf("tailg tray summary should not show xiaoha field %q: %q", forbid, stt.Texts())
		}
	}
}
