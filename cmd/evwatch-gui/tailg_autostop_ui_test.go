package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
	"evwatch/internal/core"
)

func TestTailgAutoStopPanelSwitchAndParams(t *testing.T) {
	c := sampleSourcesConfig()
	c.Batteries = []config.Battery{
		{ID: "b-1", Name: "小哈锂电 6445", Source: "xiaoha", BatteryNo: "8900000000"},
		{ID: "b-2", Name: "电池 2", Source: "tailg", AccountIDs: []string{"acc-1"}},
	}
	seedTempSourcesConfig(t, c)
	a := newApp()
	tt := ui.NewTester(a.view, 1100, 1500)

	if err := tt.Click("电池 2（台铃）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"台铃充满自动停桩", "保存自动停参数", "开启台铃充满自动停桩（开关即点即生效）", "自动停桩状态：未开启（不会自动结束任何充电桩订单）"} {
		if !tt.HasText(want) {
			t.Errorf("auto stop panel missing %q: %q", want, tt.Texts())
		}
	}

	// 默认未开启：配置里 auto_stop_enabled 不为 true
	cfg0, _ := config.Load(effectiveConfigPath())
	if core.TgAutoStopFromConfig(cfg0).Enabled {
		t.Fatal("auto stop should default to off")
	}

	// 点击开关 → 立即写入 config.json（无需点保存按钮）
	if err := tt.Click("开启台铃充满自动停桩（开关即点即生效）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cfg1, _ := config.Load(effectiveConfigPath())
	if !core.TgAutoStopFromConfig(cfg1).Enabled {
		t.Fatal("clicking switch should auto-save auto_stop_enabled=true immediately")
	}
	if !strings.Contains(a.tgAutoNote.Peek(), "已开启") {
		t.Fatalf("expected auto note feedback, got %q", a.tgAutoNote.Peek())
	}

	// 改参数点右上角保存；非法值拒绝
	a.tgAutoStopMin.Set("15")
	a.tgAutoStopConfirm.Set("3")
	if err := tt.Click("保存自动停参数"); err != nil {
		t.Fatal(err)
	}
	cfg2, _ := config.Load(effectiveConfigPath())
	sc := core.TgAutoStopFromConfig(cfg2)
	if sc.MinMinutes != 15 || sc.Confirm != 3 || !sc.Enabled {
		t.Fatalf("auto stop params not saved correctly: %+v", sc)
	}

	a.tgAutoStopConfirm.Set("1")
	a.saveTailgAutoStopParams()
	if !strings.Contains(a.tgAutoNote.Peek(), "保存失败") {
		t.Fatalf("invalid confirm should be rejected: %s", a.tgAutoNote.Peek())
	}

	// 再点一次开关关闭
	if err := tt.Click("开启台铃充满自动停桩（开关即点即生效）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	cfg3, _ := config.Load(effectiveConfigPath())
	if core.TgAutoStopFromConfig(cfg3).Enabled {
		t.Fatal("second click should turn auto stop off immediately")
	}
}
