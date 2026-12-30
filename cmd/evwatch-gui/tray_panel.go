package main

import (
	"fmt"
	"log"
	"runtime"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// 托盘快捷面板：参考 EasyTier MyGo 的 trayPanelView / mygo.NewFlyout 做法。
// 单击菜单栏托盘图标，在图标下方弹出一个原生浮层（macOS 是 NSPopover，
// Windows 11 是任务栏上方的 DWM 圆角浮层），不再只是普通菜单。

const (
	trayPanelW      = 348
	trayPanelMaxH   = 520
	trayPanelPad    = 14
	trayPanelRadius = 12
)

func trayPanelSurface(vibrant bool) s.Attr {
	box := s.Of(s.Width(s.Fill), s.Padding(trayPanelPad), s.Gap(10))
	switch {
	case vibrant:
		return box
	case runtime.GOOS == "windows":
		return s.Of(box, s.Background(s.Palette.Surface))
	default:
		return s.Of(box, s.Background(s.Palette.Surface), s.Radius(trayPanelRadius),
			s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	}
}

func (a *app) initTray() {
	tr, err := mygo.NewTray(mygo.TrayOptions{
		Icon:           trayIconData,
		IconIsTemplate: true,
		ToolTip:        "evwatch 电巡",
	})
	if err != nil {
		log.Println("tray:", err)
		return
	}
	a.tray = tr
	if runtime.GOOS == "linux" {
		// Linux 的 AppIndicator 只有菜单，没有点击回调与图标坐标。
		tr.SetMenu(a.trayMenu())
		return
	}
	tr.OnClick(a.toggleTrayPanel)
	tr.OnRightClick(func() {
		if a.trayPanel != nil {
			a.trayPanel.Close()
		}
		a.tray.SetMenu(a.trayMenu())
		defer a.tray.SetMenu(nil)
		a.tray.PopUpMenu()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { tr.Destroy() })
}

func (a *app) trayMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: "显示 evwatch 窗口", Click: func(*mygo.MenuItem, *mygo.Window) { a.showWindow() }},
		{Label: "立即在线刷新", Click: func(*mygo.MenuItem, *mygo.Window) { a.manualRefreshOnline() }},
		mygo.Separator(),
		{Role: mygo.RoleQuit},
	})
}

func (a *app) toggleTrayPanel() {
	if a.trayPanel != nil {
		a.trayPanel.Close()
		return
	}
	p := mygo.NewFlyout(mygo.FlyoutOptions{
		Tray:       a.tray,
		Placement:  mygo.PlacementBottom,
		Gap:        6,
		Width:      trayPanelW,
		Height:     320,
		FitContent: true,
		MinWidth:   trayPanelW,
		MaxWidth:   trayPanelW,
		MaxHeight:  trayPanelMaxH,
		Focusable:  true,
		Shadow:     true,
		Popover:    true,
		Content:    ui.View(a.trayPanelView),
	})
	a.trayPanel = p
	p.OnClosed(func() {
		if a.trayPanel == p {
			a.trayPanel = nil
		}
	})
}

func (a *app) closeTrayPanel() {
	if a.trayPanel != nil {
		a.trayPanel.Close()
	}
}

func (a *app) trayPanelView() {
	c := ui.Current()
	c.SetThemes(appLightTheme, appDarkTheme)
	c.Root().Style(s.Background(s.Transparent))
	vibrant := c.Vibrancy()

	ui.Column().Key("tray-panel").Style(s.Dynamic(func() s.Attr {
		return trayPanelSurface(vibrant.Get())
	})).Children(func() {
		a.trayPanelHeader()
		a.trayPanelSummary()
		a.trayPanelBatteries()
		ui.Divider()
		ui.Button("打开主窗口").Key("tray-foot-open").Style(s.Width(s.Fill)).OnClick(func() {
			a.closeTrayPanel()
			a.showWindow()
		})
		ui.Row().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
			ui.Button("立即刷新").Key("tray-foot-refresh").Style(s.Grow(1)).OnClick(a.manualRefreshOnline)
			ui.Button("退出").Key("tray-foot-quit").Style(s.Grow(1)).OnClick(mygo.App.Quit)
		})
	})
}

func (a *app) trayPanelHeader() {
	ui.Row().Key("tray-head").Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
			ui.Text("evwatch 电巡").Style(s.Of(s.FontSize(18), s.FontWeight(s.Bold), s.SingleLine(true)))
			ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(func() s.Color {
					if a.autoPollOn.Get() {
						return s.Palette.Success
					}
					return s.Palette.TextMuted
				}))
				ui.Text(func() string {
					if !a.autoPollOn.Get() {
						return "自动轮询已关闭"
					}
					return a.pollNote.Get()
				}).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")))
			})
		})
		b := ui.Button("")
		b.Label("打开设置").Tooltip("打开设置").Style(s.Width(28), s.Height(28), s.Padding(0), s.Radius(7),
			s.Background(s.Transparent), s.Hover(s.Background(s.Palette.SurfaceHover))).OnClick(func() {
			a.closeTrayPanel()
			a.showWindow()
			a.selectTab(tabIndex("设置"))
		})
		b.Children(func() {
			ui.Icon(svgFor("settings")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func (a *app) trayPanelSummary() {
	ui.Dynamic(func() {
		sn := a.snap.Get()
		b, _ := a.selectedDashBattery()
		if b.Source == "tailg" {
			a.trayPanelTailgSummary(sn, b.Name)
			return
		}
		if !sn.OK {
			ui.Text("还没有电池数据，点「立即刷新」获取").Style(small)
			return
		}
		a.trayPanelXiaohaSummary(sn, b.Name)
	})
}

func (a *app) trayPanelXiaohaSummary(sn snapshot, name string) {
	title := "电池电量"
	if name != "" {
		title = "电池电量 · " + name
	}
	ui.Column().Key("tray-summary").Style(s.Width(s.Fill), s.Padding(12), s.Gap(8), s.Radius(10),
		s.Background(s.Palette.Background)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(svgFor("batteryBolt")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent))
			ui.Text(title).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true), s.Grow(1), s.MinWidth(0)))
			ui.Text(bmsStatusTitle(sn)).Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(bmsStatusColor(sn))))
		})
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(fmt.Sprintf("%.0f%%", sn.XSOC)).Style(s.Of(s.FontSize(34), s.FontWeight(s.Bold)))
			ui.Column().Style(s.Gap(1)).Children(func() {
				ui.Text(fmt.Sprintf("%.2f V", sn.XVolt)).Style(s.Of(s.FontSize(16), s.FontWeight(s.Bold)))
				ui.Text(func() string {
					if sn.XEndurance == "" {
						return "预估续航 —"
					}
					return "预估续航 " + sn.XEndurance
				}).Style(small)
			})
			ui.Spacer()
			ui.Column().Style(s.Gap(1)).Children(func() {
				ui.Text("剩余容量").Style(fieldLabel)
				ui.Text(orDash(sn.XRemain)).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
			})
		})
		ui.ProgressBar(func() float64 { return clampFloat(sn.XSOC/100, 0, 1) }).Style(s.Height(8), s.Radius(4),
			s.Background(s.Palette.Border.Alpha(0.4)), s.TextColor(socBarColor(sn.XSOC))).Label("托盘电池电量条")
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(func() string {
				if sn.XReport == "" {
					return "BMS 报告：—"
				}
				return "BMS 报告：" + sn.XReport
			}).Style(small)
			ui.Spacer()
			ui.Text(func() string { return a.xNote.Get() }).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…")))
		})
	})
}

// trayPanelTailgSummary 是台铃电池的摘要：台铃只有整车电压、只判充电阶段，没有可信 SOC，
// 不能借用小哈的 XSOC / XVolt / XRemain / XReport（它们仍是上一块小哈电池的读数）。
func (a *app) trayPanelTailgSummary(sn snapshot, name string) {
	st := a.tgDash.Get()
	stage := "样本积累中"
	stageColor := s.Palette.TextMuted
	if st.Has {
		stage = st.R.Label()
		stageColor = tgStateColor(st.R.State)
	}
	volt := "—"
	if sn.TVolt > 0 {
		volt = fmt.Sprintf("%.2f", sn.TVolt)
	}
	title := "台铃电压"
	if name != "" {
		title = "台铃电压 · " + name
	}
	ui.Column().Key("tray-summary").Style(s.Width(s.Fill), s.Padding(12), s.Gap(8), s.Radius(10),
		s.Background(s.Palette.Background)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(svgFor("battery")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent))
			ui.Text(title).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true), s.Grow(1), s.MinWidth(0)))
			ui.Text("台铃电压策略").Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent)))
		})
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Text(volt).Style(s.Of(s.FontSize(34), s.FontWeight(s.Bold)))
			ui.Text("V").Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted)))
			ui.Spacer()
			ui.Column().Style(s.Gap(1)).Children(func() {
				ui.Text("充电阶段").Style(fieldLabel)
				ui.Text(stage).Style(s.Of(s.FontSize(18), s.FontWeight(s.Bold), s.TextColor(stageColor)))
			})
		})
		ui.Text("台铃整车电压 · 只判充电阶段，不估电量百分比").Style(small)
		ui.Show(func() bool { return st.Has && st.R.Reason != "" }, func() {
			ui.Text("判据：" + st.R.Reason).Style(small)
		})
		ui.Text(func() string {
			if sn.TTime == "" {
				return "采样时间：—"
			}
			return "采样时间：" + sn.TTime
		}).Style(small)
		ui.Show(func() bool { return a.liveNote.Get() != "" }, func() {
			ui.Text(func() string { return a.liveNote.Get() }).Style(small)
		})
	})
}

func trayPanelSourceName(source string) string {
	switch source {
	case "xiaoha":
		return "小哈"
	case "tailg":
		return "台铃"
	case "sczx":
		return "闪充智行"
	}
	return source
}

func (a *app) trayPanelBatteries() {
	ui.Dynamic(func() {
		_ = a.srcVersion.Get()
		c := loadSourcesConfig()
		if len(c.Batteries) == 0 {
			return
		}
		cur, _ := a.selectedDashBattery()
		sn := a.snap.Get()
		ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
			ui.Text("我的电池").Style(fieldLabel)
			for i := range c.Batteries {
				b := c.Batteries[i]
				active := b.ID == cur.ID
				sub := trayPanelSourceName(b.Source)
				// 非当前查看的电池也直接显示各自最近读数：不用先点一下切换才能看到。
				// BMS 快照按来源(以及电池 SN 匹配)从各自的最新快照读取，避免只看当前电池。
				switch b.Source {
				case "tailg":
					if td := a.tgDash.Peek(); td.Has && td.R.Volt > 0 {
						sub = fmt.Sprintf("%s · %.2f V · %s", sub, td.R.Volt, td.R.Label())
					} else if sn.TVolt > 0 {
						sub = fmt.Sprintf("%s · %.2f V", sub, sn.TVolt)
					}
				case "xiaoha", "sczx":
					matchSN := b.BatteryNo == "" || sn.XBatteryNo == "" || b.BatteryNo == sn.XBatteryNo
					if sn.XSOC > 0 && matchSN && (sn.XSource == b.Source || (sn.XSource == "" && sn.XBatteryNo != "")) {
						sub = fmt.Sprintf("%s · SOC %.0f%% · %.2f V", sub, sn.XSOC, sn.XVolt)
					} else if bs, ok := loadSnapshotFromKey("gui_snapshot_" + b.Source); ok &&
						(b.BatteryNo == "" || bs.XBatteryNo == "" || b.BatteryNo == bs.XBatteryNo) {
						sub = fmt.Sprintf("%s · SOC %.0f%% · %.2f V", sub, bs.XSOC, bs.XVolt)
					}
				}
				row := ui.Button("")
				row.Label(b.Name).Style(s.Width(s.Fill), s.Padding(8, 10), s.Gap(10), s.Align(s.Center), s.Radius(8),
					s.Background(func() s.Color {
						if active {
							return s.Palette.Accent.Alpha(0.14)
						}
						return s.Transparent
					}),
					s.Hover(s.Background(s.Palette.SurfaceHover)),
				).OnClick(func() { a.selectDashBattery(b) })
				row.Children(func() {
					ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Box().Style(s.Width(28), s.Height(28), s.Radius(7), s.NoShrink(true),
							s.Background(s.Palette.Accent.Alpha(0.14)), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Icon(svgFor("batteryBolt")).Style(s.Width(15), s.Height(15), s.TextColor(s.Palette.Accent))
						})
						ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(1)).Children(func() {
							ui.Text(b.Name).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.SingleLine(true), s.Ellipsis("…")))
							ui.Text(sub).Style(small)
						})
						if active {
							ui.Text("当前").Style(s.Of(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent)))
						}
					})
				})
			}
		})
	})
}
