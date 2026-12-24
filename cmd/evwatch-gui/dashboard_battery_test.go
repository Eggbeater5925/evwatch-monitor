package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
)

func TestDashboardSwitchesByBatteryBMSSource(t *testing.T) {
	c := sampleSourcesConfig()
	c.Batteries = []config.Battery{
		{ID: "b-1", Name: "小哈锂电 6445", Source: "xiaoha", BatteryNo: "8900000000", AccountIDs: []string{"acc-1"}},
		{ID: "b-2", Name: "电池 2", Source: "tailg", AccountIDs: []string{"acc-1"}},
	}
	seedTempSourcesConfig(t, c)
	a := newApp()
	sn := testSnapshot()
	sn.TVolt = 65.7
	sn.TTime = "2026-12-24 17:30:00"
	a.snap.Set(sn)
	tt := ui.NewTester(a.view, 980, 1200)

	hasVis := func(sub string) bool {
		for _, t := range tt.Texts() {
			if t == sub {
				return true
			}
		}
		return false
	}
	// 默认选中第一块（小哈）：显示 BMS SOC
	if !hasVis("BMS SOC") {
		t.Fatalf("default xiaoha card missing BMS SOC: %q", tt.Texts())
	}

	// 切到「电池 2（台铃）」按钮（禁止在点击回调中触发 refreshTailgOnline 真实网络——临时禁 token）
	// 选择器点击会触发在线刷新 goroutine（只读请求，失败也无碍），断言切到台铃电压卡片
	if err := tt.Click("电池 2（台铃）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if hasVis("BMS SOC") {
		t.Fatalf("after selecting tailg battery, xiaoha BMS SOC card still shown: %q", tt.Texts())
	}
	for _, want := range []string{"台铃电压 · 电池 2", "台铃电压策略", "65.70", "在线刷新台铃电压", "充电阶段"} {
		if !hasVis(want) {
			t.Errorf("tailg card missing %q: %q", want, tt.Texts())
		}
	}
	// 状态已持久化到配置 dash_battery_id
	saved, err := config.Load(effectiveConfigPath())
	if err != nil || saved.Str("ui", "dash_battery_id") != "b-2" {
		t.Fatalf("dash_battery_id not persisted: %q err=%v", saved.Str("ui", "dash_battery_id"), err)
	}

	// 策略面板保存写入 config.json
	if !hasVis("台铃电压充电策略 · 配置与校准") || !hasVis("保存并校准策略") {
		t.Fatalf("tailg strategy settings card not shown for tailg battery: %q", tt.Texts())
	}
	if err := tt.Click("磷酸铁锂"); err != nil {
		t.Fatal(err)
	}
	a.tgStrat.Interval.Set("300")
	a.tgStrat.Cells.Set("20")
	if err := tt.Click("保存并校准策略"); err != nil {
		t.Fatal(err)
	}
	savedAfter, err2 := config.Load(effectiveConfigPath())
	if err2 != nil || savedAfter.Src("tailg")["interval_sec"] != float64(300) {
		t.Fatalf("tailg strategy interval not saved to config: %+v err=%v", savedAfter.Src("tailg")["interval_sec"], err2)
	}

	// 切回小哈按钮恢复 SOC 卡
	if err := tt.Click("小哈锂电 6445（小哈）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !hasVis("BMS SOC") || !hasVis("54%") {
		t.Errorf("switch back to xiaoha card failed: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals after battery switch: %v", u)
	}
}

func TestEstimateTailgSOC(t *testing.T) {
	if v := estimateTailgSOC(73.0, 20, "lfp"); v != 100 {
		t.Errorf("73V lfp 20s should be 100, got %.1f", v)
	}
	mid := estimateTailgSOC(65.7, 20, "lfp")
	if mid < 30 || mid > 75 {
		t.Errorf("65.7V lfp 20s mid estimate out of range: %.1f", mid)
	}
	if estimateTailgSOC(54.6, 20, "lfp") >= mid {
		t.Error("estimate must be monotonic with voltage")
	}
}

func TestDashSourcesFullySeparatedOnMobile(t *testing.T) {
	c := sampleSourcesConfig()
	c.Batteries = []config.Battery{
		{ID: "b-1", Name: "小哈锂电 6445", Source: "xiaoha", BatteryNo: "8900000000", AccountIDs: []string{"acc-1"}},
		{ID: "b-2", Name: "电池 2", Source: "tailg", AccountIDs: []string{"acc-1"}},
	}
	seedTempSourcesConfig(t, c)
	a := newApp()
	sn := testSnapshot()
	sn.TVolt = 65.7
	sn.TTime = "2026-12-24 18:01:17"
	a.snap.Set(sn)
	tt := ui.NewTester(a.view, 360, 800)

	containsSub := func(sub string) bool {
		for _, txt := range tt.Texts() {
			if strings.Contains(txt, sub) {
				return true
			}
		}
		return false
	}

	// 小哈视图：只显示小哈内容，不出现台铃电压行与台铃策略配置
	for _, forbid := range []string{"台铃 TAILG", "台铃整车电压", "台铃电压充电策略"} {
		if containsSub(forbid) {
			t.Errorf("xiaoha view mixed %q: %q", forbid, tt.Texts())
		}
	}

	// 切到台铃
	if err := tt.Click("电池 2（台铃）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	// 电压与单位同行、无折行，字号紧凑
	rNum, okNum := tt.Find("65.70")
	rUnit, okUnit := tt.Find("V")
	if !okNum || !okUnit {
		t.Fatalf("tailg big voltage number/unit not found: %q", tt.Texts())
	}
	if rNum.Y > rUnit.Y+rUnit.H || rUnit.Y > rNum.Y+rNum.H || rUnit.X < rNum.X+rNum.W-2 {
		t.Errorf("voltage and unit V not on one line: num=%+v unit=%+v", rNum, rUnit)
	}
	if rNum.W > 130 {
		t.Errorf("voltage text still too wide/big on mobile: %+v", rNum)
	}

	// 台铃视图不混入小哈专属卡片与 BMS SOC 判据、桩侧订单、历史曲线
	for _, forbid := range []string{"BMS SOC", "自动停桩判据", "查询桩侧订单", "充电状态", "小哈扩展", "电压历史"} {
		if containsSub(forbid) {
			t.Errorf("tailg view mixed xiaoha content %q: %q", forbid, tt.Texts())
		}
	}
	// 台铃策略配置直接展示
	foundCfg := false
	for _, txt := range tt.Texts() {
		if txt == "台铃电压充电策略 · 配置与校准" {
			foundCfg = true
		}
	}
	if !foundCfg {
		t.Errorf("tailg strategy config missing on tailg view: %q", tt.Texts())
	}
}
