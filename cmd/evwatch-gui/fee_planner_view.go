package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
	"evwatch/internal/core"
)

type feeTierDraft struct {
	minW *ui.Signal[string]
	maxW *ui.Signal[string]
	feeH *ui.Signal[string]
}

type feePlannerState struct {
	initialized bool
	selectedID  *ui.Signal[string]
	name        *ui.Signal[string]
	elec        *ui.Signal[string]
	tiers       []*feeTierDraft
	tierVersion *ui.Signal[int]
	note        *ui.Signal[string]

	volt  *ui.Signal[string]
	ah    *ui.Signal[string]
	eff   *ui.Signal[string]
	from  *ui.Signal[string]
	to    *ui.Signal[string]
	hours *ui.Signal[string]
	minA  *ui.Signal[string]
	maxA  *ui.Signal[string]
}

var feePlanner = &feePlannerState{
	selectedID:  ui.NewSignal(""),
	name:        ui.NewSignal(""),
	elec:        ui.NewSignal("0.65"),
	tierVersion: ui.NewSignal(0),
	note:        ui.NewSignal(""),
	volt:        ui.NewSignal("66"),
	ah:          ui.NewSignal("45"),
	eff:         ui.NewSignal("92"),
	from:        ui.NewSignal("30"),
	to:          ui.NewSignal("90"),
	hours:       ui.NewSignal("0"),
	minA:        ui.NewSignal("4"),
	maxA:        ui.NewSignal("16"),
}

func defaultFeeProfiles() []config.FeeProfile {
	tiers := make([]config.FeeTier, 0, len(core.DefaultPowerFeeTiers))
	for _, t := range core.DefaultPowerFeeTiers {
		tiers = append(tiers, config.FeeTier{MinW: t.MinW, MaxW: t.MaxW, FeePerHour: t.FeePerHour})
	}
	return []config.FeeProfile{
		{
			ID:         "default",
			Name:       "示例充电桩（可改名）",
			ElecPerKWh: 0.65,
			Tiers:      tiers,
		},
	}
}

func effectiveFeeProfiles(c *config.Config) []config.FeeProfile {
	if c != nil && len(c.FeeProfiles) > 0 {
		return c.FeeProfiles
	}
	return defaultFeeProfiles()
}

func (f *feePlannerState) loadProfile(p config.FeeProfile) {
	f.selectedID.Set(p.ID)
	f.name.Set(p.Name)
	elec := p.ElecPerKWh
	if elec <= 0 {
		elec = 0.65
	}
	f.elec.Set(strconv.FormatFloat(elec, 'f', 2, 64))
	f.tiers = make([]*feeTierDraft, 0, len(p.Tiers))
	for _, t := range p.Tiers {
		f.tiers = append(f.tiers, &feeTierDraft{
			minW: ui.NewSignal(strconv.FormatFloat(t.MinW, 'f', 0, 64)),
			maxW: ui.NewSignal(strconv.FormatFloat(t.MaxW, 'f', 0, 64)),
			feeH: ui.NewSignal(strconv.FormatFloat(t.FeePerHour, 'f', 2, 64)),
		})
	}
	f.tierVersion.Set(f.tierVersion.Peek() + 1)
}

func (f *feePlannerState) ensureInit() {
	if f.initialized {
		return
	}
	f.initialized = true
	profs := effectiveFeeProfiles(loadSourcesConfig())
	if len(profs) > 0 {
		f.loadProfile(profs[0])
	}
}

func (f *feePlannerState) currentCoreTiers() []core.PowerFeeTier {
	out := make([]core.PowerFeeTier, 0, len(f.tiers))
	for _, td := range f.tiers {
		minW, e1 := strconv.ParseFloat(strings.TrimSpace(td.minW.Get()), 64)
		maxW, e2 := strconv.ParseFloat(strings.TrimSpace(td.maxW.Get()), 64)
		fee, e3 := strconv.ParseFloat(strings.TrimSpace(td.feeH.Get()), 64)
		if e1 != nil || e2 != nil || e3 != nil || maxW <= minW || fee < 0 {
			continue
		}
		out = append(out, core.PowerFeeTier{MinW: minW, MaxW: maxW, FeePerHour: fee})
	}
	return out
}

func (a *app) feePlannerView() {
	feePlanner.ensureInit()
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(760)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text("充电电流与阶梯计费测算").Style(cardTitle)
				ui.Spacer()
				ui.Text("给可调电流充电器用").Style(small)
			})
			ui.Text("为不同充电桩维护各自的电费与功率阶梯表，再用你自己的电池参数算出最省钱且能按时充满的电流档位。").Style(muted)

			// 1. 充电桩价格表管理
			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text("1. 站点价格表").Style(s.FontWeight(s.Bold))
					ui.Spacer()
					ui.Button("+ 新增站点").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
						c := loadSourcesConfig()
						if len(c.FeeProfiles) == 0 {
							c.FeeProfiles = defaultFeeProfiles()
						}
						np := config.FeeProfile{
							ID:         fmt.Sprintf("fp-%d", time.Now().UnixNano()),
							Name:       fmt.Sprintf("新站点 %d", len(c.FeeProfiles)+1),
							ElecPerKWh: 0.65,
							Tiers: []config.FeeTier{
								{MinW: 0, MaxW: 500, FeePerHour: 0.60},
								{MinW: 500, MaxW: 1000, FeePerHour: 1.20},
							},
						}
						c.FeeProfiles = append(c.FeeProfiles, np)
						if err := c.Save(effectiveConfigPath()); err != nil {
							feePlanner.note.Set("新增失败：" + err.Error())
							return
						}
						feePlanner.loadProfile(np)
						feePlanner.note.Set("已新增站点价格表，修改后点「保存价格表」")
						a.srcVersion.Set(a.srcVersion.Peek() + 1)
					})
					ui.Button("删除当前").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
						c := loadSourcesConfig()
						if len(c.FeeProfiles) <= 1 {
							feePlanner.note.Set("至少保留 1 个站点价格表")
							return
						}
						curID := feePlanner.selectedID.Peek()
						var next []config.FeeProfile
						for _, p := range c.FeeProfiles {
							if p.ID != curID {
								next = append(next, p)
							}
						}
						c.FeeProfiles = next
						if err := c.Save(effectiveConfigPath()); err != nil {
							feePlanner.note.Set("删除失败：" + err.Error())
							return
						}
						feePlanner.loadProfile(next[0])
						feePlanner.note.Set("已删除站点价格表")
						a.srcVersion.Set(a.srcVersion.Peek() + 1)
					})
				})

				// 站点切换按钮组
				ui.Dynamic(func() {
					_ = a.srcVersion.Get()
					profs := effectiveFeeProfiles(loadSourcesConfig())
					curID := feePlanner.selectedID.Get()
					ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
						for _, prof := range profs {
							p := prof
							if p.ID == curID {
								ui.PrimaryButton(p.Name).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() { feePlanner.loadProfile(p) })
							} else {
								ui.Button(p.Name).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() { feePlanner.loadProfile(p) })
							}
						}
					})
				})

				// 站点名称与电费
				ui.Row().Style(s.Gap(10), s.Wrap(true)).Children(func() {
					ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(160)).Children(func() {
						ui.Text("站点名称").Style(fieldLabel)
						ui.TextInput(feePlanner.name).Label("站点名称").Placeholder("如：公司楼下 / 小区东门").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Gap(4), s.Width(130)).Children(func() {
						ui.Text("电费 (元/度)").Style(fieldLabel)
						ui.TextInput(feePlanner.elec).Label("电费单价").Placeholder("0.65").Style(s.Width(s.Fill))
					})
				})

				// 阶梯档位编辑
				ui.Dynamic(func() {
					_ = feePlanner.tierVersion.Get()
					for i, td := range feePlanner.tiers {
						idx := i
						row := td
						ui.Row().Style(s.Gap(6), s.Align(s.End), s.Wrap(true)).Children(func() {
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(70)).Children(func() {
								ui.Text("起 W").Style(fieldLabel)
								ui.TextInput(row.minW).Label("起始功率").Style(s.Width(s.Fill))
							})
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(70)).Children(func() {
								ui.Text("止 W").Style(fieldLabel)
								ui.TextInput(row.maxW).Label("结束功率").Style(s.Width(s.Fill))
							})
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(80)).Children(func() {
								ui.Text("服务费/时").Style(fieldLabel)
								ui.TextInput(row.feeH).Label("服务费元每小时").Style(s.Width(s.Fill))
							})
							ui.Button("删").Style(s.Height(28), s.FontSize(11), s.Padding(0, 8)).OnClick(func() {
								if len(feePlanner.tiers) <= 1 {
									return
								}
								feePlanner.tiers = append(feePlanner.tiers[:idx], feePlanner.tiers[idx+1:]...)
								feePlanner.tierVersion.Set(feePlanner.tierVersion.Peek() + 1)
							})
						})
					}
				})

				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					ui.Button("+ 添加一档").OnClick(func() {
						lastMax := 0.0
						if n := len(feePlanner.tiers); n > 0 {
							lastMax, _ = strconv.ParseFloat(strings.TrimSpace(feePlanner.tiers[n-1].maxW.Peek()), 64)
						}
						feePlanner.tiers = append(feePlanner.tiers, &feeTierDraft{
							minW: ui.NewSignal(strconv.FormatFloat(lastMax, 'f', 0, 64)),
							maxW: ui.NewSignal(strconv.FormatFloat(lastMax+300, 'f', 0, 64)),
							feeH: ui.NewSignal("1.00"),
						})
						feePlanner.tierVersion.Set(feePlanner.tierVersion.Peek() + 1)
					})
					ui.PrimaryButton("保存价格表").OnClick(func() {
						c := loadSourcesConfig()
						if len(c.FeeProfiles) == 0 {
							c.FeeProfiles = defaultFeeProfiles()
						}
						curID := feePlanner.selectedID.Peek()
						name := strings.TrimSpace(feePlanner.name.Peek())
						if name == "" {
							feePlanner.note.Set("请填写站点名称")
							return
						}
						elec, err := strconv.ParseFloat(strings.TrimSpace(feePlanner.elec.Peek()), 64)
						if err != nil || elec < 0 {
							feePlanner.note.Set("电费单价必须是 ≥ 0 的数字")
							return
						}
						tiers := make([]config.FeeTier, 0, len(feePlanner.tiers))
						for _, td := range feePlanner.tiers {
							minW, e1 := strconv.ParseFloat(strings.TrimSpace(td.minW.Peek()), 64)
							maxW, e2 := strconv.ParseFloat(strings.TrimSpace(td.maxW.Peek()), 64)
							fee, e3 := strconv.ParseFloat(strings.TrimSpace(td.feeH.Peek()), 64)
							if e1 != nil || e2 != nil || e3 != nil || maxW <= minW || fee < 0 {
								feePlanner.note.Set("阶梯档位填写有误：请确保 结束 W > 起始 W 且服务费 ≥ 0")
								return
							}
							tiers = append(tiers, config.FeeTier{MinW: minW, MaxW: maxW, FeePerHour: fee})
						}
						updated := false
						for i := range c.FeeProfiles {
							if c.FeeProfiles[i].ID == curID {
								c.FeeProfiles[i].Name = name
								c.FeeProfiles[i].ElecPerKWh = elec
								c.FeeProfiles[i].Tiers = tiers
								updated = true
								break
							}
						}
						if !updated {
							c.FeeProfiles = append(c.FeeProfiles, config.FeeProfile{ID: curID, Name: name, ElecPerKWh: elec, Tiers: tiers})
						}
						if err := c.Save(effectiveConfigPath()); err != nil {
							feePlanner.note.Set("保存失败：" + err.Error())
							return
						}
						feePlanner.note.Set("价格表已保存 " + time.Now().Format("15:04:05"))
						a.srcVersion.Set(a.srcVersion.Peek() + 1)
					})
				})
				ui.Show(func() bool { return feePlanner.note.Get() != "" }, func() {
					ui.Text(feePlanner.note).Style(small)
				})
			})

			// 2. 充电器与电池参数
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("2. 充电器与电池参数").Style(s.FontWeight(s.Bold))
				ui.Text("按充电器输出电压 × 电流 ÷ 转换效率 计算桩端 AC 功率，用于匹配服务费档位与计费度数。").Style(small)
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(90)).Children(func() {
						ui.Text("充电器电压 V").Style(fieldLabel)
						ui.TextInput(feePlanner.volt).Label("充电器输出电压").Placeholder("如 71.4").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(70)).Children(func() {
						ui.Text("容量 Ah").Style(fieldLabel)
						ui.TextInput(feePlanner.ah).Label("电池容量").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(75)).Children(func() {
						ui.Text("转换效率 %").Style(fieldLabel)
						ui.TextInput(feePlanner.eff).Label("充电器转换效率").Placeholder("92").Style(s.Width(s.Fill))
					})
					ui.Row().Style(s.Gap(4), s.Align(s.End)).Children(func() {
						ui.Button("铅酸 85%").Style(s.Height(28), s.FontSize(11), s.Padding(0, 8)).OnClick(func() { feePlanner.eff.Set("85") })
						ui.Button("锂电 92%").Style(s.Height(28), s.FontSize(11), s.Padding(0, 8)).OnClick(func() { feePlanner.eff.Set("92") })
					})
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(60)).Children(func() {
						ui.Text("起 %").Style(fieldLabel)
						ui.TextInput(feePlanner.from).Label("起始电量").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(60)).Children(func() {
						ui.Text("止 %").Style(fieldLabel)
						ui.TextInput(feePlanner.to).Label("目标电量").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(65)).Children(func() {
						ui.Text("时长 h").Style(fieldLabel)
						ui.TextInput(feePlanner.hours).Label("可用时长").Placeholder("0不限").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(55)).Children(func() {
						ui.Text("最小 A").Style(fieldLabel)
						ui.TextInput(feePlanner.minA).Label("最小电流").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(55)).Children(func() {
						ui.Text("最大 A").Style(fieldLabel)
						ui.TextInput(feePlanner.maxA).Label("最大电流").Style(s.Width(s.Fill))
					})
				})
			})

			// 3. 测算结果表
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("3. 各档电流对比").Style(s.FontWeight(s.Bold))
				ui.Dynamic(func() {
					_ = feePlanner.tierVersion.Get()
					v, _ := strconv.ParseFloat(strings.TrimSpace(feePlanner.volt.Get()), 64)
					ah, _ := strconv.ParseFloat(strings.TrimSpace(feePlanner.ah.Get()), 64)
					eff, _ := strconv.ParseFloat(strings.TrimSpace(feePlanner.eff.Get()), 64)
					from, _ := strconv.ParseFloat(strings.TrimSpace(feePlanner.from.Get()), 64)
					to, _ := strconv.ParseFloat(strings.TrimSpace(feePlanner.to.Get()), 64)
					hrs, _ := strconv.ParseFloat(strings.TrimSpace(feePlanner.hours.Get()), 64)
					elec, _ := strconv.ParseFloat(strings.TrimSpace(feePlanner.elec.Get()), 64)
					minA, _ := strconv.Atoi(strings.TrimSpace(feePlanner.minA.Get()))
					maxA, _ := strconv.Atoi(strings.TrimSpace(feePlanner.maxA.Get()))
					tiers := feePlanner.currentCoreTiers()
					if len(tiers) == 0 {
						ui.Text("请至少填写一个有效功率档位（结束 W > 起始 W）。").Style(small)
						return
					}
					rows := core.PlanChargingCurrents(core.CurrentPlanInput{
						VoltageV:      v,
						CapacityAh:    ah,
						EfficiencyPct: eff,
						StartSOC:      from,
						TargetSOC:     to,
						RemainHours:   hrs,
						ElecPerKWh:    elec,
						MinCurrentA:   minA,
						MaxCurrentA:   maxA,
						Tiers:         tiers,
					})
					for _, r := range rows {
						tag := ""
						col := s.Palette.TextMuted
						if r.Recommended {
							tag = "★ 推荐"
							col = s.Palette.Accent
						} else if !r.FitsWindow {
							tag = "超时"
							col = s.Palette.Warning
						}
						line := fmt.Sprintf("%2d A · 桩端 %4.0fW · 服务费 ¥%.2f/时 · 综合 ¥%.2f/度 · 约 %.2fh · ¥%.2f",
							r.CurrentA, r.PowerW, r.FeePerHour, r.TotalPerKWh, r.EstHours, r.EstCost)
						rowStyle := s.Of(s.Gap(8), s.Align(s.Center), s.Padding(4, 6), s.Radius(6))
						if r.Recommended {
							rowStyle = s.Of(rowStyle, s.Background(s.Palette.Accent.Alpha(0.10)))
						}
						ui.Row().Style(rowStyle).Children(func() {
							ui.Text(line).Style(s.FontSize(12))
							ui.Spacer()
							if tag != "" {
								ui.Text(tag).Style(s.Of(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(col), s.NoWrap(true)))
							}
						})
					}
				})
			})
		})
	})
}
