package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestHistoryChartHoverSelectsPointAndLeavesClear(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	hs := make([]historyPoint, 50)
	base := time.Now().Add(-24 * time.Hour).Unix()
	for i := range hs {
		hs[i] = historyPoint{TS: base + int64(i)*1200, Volt: 63.5 + float64(i%10)*0.3}
	}
	a.hist.Set(hs)
	tt := ui.NewTester(a.view, 980, 1100)
	tt.Frame()

	inf, ok := tt.AccessNamed("小哈电压历史（近 24 小时）")
	if !ok || inf.Bounds.W == 0 {
		t.Fatalf("chart area not found: ok=%v", ok)
	}
	b := inf.Bounds
	// 悬停到绘图区中部：应选中一个点，读数行显示 选中：时间 · 电压
	tt.MoveTo(ui.Point{X: b.X + b.W*0.5, Y: b.Y + b.H*0.5})
	tt.Frame()
	idx := a.histSel.Peek()
	if idx < 0 || idx >= len(hs) {
		t.Fatalf("hover did not select point: idx=%d", idx)
	}
	joined := strings.Join(tt.Texts(), " ")
	if !strings.Contains(joined, "选中：") || !strings.Contains(joined, formatHistoryPoint(hs[idx])) {
		t.Errorf("readout line not showing selected point info: %q", joined)
	}

	// 移出图表区域：选择应清除，提示行恢复说明文字
	tt.MoveTo(ui.Point{X: 2, Y: 2})
	tt.Frame()
	if a.histSel.Peek() != -1 {
		t.Errorf("pointer leave did not clear selection: idx=%d", a.histSel.Peek())
	}
}

func TestHistoryChartKeyboardSelection(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	hs := make([]historyPoint, 20)
	base := time.Now().Add(-24 * time.Hour).Unix()
	for i := range hs {
		hs[i] = historyPoint{TS: base + int64(i)*3600, Volt: 65.0 + float64(i)*0.1}
	}
	a.hist.Set(hs)
	tt := ui.NewTester(func() {
		ui.Column().Style().Children(func() { a.historyCard() })
	}, 700, 400)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	// Tab 聚焦到图表后按方向右键：第一点 0 → 再按到 1
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	idx1 := a.histSel.Peek()
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	idx2 := a.histSel.Peek()
	if idx1 < 0 || idx2 != idx1+1 {
		t.Fatalf("keyboard navigation failed: idx1=%d idx2=%d", idx1, idx2)
	}
}

func TestHistoryChartPressDragMovesSelection(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	hs := make([]historyPoint, 40)
	base := time.Now().Add(-24 * time.Hour).Unix()
	for i := range hs {
		hs[i] = historyPoint{TS: base + int64(i)*1800, Volt: 64.0 + float64(i)*0.05}
	}
	a.hist.Set(hs)
	tt := ui.NewTester(func() { ui.Column().Style().Children(func() { a.historyCard() }) }, 800, 450)
	tt.Frame()
	inf, ok := tt.AccessNamed("小哈电压历史（近 24 小时）")
	if !ok {
		t.Fatal("plot area label not found")
	}
	b := inf.Bounds
	start := ui.Point{X: b.X + b.W*0.2, Y: b.Y + b.H*0.5}
	tt.PressButton(start, 0, 1)
	tt.MoveTo(ui.Point{X: b.X + b.W*0.8, Y: start.Y}) // 按住滑到右侧
	tt.Frame()
	idxDrag := a.histSel.Peek()
	tt.ReleaseButton(start, 0)
	tt.Frame()
	if idxDrag < 20 {
		t.Fatalf("press-drag to right side did not select later points: idx=%d", idxDrag)
	}
}
