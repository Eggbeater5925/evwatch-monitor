package main

import (
	"testing"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestGuideOpenNavigateAndProgress(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	tt := ui.NewTester(a.view, 980, 1200)
	// 桌面侧边栏底部「新手引导」入口
	if err := tt.Click("新手引导"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"新手引导 · 四步上手", "第 1 步 · 登录平台账号", "第 2 步 · 绑定电池与充电账号", "第 3 步 · 验证码自动续签", "第 4 步 · 配置推送通知", "系统权限清单", "常见问题速查"} {
		if !tt.HasText(want) {
			t.Errorf("guide missing %q: %q", want, tt.Texts())
		}
	}
	// 切换查看各平台权限清单
	for _, tab := range []string{"iOS", "Android", "Windows"} {
		if err := tt.Click(tab); err != nil {
			t.Errorf("click %s tab: %v", tab, err)
		}
	}
	// 点「去登录中心」自动关闭引导并跳到登录中心
	if err := tt.Click("去登录中心"); err != nil {
		t.Fatal(err)
	}
	if a.guideOpen.Peek() || a.tab.Peek() != tabIndex("登录中心") {
		t.Fatalf("guide jump failed: open=%v tab=%d", a.guideOpen.Peek(), a.tab.Peek())
	}
	if !tt.HasText("← 返回引导") {
		t.Fatalf("expected return-to-guide button after jumping from guide: %q", tt.Texts())
	}
	if err := tt.Click("← 返回引导"); err != nil {
		t.Fatal(err)
	}
	if !a.guideOpen.Peek() {
		t.Fatalf("expected guide to reopen after clicking return button")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals on guide: %v", u)
	}
}

func TestMobileGuideEntryAndBannerDismiss(t *testing.T) {
	c := sampleSourcesConfig()
	c.Src("xiaoha")["token"] = "" // 模拟全新未登录小哈
	c.Src("xiaoha")["ticket"] = ""
	c.Src("ui")["guide_dismissed"] = ""
	seedTempSourcesConfig(t, c)
	a := newApp()
	tt := ui.NewTester(a.view, 360, 800)
	if !tt.HasText("第一次使用？按 4 步配好电池、充电与推送") {
		t.Fatalf("first-run banner missing on fresh install: %q", tt.Texts())
	}
	openDrawerForTest(t, tt)
	if err := tt.Click("新手引导"); err != nil {
		t.Fatal(err)
	}
	if !a.guideOpen.Peek() || !tt.HasText("新手引导 · 四步上手") {
		t.Fatal("mobile 引导 button did not open guide")
	}
	if err := tt.Click("完成，开始使用"); err != nil {
		t.Fatal(err)
	}
	// 点「不再提示」后横幅不再出现
	if err := tt.Click("不再提示"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("第一次使用？按 4 步配好电池、充电与推送") {
		t.Error("banner still shown after dismiss")
	}
}

func TestBrandThemeUniformAccent(t *testing.T) {
	blue := s.Hex("#2563EB")
	if appLightTheme.Accent != blue || appLightTheme.InactiveAccent != blue {
		t.Fatalf("light theme accent mismatch")
	}
}
