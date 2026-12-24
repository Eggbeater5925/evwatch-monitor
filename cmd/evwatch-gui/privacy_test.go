package main

import (
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
)

func TestPrivacyMaskingDefaultsAndAliases(t *testing.T) {
	c := sampleSourcesConfig()
	c.Batteries[0].BatteryNo = "8900000000"
	seedTempSourcesConfig(t, c)

	a := newApp()
	if !a.privacyOn.Peek() {
		t.Fatal("privacyOn must default to true")
	}
	// 账号开关只显示别名，不带手机号
	acc := config.Account{ID: "x", Name: "跑单小号", Mobile: "13800138000"}
	if got := accountSwitchLabel(acc); got != "跑单小号" {
		t.Fatalf("switch label = %q, want alias only", got)
	}
	// 日志/错误回显自动脱敏
	scrubbed := redactSensitiveText("手机 13800138000 电池 8900000000 token eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.abcdef123456")
	for _, leak := range []string{"13800138000", "8900000000", "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9"} {
		if strings.Contains(scrubbed, leak) {
			t.Errorf("sensitive value leaked after redact: %q in %q", leak, scrubbed)
		}
	}
	// 仪表盘显示电池别名而非编号
	a.snap.Set(testSnapshot())
	tt := ui.NewTester(a.view, 980, 900)
	if tt.HasText("8900000000") {
		t.Errorf("battery number leaked on dashboard: %q", tt.Texts())
	}
	if !tt.HasText("小哈锂电 6445") {
		t.Errorf("battery alias not shown on dashboard: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals on dashboard: %v", u)
	}

	// 数据源页：默认脱敏开启时电池编号输入框为密码圆点显示，页面文本不含原始编号/手机号
	tt2 := ui.NewTester(a.view, 980, 1600)
	if err := tt2.Click("数据源"); err != nil {
		t.Fatal(err)
	}
	if tt2.HasText("8900000000") || tt2.HasText("13800138000") {
		t.Errorf("sensitive raw numbers visible on sources page: %q", tt2.Texts())
	}
	if !tt2.HasText("小哈锂电 6445") {
		t.Error("battery alias missing on sources page")
	}
	if u := tt2.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals on sources page: %v", u)
	}
}
