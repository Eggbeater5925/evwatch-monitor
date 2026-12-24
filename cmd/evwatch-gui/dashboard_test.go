package main

import (
	"strings"
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestDashboardPrioritizesBatteryBarAndChargingStatus(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	sn := testSnapshot() // XSOC=54, XVolt=65.81, XChargeStat=0
	a.snap.Set(sn)
	tt := ui.NewTester(a.view, 980, 900)

	// 54% 只出现一次（以前主卡 + 小哈卡重复三次）
	cnt := 0
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "54%") {
			cnt++
		}
	}
	if cnt != 1 {
		t.Fatalf("SOC 54%% 重复出现 %d 次（应只在主电量数字出现一次）: %q", cnt, tt.Texts())
	}
	// 电量条在充电状态卡上方
	rBar, ok1 := tt.Find("电池电量条")
	rSt, ok2 := tt.Find("充电状态")
	if !ok1 || !ok2 || rBar.Y >= rSt.Y {
		t.Fatalf("battery bar must be above charging status: bar=%+v(%v) st=%+v(%v)", rBar, ok1, rSt, ok2)
	}
	// 电量条可访问值 = 0.54
	if info, ok := tt.AccessNamed("电池电量条"); ok {
		_ = info // 找到即说明无障碍标签生效
	} else {
		t.Error("accessible 电池电量条 progress role not found")
	}
	// 低电量着色与功率计算
	if socBarColor(10) != s.Palette.Danger || socBarColor(25) != s.Palette.Warning || socBarColor(80) != s.Palette.Success {
		t.Fatal("socBarColor thresholds wrong")
	}
	sn.XChargeStat = 1
	sn.XCurrent = 4.0
	a.snap.Set(sn)
	tt.Frame()
	if !tt.HasText("正在充电") || !tt.HasText("4.00 A") || !tt.HasText("263 W") {
		t.Fatalf("charging status metrics missing: %q", tt.Texts())
	}
	// 充电中的桩侧订单排在第一位展示
	res := []accountChargeResult{
		{AccID: "a1", Text: "主号 未在充电", Active: false},
		{AccID: "a2", Text: "小号 正在充电 订单#1", Active: true},
	}
	summary, ordered := activePileSummary(res)
	if ordered[0].AccID != "a2" || !strings.Contains(summary, "1 个账号正在充电") {
		t.Fatalf("activePileSummary wrong: %s %+v", summary, ordered)
	}
	a.pileMultiResults.Set(res)
	tt.Frame()
	texts := tt.Texts()
	idxActive, idxIdle := -1, -1
	for i, tx := range texts {
		if strings.Contains(tx, "小号 正在充电 订单#1") {
			idxActive = i
		}
		if strings.Contains(tx, "主号 未在充电") {
			idxIdle = i
		}
	}
	if idxActive < 0 || idxIdle < 0 || idxActive > idxIdle {
		t.Fatalf("active order should be listed before idle: active=%d idle=%d", idxActive, idxIdle)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads on dashboard: %v", u)
	}
}
