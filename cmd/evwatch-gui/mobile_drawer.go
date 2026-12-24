package main

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// mobileDrawer 带完整「入场 + 离场」滑动动画的左侧抽屉。
// 原生 mobile.Drawer 展开时用 c.After(0) 在首帧布局前就把位置切到终点，导致展开无动画；
// 这里在面板挂载后先在屏幕外起点（X=-width）停留约 50ms（约 3 帧）完成布局与绘制，再切到展开位置触发滑入动画。
func (a *app) mobileDrawer(open *ui.Signal[bool], width float32, build func()) {
	c := ui.Current()
	shown := ui.NewSignal(false)
	in := ui.NewSignal(false)
	safe := c.SafeArea()

	var openTimer, closeTimer func()
	ui.OnCleanup(func() {
		if openTimer != nil {
			openTimer()
		}
		if closeTimer != nil {
			closeTimer()
		}
	})

	ui.Watch(func() bool { return open.Get() }, func(o, _ bool) {
		if openTimer != nil {
			openTimer()
			openTimer = nil
		}
		if closeTimer != nil {
			closeTimer()
			closeTimer = nil
		}
		if o {
			shown.Set(true)
			in.Set(false) // 起点：抽屉在屏幕左侧外
			openTimer = c.After(50*time.Millisecond, func() {
				if open.Peek() {
					in.Set(true) // 播放滑入动画
				}
			})
		} else {
			in.Set(false) // 立即从当前位置滑出
			closeTimer = c.After(320*time.Millisecond, func() {
				if !open.Peek() {
					shown.Set(false) // 离场动画播完再卸载节点
				}
			})
		}
	})

	ui.Show(shown, func() {
		ui.Overlay(func() {
			// 遮罩淡入/淡出
			ui.Box().Style(s.Dynamic(func() s.Attr {
				op := float32(0)
				if in.Get() {
					op = 0.38
				}
				return s.Of(
					s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0),
					s.Background(s.RGBA(0, 0, 0, 1)),
					s.Opacity(op),
					ui.Animate(&ui.Transition{Animation: ui.Smooth, Opacity: true}),
				)
			})).Modal().OverlayShortcut(0, ui.KeyEscape, func() { open.Set(false) }).OnClick(func() { open.Set(false) })

			// 抽屉面板左右滑动
			panel := ui.Column().Style(s.Dynamic(func() s.Attr {
				x := float32(0)
				if !in.Get() {
					x = -width
				}
				area := safe.Get()
				return s.Of(
					s.Position(s.Absolute), s.Top(0), s.Bottom(0), s.Left(0), s.Width(width),
					s.Background(s.Palette.Background),
					s.Shadow(s.BoxShadow{Blur: 16, Color: s.RGBA(0, 0, 0, 0.22)}),
					s.X(x),
					s.Padding(area.Top, 0, area.Bottom, 0),
					ui.Animate(&ui.Transition{Animation: ui.Smooth, Pose: true}),
				)
			})).Role(ui.RoleDialog).OnClick(func() {})
			panel.Children(build)
		})
	})
}
