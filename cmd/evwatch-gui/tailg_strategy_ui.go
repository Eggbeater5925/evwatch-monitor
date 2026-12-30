package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
	"evwatch/internal/core"
)

// 台铃电压估算充电策略在 App 里的配置与展示（基于 internal/core/charge_state.go 的 ChargeTracker）。

type tgStrategyDraft struct {
	Chem             *ui.Signal[string]
	Cells            *ui.Signal[string]
	NominalV         *ui.Signal[string]
	Ah               *ui.Signal[string]
	FullV            *ui.Signal[string] // 仅用于「按充电器电压推串数」辅助输入
	Interval         *ui.Signal[string]
	FlatMin          *ui.Signal[string]
	HoldMin          *ui.Signal[string]
	DropTol          *ui.Signal[string]
	NotifyFull       *ui.Signal[bool]
	NotifyStart      *ui.Signal[bool]
	AllowHoldUnknown *ui.Signal[bool]
}

func newTgStrategyDraft() *tgStrategyDraft {
	d := &tgStrategyDraft{
		Chem: ui.NewSignal("lfp"), Cells: ui.NewSignal("20"), NominalV: ui.NewSignal("64"), Ah: ui.NewSignal("45"),
		FullV: ui.NewSignal(""), Interval: ui.NewSignal("300"), FlatMin: ui.NewSignal("8"), HoldMin: ui.NewSignal("25"), DropTol: ui.NewSignal("0.8"),
		NotifyFull: ui.NewSignal(true), NotifyStart: ui.NewSignal(true), AllowHoldUnknown: ui.NewSignal(false),
	}
	d.loadFromConfig(loadSourcesConfig())
	return d
}

func (d *tgStrategyDraft) loadFromConfig(c *config.Config) {
	sc := core.TgStrategyFromConfig(c)
	d.Chem.Set(sc.Chemistry)
	if sc.Cells > 0 {
		d.Cells.Set(strconv.Itoa(sc.Cells))
	}
	if sc.NominalV > 0 {
		d.NominalV.Set(strconv.FormatFloat(sc.NominalV, 'f', -1, 64))
	}
	if sc.CapacityAh > 0 {
		d.Ah.Set(strconv.FormatFloat(sc.CapacityAh, 'f', -1, 64))
	}
	d.Interval.Set(strconv.Itoa(sc.IntervalSec))
	d.FlatMin.Set(strconv.FormatFloat(sc.Cfg.FlatConfirmMin, 'f', -1, 64))
	d.HoldMin.Set(strconv.FormatFloat(sc.Cfg.HoldMinutes, 'f', -1, 64))
	d.DropTol.Set(strconv.FormatFloat(sc.Cfg.DropTol, 'f', 2, 64))
	d.NotifyFull.Set(sc.NotifyFull)
	d.NotifyStart.Set(sc.NotifyStart)
	d.AllowHoldUnknown.Set(sc.Cfg.AllowHoldUnknown)
}

type tgDashSummary struct {
	Has         bool
	R           core.Reading
	PeakHist    float64
	CurPeak     float64
	Suggest     string
	SuggestConf string
	Samples     int
}

func (a *app) tgConfigDir() string { return filepath.Dir(effectiveConfigPath()) }

// refreshTgStrategyState 从持久化状态文件刷新 UI 上的策略读数信号。
func (a *app) refreshTgStrategyState() {
	if a.tgDash == nil {
		return
	}
	sc := core.TgStrategyFromConfig(loadSourcesConfig())
	r, prof, _, ok := core.LastTailgStrategyState(a.tgConfigDir(), sc)
	if !ok || prof == nil {
		a.tgDash.Set(tgDashSummary{})
		a.pushAndroidBatteryWidget()
		return
	}
	a.tgDash.Set(tgDashSummary{Has: true, R: r, PeakHist: prof.PeakHist(), CurPeak: prof.CurPeak, Suggest: prof.Suggest, SuggestConf: prof.SuggestConf, Samples: prof.Samples})
	a.pushAndroidBatteryWidget()
}

// seedTailgHistoryOnce 首次启用时用本地历史 CSV 电压序列暖启动跟踪器（已有持久化样本则自动跳过）。
func (a *app) seedTailgHistoryOnce() {
	sc := core.TgStrategyFromConfig(loadSourcesConfig())
	root := a.root.Peek()
	csvPath := filepath.Join(root, "data", "tailg.csv")
	f, err := os.Open(csvPath)
	if err != nil {
		return
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return
	}
	var pts [][2]float64
	for i, row := range recs {
		if i == 0 || len(row) < 2 {
			continue
		}
		tm, err1 := time.ParseInLocation("2006-01-02 15:04:05", strings.TrimSpace(row[0]), time.Local)
		v, err2 := strconv.ParseFloat(strings.TrimSpace(row[1]), 64)
		if err1 == nil && err2 == nil && v > 1 {
			pts = append(pts, [2]float64{float64(tm.Unix()), v})
		}
	}
	sort.Slice(pts, func(i, j int) bool { return pts[i][0] < pts[j][0] })
	core.SeedTailgPointsIfEmpty(a.tgConfigDir(), sc, pts)
}

// stepTailgAfterFetch 在拿到台铃实时电压后喂给共享跟踪器，并按策略开关触发充满/开始充电推送。
func (a *app) stepTailgAfterFetch(v float64) {
	sc := core.TgStrategyFromConfig(loadSourcesConfig())
	r, prevState, err := core.StepTailgWithVoltage(a.tgConfigDir(), sc, float64(time.Now().Unix()), v)
	a.refreshTgStrategyState()
	if err != nil {
		return
	}
	if r.State == core.StateFull && prevState != core.StateFull && sc.NotifyFull {
		a.pushAlert(core.FormatTailgFullNotice(v, r.Reason))
		a.pushFullChargeBillAsync("台铃整车")
	}
	if r.State == core.StateCharging && prevState != core.StateCharging && sc.NotifyStart {
		a.pushAlert(core.FormatTailgStartNotice(v))
	}
	if core.TgAutoStopFromConfig(loadSourcesConfig()).Enabled {
		a.runTailgAutoStopBgAsync(r)
	}
	a.syncChargingLive(a.snap.Peek())
}

func tgStateColor(st string) s.Color {
	switch st {
	case core.StateFull:
		return s.Palette.Success
	case core.StateCharging:
		return s.Palette.Accent
	case core.StateAtPeak:
		return s.Palette.Warning
	default:
		return s.Palette.TextMuted
	}
}

func parseFloatDraft(sig *ui.Signal[string], def float64) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(sig.Peek()), 64)
	if err != nil {
		return def
	}
	return v
}

// applyStrategyDraft 把界面草稿写入 config.json 的 sources.tailg，并返回校准对账提示。
func (a *app) saveTailgStrategy() {
	d := a.tgStrat
	chem := d.Chem.Peek()
	cellsIn := int(parseFloatDraft(d.Cells, 0))
	nomIn := parseFloatDraft(d.NominalV, 0)
	fullIn := parseFloatDraft(d.FullV, 0)
	cellsToSave := cellsIn
	nominalToSave := nomIn
	dropTol := parseFloatDraft(d.DropTol, 0.8)
	if dropTol <= 0.1 || dropTol > 2 {
		dropTol = 0.8
	}
	dr := core.DeriveCells(chem, nomIn, fullIn, cellsIn)
	var reconLabel, reconCV string
	var dropThrPct float64
	if chem == "unknown" {
		if cellsToSave < 0 {
			cellsToSave = 0
		}
		reconLabel = "未声明体系"
		reconCV = "—"
		dropThrPct = 5.0 * dropTol
	} else {
		if !dr.OK {
			a.tgSaveNote.Set("保存失败：" + dr.Error + "（请填写串数、标称或充电器满充电压之一）")
			return
		}
		cellsToSave = dr.Cells
		nominalToSave = dr.Nominal
		reconLabel = dr.Label
		reconCV = fmt.Sprintf("%.1fV", dr.CV)
		dropThrPct = dr.DropAtFull * 100 * dropTol
	}
	interval := int(parseFloatDraft(d.Interval, 300))
	if interval < 60 {
		interval = 60
	}
	flatMin := parseFloatDraft(d.FlatMin, 8)
	if flatMin < 2 {
		flatMin = 2
	}
	holdMin := parseFloatDraft(d.HoldMin, 25)
	if holdMin < 5 {
		holdMin = 5
	}
	ah := parseFloatDraft(d.Ah, 0)

	c := loadSourcesConfig()
	m := c.Src("tailg")
	m["chemistry"] = chem
	m["cells"] = float64(cellsToSave)
	m["capacity_ah"] = ah
	m["nominal_v"] = nominalToSave
	m["interval_sec"] = float64(interval)
	m["flat_confirm_min"] = flatMin
	m["hold_minutes"] = holdMin
	m["full_drop_tol"] = dropTol
	m["notify_full"] = d.NotifyFull.Peek()
	m["notify_start"] = d.NotifyStart.Peek()
	m["allow_hold_unknown"] = d.AllowHoldUnknown.Peek()
	if err := c.Save(effectiveConfigPath()); err != nil {
		a.tgSaveNote.Set("保存失败: " + err.Error())
		return
	}
	a.tgStrat.loadFromConfig(c)
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
	a.refreshTgStrategyState()

	// 原版 calibrate 的「观测峰值 vs 满充点」对账提示
	peakHist := a.tgDash.Peek().PeakHist
	reconcile := "尚无历史峰值，等充一轮后再对账"
	if chem != "unknown" {
		cvFull := dr.CV
		if peakHist > 0 {
			ratio := peakHist / cvFull
			switch {
			case ratio < 0.90:
				reconcile = fmt.Sprintf("观测峰值 %.1fV 只有满充点的 %.0f%%，还没充到顶，别拿它反推串数", peakHist, ratio*100)
			case ratio > 1.03:
				reconcile = fmt.Sprintf("⚠ 观测峰值 %.1fV 已超过满充点 %.1fV，串数或体系可能不对，请核对", peakHist, cvFull)
			default:
				reconcile = fmt.Sprintf("✓ 观测峰值 %.1fV 与满充点 %.1fV 对得上", peakHist, cvFull)
			}
		}
	} else {
		reconcile = "未声明体系只走默认回落阈值（%s）判满"
		reconcile = fmt.Sprintf("未声明体系按默认回落阈值 %.1f%% 判满", 5.0*dropTol)
	}
	extra := ""
	if chem != "unknown" && len(dr.Warnings) > 0 {
		extra = " · 注意：" + strings.Join(dr.Warnings, "、")
	}
	a.tgSaveNote.Set(fmt.Sprintf("已保存并校准：%s %d 串（满充 %s）· A 回落阈值约 %.1f%%。%s%s", reconLabel, cellsToSave, reconCV, dropThrPct, reconcile, extra))
}

// tailgStrategyPanel 配置卡：仪表盘（台铃电池）和数据源（台铃来源电池）共用。
func (a *app) tailgStrategyPanel() {
	d := a.tgStrat
	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		ui.Text("台铃电压充电策略 · 配置与校准").Style(s.FontWeight(s.Bold))
		ui.Text("沿用原策略：只凭电压序列判断「充电中 / 已到顶 / 已充满」，不走台铃 App 不可信的百分比。参数改完点「保存并校准策略」生效；下方开关即点即生效。").Style(small)

		// 化学体系按钮：2×2 等宽排列，窄屏不出现 3+1 落单
		ui.Text("化学体系").Style(fieldLabel)
		ui.Dynamic(func() {
			cur := d.Chem.Get()
			labels := []string{"磷酸铁锂", "三元锂", "铅酸", "未声明"}
			keys := []string{"lfp", "nmc", "lead_acid", "unknown"}
			ui.Column().Style(s.Gap(8)).Children(func() {
				ui.Row().Style(s.Gap(8)).Children(func() {
					for i := 0; i < 2; i++ {
						idx := i
						if cur == keys[idx] {
							ui.PrimaryButton(labels[idx]).Style(s.Grow(1)).OnClick(func() { d.Chem.Set(keys[idx]) })
						} else {
							ui.Button(labels[idx]).Style(s.Grow(1)).OnClick(func() { d.Chem.Set(keys[idx]) })
						}
					}
				})
				ui.Row().Style(s.Gap(8)).Children(func() {
					for i := 2; i < 4; i++ {
						idx := i
						if cur == keys[idx] {
							ui.PrimaryButton(labels[idx]).Style(s.Grow(1)).OnClick(func() { d.Chem.Set(keys[idx]) })
						} else {
							ui.Button(labels[idx]).Style(s.Grow(1)).OnClick(func() { d.Chem.Set(keys[idx]) })
						}
					}
				})
			})
		})

		// 参数输入：3 列等宽自适应，手机窄屏也保持并排紧凑
		ui.Row().Style(s.Gap(10)).Children(func() {
			ui.Column().Style(s.Gap(4), s.Grow(1), s.Shrink(1)).Children(func() {
				ui.Text("串数(0自动)").Style(fieldLabel)
				ui.TextInput(d.Cells).Label("台铃串数").Placeholder("20").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(4), s.Grow(1), s.Shrink(1)).Children(func() {
				ui.Text("标称电压 V").Style(fieldLabel)
				ui.TextInput(d.NominalV).Label("台铃标称电压").Placeholder("64").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(4), s.Grow(1), s.Shrink(1)).Children(func() {
				ui.Text("容量 Ah").Style(fieldLabel)
				ui.TextInput(d.Ah).Label("台铃容量Ah").Placeholder("45").Style(s.Width(s.Fill))
			})
		})
		ui.Row().Style(s.Gap(10)).Children(func() {
			ui.Column().Style(s.Gap(4), s.Grow(1), s.Shrink(1)).Children(func() {
				ui.Text("轮询秒").Style(fieldLabel)
				ui.TextInput(d.Interval).Label("台铃策略轮询秒").Placeholder("默认300").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(4), s.Grow(1), s.Shrink(1)).Children(func() {
				ui.Text("停涨(分钟)").Style(fieldLabel)
				ui.TextInput(d.FlatMin).Label("停涨确认分钟").Placeholder("默认8").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(4), s.Grow(1), s.Shrink(1)).Children(func() {
				ui.Text("回落系数").Style(fieldLabel)
				ui.TextInput(d.DropTol).Label("回落阈值系数").Placeholder("默认0.8").Style(s.Width(s.Fill))
			})
		})

		// 选填充电器满充电压快速推串数（原版 calibrate --full）
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text("充电器满充电压（选填）").Style(fieldLabel)
			ui.TextInput(d.FullV).Label("充电器满充电压").Placeholder("如 73").Style(s.Width(100))
			ui.Button("据此推串数").OnClick(func() {
				dr := core.DeriveCells(d.Chem.Peek(), 0, parseFloatDraft(d.FullV, 0), 0)
				if !dr.OK {
					a.tgSaveNote.Set("推串数失败：" + dr.Error)
					return
				}
				d.Cells.Set(strconv.Itoa(dr.Cells))
				d.NominalV.Set(strconv.FormatFloat(dr.Nominal, 'f', -1, 64))
				a.tgSaveNote.Set(fmt.Sprintf("已按满充电压推出 %s %d 串（满充 %.1fV），确认后点下方「保存并校准策略」生效", dr.Label, dr.Cells, dr.CV))
			})
			ui.Text("优先级：串数 > 满充电压 > 标称电压").Style(small)
		})

		ui.Switch(d.NotifyFull, "进入「已充满」时推送").OnChange(func() {
			a.autoSaveTailgSwitch(false, d.NotifyFull.Peek(), "台铃页")
		})
		ui.Switch(d.NotifyStart, "进入「充电中」时推送").OnChange(func() {
			a.autoSaveTailgSwitch(true, d.NotifyStart.Peek(), "台铃页")
		})
		ui.Show(func() bool { return d.Chem.Get() == "unknown" }, func() {
			ui.Switch(d.AllowHoldUnknown, "未声明体系时也允许「持平」判满（铅酸不建议开）").OnChange(func() {
				a.persistConfigNow(func(c *config.Config) {
					c.Src("tailg")["allow_hold_unknown"] = d.AllowHoldUnknown.Peek()
				}, a.tgSaveNote, "开关已自动生效")
			})
		})

		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.PrimaryButton("保存并校准策略").OnClick(a.saveTailgStrategy)
			ui.Text(func() string { return "当前体系：" + tgChemLabel(d.Chem.Get()) }).Style(small)
		})
		ui.Show(func() bool { return a.tgSaveNote.Get() != "" }, func() {
			ui.Text(a.tgSaveNote).Style(small)
		})

		// 已生效参数对账与「spec」峰值反推候选展示
		ui.Dynamic(func() {
			_ = a.srcVersion.Get()
			st := a.tgDash.Get()
			c := loadSourcesConfig()
			sc := core.TgStrategyFromConfig(c)
			dr := core.DeriveCells(sc.Chemistry, sc.NominalV, 0, sc.Cells)
			profLine := fmt.Sprintf("已生效：未声明体系 · A 回落阈值约 %.1f%%（轮询 %ds）", 5.0*sc.Cfg.DropTol, sc.IntervalSec)
			if dr.OK {
				profLine = fmt.Sprintf("已生效：%s %d 串 · 标称 %.1fV · 满充 %.1fV · 充满回落约 %.1f%%（轮询 %ds）", dr.Label, dr.Cells, dr.Nominal, dr.CV, dr.DropAtFull*100, sc.IntervalSec)
			}
			ui.Column().Style(s.Gap(4)).Children(func() {
				ui.Text(profLine).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.Accent)))
				if st.Has && st.PeakHist > 0 {
					gs := core.GuessSpec(st.PeakHist, sc.Chemistry, sc.NominalV, 0.03)
					if len(gs) > 0 {
						var parts []string
						for i, g := range gs {
							if i >= 3 {
								break
							}
							tag := ""
							if g.NominalOff {
								tag = "(与标称差远)"
							}
							parts = append(parts, fmt.Sprintf("%s %d串/满充%.1fV/误差%.1f%%%s", g.Label, g.Cells, g.PeakAtFull, g.Err*100, tag))
						}
						ui.Text(fmt.Sprintf("按观测峰值 %.2fV 反推候选：%s", st.PeakHist, strings.Join(parts, "；"))).Style(small)
					}
				}
			})
		})
		a.tailgAutoStopPanel()
	})
}

func tgChemLabel(chem string) string {
	if c, ok := core.Chems[chem]; ok {
		return c.Label
	}
	return "未声明"
}
