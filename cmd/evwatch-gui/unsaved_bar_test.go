package main

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
)

func TestUnsavedBarBlocksSwitchThenSaveOrDiscard(t *testing.T) {
	c := sampleSourcesConfig()
	c.Batteries = []config.Battery{{ID: "b-1", Name: "小哈锂电", Source: "xiaoha", BatteryNo: "SN001"}}
	path := seedTempSourcesConfig(t, c)

	a := newApp()
	a.selectTab(tabIndex("数据源"))
	if a.isCurrentTabDirty() {
		t.Fatal("freshly loaded 数据源 should not be dirty")
	}

	d := a.srcDrafts["b-1"]
	if d == nil {
		t.Fatal("missing draft b-1")
	}
	d.name.Set("小哈锂电改名")
	if !a.isCurrentTabDirty() {
		t.Fatal("expected 数据源 to be dirty after editing battery name")
	}

	// 尝试切页：应被拦截并记录 pendingTab
	dashIdx := tabIndex("仪表盘")
	a.selectTab(dashIdx)
	if a.tab.Peek() != tabIndex("数据源") {
		t.Fatalf("expected tab switch to be blocked, got %q", tabLabels[a.tab.Peek()])
	}
	if a.pendingTab != dashIdx {
		t.Fatalf("expected pendingTab=%d, got %d", dashIdx, a.pendingTab)
	}

	// 放弃更改：应恢复原名并自动跳到目标页
	a.discardCurrentTabChanges()
	if a.tab.Peek() != dashIdx {
		t.Fatalf("expected switch to 仪表盘 after discard, got %q", tabLabels[a.tab.Peek()])
	}
	if got := a.srcDrafts["b-1"].name.Peek(); got != "小哈锂电" {
		t.Fatalf("expected reverted name 小哈锂电, got %q", got)
	}

	// 再次修改后点击「保存并应用」：应落盘并跳转
	a.selectTab(tabIndex("数据源"))
	a.srcDrafts["b-1"].name.Set("小哈新名")
	a.selectTab(tabIndex("设置"))
	if a.tab.Peek() != tabIndex("数据源") {
		t.Fatalf("expected blocked before save, got %q", tabLabels[a.tab.Peek()])
	}
	if !a.saveCurrentTabChanges() {
		t.Fatal("expected saveCurrentTabChanges to succeed")
	}
	if a.tab.Peek() != tabIndex("设置") {
		t.Fatalf("expected switch to 设置 after save, got %q", tabLabels[a.tab.Peek()])
	}
	saved, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Batteries[0].Name != "小哈新名" {
		t.Fatalf("expected saved name 小哈新名, got %q", saved.Batteries[0].Name)
	}
}

func TestUnsavedBarAppearsImmediatelyOnFirstVisitSettings(t *testing.T) {
	c := sampleSourcesConfig()
	seedTempSourcesConfig(t, c)

	a := newApp()
	tt := ui.NewTester(a.view, 393, 852)
	tt.Frame()

	// 首次进入设置页，此时 hourGuard 信号原本尚未初始化
	a.selectTab(tabIndex("设置"))
	tt.Frame()
	if tt.HasText("保存并应用") {
		t.Fatal("unsaved bar should be hidden before editing")
	}

	// 直接修改整点守卫最低电量：置顶栏必须立刻出现
	a.hgMinSOC.Set("95")
	tt.Frame()
	if !tt.HasText("保存并应用") || !tt.HasText("放弃") {
		t.Fatalf("expected unsaved bar to appear immediately on first edit in 设置, texts=%q", tt.Texts())
	}

	// 此时点击「返回引导」也必须被拦截，放弃后自动回到引导
	a.openGuide()
	if a.guideOpen.Peek() {
		t.Fatal("openGuide should be blocked when current tab has unsaved changes")
	}
	a.discardCurrentTabChanges()
	if !a.guideOpen.Peek() {
		t.Fatal("expected guide to open automatically after discarding unsaved changes")
	}
}
