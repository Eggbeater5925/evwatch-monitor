package main

import (
	"evwatch/internal/update"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// sidebarRail macOS 风格左侧导航：单行品牌标 + 扁平列表项（无边框，选中淡蓝胶囊）。
func (a *app) sidebarRail() {
	ui.Column().Style(
		s.Width(164), s.Height(s.Fill), s.Padding(12, 10), s.Gap(4),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		// 品牌区：小圆角方块图标 + 单行 evwatch，不再大字折行
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(4, 4, 14, 4)).Children(func() {
			ui.Column().Style(s.Width(28), s.Height(28), s.Radius(8), s.Background(s.Palette.Accent), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
				ui.Icon(svgFor("batteryMark")).Style(s.Width(17), s.Height(17), s.TextColor(s.Palette.AccentText))
			})
			ui.Text("evwatch 电巡").Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold), s.SingleLine(true)))
		})
		ui.Text("导航").Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(4, 4, 10, 4)))

		for i, label := range tabLabels {
			idx := i
			lab := label
			iconKey := navIconKeys[i]
			ui.Dynamic(func() {
				active := a.tab.Get() == idx
				b := ui.Button("")
				b.Label(lab).Style(sidebarItemStyle(active)).OnClick(func() { a.selectTab(idx) })
				b.Children(func() {
					ui.Icon(svgFor(iconKey)).Style(s.Width(16), s.Height(16))
					ui.Text(lab).Style(sidebarLabelStyle(active))
					ui.Spacer()
					if active {
						ui.Box().Style(s.Width(5), s.Height(5), s.Radius(3), s.Background(s.Palette.Accent))
					}
				})
			})
		}

		ui.Spacer()
		gb := ui.Button("")
		gb.Label("新手引导").Style(sidebarItemStyle(false)).OnClick(a.openGuide)
		gb.Children(func() {
			ui.Icon(svgFor("compass")).Style(s.Width(16), s.Height(16))
			ui.Text("新手引导").Style(sidebarLabelStyle(false))
		})
		ui.Text("v" + update.CurrentVersion).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Padding(8, 4, 0, 4)))
	})
}

func sidebarItemStyle(active bool) s.Attr {
	base := s.Of(s.Direction(s.Horizontal), s.Justify(s.Start), s.Align(s.Center),
		s.Gap(10), s.Width(s.Fill), s.Height(36), s.Padding(0, 10), s.Radius(8), s.BorderWidth(0), s.NoShrink(true), s.TextColor(s.Palette.Text))
	if active {
		return s.Of(base,
			s.TextColor(s.Palette.Accent),
			s.Background(s.Palette.Accent.Alpha(0.14)),
			s.Hover(s.Background(s.Palette.Accent.Alpha(0.18))),
			s.Pressed(s.Background(s.Palette.Accent.Alpha(0.22))))
	}
	return s.Of(base,
		s.Background(s.Transparent),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
		s.Pressed(s.Background(s.Palette.SurfacePressed)))
}

func sidebarLabelStyle(active bool) s.Attr {
	if active {
		return s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent), s.SingleLine(true))
	}
	return s.Of(s.FontSize(13), s.TextColor(s.Palette.Text), s.SingleLine(true))
}
