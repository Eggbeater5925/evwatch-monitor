package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
	"evwatch/internal/core"
)

const feeProfilePrompt = `请把我发给你的充电桩收费表（图片或文字）转换成以下 JSON 格式，只输出 JSON，不要多余解释：

{
  "name": "站点名称（如未提供则填：新站点）",
  "elec_per_kwh": 0.65,
  "billing_unit": "hour",
  "tiers": [
    {"min_w": 0, "max_w": 200, "fee_per_hour": 0.25},
    {"min_w": 200, "max_w": 400, "fee_per_hour": 0.45}
  ]
}

说明：
- elec_per_kwh：电费单价（元/度）；如收费表只写服务费/总价，填 0 或 0.65。
- billing_unit：服务费计费方式（三选一）：
  - "minute"：按分钟精确计费（默认，如收费表写「按分钟计费/用多久算多久」）。
  - "half_hour"：按半小时向上取整（如收费表写「不满半小时按半小时/每 30 分钟计费」）。
  - "hour"：按小时向上取整（如收费表写「不满 1 小时按 1 小时计费」）。
- tiers：按功率从低到高填写，min_w 为起始瓦数，max_w 为结束瓦数（最后一档如无上限可填 3000），fee_per_hour 为折算后的该档服务费（元/小时；若原表写的是「元/半小时」请先乘以 2）。
- 如果有多张不同站点的价格表，请输出 JSON 数组 [{...}, {...}]。`

func parseFeeProfilesJSON(raw string) ([]config.FeeProfile, error) {
	txt := strings.TrimSpace(raw)
	if txt == "" {
		return nil, fmt.Errorf("剪贴板为空")
	}
	// 自动剥离 AI 常见的 Markdown 代码块围栏
	if strings.HasPrefix(txt, "```") {
		lines := strings.Split(txt, "\n")
		if len(lines) >= 2 && strings.HasPrefix(strings.TrimSpace(lines[len(lines)-1]), "```") {
			txt = strings.TrimSpace(strings.Join(lines[1:len(lines)-1], "\n"))
		}
	}
	var profs []config.FeeProfile
	if strings.HasPrefix(txt, "[") {
		if err := json.Unmarshal([]byte(txt), &profs); err != nil {
			return nil, fmt.Errorf("JSON 数组解析失败：%w", err)
		}
	} else if strings.HasPrefix(txt, "{") {
		var single config.FeeProfile
		if err := json.Unmarshal([]byte(txt), &single); err != nil {
			return nil, fmt.Errorf("JSON 对象解析失败：%w", err)
		}
		profs = []config.FeeProfile{single}
	} else {
		return nil, fmt.Errorf("剪贴板内容不是有效的 JSON（需以 { 或 [ 开头）")
	}
	if len(profs) == 0 {
		return nil, fmt.Errorf("JSON 中没有包含任何站点价格表")
	}
	now := time.Now().UnixNano()
	out := make([]config.FeeProfile, 0, len(profs))
	for i, p := range profs {
		p.Name = strings.TrimSpace(p.Name)
		if p.Name == "" {
			p.Name = fmt.Sprintf("导入站点 %d", i+1)
		}
		if strings.TrimSpace(p.ID) == "" {
			p.ID = fmt.Sprintf("fp-imp-%d-%d", now, i)
		}
		if p.ElecPerKWh < 0 {
			return nil, fmt.Errorf("站点「%s」电费单价不能为负数", p.Name)
		}
		if len(p.Tiers) == 0 {
			return nil, fmt.Errorf("站点「%s」缺少 tiers 阶梯档位", p.Name)
		}
		for _, t := range p.Tiers {
			if t.MaxW <= t.MinW || t.FeePerHour < 0 {
				return nil, fmt.Errorf("站点「%s」存在无效档位（需满足 max_w > min_w 且 fee_per_hour >= 0）", p.Name)
			}
		}
		out = append(out, p)
	}
	return out, nil
}

type feeTierDraft struct {
	minW *ui.Signal[string]
	maxW *ui.Signal[string]
	feeH *ui.Signal[string]
}

type feePlannerState struct {
	initialized bool
	socSynced   bool
	selectedID  *ui.Signal[string]
	name        *ui.Signal[string]
	elec        *ui.Signal[string]
	billingUnit *ui.Signal[string] // "minute" | "hour"
	tiers       []*feeTierDraft
	tierVersion *ui.Signal[int]
	note        *ui.Signal[string]

	volt     *ui.Signal[string]
	ah       *ui.Signal[string]
	eff      *ui.Signal[string]
	chem     *ui.Signal[string] // "lfp" | "nmc" | "lead"
	showAdv  *ui.Signal[bool]
	from     *ui.Signal[string]
	to       *ui.Signal[string]
	hours    *ui.Signal[string]
	minA     *ui.Signal[string]
	maxA     *ui.Signal[string]
}

var feePlanner = &feePlannerState{
	selectedID:  ui.NewSignal(""),
	name:        ui.NewSignal(""),
	elec:        ui.NewSignal("0.65"),
	billingUnit: ui.NewSignal("minute"),
	tierVersion: ui.NewSignal(0),
	note:        ui.NewSignal(""),
	volt:        ui.NewSignal("67.0"),
	ah:          ui.NewSignal("45"),
	eff:         ui.NewSignal("93"),
	chem:        ui.NewSignal("lfp"),
	showAdv:     ui.NewSignal(false),
	from:        ui.NewSignal("30"),
	to:          ui.NewSignal("90"),
	hours:       ui.NewSignal("0"),
	minA:        ui.NewSignal("4"),
	maxA:        ui.NewSignal("17"),
}

type batteryPreset struct {
	Label   string
	NMCVolt string // 三元锂恒流工作电压 (~3.85V/串)
	LFPVolt string // 磷酸铁锂恒流工作电压 (~3.35V/串)
	LeadV   string // 铅酸恒流工作电压 (~13.0V/块)
}

var batteryVoltPresets = []batteryPreset{
	{"48V", "50.0", "53.6", "52.0"},
	{"52V", "53.9", "57.0", "56.0"},
	{"60V", "65.5", "67.0", "65.0"},
	{"64V", "69.3", "67.0", "68.5"},
	{"72V", "77.0", "80.4", "78.0"},
	{"76V", "80.9", "83.8", "82.0"},
	{"96V", "100.1", "107.2", "104.0"},
}

func (f *feePlannerState) applyPreset(p batteryPreset, chem string) {
	f.chem.Set(chem)
	switch chem {
	case "lead":
		f.volt.Set(p.LeadV)
		f.eff.Set("85")
	case "nmc":
		f.volt.Set(p.NMCVolt)
		f.eff.Set("93")
	default:
		f.volt.Set(p.LFPVolt)
		f.eff.Set("93")
	}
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
	unit := strings.TrimSpace(p.BillingUnit)
	if unit != "hour" && unit != "half_hour" {
		unit = "minute"
	}
	f.billingUnit.Set(unit)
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

func (a *app) currentBatterySOC() (float64, string, bool) {
	sn := a.snap.Get()
	if sn.XSOC > 0 {
		return sn.XSOC, "当前电池 BMS", true
	}
	if sn.TTime != "" && sn.TVolt > 0 {
		est := estimateTailgSOC(sn.TVolt, 20, "lfp")
		if est > 0 {
			return est, "台铃电压估算", true
		}
	}
	return 0, "", false
}

func formatPlanDuration(estHours, billedHours float64, unit string) string {
	switch unit {
	case "hour":
		return fmt.Sprintf("%.2fh(计%.0fh)", estHours, billedHours)
	case "half_hour":
		return fmt.Sprintf("%.2fh(计%.1fh)", estHours, billedHours)
	}
	mins := estHours * 60
	if estHours < 1 {
		return fmt.Sprintf("%.0f分钟", mins)
	}
	return fmt.Sprintf("%.2fh", estHours)
}

func (a *app) feePlannerView() {
	feePlanner.ensureInit()
	if !feePlanner.socSynced {
		if soc, _, ok := a.currentBatterySOC(); ok {
			feePlanner.from.Set(fmt.Sprintf("%.0f", soc))
			feePlanner.socSynced = true
		}
	}
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(760)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text("充电电流与阶梯计费测算").Style(cardTitle)
				ui.Spacer()
				ui.Text("给可调电流充电器用").Style(small)
			})
			ui.Text("怎么用：选好充电桩 → 点一下你的电池型号 → 看下面「建议调到 X A」（固定电流充电器不用管）。").Style(muted)

			// 1. 充电桩价格表管理
			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text("1. 站点价格表").Style(s.FontWeight(s.Bold))
					ui.Spacer()
					ui.Button("复制 JSON 提示词").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
						mygo.Clipboard.WriteText(feeProfilePrompt)
						feePlanner.note.Set("已复制提示词：把收费表截图/文字一起发给 AI，拿到 JSON 后点「从剪贴板导入」。")
					})
					ui.Button("从剪贴板导入").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
						raw := mygo.Clipboard.ReadText()
						imported, err := parseFeeProfilesJSON(raw)
						if err != nil {
							feePlanner.note.Set("导入失败：" + err.Error())
							return
						}
						c := loadSourcesConfig()
						if len(c.FeeProfiles) == 0 {
							c.FeeProfiles = defaultFeeProfiles()
						}
						c.FeeProfiles = append(c.FeeProfiles, imported...)
						if err := c.Save(effectiveConfigPath()); err != nil {
							feePlanner.note.Set("保存失败：" + err.Error())
							return
						}
						feePlanner.loadProfile(imported[0])
						feePlanner.note.Set(fmt.Sprintf("已成功导入 %d 个站点价格表（当前选中：%s）", len(imported), imported[0].Name))
						a.srcVersion.Set(a.srcVersion.Peek() + 1)
					})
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

				// 站点名称、电费与计费方式
				ui.Row().Style(s.Gap(10), s.Wrap(true), s.Align(s.End)).Children(func() {
					ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(160)).Children(func() {
						ui.Text("站点名称").Style(fieldLabel)
						ui.TextInput(feePlanner.name).Label("站点名称").Placeholder("如：公司楼下 / 小区东门").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Gap(4), s.Width(110)).Children(func() {
						ui.Text("电费 (元/度)").Style(fieldLabel)
						ui.TextInput(feePlanner.elec).Label("电费单价").Placeholder("0.65").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Gap(4)).Children(func() {
						ui.Text("计费方式").Style(fieldLabel)
						ui.Row().Style(s.Gap(6)).Children(func() {
							ui.Dynamic(func() {
								cur := feePlanner.billingUnit.Get()
								opts := []struct{ key, label string }{
									{"minute", "按分钟"},
									{"half_hour", "按半小时"},
									{"hour", "按小时"},
								}
								for _, opt := range opts {
									k, lab := opt.key, opt.label
									if cur == k {
										ui.PrimaryButton(lab).Style(s.Height(30), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
											feePlanner.billingUnit.Set(k)
										})
									} else {
										ui.Button(lab).Style(s.Height(30), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
											feePlanner.billingUnit.Set(k)
										})
									}
								}
							})
						})
					})
				})

				// 阶梯档位编辑
				ui.Column().Style(s.Gap(6), s.Padding(10, 12), s.Radius(10), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
					ui.Dynamic(func() {
						_ = feePlanner.tierVersion.Get()
						for i, td := range feePlanner.tiers {
							idx := i
							row := td
							ui.Row().Style(s.Gap(8), s.Align(s.End)).Children(func() {
								ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(60)).Children(func() {
									ui.Text("起 W").Style(fieldLabel)
									ui.TextInput(row.minW).Label("起始功率").Style(s.Width(s.Fill))
								})
								ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(60)).Children(func() {
									ui.Text("止 W").Style(fieldLabel)
									ui.TextInput(row.maxW).Label("结束功率").Style(s.Width(s.Fill))
								})
								ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(76)).Children(func() {
									ui.Text("服务费 (元/时)").Style(fieldLabel)
									ui.TextInput(row.feeH).Label("服务费元每小时").Style(s.Width(s.Fill))
								})
								db := ui.Button("")
								db.Label("删除档位").Style(s.Width(32), s.Height(32), s.Padding(0), s.Radius(8), s.Justify(s.Center), s.Align(s.Center), s.TextColor(s.Palette.TextMuted)).OnClick(func() {
									if len(feePlanner.tiers) <= 1 {
										return
									}
									feePlanner.tiers = append(feePlanner.tiers[:idx], feePlanner.tiers[idx+1:]...)
									feePlanner.tierVersion.Set(feePlanner.tierVersion.Peek() + 1)
								})
								db.Children(func() { ui.Icon(svgFor("trash")).Style(s.Width(15), s.Height(15)) })
							})
						}
					})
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
						unit := feePlanner.billingUnit.Peek()
						if unit != "hour" && unit != "half_hour" {
							unit = "minute"
						}
						for i := range c.FeeProfiles {
							if c.FeeProfiles[i].ID == curID {
								c.FeeProfiles[i].Name = name
								c.FeeProfiles[i].ElecPerKWh = elec
								c.FeeProfiles[i].BillingUnit = unit
								c.FeeProfiles[i].Tiers = tiers
								updated = true
								break
							}
						}
						if !updated {
							c.FeeProfiles = append(c.FeeProfiles, config.FeeProfile{ID: curID, Name: name, ElecPerKWh: elec, BillingUnit: unit, Tiers: tiers})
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

			// 2. 充电器与电池参数（小白友好：一键选类型和电压，高级参数默认折叠）
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("2. 充电器与电池参数").Style(s.FontWeight(s.Bold))
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Dynamic(func() {
						cur := feePlanner.chem.Get()
						chems := []struct{ key, label, eff string }{
							{"lfp", "磷酸铁锂 93%", "93"},
							{"nmc", "三元锂 93%", "93"},
							{"lead", "铅酸 85%", "85"},
						}
						for _, ch := range chems {
							k, lab, ef := ch.key, ch.label, ch.eff
							if cur == k {
								ui.PrimaryButton(lab).Style(s.Height(28), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
									feePlanner.chem.Set(k)
									feePlanner.eff.Set(ef)
								})
							} else {
								ui.Button(lab).Style(s.Height(28), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
									feePlanner.chem.Set(k)
									feePlanner.eff.Set(ef)
								})
							}
						}
					})
				})
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Text("常见电压（恒流工作电压）：").Style(small)
					ui.Dynamic(func() {
						curV := strings.TrimSpace(feePlanner.volt.Get())
						curC := feePlanner.chem.Get()
						for _, preset := range batteryVoltPresets {
							pr := preset
							targetV := pr.LFPVolt
							if curC == "nmc" {
								targetV = pr.NMCVolt
							} else if curC == "lead" {
								targetV = pr.LeadV
							}
							if curV == targetV {
								ui.PrimaryButton(pr.Label).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
									feePlanner.applyPreset(pr, feePlanner.chem.Peek())
								})
							} else {
								ui.Button(pr.Label).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
									feePlanner.applyPreset(pr, feePlanner.chem.Peek())
								})
							}
						}
					})
				})
				ui.Row().Style(s.Gap(8), s.Wrap(true), s.Align(s.End)).Children(func() {
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(96)).Children(func() {
						ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Text("现在电量 %").Style(fieldLabel)
							ui.Spacer()
							ui.Button("读电池").Style(s.Height(20), s.FontSize(10), s.Padding(0, 6)).OnClick(func() {
								soc, src, ok := a.currentBatterySOC()
								if !ok {
									feePlanner.note.Set("暂未获取到电池电量，请先在仪表盘刷新。")
									return
								}
								feePlanner.from.Set(fmt.Sprintf("%.0f", soc))
								feePlanner.socSynced = true
								feePlanner.note.Set(fmt.Sprintf("已读取%s：%.0f%%", src, soc))
							})
						})
						ui.TextInput(feePlanner.from).Label("起始电量").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(75)).Children(func() {
						ui.Text("充到 %").Style(fieldLabel)
						ui.TextInput(feePlanner.to).Label("目标电量").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(100)).Children(func() {
						ui.Text("几小时内充满 (0不限)").Style(fieldLabel)
						ui.TextInput(feePlanner.hours).Label("可用时长").Placeholder("0不限").Style(s.Width(s.Fill))
					})
				})
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Button(func() string {
						if feePlanner.showAdv.Get() {
							return "收起高级参数 ▲"
						}
						return "高级参数（电压 / 容量 / 效率） ▼"
					}).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
						feePlanner.showAdv.Set(!feePlanner.showAdv.Peek())
					})
				})
				ui.Show(func() bool { return feePlanner.showAdv.Get() }, func() {
					ui.Column().Style(s.Gap(8), s.Padding(10, 12), s.Radius(10), s.Background(s.Palette.Background), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
						ui.Text("公式：工作电压 × 电流 ÷ 转换效率 = 桩端实际 AC 功率（不要填满电截止电压，否则会和效率重复叠加导致偏大）。").Style(small)
						ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(90)).Children(func() {
								ui.Text("充电器电压 V").Style(fieldLabel)
								ui.TextInput(feePlanner.volt).Label("充电器输出电压").Placeholder("如 67.0").Style(s.Width(s.Fill))
							})
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(70)).Children(func() {
								ui.Text("容量 Ah").Style(fieldLabel)
								ui.TextInput(feePlanner.ah).Label("电池容量").Style(s.Width(s.Fill))
							})
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(75)).Children(func() {
								ui.Text("转换效率 %").Style(fieldLabel)
								ui.TextInput(feePlanner.eff).Label("充电器转换效率").Placeholder("93").Style(s.Width(s.Fill))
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
					unit := feePlanner.billingUnit.Get()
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
						BillingUnit:   unit,
						Tiers:         tiers,
					})
					unitHint := "按分钟计费"
					switch unit {
					case "hour":
						unitHint = "按小时向上取整"
					case "half_hour":
						unitHint = "按半小时向上取整"
					}
					for _, r := range rows {
						if r.Recommended {
							durTxt := formatPlanDuration(r.EstHours, r.BilledHours, unit)
							ui.Box().Style(s.Width(s.Fill), s.Padding(10, 12), s.Radius(10), s.Background(s.Palette.Accent.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.35))).Children(func() {
								ui.Text(fmt.Sprintf("建议把充电器调到 %d A（最省钱）", r.CurrentA)).Style(s.Of(s.FontSize(15), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent)))
								ui.Text(fmt.Sprintf("预计花费 ¥%.2f · %s · 桩端约 %.0fW · %s", r.EstCost, durTxt, r.PowerW, unitHint)).Style(small)
							})
							break
						}
					}
					if a.isNarrow() {
						// 手机窄屏：双行紧凑卡片，避免横向裁切
						for i, r := range rows {
							rowStyle := s.Of(s.Gap(3), s.Padding(8, 10), s.Radius(8), s.Width(s.Fill))
							if r.Recommended {
								rowStyle = s.Of(rowStyle, s.Background(s.Palette.Accent.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.30)))
							} else if i%2 == 1 {
								rowStyle = s.Of(rowStyle, s.Background(s.Palette.Background))
							}
							primaryStyle := s.Of(s.FontSize(13), s.FontWeight(s.Bold))
							if r.Recommended {
								primaryStyle = s.Of(primaryStyle, s.TextColor(s.Palette.Accent))
							}
							durTxt := formatPlanDuration(r.EstHours, r.BilledHours, unit)
							ui.Column().Style(rowStyle).Children(func() {
								ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
									ui.Text(fmt.Sprintf("%d A · %.0f W", r.CurrentA, r.PowerW)).Style(primaryStyle)
									ui.Spacer()
									if r.Recommended {
										ui.Box().Style(s.Padding(2, 8), s.Radius(10), s.Background(s.Palette.Accent)).Children(func() {
											ui.Text("★ 推荐").Style(s.Of(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true)))
										})
									} else if !r.FitsWindow {
										ui.Box().Style(s.Padding(2, 8), s.Radius(10), s.Background(s.Palette.Warning.Alpha(0.18))).Children(func() {
											ui.Text("超时").Style(s.Of(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(s.Palette.Warning), s.NoWrap(true)))
										})
									}
								})
								ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
									ui.Text(fmt.Sprintf("服务费 ¥%.2f/时 · 综合 ¥%.2f/度 · %s", r.FeePerHour, r.TotalPerKWh, durTxt)).Style(s.Of(s.FontSize(11), s.TextColor(s.Palette.TextMuted)))
									ui.Spacer()
									ui.Text(fmt.Sprintf("¥%.2f", r.EstCost)).Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold)))
								})
							})
						}
						return
					}
					// 桌面宽屏：对齐表头与 7 列数据
					ui.Row().Style(s.Gap(6), s.Padding(6, 8), s.Align(s.Center)).Children(func() {
						ui.Text("电流").Style(s.Of(s.Width(48), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted)))
						ui.Text("桩端功率").Style(s.Of(s.Width(72), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted)))
						ui.Text("服务费/时").Style(s.Of(s.Width(70), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted)))
						ui.Text("综合/度").Style(s.Of(s.Width(70), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted)))
						ui.Text("耗时").Style(s.Of(s.Width(86), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted)))
						ui.Text("花费").Style(s.Of(s.Width(60), s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted)))
						ui.Spacer()
					})
					for i, r := range rows {
						rowStyle := s.Of(s.Gap(6), s.Align(s.Center), s.Padding(6, 8), s.Radius(8))
						if r.Recommended {
							rowStyle = s.Of(rowStyle, s.Background(s.Palette.Accent.Alpha(0.12)), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.30)))
						} else if i%2 == 1 {
							rowStyle = s.Of(rowStyle, s.Background(s.Palette.Background))
						}
						txtStyle := s.Of(s.FontSize(12))
						if r.Recommended {
							txtStyle = s.Of(s.FontSize(12), s.FontWeight(s.Bold))
						}
						durTxt := formatPlanDuration(r.EstHours, r.BilledHours, unit)
						ui.Row().Style(rowStyle).Children(func() {
							ui.Text(fmt.Sprintf("%d A", r.CurrentA)).Style(s.Of(txtStyle, s.Width(48)))
							ui.Text(fmt.Sprintf("%.0f W", r.PowerW)).Style(s.Of(txtStyle, s.Width(72)))
							ui.Text(fmt.Sprintf("¥%.2f", r.FeePerHour)).Style(s.Of(txtStyle, s.Width(70)))
							ui.Text(fmt.Sprintf("¥%.2f", r.TotalPerKWh)).Style(s.Of(txtStyle, s.Width(70)))
							ui.Text(durTxt).Style(s.Of(txtStyle, s.Width(86)))
							ui.Text(fmt.Sprintf("¥%.2f", r.EstCost)).Style(s.Of(txtStyle, s.Width(60)))
							ui.Spacer()
							if r.Recommended {
								ui.Box().Style(s.Padding(2, 8), s.Radius(10), s.Background(s.Palette.Accent)).Children(func() {
									ui.Text("★ 推荐").Style(s.Of(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(s.Hex("#FFFFFF")), s.NoWrap(true)))
								})
							} else if !r.FitsWindow {
								ui.Box().Style(s.Padding(2, 8), s.Radius(10), s.Background(s.Palette.Warning.Alpha(0.18))).Children(func() {
									ui.Text("超时").Style(s.Of(s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(s.Palette.Warning), s.NoWrap(true)))
								})
							}
						})
					}
				})
			})
		})
	})
}
