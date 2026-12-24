package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 统一品牌主题色：不跟随各操作系统的默认强调色（macOS 系统蓝 vs MyGo 安卓默认深蓝灰），
// 让 Mac 和 Android 的按钮、开关、选中态、进度强调色一致；亮暗模式仍跟随系统。
var (
	appLightTheme = withInactiveAccent(ui.LightTheme().WithAccent(s.Hex("#2563EB")))
	appDarkTheme  = withInactiveAccent(ui.DarkTheme().WithAccent(s.Hex("#3B82F6")))
)

func withInactiveAccent(t *ui.Theme) *ui.Theme {
	t.InactiveAccent = t.Accent // 后台未激活窗口也保持品牌蓝，不变灰
	return t
}

func applyBrandTheme(a *app) {
	if a.themeApplied {
		return
	}
	a.themeApplied = true
	ui.Current().SetThemes(appLightTheme, appDarkTheme)
}
