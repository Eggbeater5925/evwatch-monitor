package main

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func cellStats(cs []float64) (lo, hi float64, ok bool) {
	if len(cs) == 0 {
		return 0, 0, false
	}
	lo, hi = cs[0], cs[0]
	for _, v := range cs[1:] {
		if v < lo {
			lo = v
		}
		if v > hi {
			hi = v
		}
	}
	return lo, hi, true
}

func (a *app) xiaohaExtraView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(720)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("电池扩展 · 小哈智电").Style(cardTitle)
				ui.Spacer()
				ui.Text(func() string { return a.xNote.Get() }).Style(small)
			})
			// 分段选择器：一次只开一个工具页，不再五个卡片叠一长页
			ui.Row().Style(s.Gap(8)).Children(func() {
				for i, name := range []string{"单体电压", "充电限流", "定位与工具"} {
					idx := i
					ui.Dynamic(func() {
						if a.xTab.Get() == idx {
							ui.PrimaryButton(name).Style(s.Grow(1)).OnClick(func() { a.xTab.Set(idx) })
						} else {
							ui.Button(name).Style(s.Grow(1)).OnClick(func() { a.xTab.Set(idx) })
						}
					})
				}
			})

			ui.Dynamic(func() {
				switch a.xTab.Get() {
				case 1:
					a.xiaohaLimitPanel()
				case 2:
					a.xiaohaGpsPanel()
				default:
					a.xiaohaCellsPanel()
				}
			})
		})
	})
}

func (a *app) xiaohaCellsPanel() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("单体电压").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Button("刷新小哈电池数据").Disabled(func() bool { return a.xBusy.Get() }).OnClick(a.refreshXiaohaOnline)
		})
		ui.Dynamic(func() {
			cs := a.cells.Get()
			lo, hi, ok := cellStats(cs)
			if !ok {
				ui.Text("还没读到单体电压，点上方「刷新小哈电池数据」获取。").Style(muted)
				return
			}
			ui.Text(fmt.Sprintf("共 %d 串 · 最高 %.3fV · 最低 %.3fV · 压差 %.0fmV", len(cs), hi, lo, (hi-lo)*1000)).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold)))
			for start := 0; start < len(cs); start += 4 {
				end := start + 4
				if end > len(cs) {
					end = len(cs)
				}
				seg := cs[start:end]
				base := start
				ui.Row().Style(s.Gap(8)).Children(func() {
					for j, v := range seg {
						ui.Column().Style(s.Grow(1), s.Gap(2), s.Padding(6), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
							ui.Text(fmt.Sprintf("C%02d", base+j+1)).Style(small)
							ui.Text(fmt.Sprintf("%.3f", v)).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
						})
					}
					// 补齐不足 4 个的空位，保持格子等宽对齐
					for k := len(seg); k < 4; k++ {
						ui.Column().Style(s.Grow(1)).Children(func() {})
					}
				})
			}
		})
		ui.Text(func() string {
			v := a.snap.Get()
			return fmt.Sprintf("电池电压 %.2fV · 电流 %.2fA · 温度/健康等详情随 BMS 一起更新", v.XVolt, v.XCurrent)
		}).Style(small)
	})
}

func (a *app) xiaohaLimitPanel() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Text("充电限流").Style(s.FontWeight(s.Bold))
		ui.Text(func() string { return "当前限流：" + a.limit.Get().Text() }).Style(s.Of(s.FontSize(18), s.FontWeight(s.Bold)))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.TextInput(a.limitDraft).Label("限流（A）").Placeholder("如 10").Style(s.Width(140))
			ui.PrimaryButton("保存限流").Disabled(func() bool { return a.extraBusy.Get() }).OnClick(a.applyChargeLimit)
			ui.Button("读取").Disabled(func() bool { return a.extraBusy.Get() }).OnClick(a.loadXiaohaLimit)
		})
		ui.Text("写操作会下发到小哈 BMS；允许范围见「当前限流」。").Style(small)
		ui.Show(func() bool { return a.extraNote.Get() != "" }, func() {
			ui.Text(a.extraNote).Style(small)
		})
	})
}

func (a *app) xiaohaGpsPanel() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("最近定位").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Button("读取定位").Disabled(func() bool { return a.extraBusy.Get() }).OnClick(a.loadXiaohaGPS)
			ui.Button("在地图中打开").OnClick(a.xiaohaOpenGPSMap)
		})
		ui.Text(func() string {
			g := a.gps.Get()
			if !g.Loaded {
				return "还没读取定位，点右上「读取定位」。"
			}
			addr := g.Address
			if addr == "" {
				addr = "（未解析到地址）"
			}
			return addr
		}).Style(s.FontSize(15))
		ui.Text(func() string {
			g := a.gps.Get()
			if !g.Loaded {
				return ""
			}
			coord := "坐标已脱敏（防位置泄露）"
			if !a.privacyOn.Get() && (g.Lat != 0 || g.Lng != 0) {
				coord = fmt.Sprintf("%.5f, %.5f", g.Lat, g.Lng)
			}
			return coord + " · 定位时间 " + g.Time
		}).Style(small)
		ui.Show(func() bool { return a.extraNote.Get() != "" }, func() {
			ui.Text(a.extraNote).Style(small)
		})
	})
	if runtime.GOOS == "android" {
		ui.Column().Style(cardStyle).Children(func() {
			ui.Text("手机工具").Style(s.FontWeight(s.Bold))
			ui.Button("从哈啰 App 导入凭证（需 Root）").OnClick(a.importHbCred)
			ui.Show(func() bool { return a.extraNote.Get() != "" }, func() {
				ui.Text(a.extraNote).Style(small)
			})
		})
	}
}

func (a *app) loadXiaohaLimit() {
	if a.extraBusy.Get() {
		return
	}
	root := a.root.Get()
	no := a.snap.Get().XBatteryNo
	a.extraBusy.Set(true)
	a.extraNote.Set("正在读取充电限流…")
	c := ui.Current()
	go func() {
		lim, err := fetchChargeLimit(context.Background(), root, no)
		c.Post(func() {
			a.extraBusy.Set(false)
			if err != nil {
				a.extraNote.Set("限流读取失败: " + err.Error())
				return
			}
			a.limit.Set(lim)
			a.limitDraft.Set(strconv.Itoa(lim.Current))
			a.extraNote.Set("已读取当前限流")
		})
	}()
}

func (a *app) loadXiaohaGPS() {
	if a.extraBusy.Get() {
		return
	}
	root := a.root.Get()
	no := a.snap.Get().XBatteryNo
	a.extraBusy.Set(true)
	a.extraNote.Set("正在读取定位…")
	c := ui.Current()
	go func() {
		g, err := fetchGpsPoint(context.Background(), root, no)
		c.Post(func() {
			a.extraBusy.Set(false)
			if err != nil {
				a.extraNote.Set("定位读取失败: " + err.Error())
				return
			}
			a.gps.Set(g)
			a.extraNote.Set("已更新最近定位")
		})
	}()
}

func (a *app) applyChargeLimit() {
	if a.extraBusy.Get() {
		return
	}
	raw := strings.TrimSpace(a.limitDraft.Get())
	amps, err := strconv.Atoi(raw)
	lim := a.limit.Get()
	if err != nil || amps <= 0 {
		a.extraNote.Set("限流要填正整数（A）")
		return
	}
	if lim.Loaded && (amps < lim.MinCurrent || amps > lim.MaxCurrent) {
		a.extraNote.Set(fmt.Sprintf("超出允许范围 %d~%d A", lim.MinCurrent, lim.MaxCurrent))
		return
	}
	root := a.root.Get()
	no := a.snap.Get().XBatteryNo
	a.extraBusy.Set(true)
	a.extraNote.Set(fmt.Sprintf("正在设置充电限流 %d A…", amps))
	c := ui.Current()
	go func() {
		err := setChargeLimit(context.Background(), root, no, amps)
		lim2, _ := fetchChargeLimit(context.Background(), root, no)
		c.Post(func() {
			a.extraBusy.Set(false)
			if err != nil {
				a.extraNote.Set("设置限流失败: " + err.Error())
				a.logf("错误", "设置限流失败: "+err.Error())
				return
			}
			if lim2.Loaded {
				a.limit.Set(lim2)
				a.limitDraft.Set(strconv.Itoa(lim2.Current))
			}
			a.extraNote.Set(fmt.Sprintf("充电限流已设为 %d A", amps))
			a.logf("信息", fmt.Sprintf("充电限流已设为 %d A", amps))
		})
	}()
}

func xiaohaDetailLine(v xiaohaLive) string {
	diff := 0.0
	if len(v.Cells) > 1 {
		lo, hi := v.Cells[0], v.Cells[0]
		for _, c := range v.Cells[1:] {
			if c < lo {
				lo = c
			}
			if c > hi {
				hi = c
			}
		}
		diff = (hi - lo) * 1000
	}
	return fmt.Sprintf("额定 %.1fV · %d 串 · 压差 %.0fmV · 功率 %.0fW · 电流 %.1fA · MOS %.0f℃ · 环境 %.0f℃ · SOH %.0f%% · 循环 %s · 总里程 %s · 剩余 %s · 续航 %s",
		v.RatedVolt, len(v.Cells), diff, v.Volt*v.Current, v.Current, v.MosTemp, v.EnvTemp, v.SOH,
		v.Cycles, v.TotalMileage, v.Remain, v.Endurance)
}

func (a *app) importHbCred() {
	root := a.root.Get()
	a.extraNote.Set("正在尝试从哈啰 App 导入凭证（Android root）…")
	c := ui.Current()
	go func() {
		msg, err := importHelloBikeCredentials(root)
		c.Post(func() {
			if err != nil {
				a.extraNote.Set("导入凭证失败: " + err.Error())
				return
			}
			a.extraNote.Set(msg)
			a.logf("信息", msg)
		})
	}()
}

func (a *app) xiaohaOpenGPSMap() {
	g := a.gps.Get()
	if !g.Loaded || (g.Lat == 0 && g.Lng == 0) {
		a.extraNote.Set("请先点「读取定位」")
		return
	}
	label := "小哈电池"
	if b, ok := a.selectedDashBattery(); ok && b.Source == "xiaoha" && strings.TrimSpace(b.Name) != "" {
		label = strings.TrimSpace(b.Name)
	}
	ui.Current().OpenURL(mapURLFor(runtime.GOOS, g.Lat, g.Lng, label))
	a.extraNote.Set("已用系统默认地图/浏览器打开位置")
}
