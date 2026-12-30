package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/core"
)

func rideBatteryShortSN(no string) string {
	no = strings.TrimSpace(no)
	if len(no) > 4 {
		return no[len(no)-4:]
	}
	return no
}

func rideBatteryLabel(no string) string {
	no = strings.TrimSpace(no)
	if no == "" {
		return "未知电池"
	}
	for _, b := range loadSourcesConfig().Batteries {
		if strings.TrimSpace(b.BatteryNo) == no {
			if name := strings.TrimSpace(b.Name); name != "" {
				return name
			}
			switch b.Source {
			case "xiaoha":
				return "小哈 · " + rideBatteryShortSN(no)
			case "sczx":
				return "闪充智行 · " + rideBatteryShortSN(no)
			case "tailg":
				return "台铃 · " + rideBatteryShortSN(no)
			}
		}
	}
	return "电池 " + rideBatteryShortSN(no)
}

func (a *app) rideBatteryOptions() []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range a.rideRecords.Get() {
		no := strings.TrimSpace(r.BatteryNo)
		if no != "" && !seen[no] {
			seen[no] = true
			out = append(out, no)
		}
	}
	return out
}

func equalRideRecords(a, b []core.RideRecord) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (a *app) refreshRideRecords() {
	for _, msg := range a.settleIdleRide() {
		a.logf("提醒", msg)
		a.pushAlert(msg)
	}
	a.loadRideActiveForCurrent()
	a.rideRecords.Set(loadRideRecordsDB(200))
}

func (a *app) importRideHistory() {
	cfg := core.RideConfigFromConfig(loadSourcesConfig())
	n, err := extractRidesFromHistoryDB(cfg)
	if err != nil {
		a.rideNote.Set("提取失败：" + err.Error())
		return
	}
	a.refreshRideRecords()
	if n == 0 {
		a.rideNote.Set("历史采样中暂未发现符合条件的骑行片段")
		return
	}
	a.rideNote.Set(fmt.Sprintf("已从历史采样提取并同步 %d 条骑行记录", n))
}

func (a *app) filteredRideRecords() []core.RideRecord {
	all := a.rideRecords.Get()
	f := a.rideFilter.Get()
	bf := strings.TrimSpace(a.rideBatteryFilter.Get())
	var cutoff int64
	if f == 1 {
		cutoff = time.Now().Add(-7 * 24 * time.Hour).Unix()
	} else if f == 2 {
		cutoff = time.Now().Add(-30 * 24 * time.Hour).Unix()
	}
	if cutoff == 0 && bf == "" {
		return all
	}
	out := make([]core.RideRecord, 0, len(all))
	for _, r := range all {
		if cutoff > 0 && r.StartTS < cutoff {
			continue
		}
		if bf != "" && strings.TrimSpace(r.BatteryNo) != bf {
			continue
		}
		out = append(out, r)
	}
	return out
}

type rideSummary struct {
	Count    int
	Duration int64
	UsedAh   float64
	UsedKWh  float64
}

func summarizeRides(recs []core.RideRecord) rideSummary {
	var sum rideSummary
	sum.Count = len(recs)
	for _, r := range recs {
		sum.Duration += r.Duration
		sum.UsedAh += r.UsedAh
		sum.UsedKWh += r.UsedKWh
	}
	return sum
}

func formatRideTimeRange(startTS, endTS int64) string {
	st := time.Unix(startTS, 0)
	et := time.Unix(endTS, 0)
	if st.Format("2006-01-02") == et.Format("2006-01-02") {
		return fmt.Sprintf("%s  %s → %s", st.Format("01-02"), st.Format("15:04"), et.Format("15:04"))
	}
	return fmt.Sprintf("%s → %s", st.Format("01-02 15:04"), et.Format("01-02 15:04"))
}

func formatRideSOCLine(startSOC, endSOC float64) string {
	d := startSOC - endSOC
	verb := "耗"
	if d < 0 {
		verb = "增"
	}
	return fmt.Sprintf("电量 %.0f%% → %.0f%%（%s %.0f%%）", startSOC, endSOC, verb, math.Abs(d))
}

func (a *app) rideView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(760)).Children(func() {
			// 顶部标题与操作栏
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text("骑行记录").Style(cardTitle)
				ui.Spacer()
				ui.Button("刷新").Style(s.Height(28), s.FontSize(12), s.Padding(0, 10)).OnClick(func() {
					a.rideNote.Set("")
					a.refreshRideRecords()
				})
				ui.Button("历史提取").Style(s.Height(28), s.FontSize(12), s.Padding(0, 10)).OnClick(a.importRideHistory)
				ui.Dynamic(func() {
					if len(a.rideRecords.Get()) > 0 {
						ui.Button("清空").Style(s.Height(28), s.FontSize(12), s.Padding(0, 10)).OnClick(func() {
							if err := clearRideRecordsDB(); err != nil {
								a.rideNote.Set("清空失败：" + err.Error())
								return
							}
							a.rideNote.Set("已清空全部骑行记录")
							a.refreshRideRecords()
						})
					}
				})
			})

			ui.Show(func() bool { return a.rideNote.Get() != "" }, func() {
				ui.Text(a.rideNote).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.Accent)))
			})

			// 当前骑行状态卡片
			a.rideActiveCard()

			// 统计与筛选卡片
			a.rideSummaryCard()

			// 历史骑行列表
			a.rideListCard()
		})
	})
}

func (a *app) rideActiveCard() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Dynamic(func() {
			st := a.rideActive.Get()
			cfg := core.RideConfigFromConfig(loadSourcesConfig())
			if st.Riding && st.StartTS > 0 {
				elapsed := st.LastMoveTS - st.StartTS
				if elapsed < 0 {
					elapsed = 0
				}
				ref := st.LastSeenTS
				if ref <= 0 {
					ref = st.LastMoveTS
				}
				idleSec := time.Now().Unix() - ref
				if idleSec < 0 {
					idleSec = 0
				}
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(4), s.Background(s.Palette.Success))
					ui.Text("正在骑行中").Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.Success)))
					if b, ok := a.selectedDashBattery(); ok && strings.TrimSpace(b.BatteryNo) != "" {
						ui.Box().Style(s.Padding(2, 8), s.Radius(10), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
							ui.Text(rideBatteryLabel(b.BatteryNo)).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
						})
					}
					ui.Spacer()
					ui.Text("已行驶 " + core.RideDurText(elapsed)).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold)))
					ui.Button("手动结束").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
						msgs, rec := a.finishRideNow()
						for _, msg := range msgs {
							a.logf("提醒", msg)
						}
						if rec != nil {
							a.rideNote.Set("已手动结算本次骑行记录")
						}
					})
				})
				ui.Text(fmt.Sprintf("出发时间：%s · %s", time.Unix(st.StartTS, 0).Format("01-02 15:04:05"), formatRideSOCLine(st.StartSOC, st.LastSOC))).Style(s.FontSize(13))
				meta := ""
				if st.StartVolt > 0 || st.LastVolt > 0 {
					meta = fmt.Sprintf("电压变化：%.2f V → %.2f V · ", st.StartVolt, st.LastVolt)
				}
				ui.Text(fmt.Sprintf("%s已静默 %s（静默满 %d 分钟或充电时自动结算）", meta, core.RideDurText(idleSec), cfg.Silence/60)).Style(small)
				return
			}
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Column().Style(s.Gap(4), s.Grow(1)).Children(func() {
					ui.Text("当前未在骑行中").Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
					stateLabel := "已开启自动记录"
					if !cfg.Enabled {
						stateLabel = "已关闭（可在推送通知中开启）"
					}
					ui.Text(fmt.Sprintf("%s · 放电 ≤ -%.1f A 启动 · 静默 %d 分钟或充电时结束", stateLabel, cfg.RideCurrent, cfg.Silence/60)).Style(small)
				})
				ui.Button("推送设置").OnClick(func() { a.selectTab(tabIndex("推送通知")) })
			})
		})
	})
}

func (a *app) rideSummaryCard() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text("行程统计").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			labels := []string{"全部", "近 7 天", "近 30 天"}
			for i, lab := range labels {
				idx := i
				l := lab
				ui.Dynamic(func() {
					if a.rideFilter.Get() == idx {
						ui.PrimaryButton(l).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() { a.rideFilter.Set(idx) })
					} else {
						ui.Button(l).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() { a.rideFilter.Set(idx) })
					}
				})
			}
		})
		ui.Dynamic(func() {
			opts := a.rideBatteryOptions()
			if len(opts) < 2 {
				return
			}
			cur := strings.TrimSpace(a.rideBatteryFilter.Get())
			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				if cur == "" {
					ui.PrimaryButton("全部电池").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() { a.rideBatteryFilter.Set("") })
				} else {
					ui.Button("全部电池").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() { a.rideBatteryFilter.Set("") })
				}
				for _, no := range opts {
					bno := no
					label := rideBatteryLabel(bno)
					if cur == bno {
						ui.PrimaryButton(label).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() { a.rideBatteryFilter.Set(bno) })
					} else {
						ui.Button(label).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() { a.rideBatteryFilter.Set(bno) })
					}
				}
			})
		})
		ui.Dynamic(func() {
			sum := summarizeRides(a.filteredRideRecords())
			if sum.Count == 0 {
				ui.Text("暂无统计数据").Style(muted)
				return
			}
			ui.Row().Style(s.Gap(12), s.Align(s.Stretch), s.Wrap(true)).Children(func() {
				rideStatBox("累计骑行", fmt.Sprintf("%d 次", sum.Count))
				rideStatBox("累计时长", core.RideDurText(sum.Duration))
				rideStatBox("累计耗电", fmt.Sprintf("%.1f Ah · %.2f 度", sum.UsedAh, sum.UsedKWh))
			})
		})
	})
}

func rideStatBox(label, val string) {
	ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(160), s.Gap(4), s.Padding(12, 14), s.Radius(10), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
		ui.Text(label).Style(small)
		ui.Text(val).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold), s.SingleLine(true)))
	})
}

func (a *app) rideListCard() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Text(func() string {
			return fmt.Sprintf("历史行程（%d 条）", len(a.filteredRideRecords()))
		}).Style(s.FontWeight(s.Bold))
		ui.Dynamic(func() {
			recs := a.filteredRideRecords()
			if len(recs) == 0 {
				ui.Column().Style(s.Gap(6), s.Padding(12, 0)).Children(func() {
					ui.Text("暂无已完成的骑行记录").Style(muted)
					ui.Text("放电达阈值后自动记录。").Style(small)
				})
				return
			}
			for _, rec := range recs {
				r := rec
				ui.Column().Style(s.Gap(6), s.Padding(10, 4)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(formatRideTimeRange(r.StartTS, r.EndTS)).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
						ui.Spacer()
						if r.ID > 0 {
							ui.Button("删除").Style(s.Height(24), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
								if err := deleteRideRecordDB(r.ID); err != nil {
									a.rideNote.Set("删除失败：" + err.Error())
									return
								}
								a.refreshRideRecords()
							})
						}
					})
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Box().Style(s.Padding(2, 8), s.Radius(10), s.Background(s.Palette.Accent.Alpha(0.14))).Children(func() {
							ui.Text(core.RideDurText(r.Duration)).Style(s.Of(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent)))
						})
						if strings.TrimSpace(r.BatteryNo) != "" {
							ui.Box().Style(s.Padding(2, 8), s.Radius(10), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
								ui.Text(rideBatteryLabel(r.BatteryNo)).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
							})
						}
					})
					ui.Text(formatRideSOCLine(r.StartSOC, r.EndSOC)).Style(s.FontSize(13))
					detail := ""
					if r.UsedAh > 0 {
						detail = fmt.Sprintf("耗电 %.2f Ah ≈ %.2f 度", r.UsedAh, r.UsedKWh)
					} else {
						detail = "容量记录不足，未估算耗电量"
					}
					if r.StartVolt > 0 || r.EndVolt > 0 {
						detail += fmt.Sprintf(" · 电压 %.2fV → %.2fV", r.StartVolt, r.EndVolt)
					}
					ui.Text(detail).Style(small)
				})
				ui.Divider()
			}
		})
	})
}
