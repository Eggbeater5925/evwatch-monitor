package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
)

func testSnapshot() snapshot {
	s := snapshot{
		OK: true, XVolt: 65.81, XSOC: 54, XCurrent: 0, XChargeStat: 0,
		XRemain: "24.30Ah", XEndurance: "52km", XBatteryNo: "8900000000",
		XReport: "12-24 11:18:10（BMS 11:12:35）",
		TVolt:   65.9, TTime: "2026-12-24 11:25:59", TSpec: "锂电电池48V48AH", TState: "unknown",
	}
	recalc(&s)
	return s
}

func TestDashboardView(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.snap.Set(testSnapshot())
	tt := ui.NewTester(a.view, 980, 720)
	for _, want := range []string{"evwatch 电巡", "电池电量", "54%", "充电状态", "65.81"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	for _, forbid := range []string{"台铃 TAILG", "台铃电压充电策略"} {
		if tt.HasText(forbid) {
			t.Errorf("xiaoha dashboard should not mix %q: %q", forbid, tt.Texts())
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside a binding: %v", u)
	}
}

func TestTabsToSettings(t *testing.T) {
	a := newApp()
	a.snap.Set(testSnapshot())
	tt := ui.NewTester(a.view, 980, 720)
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("数据源登录状态") || !tt.HasText("偏好设置") {
		t.Errorf("settings tab missing, texts: %q", tt.Texts())
	}
}

func TestAlwaysOnAutoRefreshAndRelaySettings(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.snap.Set(testSnapshot())
	tt := ui.NewTester(a.view, 980, 1800)
	// 顶部不再有「自动刷新」开关，只有常开提示
	if tt.HasText("自动刷新") {
		t.Fatalf("old auto-refresh switch should be removed: %q", tt.Texts())
	}
	if err := tt.Click("设置"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("平时未充电（秒）") || !tt.HasText("iPhone 验证码公网信箱（按需拉取）") {
		t.Fatalf("settings missing always-on/relay info: %q", tt.Texts())
	}
	// 切换「铁塔 303 自动续签」开关 → Effect 落盘到临时 config.json
	if err := tt.Click("铁塔 303 自动发码重登"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saved, _ := config.Load(effectiveConfigPath())
	if saved.CodeRelay.AutoRelogin != false {
		t.Fatalf("expected AutoRelogin false after toggling off, got %v", saved.CodeRelay.AutoRelogin)
	}
	// 保存自适应轮询参数
	a.pollIdleDraft.Set("180")
	a.pollActiveDraft.Set("45")
	a.savePollSettings()
	saved2, _ := config.Load(effectiveConfigPath())
	if saved2.Watch.IntervalSec != 180 || saved2.Watch.IntervalActiveSec != 45 {
		t.Fatalf("poll settings not saved: %+v", saved2.Watch)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals in settings: %v", u)
	}
}

func TestLoginTab(t *testing.T) {
	c := sampleSourcesConfig()
	c.Src("tailg")["mobile"] = "13800138000"
	c.Src("tailg")["authorization"] = "t-auth"
	seedTempSourcesConfig(t, c)
	a := newApp()
	a.snap.Set(testSnapshot())
	a.loginInfo.Set(loadTailgLoginInfo(a.root.Peek()))
	tt := ui.NewTester(a.view, 980, 1000)
	if err := tt.Click("登录中心"); err != nil {
		t.Fatal(err)
	}
	loginCenter.formTab.Set("tailg")
	tt.Frame()
	for _, want := range []string{"台铃 TAILG · 登录", "token + 手机号", "手机号 + 验证码", "状态：已登录 · 当前绑定手机号：*** **** 8000", "登录手机号（可修改保存）", "保存手机号", "台铃登录"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in %q", want, tt.Texts())
		}
	}
	if tt.HasText("13800138000") {
		t.Error("full phone leaked in privacy mode")
	}
	// 关闭脱敏后输入框不再圆点，状态显示完整绑定手机号（用户主动核对场景）
	if err := tt.Click("脱敏防截图"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("当前绑定手机号：13800138000") {
		t.Errorf("expected full phone after turning privacy off: %q", tt.Texts())
	}
	loginCenter.formTab.Set("xiaoha")
	loginCenter.loginMode.Set("sms")
}

func TestMobileView(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.snap.Set(testSnapshot())
	tt := ui.NewTester(a.view, 360, 800)
	for _, want := range []string{"仪表盘", "电池电量", "54%", "充电状态", "65.81"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in mobile view", want)
		}
	}
	if tt.HasText("台铃 TAILG") {
		t.Errorf("xiaoha mobile dashboard should not mix tailg voltage: %q", tt.Texts())
	}
	if _, ok := tt.AccessNamed("打开导航菜单"); !ok {
		t.Error("mobile top bar missing 打开导航菜单 button")
	}
	// 含 MyGo 原生 Drawer 的视图内部有自身的非追踪方向读取，不断言 Untracked
}

func TestLoginCenterTab(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.snap.Set(testSnapshot())
	tt := ui.NewTester(a.view, 980, 1200)
	if err := tt.Click("登录中心"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("登录中心") || !tt.HasText("充电账号管理") {
		t.Fatalf("login center account management missing: %q", tt.Texts())
	}
	// 默认显示小哈表单，切换 formTab 后分别显示对应平台的登录表单
	loginCenter.formTab.Set("xiaoha")
	loginCenter.loginMode.Set("token")
	tt.Frame()
	if !tt.HasText("小哈智电 · 登录") || !tt.HasText("电池账号管理") || !tt.HasText("token + 手机号") || !tt.HasText("手机号 + 验证码") {
		t.Errorf("xiaoha form missing: %q", tt.Texts())
	}
	for form, title := range map[string]string{
		"tower":   "中国铁塔 · 登录",
		"pile":    "麦希充 · 登录",
		"huiming": "荟铭 · token 登录",
	} {
		loginCenter.formTab.Set(form)
		tt.Frame()
		if !tt.HasText(title) {
			t.Errorf("form %s missing title %q: %q", form, title, tt.Texts())
		}
	}
	loginCenter.formTab.Set("xiaoha")
	loginCenter.loginMode.Set("sms")
}

func TestMobileNavDrawer(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.snap.Set(testSnapshot())
	tt := ui.NewTester(a.view, 360, 800)
	if a.drawerOpen.Peek() {
		t.Fatal("drawer should start closed")
	}
	openDrawerForTest(t, tt)
	if !a.drawerOpen.Peek() {
		t.Fatal("menu button did not open drawer")
	}
	for _, name := range []string{"evwatch 电巡", "推送通知", "登录中心", "日志", "设置"} {
		if !tt.HasText(name) {
			t.Errorf("drawer missing %q: %q", name, tt.Texts())
		}
	}
	if err := tt.Click("电池扩展"); err != nil {
		t.Fatal(err)
	}
	if a.tab.Peek() != tabIndex("电池扩展") || a.drawerOpen.Peek() {
		t.Fatalf("drawer nav did not switch and close: tab=%d open=%v", a.tab.Peek(), a.drawerOpen.Peek())
	}
	tt.Frame()
	if !tt.HasText("单体电压") {
		t.Errorf("target page not rendered after drawer navigation: %q", tt.Texts())
	}
}

func TestTailgPhoneMaintenance(t *testing.T) {
	c := sampleSourcesConfig()
	c.Src("tailg")["mobile"] = "13800138000"
	c.Src("tailg")["authorization"] = "old-auth"
	seedTempSourcesConfig(t, c)
	a := newApp()
	loginCenter.tgPhone.Set(c.Str("tailg", "mobile"))
	a.selectTab(tabIndex("登录中心"))
	tt := ui.NewTester(a.view, 980, 1000)
	loginCenter.formTab.Set("tailg")
	tt.Frame()
	if !tt.HasText("登录手机号（可修改保存）") || !tt.HasText("保存手机号") {
		t.Fatalf("tailg phone maintenance inputs missing: %q", tt.Texts())
	}
	// 修改手机号并保存 → 写入 config.json
	loginCenter.tgPhone.Set("13912345678")
	if err := tt.Click("保存手机号"); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(effectiveConfigPath())
	if err != nil || saved.Str("tailg", "mobile") != "13912345678" {
		t.Fatalf("tailg mobile not saved: %q err=%v", saved.Str("tailg", "mobile"), err)
	}
	// 脱敏开启时状态文本只显示后 4 位，不露完整新手机号
	if a.privacyOn.Peek() && strings.Contains(strings.Join(tt.Texts(), " "), "13912345678") {
		t.Fatal("unexpected plain phone leak")
	}
	// 清理共享全局输入草稿，避免影响后续测试
	loginCenter.formTab.Set("xiaoha")
	loginCenter.loginMode.Set("sms")
}
