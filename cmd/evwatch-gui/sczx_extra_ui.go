package main

import (
	"context"
	"fmt"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/core"
	"evwatch/internal/source/sczx"
)

type sczxGPSUI struct {
	Loaded   bool
	Lat, Lng float64
	Odo      float64
	TS       string
}

type sczxExtraState struct {
	tab          *ui.Signal[int]
	busy         *ui.Signal[bool]
	note         *ui.Signal[string]
	pending      *ui.Signal[string]
	pendingLabel *ui.Signal[string]

	lowID      *ui.Signal[int64]
	lowLoaded  *ui.Signal[bool]
	lowEnabled *ui.Signal[bool]
	lowDisturb *ui.Signal[bool]
	lowStart   *ui.Signal[string]
	lowEnd     *ui.Signal[string]

	gps *ui.Signal[sczxGPSUI]
}

var sczxExtra = &sczxExtraState{
	tab:          ui.NewSignal(0),
	busy:         ui.NewSignal(false),
	note:         ui.NewSignal(""),
	pending:      ui.NewSignal(""),
	pendingLabel: ui.NewSignal(""),
	lowID:        ui.NewSignal[int64](0),
	lowLoaded:    ui.NewSignal(false),
	lowEnabled:   ui.NewSignal(true),
	lowDisturb:   ui.NewSignal(false),
	lowStart:     ui.NewSignal("23:00:00"),
	lowEnd:       ui.NewSignal("08:00:00"),
	gps:          ui.NewSignal(sczxGPSUI{}),
}

func (a *app) sczxExtraView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(720)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("电池扩展 · 闪充智行").Style(cardTitle)
				ui.Spacer()
				ui.Text(func() string { return sczxExtra.note.Get() }).Style(small)
			})
			ui.Text("闪充智行电池扩展与控制。").Style(small)
			ui.Row().Style(s.Gap(8)).Children(func() {
				for i, name := range []string{"单体电压", "控制", "低电量提醒", "定位"} {
					idx := i
					ui.Dynamic(func() {
						if sczxExtra.tab.Get() == idx {
							ui.PrimaryButton(name).Style(s.Grow(1)).OnClick(func() { sczxExtra.tab.Set(idx) })
						} else {
							ui.Button(name).Style(s.Grow(1)).OnClick(func() { sczxExtra.tab.Set(idx) })
						}
					})
				}
			})
			ui.Dynamic(func() {
				switch sczxExtra.tab.Get() {
				case 1:
					a.sczxControlPanel()
				case 2:
					a.sczxLowBatteryPanel()
				case 3:
					a.sczxGPSPanel()
				default:
					a.sczxCellsPanel()
				}
			})
		})
	})
}

func (a *app) sczxNotSelectedHint() bool {
	if a.snap.Peek().XSource == "sczx" {
		return false
	}
	ui.Text("请先在仪表盘切换到闪充智行电池。").Style(s.TextColor(s.Palette.Warning))
	return true
}

func (a *app) sczxCellsPanel() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("单体电压").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Button("刷新闪充智行电池").Disabled(func() bool { return a.sBusy.Get() }).OnClick(a.refreshScxzOnline)
		})
		if a.sczxNotSelectedHint() {
			return
		}
		ui.Dynamic(func() {
			cs := a.cells.Get()
			lo, hi, ok := cellStats(cs)
			if !ok {
				ui.Text("暂无单体电压，点击刷新获取。").Style(muted)
				return
			}
			ui.Text(fmt.Sprintf("共 %d 节 · 最高 %.3fV · 最低 %.3fV · 压差 %.0fmV", len(cs), hi, lo, (hi-lo)*1000)).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold)))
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
					for k := len(seg); k < 4; k++ {
						ui.Column().Style(s.Grow(1)).Children(func() {})
					}
				})
			}
		})
		ui.Text(func() string {
			return fmt.Sprintf("电池电压 %.2fV · 电流 %.2fA · 单体随 BMS 快照更新", a.snap.Get().XVolt, a.snap.Get().XCurrent)
		}).Style(small)
	})
}

func (a *app) sczxControlPanel() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Text("蜂鸣器 / 寻车").Style(s.FontWeight(s.Bold))
		ui.Text("控制蜂鸣器响铃或停止。").Style(small)
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Button("响铃 / 寻车").OnClick(func() { a.sczxQueueBuzzer(1) })
			ui.Button("停止蜂鸣").OnClick(func() { a.sczxQueueBuzzer(0) })
		})
		ui.Divider()
		ui.Text("MOS 控制（小程序内测功能）").Style(s.FontWeight(s.Bold))
		ui.Text("直接控制真实电池充放电开关，请谨慎操作。").Style(small)
		if a.sczxNotSelectedHint() {
			return
		}
		sn := a.snap.Peek()
		actions := sczx.MOSActions(sn.XProviderID)
		if len(actions) == 0 {
			ui.Text(fmt.Sprintf("当前 providerId=%d 不支持在小程序里做 MOS 控制。", sn.XProviderID)).Style(small)
		} else {
			ui.Text(fmt.Sprintf("BMS SN 已配置 · providerId=%d · cmdType=2", sn.XProviderID)).Style(small)
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				for _, act := range actions {
					ac := act
					ui.Button(ac.Label).OnClick(func() { a.sczxQueueMOS(ac.Detail, ac.Label) })
				}
			})
		}
		ui.Show(func() bool { return sczxExtra.pendingLabel.Get() != "" }, func() {
			ui.Divider()
			ui.Text(func() string { return "待确认：" + sczxExtra.pendingLabel.Get() }).Style(s.Of(s.FontWeight(s.Bold), s.TextColor(s.Palette.Danger)))
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.PrimaryButton("确认执行").Disabled(func() bool { return sczxExtra.busy.Get() }).OnClick(a.sczxConfirmPending)
				ui.Button("取消").OnClick(a.sczxClearPending)
			})
		})
		ui.Text("切勿在骑行中关闭放电 MOS，以免车辆断电。").Style(small)
	})
}

func (a *app) sczxLowBatteryPanel() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("低电量提醒（微信订阅配置）").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Button("读取设置").Disabled(func() bool { return sczxExtra.busy.Get() }).OnClick(a.sczxLoadLowConfig)
		})
		if a.sczxNotSelectedHint() {
			return
		}
		ui.Dynamic(func() {
			if !sczxExtra.lowLoaded.Get() {
				ui.Text("还没读取低电量提醒设置，点右上「读取设置」。").Style(small)
				return
			}
			ui.Switch(sczxExtra.lowEnabled, "开启低电量提醒")
			ui.Switch(sczxExtra.lowDisturb, "开启免打扰时段")
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				ui.TextInput(sczxExtra.lowStart).Label("免打扰开始 HH:MM:SS").Placeholder("23:00:00").Style(s.Width(170))
				ui.TextInput(sczxExtra.lowEnd).Label("免打扰结束 HH:MM:SS").Placeholder("08:00:00").Style(s.Width(170))
			})
			ui.Row().Style(s.Gap(8)).Children(func() {
				ui.PrimaryButton("保存低电量提醒").Disabled(func() bool { return sczxExtra.busy.Get() }).OnClick(a.sczxSaveLowConfig)
			})
		})
	})
}

func (a *app) sczxGPSPanel() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("最近定位").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Button("读取定位").Disabled(func() bool { return sczxExtra.busy.Get() }).OnClick(a.sczxLoadGPS)
			ui.Button("在地图中打开").OnClick(a.sczxOpenGPSMap)
		})
		if a.sczxNotSelectedHint() {
			return
		}
		ui.Dynamic(func() {
			g := sczxExtra.gps.Get()
			if !g.Loaded {
				ui.Text("还没读取定位，点右上「读取定位」。").Style(small)
				return
			}
			coord := "坐标已脱敏（防位置泄露）"
			if !a.privacyOn.Get() && (g.Lat != 0 || g.Lng != 0) {
				coord = fmt.Sprintf("%.5f, %.5f", g.Lat, g.Lng)
			}
			ui.Text(coord).Style(s.FontSize(15))
			ui.Text(fmt.Sprintf("定位时间 %s · 总里程 odo %.0f", g.TS, g.Odo)).Style(small)
		})
	})
}

func (a *app) sczxQueueBuzzer(status int) {
	sn := a.snap.Get()
	if sn.XSource != "sczx" || sn.XBatteryNo == "" {
		sczxExtra.note.Set("请先在仪表盘选中闪充智行电池并刷新")
		return
	}
	label := "停止蜂鸣"
	if status == 1 {
		label = "响铃 / 寻车"
	}
	sczxExtra.pending.Set("buzzer:" + strconv.Itoa(status))
	sczxExtra.pendingLabel.Set(label)
	sczxExtra.note.Set("再点「确认执行」才会下发")
}

func (a *app) sczxQueueMOS(detail int, label string) {
	sn := a.snap.Get()
	if sn.XSource != "sczx" || sn.XBatteryNo == "" || sn.XBmsSn == "" {
		sczxExtra.note.Set("缺少闪充智行电池元数据（bmsSn），请先刷新")
		return
	}
	sczxExtra.pending.Set("mos:" + strconv.Itoa(detail))
	sczxExtra.pendingLabel.Set(label)
	sczxExtra.note.Set("再点「确认执行」才会下发 MOS 控制")
}

func (a *app) sczxClearPending() {
	sczxExtra.pending.Set("")
	sczxExtra.pendingLabel.Set("")
	sczxExtra.note.Set("已取消")
}

func (a *app) sczxConfirmPending() {
	key := sczxExtra.pending.Get()
	label := sczxExtra.pendingLabel.Get()
	if key == "" || sczxExtra.busy.Get() {
		return
	}
	sn := a.snap.Get()
	if sn.XSource != "sczx" || sn.XBatteryNo == "" {
		sczxExtra.note.Set("当前不是闪充智行电池快照")
		return
	}
	c := loadSourcesConfig()
	client := core.New(c).SczxClient()
	uctx := ui.Current()
	sczxExtra.busy.Set(true)
	sczxExtra.note.Set("正在下发 " + label + "…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		var err error
		switch {
		case strings.HasPrefix(key, "buzzer:"):
			status, _ := strconv.Atoi(strings.TrimPrefix(key, "buzzer:"))
			err = client.BuzzerControl(ctx, sn.XBatteryNo, status)
		case strings.HasPrefix(key, "mos:"):
			detail, _ := strconv.Atoi(strings.TrimPrefix(key, "mos:"))
			err = client.MOSControl(ctx, sn.XBatteryNo, sn.XBmsSn, sn.XProviderID, detail, sn.XBatteryID)
		default:
			err = fmt.Errorf("未知操作")
		}
		uctx.Post(func() {
			sczxExtra.busy.Set(false)
			if err != nil {
				sczxExtra.note.Set(label + " 失败: " + err.Error())
				return
			}
			sczxExtra.pending.Set("")
			sczxExtra.pendingLabel.Set("")
			sczxExtra.note.Set(label + " 已下发，正在刷新电池状态…")
			a.refreshScxzOnline()
		})
	}()
}

func (a *app) sczxLoadLowConfig() {
	if sczxExtra.busy.Get() {
		return
	}
	sn := a.snap.Get()
	if sn.XSource != "sczx" || sn.XBatteryNo == "" {
		sczxExtra.note.Set("请先选中闪充智行电池并刷新")
		return
	}
	client := core.New(loadSourcesConfig()).SczxClient()
	uctx := ui.Current()
	sczxExtra.busy.Set(true)
	sczxExtra.note.Set("正在读取低电量提醒设置…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cfg, err := client.GetLowBatteryConfig(ctx, sn.XBatteryNo)
		uctx.Post(func() {
			sczxExtra.busy.Set(false)
			if err != nil {
				sczxExtra.note.Set("读取低电量提醒失败: " + err.Error())
				return
			}
			sczxExtra.lowID.Set(cfg.ID)
			sczxExtra.lowLoaded.Set(cfg.ID != 0)
			sczxExtra.lowEnabled.Set(cfg.Status == 1)
			sczxExtra.lowDisturb.Set(cfg.NotDisturbStatus == 1)
			if strings.TrimSpace(cfg.StartTime) != "" {
				sczxExtra.lowStart.Set(cfg.StartTime)
			}
			if strings.TrimSpace(cfg.EndTime) != "" {
				sczxExtra.lowEnd.Set(cfg.EndTime)
			}
			if cfg.ID == 0 {
				sczxExtra.note.Set("该电池还没有低电量提醒配置记录（id 为空），暂不能保存")
			} else {
				sczxExtra.note.Set("已读取低电量提醒设置")
			}
		})
	}()
}

func (a *app) sczxSaveLowConfig() {
	if sczxExtra.busy.Get() || !sczxExtra.lowLoaded.Get() || sczxExtra.lowID.Get() == 0 {
		sczxExtra.note.Set("请先读取低电量提醒设置")
		return
	}
	sn := a.snap.Get()
	if sn.XSource != "sczx" || sn.XBatteryNo == "" {
		sczxExtra.note.Set("请先选中闪充智行电池并刷新")
		return
	}
	cfg := sczx.LowBatteryConfig{
		ID: sczxExtra.lowID.Get(), SN: sn.XBatteryNo,
		Status: btoi(sczxExtra.lowEnabled.Get()), NotDisturbStatus: btoi(sczxExtra.lowDisturb.Get()),
		StartTime: strings.TrimSpace(sczxExtra.lowStart.Get()), EndTime: strings.TrimSpace(sczxExtra.lowEnd.Get()),
	}
	if cfg.StartTime == "" || cfg.EndTime == "" {
		sczxExtra.note.Set("请填写免打扰开始/结束时间（HH:MM:SS）")
		return
	}
	client := core.New(loadSourcesConfig()).SczxClient()
	uctx := ui.Current()
	sczxExtra.busy.Set(true)
	sczxExtra.note.Set("正在保存低电量提醒设置…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := client.SetLowBatteryConfig(ctx, cfg)
		uctx.Post(func() {
			sczxExtra.busy.Set(false)
			if err != nil {
				sczxExtra.note.Set("保存低电量提醒失败: " + err.Error())
				return
			}
			sczxExtra.note.Set("低电量提醒设置已保存")
		})
	}()
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (a *app) sczxLoadGPS() {
	if sczxExtra.busy.Get() {
		return
	}
	sn := a.snap.Get()
	if sn.XSource != "sczx" || sn.XBatteryNo == "" {
		sczxExtra.note.Set("请先选中闪充智行电池并刷新")
		return
	}
	client := core.New(loadSourcesConfig()).SczxClient()
	uctx := ui.Current()
	sczxExtra.busy.Set(true)
	sczxExtra.note.Set("正在读取闪充智行定位…")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		p, err := client.GPS(ctx, sn.XBatteryNo)
		uctx.Post(func() {
			sczxExtra.busy.Set(false)
			if err != nil {
				sczxExtra.note.Set("定位读取失败: " + err.Error())
				return
			}
			sczxExtra.gps.Set(sczxGPSUI{Loaded: true, Lat: p.Lat, Lng: p.Lng, Odo: p.Odo, TS: p.TS})
			sczxExtra.note.Set("已更新闪充智行定位")
		})
	}()
}

func (a *app) sczxOpenGPSMap() {
	g := sczxExtra.gps.Get()
	if !g.Loaded || (g.Lat == 0 && g.Lng == 0) {
		sczxExtra.note.Set("请先点「读取定位」")
		return
	}
	label := "闪充智行电池"
	if b, ok := a.selectedDashBattery(); ok && strings.TrimSpace(b.Name) != "" {
		label = strings.TrimSpace(b.Name)
	}
	ui.Current().OpenURL(mapURLFor(runtime.GOOS, g.Lat, g.Lng, label))
	sczxExtra.note.Set("已用系统默认地图/浏览器打开位置")
}

// mapURLFor chooses the platform-appropriate map URL:
// iOS -> Apple Maps app, Android -> geo: map intent,
// desktop (PC/Mac) -> 高德网页，由默认浏览器打开.
func mapURLFor(goos string, lat, lng float64, label string) string {
	escaped := url.QueryEscape(label)
	switch goos {
	case "ios":
		return fmt.Sprintf("maps://?ll=%.6f,%.6f&q=%s", lat, lng, escaped)
	case "android":
		// 安卓地图 App 直接读取 geo: 括号里的 UTF-8 名称；若做 QueryEscape 会显示成 %E5%B0%8F... 乱码。
		safe := strings.NewReplacer("(", " ", ")", " ", "&", " ", "?", " ", "#", " ").Replace(strings.TrimSpace(label))
		return fmt.Sprintf("geo:%.6f,%.6f?q=%.6f,%.6f(%s)", lat, lng, lat, lng, safe)
	default:
		return fmt.Sprintf("https://uri.amap.com/marker?position=%.6f,%.6f&name=%s", lng, lat, escaped)
	}
}
