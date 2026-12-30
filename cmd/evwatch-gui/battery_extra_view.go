package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// batteryExtraView is the single sidebar entry for all BMS platforms'
// extension features. The platform is picked from the battery currently being
// viewed, so adding a new BMS source only adds a branch here and never another
// top-level sidebar item.
func (a *app) batteryExtraView() {
	ui.Dynamic(func() {
		if b, ok := a.selectedDashBattery(); ok {
			switch b.Source {
			case "sczx":
				a.sczxExtraView()
				return
			case "tailg":
				a.tailgNoExtraView()
				return
			}
		}
		a.xiaohaExtraView()
	})
}

func (a *app) tailgNoExtraView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(720)).Children(func() {
			ui.Text("电池扩展 · 台铃").Style(cardTitle)
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("台铃没有 BMS 扩展控制接口").Style(s.FontWeight(s.Bold))
				ui.Text("台铃充电策略的校准、判段与推送开关在仪表盘的台铃策略卡片中；这里不再单独占一个侧栏入口。").Style(small)
			})
		})
	})
}
