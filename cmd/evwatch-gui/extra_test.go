package main

import (
	"testing"

	"evwatch/internal/config"

	"github.com/egoist/mygo/ui"
)

func TestXiaohaExtraTab(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.snap.Set(testSnapshot())
	a.cells.Set([]float64{3.28, 3.29, 3.27, 3.30})
	tt := ui.NewTester(a.view, 980, 900)
	if err := tt.Click("电池扩展"); err != nil {
		t.Fatal(err)
	}
	// 默认显示单体电压面板，不显示限流/GPS 面板（避免一坨）
	for _, want := range []string{"电池扩展 · 小哈智电", "单体电压", "充电限流", "定位与工具", "共 4 串", "刷新小哈电池数据"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("保存限流") || tt.HasText("最近定位") {
		t.Errorf("unselected sub-panel should be hidden: %q", tt.Texts())
	}
	// 切到充电限流子页
	if err := tt.Click("充电限流"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("保存限流") || tt.HasText("刷新小哈电池数据") {
		t.Errorf("limit sub-tab not switched cleanly: %q", tt.Texts())
	}
	// 切到定位工具子页：坐标脱敏隐藏
	if err := tt.Click("定位与工具"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("最近定位") || tt.HasText("保存限流") {
		t.Errorf("gps sub-tab not switched cleanly: %q", tt.Texts())
	}
	a.gps.Set(gpsPoint{Loaded: true, Address: "深圳市南山区", Lat: 22.53332, Lng: 113.93041, Time: "12-24 14:00:00"})
	tt.Frame()
	if tt.HasText("22.53332") {
		t.Error("exact coordinates leaked while privacy on")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked on 电池扩展: %v", u)
	}
}

func TestSourcesTab(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.snap.Set(testSnapshot())
	tt := ui.NewTester(a.view, 980, 1200)
	if err := tt.Click("数据源"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"数据源 · 电池绑定", "我的电池", "小哈锂电 6445", "编辑电池", "保存这块电池", "中国铁塔"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q", want)
		}
	}
	// 账号管理（备注/主用/删除）只在登录中心，数据源页不重复出现
	if tt.HasText("保存备注") || tt.HasText("设为主用") {
		t.Errorf("account management UI leaked into 数据源 page: %q", tt.Texts())
	}
	if err := tt.Click("管理/登录账号"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("充电账号管理") || !tt.HasText("改名") {
		t.Errorf("account management not found on 登录中心: %q", tt.Texts())
	}
	for _, gone := range []string{"单车模式", "车辆 → 电池 → 充电桩", "新增车辆"} {
		if tt.HasText(gone) {
			t.Errorf("old confusing UI still present: %q", gone)
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside a binding: %v", u)
	}
}

func TestPileTab(t *testing.T) {
	c := sampleSourcesConfig()
	c.Accounts = []config.Account{{ID: "acc-tower", Name: "主号", Platform: "tower", Mobile: "13800138000"}}
	seedTempSourcesConfig(t, c)
	a := newApp()
	a.snap.Set(testSnapshot())
	tt := ui.NewTester(a.view, 980, 720)
	if err := tt.Click("充电桩"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"充电桩订单", "刷新充电状态", "中国铁塔"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q", want)
		}
	}
}
