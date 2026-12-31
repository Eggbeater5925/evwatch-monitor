package main

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
	"evwatch/internal/core"
	"evwatch/internal/source/sczx"
)

// 仪表盘按所选电池来源彻底分开：小哈只显示 BMS SOC / 小哈充电状态与桩侧 / 小哈历史，
// 台铃只显示台铃电压与原版充电阶段策略，两边互不混入对方的指标和判据。

var (
	socBig     = s.Of(s.FontSize(44), s.FontWeight(s.Bold))
	metricVal  = s.Of(s.FontSize(19), s.FontWeight(s.Bold))
	sectionCap = s.Of(s.FontSize(13), s.FontWeight(s.Bold))
)

func clampFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// socBarColor 电量条颜色：低于 20% 红、低于 35% 橙，其余绿；充电中统一用 Success。
func socBarColor(soc float64) s.Color {
	switch {
	case soc < 20:
		return s.Palette.Danger
	case soc < 35:
		return s.Palette.Warning
	default:
		return s.Palette.Success
	}
}

func chargeStatusTitle(st int) string {
	switch st {
	case 1:
		return "正在充电"
	case -1:
		return "已断电"
	default:
		return "未充电"
	}
}

func chargeStatusColor(st int) s.Color {
	switch st {
	case 1:
		return s.Palette.Success
	case -1:
		return s.Palette.Warning
	default:
		return s.Palette.TextMuted
	}
}

// sczxStatusLabel is the user-facing status for 闪充智行. The API's status=2
// with essentially zero current is a resting/discharge-MOS-on state, not real
// riding current; show it as standby instead of the mini program's 放电中.
func sczxStatusLabel(status int, current float64, raw string) string {
	if status == 2 && math.Abs(current) < 0.05 {
		return "待机中"
	}
	if raw != "" {
		return raw
	}
	return sczx.StatusText(status)
}

// bmsStatusTitle / bmsStatusColor / bmsChargeLabel present the current BMS
// snapshot. xiaoha keeps its historical chargeStatus text; sczx uses the
// 0/1/2/-1 enum from 闪充智行 (which has a real 放电中/空闲中/离线中 state).
func bmsStatusTitle(sn snapshot) string {
	if sn.XSource == "sczx" {
		return sczxStatusLabel(sn.XStatusRaw, sn.XCurrent, sn.XStatusText)
	}
	return chargeStatusTitle(sn.XChargeStat)
}

func bmsChargeLabel(sn snapshot) string {
	if sn.XSource == "sczx" {
		return sczxStatusLabel(sn.XStatusRaw, sn.XCurrent, sn.XStatusText)
	}
	return chargeLabel(sn.XChargeStat)
}

func bmsStatusColor(sn snapshot) s.Color {
	if sn.XSource == "sczx" {
		switch sn.XStatusRaw {
		case 1:
			return s.Palette.Success
		case 2:
			if math.Abs(sn.XCurrent) < 0.05 {
				return s.Palette.TextMuted
			}
			return s.Palette.Warning
		case -1:
			return s.Palette.Danger
		default:
			return s.Palette.TextMuted
		}
	}
	return chargeStatusColor(sn.XChargeStat)
}

// topStatusText is the status pill in the top toolbar. It must follow the
// selected battery: tailg has its own voltage-stage state, not the BMS status
// left over from xiaoha/sczx (e.g. sczx's 放电中 while viewing 台铃).
func (a *app) topStatusText() string {
	if b, ok := a.selectedDashBattery(); ok && b.Source == "tailg" {
		if a.tgDash != nil {
			if td := a.tgDash.Peek(); td.Has && td.R.State != "" {
				return td.R.Label()
			}
		}
		return "台铃"
	}
	return bmsStatusTitle(a.snap.Get())
}

func chargePowerW(v snapshot) float64 {
	cur := math.Abs(v.XCurrent)
	return v.XVolt * cur
}

// activePileSummary 汇总桩侧查询结果，充电中的排在最前展示。
func activePileSummary(res []accountChargeResult) (string, []accountChargeResult) {
	cp := append([]accountChargeResult(nil), res...)
	sort.SliceStable(cp, func(i, j int) bool { return cp[i].Active && !cp[j].Active })
	n := 0
	for _, r := range cp {
		if r.Active {
			n++
		}
	}
	if len(cp) == 0 {
		return "桩侧订单：尚未查询（点上方「在线刷新」或「查询桩侧订单」）", nil
	}
	if n == 0 {
		return fmt.Sprintf("桩侧订单：已查 %d 个账号，均未在充电", len(cp)), cp
	}
	return fmt.Sprintf("桩侧订单：%d 个账号正在充电（共查 %d 个）", n, len(cp)), cp
}

func (a *app) selectedDashBattery() (config.Battery, bool) {
	c := loadSourcesConfig()
	if len(c.Batteries) == 0 {
		return config.Battery{}, false
	}
	id := a.dashBattID.Get()
	for _, b := range c.Batteries {
		if b.ID == id {
			return b, true
		}
	}
	return c.Batteries[0], true
}

func (a *app) viewingBattery(source, batteryNo string) bool {
	b, ok := a.selectedDashBattery()
	if !ok {
		return true
	}
	if b.Source != source {
		return false
	}
	if strings.TrimSpace(b.BatteryNo) != "" && strings.TrimSpace(batteryNo) != "" && strings.TrimSpace(b.BatteryNo) != strings.TrimSpace(batteryNo) {
		return false
	}
	return true
}

func (a *app) selectDashBattery(b config.Battery) {
	prev, hadPrev := a.selectedDashBattery()
	a.dashBattID.Set(b.ID)
	c := loadSourcesConfig()
	c.Src("ui")["dash_battery_id"] = b.ID
	_ = c.Save(effectiveConfigPath())
	a.pileMultiResults.Set(nil)
	a.pileMultiNote.Set("")
	a.pushAndroidBatteryWidget()
	a.xNote.Set("")
	a.liveNote.Set("")
	a.loadRideActiveForCurrent()
	if b.Source == "tailg" {
		// 从另一辆台铃车切过来时清空缓存电压/时间，避免新车离线时仍显示旧车电压
		if hadPrev && prev.Source == "tailg" && prev.ID != b.ID {
			sn := a.snap.Peek()
			sn.TVolt = 0
			sn.TTime = ""
			a.snap.Set(sn)
		}
		a.refreshTailgOnline()
	} else if b.Source == "sczx" {
		a.refreshScxzOnline()
	} else {
		a.refreshXiaohaOnline()
	}
}

// estimateTailgSOC 按串数与化学体系从电压粗估 SOC（台铃接口没有可信 SOC 时的参考值，非 BMS 精确电量）。
func estimateTailgSOC(volt float64, cells int, chem string) float64 {
	if volt <= 0 || cells <= 0 {
		return 0
	}
	v := volt / float64(cells)
	type pt struct{ v, s float64 }
	pts := []pt{{3.00, 0}, {3.18, 15}, {3.25, 40}, {3.30, 62}, {3.35, 85}, {3.45, 95}, {3.65, 100}}
	if chem == "nmc" || chem == "三元" {
		pts = []pt{{3.0, 0}, {3.4, 15}, {3.6, 35}, {3.7, 55}, {3.85, 80}, {4.0, 92}, {4.2, 100}}
	}
	if v <= pts[0].v {
		return 0
	}
	for i := 1; i < len(pts); i++ {
		if v <= pts[i].v {
			t := (v - pts[i-1].v) / (pts[i].v - pts[i-1].v)
			return pts[i-1].s + t*(pts[i].s-pts[i-1].s)
		}
	}
	return 100
}

func (a *app) tailgCalibratedCellsChem() (int, string) {
	m := loadSourcesConfig().Src("tailg")
	cells := 20
	switch v := m["cells"].(type) {
	case float64:
		if v > 0 {
			cells = int(v)
		}
	case int:
		if v > 0 {
			cells = v
		}
	}
	chem, _ := m["chemistry"].(string)
	if chem == "" {
		chem = "lfp"
	}
	return cells, chem
}

func (a *app) dashBatterySwitcher() {
	ui.Dynamic(func() {
		_ = a.srcVersion.Get()
		c := loadSourcesConfig()
		if len(c.Batteries) == 0 {
			return
		}
		id := a.dashBattID.Get()
		ui.Column().Style(s.Gap(6)).Children(func() {
			ui.Text("当前电池").Style(fieldLabel)
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				for _, b := range c.Batteries {
					bb := b
					srcTag := map[string]string{"xiaoha": "小哈", "tailg": "台铃", "sczx": "闪充智行"}[bb.Source]
					label := bb.Name + "（" + srcTag + "）"
					on := bb.ID == id
					if on {
						ui.PrimaryButton(label).OnClick(func() { a.selectDashBattery(bb) })
					} else {
						ui.Button(label).OnClick(func() { a.selectDashBattery(bb) })
					}
				}
			})
		})
	})
}

func (a *app) dashboardView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(820)).Children(func() {
			ui.Show(func() bool { return a.snap.Get().Err != "" }, func() {
				ui.Text(func() string { return "提示：" + a.snap.Get().Err }).Style(s.TextColor(s.Palette.Danger))
			})
			// 首次未配置电池凭证时显示的非阻塞新手引导入口（可永久关闭）
			ui.Show(a.showGuideBanner, func() {
				ui.Column().Style(cardStyle).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Icon(svgFor("lightbulb")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent))
						ui.Text("第一次使用？按 4 步配好电池、充电与推送").Style(s.FontSize(13), s.Grow(1))
					})
					ui.Row().Style(s.Gap(10)).Children(func() {
						ui.PrimaryButton("新手引导").OnClick(a.openGuide)
						ui.Button("不再提示").OnClick(a.dismissGuideBanner)
					})
				})
			})

			// 电池切换 + 按来源彻底分开渲染：小哈就是小哈，台铃就是台铃
			a.dashBatterySwitcher()
			ui.Dynamic(func() {
				b, ok := a.selectedDashBattery()
				if ok && b.Source == "tailg" {
					a.tailgDashboardBody(b)
				} else {
					a.xiaohaDashboardBody()
				}
			})
		})
	})
}

// xiaohaDashboardBody 只渲染小哈 BMS 相关内容（SOC、小哈充电状态与桩侧订单、小哈历史曲线）。
func (a *app) xiaohaDashboardBody() {
	ui.Column().Style(s.Gap(14)).Children(func() {
		a.xiaohaBatteryCard()

		ui.Column().Style(cardStyle).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(svgFor("plug")).Style(s.Width(17), s.Height(17), s.TextColor(s.Palette.Accent))
				ui.Text("充电状态").Style(cardTitle)
				ui.Spacer()
				ui.Dynamic(func() {
					sn := a.snap.Get()
					ui.Text(bmsChargeLabel(sn)).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(bmsStatusColor(sn))))
				})
			})
			ui.Dynamic(func() {
				v := a.snap.Get()
				ui.Row().Style(s.Gap(12)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						ui.Text("电流").Style(fieldLabel)
						ui.Text(fmt.Sprintf("%.2f A", v.XCurrent)).Style(metricVal)
					})
					ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						ui.Text("电压").Style(fieldLabel)
						ui.Text(fmt.Sprintf("%.2f V", v.XVolt)).Style(metricVal)
					})
					ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						ui.Text("估算功率").Style(fieldLabel)
						ui.Text(fmt.Sprintf("%.0f W", chargePowerW(v))).Style(metricVal)
					})
				})
				if v.XChargeStat == 1 {
					capAh := estimateCapacityAh(v.XRemain, v.XSOC)
					if mins, ok := core.EstimateFullMinutes(v.XSOC, math.Abs(v.XCurrent), capAh); ok {
						h, m := mins/60, mins%60
						dur := fmt.Sprintf("%d 分钟", m)
						if h > 0 && m == 0 {
							dur = fmt.Sprintf("%d 小时", h)
						} else if h > 0 {
							dur = fmt.Sprintf("%d 小时 %d 分钟", h, m)
						}
						etaAt := time.Now().Add(time.Duration(mins) * time.Minute).Format("15:04")
						ui.Text(fmt.Sprintf("预计还需约 %s 充满（约 %s 充满）", dur, etaAt)).Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent)))
					}
				}
			})
			ui.Divider()
			ui.Dynamic(func() {
				_ = a.srcVersion.Get()
				res := a.pileMultiResults.Get()
				note := a.pileMultiNote.Get()
				txt, items := activePileSummary(res)
				if note != "" && len(res) == 0 {
					txt += "（" + note + "）"
				}
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text(txt).Style(sectionCap)
					for _, it := range items {
						ui.Text(it.Text).Style(s.Of(s.FontSize(13), s.TextColor(chargeResultColor(it.Active))))
					}
				})
			})
			ui.Text("BMS 满电或退出充电时自动结束绑定订单。").Style(small)
		})

		a.historyCard()

		ui.Column().Style(cardStyle).Children(func() {
			ui.Text("参考信息").Style(cardTitle)
			ui.Text("单体/限流/GPS 在「电池扩展」，查单在「充电桩」。").Style(small)
		})
	})
}

// tailgDashboardBody 只渲染台铃电压与充电阶段，以及紧挨着的台铃策略配置，不混入小哈卡片。
func (a *app) tailgDashboardBody(b config.Battery) {
	ui.Column().Style(s.Gap(14)).Children(func() {
		a.tailgBatteryCard(b)
		ui.Column().Style(cardStyle).Children(func() {
			a.tailgStrategyPanel()
		})
	})
}

func (a *app) xiaohaBatteryCard() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(svgFor("batteryBolt")).Style(s.Width(17), s.Height(17), s.TextColor(s.Palette.Accent))
			ui.Text(func() string {
				if b, ok := a.selectedDashBattery(); ok && b.Name != "" {
					return "电池电量 · " + b.Name
				}
				return "电池电量"
			}).Style(cardTitle)
			ui.Spacer()
			ui.Dynamic(func() {
				sn := a.snap.Get()
				ui.Text(bmsStatusTitle(sn)).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(bmsStatusColor(sn))))
			})
		})

		ui.Row().Style(s.Gap(14), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return fmt.Sprintf("%.0f%%", a.snap.Get().XSOC) }).Style(socBig)
			ui.Column().Style(s.Gap(2), s.Padding(0, 0, 8, 0)).Children(func() {
				ui.Text("BMS SOC").Style(muted)
				ui.Text(func() string {
					v := a.snap.Get()
					if v.XEndurance == "" {
						return "预估续航 —"
					}
					return "预估续航 " + v.XEndurance
				}).Style(small)
			})
			ui.Spacer()
			ui.Column().Style(s.Gap(2), s.Padding(0, 0, 8, 0)).Children(func() {
				ui.Text("剩余容量").Style(fieldLabel)
				ui.Text(func() string { return orDash(a.snap.Get().XRemain) }).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
			})
		})

		ui.Dynamic(func() {
			soc := a.snap.Get().XSOC
			pb := ui.ProgressBar(func() float64 { return clampFloat(soc/100, 0, 1) })
			pb.Style(s.Height(28), s.Radius(8), s.Background(s.Palette.Border.Alpha(0.4)), s.TextColor(socBarColor(soc)))
			pb.Label("电池电量条")
		})
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			ui.Text("0%").Style(small)
			ui.Spacer()
			ui.Text("20%").Style(small)
			ui.Spacer()
			ui.Text("50%").Style(small)
			ui.Spacer()
			ui.Text("80%").Style(small)
			ui.Spacer()
			ui.Text("100%").Style(small)
		})

		ui.Text(func() string {
			v := a.snap.Get()
			if !v.OK {
				if v.XSource == "sczx" {
					return "还没有电池数据，点下方「在线刷新」获取闪充智行电池 SOC"
				}
				return "还没有电池数据，点下方「在线刷新」获取小哈电池 SOC"
			}
			return fmt.Sprintf("电压 %.2f V · 电池 %s", v.XVolt, a.batteryAliasFor(v.XBatteryNo))
		}).Style(s.FontSize(14))
		ui.Row().Style(s.Gap(10)).Children(func() {
			ui.PrimaryButton("在线刷新电量/充电").Style(s.Grow(1)).OnClick(a.refreshSelectedBMSOnline)
			ui.Button("查询桩侧订单").Style(s.Grow(1)).OnClick(a.queryDashPileOrders)
		})
		ui.Show(func() bool { return a.xNote.Get() != "" }, func() {
			ui.Text(a.xNote).Style(small)
		})
		ui.Show(func() bool { return a.snap.Get().XReport != "" }, func() {
			ui.Text(func() string { return "BMS 报告：" + a.snap.Get().XReport }).Style(small)
		})
		ui.Text(a.pollNote).Style(small)
	})
}

func (a *app) tailgBatteryCard(b config.Battery) {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(svgFor("battery")).Style(s.Width(17), s.Height(17), s.TextColor(s.Palette.Accent))
			ui.Text("台铃电压 · " + b.Name).Style(cardTitle)
			ui.Spacer()
			ui.Text("台铃电压策略").Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent)))
		})

		// 左：电压数字与单位同一行不折行；右：充电阶段短标签，窄屏不再挤压换行
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Dynamic(func() {
				tv := a.snap.Get().TVolt
				numTxt := "—"
				if tv > 0 {
					numTxt = fmt.Sprintf("%.2f", tv)
				}
				ui.Row().Style(s.Align(s.End), s.Gap(4), s.Shrink(0), s.NoWrap(true)).Children(func() {
					ui.Text(numTxt).Style(s.Of(s.FontSize(36), s.FontWeight(s.Bold), s.NoWrap(true), s.Shrink(0)))
					ui.Text("V").Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted), s.Padding(0, 0, 5, 0), s.NoWrap(true)))
				})
			})
			ui.Spacer()
			ui.Column().Style(s.Gap(2), s.Shrink(0)).Children(func() {
				ui.Text("充电阶段").Style(fieldLabel)
				ui.Dynamic(func() {
					st := a.tgDash.Get()
					lbl := "样本积累中"
					col := s.Palette.TextMuted
					if st.Has {
						lbl = st.R.Label()
						col = tgStateColor(st.R.State)
					}
					ui.Text(lbl).Style(s.Of(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(col), s.NoWrap(true)))
				})
			})
		})
		ui.Text("台铃整车电压 · 只判充电阶段，不估电量百分比").Style(small)

		// 四阶段状态胶囊条（未充电 → 充电中 → 已到顶 → 已充满）
		ui.Dynamic(func() {
			st := a.tgDash.Get()
			cur := ""
			if st.Has {
				cur = st.R.State
			}
			steps := []struct{ k, label string }{
				{core.StateIdle, "未充电"}, {core.StateCharging, "充电中"}, {core.StateAtPeak, "已到顶"}, {core.StateFull, "已充满"},
			}
			ui.Row().Style(s.Gap(8)).Children(func() {
				for _, sp := range steps {
					ss := sp
					isCur := cur == ss.k
					bg := s.Palette.Surface
					fg := s.Palette.TextMuted
					if isCur {
						bg = tgStateColor(ss.k).Alpha(0.16)
						fg = tgStateColor(ss.k)
					}
					ui.Box().Style(s.Grow(1), s.Height(32), s.Radius(8), s.Background(bg), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
						ui.Text(ss.label).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(fg)))
					})
				}
			})
		})

		// 策略判据原因与关键指标
		ui.Dynamic(func() {
			st := a.tgDash.Get()
			if !st.Has {
				ui.Column().Style(s.Gap(4)).Children(func() {
					ui.Text("判据：正在积累电压样本（跨度满 5 分钟后开始判断）").Style(s.FontSize(13))
					ui.Text(fmt.Sprintf("累计样本 %d", st.Samples)).Style(small)
				})
				return
			}
			kTxt := "—"
			if st.R.HasK {
				kTxt = fmt.Sprintf("%.1f%%", st.R.K*100)
			}
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text("判据：" + st.R.Reason).Style(s.FontSize(13))
				ui.Text(fmt.Sprintf("峰值比 %s · 回落 %.1f%% · 持平 %.0f 分 · 样本 %d", kTxt, st.R.Drop*100, st.R.FlatMin, st.Samples)).Style(small)
			})
		})
		ui.Show(func() bool { return a.tgDash.Get().Suggest != "" }, func() {
			ui.Text(func() string {
				st := a.tgDash.Get()
				return fmt.Sprintf("策略建议体系：%s（置信度 %s，可在下方校准）", st.Suggest, st.SuggestConf)
			}).Style(small)
		})

		ui.PrimaryButton("在线刷新台铃电压").Style(s.Width(s.Fill)).OnClick(a.refreshTailgOnline)
		ui.Show(func() bool { return a.liveNote.Get() != "" }, func() {
			ui.Text(a.liveNote).Style(small)
		})
		ui.Dynamic(func() {
			sn := a.snap.Get()
			txt := "尚未采到台铃电压（电池离线/休眠时服务端不下发电压，可点上方重试）"
			if sn.TTime != "" && sn.TVolt > 0 {
				txt = "采样时间：" + sn.TTime
			}
			ui.Text(txt).Style(small)
		})
	})
}

func chargeResultColor(active bool) s.Color {
	if active {
		return s.Palette.Success
	}
	return s.Palette.TextMuted
}

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

// queryDashPileOrders 只查询当前查看电池显式绑定的充电平台账号。
// 不再回退到其他电池的绑定或全部已保存账号，避免闪充电池串到小哈的铁塔主号。
func (a *app) queryDashPileOrders() {
	c := loadSourcesConfig()
	var targets []config.Account
	if b, ok := a.selectedDashBattery(); ok {
		targets = targetAccountsForQuery(c, b.ID)
	}
	if len(targets) == 0 {
		a.pileMultiResults.Set(nil)
		a.pileMultiNote.Set("当前电池未绑定充电平台账号（去「数据源」给这块电池勾选账号）")
		return
	}
	if a.pileQueryBusy.Peek() {
		return
	}
	post := a.capturePoster()
	a.pileQueryBusy.Set(true)
	a.pileMultiNote.Set("正在查询桩侧订单…")
	go func() {
		res := runAccountChargeQueries(context.Background(), c, targets)
		post(func() {
			a.pileQueryBusy.Set(false)
			a.pileMultiResults.Set(res)
			a.pileMultiNote.Set("已更新 " + time.Now().Format("15:04:05"))
			a.logf("遥测状态", "仪表盘桩侧订单查询完成，共 "+fmt.Sprint(len(res))+" 个账号")
			a.maybeAutoReloginExpired(c, res, nil)
		})
	}()
}

// batteryAliasFor 优先用电池备注名展示，避免仪表盘直接露出电池编号。
func (a *app) batteryAliasFor(no string) string {
	c := loadSourcesConfig()
	for _, b := range c.Batteries {
		if no != "" && b.BatteryNo == no && strings.TrimSpace(b.Name) != "" {
			return b.Name
		}
	}
	if len(c.Batteries) > 0 && strings.TrimSpace(c.Batteries[0].Name) != "" {
		return c.Batteries[0].Name
	}
	return "小哈电池"
}
