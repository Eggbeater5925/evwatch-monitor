package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestDashboardButtonRowNoBlankBandsAfterOnlineRefresh(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.snap.Set(testSnapshot())
	a.xNote.Set("在线刷新成功: 65.84 V · 数据时间 12-24 15:30:00")
	tt := ui.NewTester(a.view, 360, 800)

	rVolt, ok1 := tt.Find("电压 65.81 V · 电池 小哈锂电 6445")
	rBtn, ok2 := tt.Find("在线刷新电量/充电")
	if !ok1 || !ok2 {
		t.Fatalf("nodes not found: volt=%v btn=%v texts=%q", ok1, ok2, tt.Texts())
	}
	gapAbove := rBtn.Y - (rVolt.Y + rVolt.H)
	t.Logf("button top - volt bottom = %.1f px (btnY=%.1f voltBottom=%.1f)", gapAbove, rBtn.Y, rVolt.Y+rVolt.H)
	if gapAbove > 35 {
		t.Errorf("blank band above buttons too tall: %.1f px", gapAbove)
	}
	// 按钮之间也不应横向溢出卡片
	if rRep, okR := tt.Find("BMS 报告：12-24 11:18:10（BMS 11:12:35）"); okR {
		// xNote 占一行（约15px），按钮底到报告顶间距应在正常范围内（<40px，没有额外空带）
		gapBelow := rRep.Y - (rBtn.Y + rBtn.H)
		t.Logf("below-button gap = %.1f px", gapBelow)
		if gapBelow > 40 {
			t.Errorf("blank band below buttons too tall: %.1f px", gapBelow)
		}
	}
	if rBtn.X < 0 || rBtn.W > 360 {
		t.Errorf("button out of window: %+v", rBtn)
	}
}
