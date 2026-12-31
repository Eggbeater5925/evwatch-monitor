package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
	"evwatch/internal/source/sczx"
)

func TestSczxRegisteredAsBmsSource(t *testing.T) {
	if !containsStr(bmsSources, "sczx") {
		t.Fatalf("bmsSources missing sczx: %v", bmsSources)
	}
	if got := bmsSourceLabel("sczx"); got != "闪充智行（BMS 电量/电流/状态）" {
		t.Fatalf("bmsSourceLabel(sczx) = %q", got)
	}
	if got := trayPanelSourceName("sczx"); got != "闪充智行" {
		t.Fatalf("trayPanelSourceName(sczx) = %q", got)
	}
}

func TestBmsStatusHelpersUseSczxRawStatus(t *testing.T) {
	cases := []struct {
		raw   int
		text  string
		label string
	}{
		{0, "空闲中", "空闲中"},
		{1, "充电中", "充电中"},
		{2, "待机中", "待机中"},
		{-1, "离线中", "离线中"},
	}
	for _, tc := range cases {
		sn := snapshot{XSource: "sczx", XStatusRaw: tc.raw, XStatusText: sczx.StatusText(tc.raw), XChargeStat: 0}
		if tc.raw == 1 {
			sn.XChargeStat = 1
		}
		if got := bmsStatusTitle(sn); got != tc.text {
			t.Errorf("bmsStatusTitle status=%d = %q, want %q", tc.raw, got, tc.text)
		}
		if got := bmsChargeLabel(sn); got != tc.label {
			t.Errorf("bmsChargeLabel status=%d = %q, want %q", tc.raw, got, tc.label)
		}
	}
	// Real discharge current (>=0.05A) still shows the raw BMS 放电中 state.
	for _, cur := range []float64{0.05, -0.06, 2.0} {
		sn := snapshot{XSource: "sczx", XStatusRaw: 2, XStatusText: "放电中", XCurrent: cur}
		if got := bmsStatusTitle(sn); got != "放电中" {
			t.Errorf("current=%v title=%q, want 放电中", cur, got)
		}
	}
	if got := sczxStatusLabel(2, -0.049, "放电中"); got != "待机中" {
		t.Errorf("negative small current label=%q", got)
	}
	// Existing xiaoha fallback must not change.
	x := snapshot{XChargeStat: 1}
	if bmsStatusTitle(x) != "正在充电" || bmsChargeLabel(x) != "充电中" {
		t.Fatalf("xiaoha labels changed: %q / %q", bmsStatusTitle(x), bmsChargeLabel(x))
	}
}

func TestSaveSczxBatteryPersistsSourceSNToken(t *testing.T) {
	c := sampleSourcesConfig()
	c.Batteries = []config.Battery{{ID: "b-1", Name: "闪充智行电池", Source: "sczx", BatteryNo: "OLD-SN"}}
	c.Src("sczx")["token"] = "old-token"
	path := seedTempSourcesConfig(t, c)
	a := newApp()
	d := a.srcDrafts["b-1"]
	if d == nil {
		t.Fatal("missing battery draft")
	}
	d.source.Set("sczx")
	d.sourceAccID.Set("sczx-primary")
	d.batteryNo.Set("BT000000000000000000000001")
	a.saveSourceBattery("b-1")
	saved, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Batteries) != 1 || saved.Batteries[0].Source != "sczx" ||
		saved.Batteries[0].SourceAccountID != "sczx-primary" ||
		saved.Batteries[0].BatteryNo != "BT000000000000000000000001" {
		t.Fatalf("saved battery = %+v", saved.Batteries)
	}
	// token 归「登录中心」管理，保存电池时不得清空或覆盖已有 token
	if got := saved.Str("sczx", "token"); got != "old-token" {
		t.Fatalf("saved token = %q, want old-token preserved", got)
	}
}

func TestSczxExtraViewRendersAllPanels(t *testing.T) {
	c := sampleSourcesConfig()
	c.Batteries = append(c.Batteries, config.Battery{ID: "b-sc", Name: "闪充智行电池", Source: "sczx", BatteryNo: "BT000000000000000000000001"})
	c.Src("sczx")["token"] = "tok"
	seedTempSourcesConfig(t, c)
	a := newApp()
	sn := snapshot{OK: true, XSource: "sczx", XBatteryNo: "BT000000000000000000000001", XBmsSn: "BMS00000000000000000001",
		XBatteryID: 100001, XProviderID: 2, XBmsType: 1, XVolt: 53.2, XSOC: 70, XStatusRaw: 2, XStatusText: "放电中", XOnline: true}
	a.snap.Set(sn)
	a.dashBattID.Set("b-sc")
	a.cells.Set([]float64{3.327, 3.328, 3.329, 3.330})
	sczxExtra.tab.Set(0)
	t.Cleanup(func() {
		sczxExtra.tab.Set(0)
		sczxExtra.pending.Set("")
		sczxExtra.pendingLabel.Set("")
	})
	tt := ui.NewTester(a.view, 980, 1700)
	if err := tt.Click("电池扩展"); err != nil {
		t.Fatalf("click 电池扩展: %v", err)
	}
	if !tt.HasText("电池扩展 · 闪充智行") || !tt.HasText("共 4 节") || !tt.HasText("最高 3.330V") {
		t.Fatalf("sczx cells panel missing texts: %v", tt.Texts())
	}
	for i, want := range []string{"蜂鸣器 / 寻车", "低电量提醒（微信订阅配置）", "最近定位"} {
		sczxExtra.tab.Set(i + 1)
		tt.Frame()
		if !tt.HasText(want) {
			t.Errorf("sczx tab %d missing %q", i+1, want)
		}
	}
	sczxExtra.tab.Set(1)
	tt.Frame()
	if !tt.HasText("关闭充放电功能") || !tt.HasText("重新启动充放电功能") {
		t.Errorf("sczx MOS actions missing: %v", tt.Texts())
	}
}

func TestMapURLForPlatforms(t *testing.T) {
	if got := mapURLFor("darwin", 22.5, 113.9, "我的电池"); !strings.HasPrefix(got, "https://uri.amap.com/marker?position=113.900000,22.500000&name=") || !strings.Contains(got, "%E6%88%91%E7%9A%84%E7%94%B5%E6%B1%A0") {
		t.Errorf("desktop map URL = %q", got)
	}
	if got := mapURLFor("ios", 22.5, 113.9, "battery"); !strings.HasPrefix(got, "maps://?ll=22.500000,113.900000&q=battery") {
		t.Errorf("ios map URL = %q", got)
	}
	if got := mapURLFor("android", 22.5, 113.9, "battery"); !strings.HasPrefix(got, "geo:22.500000,113.900000?q=22.500000,113.900000(battery)") {
		t.Errorf("android map URL = %q", got)
	}
	if got := mapURLFor("android", 22.5, 113.9, "小哈锂电 6445"); got != "geo:22.500000,113.900000?q=22.500000,113.900000(小哈锂电 6445)" {
		t.Errorf("android map URL should keep UTF-8 label unescaped, got %q", got)
	}
}
