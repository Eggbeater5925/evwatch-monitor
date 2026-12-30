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

func (a *app) ensureHourGuardSignals() {
	if a.hgEnabled != nil {
		return
	}
	c := loadSourcesConfig()
	hg := core.HourGuardFromConfig(c)
	mg := core.MarginalStopFromConfig(c)
	a.hgEnabled = ui.NewSignal(hg.Enabled)
	a.hgMinSOC = ui.NewSignal(strconv.Itoa(hg.MinSOC))
	a.hgPreMin = ui.NewSignal(strconv.Itoa(hg.PreMin))
	a.hgNote = ui.NewSignal("")

	a.mgEnabled = ui.NewSignal(mg.Enabled)
	a.mgMinSOC = ui.NewSignal(strconv.Itoa(mg.MinSOC))
	a.mgMaxMinPct = ui.NewSignal(strconv.FormatFloat(mg.MaxMinPerPct, 'f', 1, 64))

	a.cpVolt = ui.NewSignal("66")
	a.cpAh = ui.NewSignal("45")
	a.cpFrom = ui.NewSignal("30")
	a.cpTo = ui.NewSignal("90")
	a.cpHours = ui.NewSignal("0")
}

func (a *app) hourGuardCard() {
	a.ensureHourGuardSignals()
	ui.Column().Style(cardStyle).Children(func() {
		// 1. 整点计费守卫（仅在整点前提前断，不设整点后宽限）
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text("充电策略：整点守卫 & 慢充自动停").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Switch(a.hgEnabled, "整点守卫").OnChange(func() {
				on := a.hgEnabled.Peek()
				a.persistConfigNow(func(c *config.Config) {
					c.Watch.HourGuardEnabled = on
				}, a.hgNote, map[bool]string{true: "已开启整点守卫", false: "已关闭整点守卫"}[on])
			})
		})
		ui.Text("按小时整档计费的桩：电量达到门槛且距整点只剩 N 分钟时提前断开，避免跨进下一小时多花一整小时服务费（小哈 / 闪充 / 台铃通用）。").Style(small)
		ui.Row().Style(s.Gap(10), s.Align(s.End), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(110)).Children(func() {
				ui.Text("最低电量 (%)").Style(fieldLabel)
				ui.TextInput(a.hgMinSOC).Label("整点守卫最低电量").Placeholder("90").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(110)).Children(func() {
				ui.Text("整点前断开 (分)").Style(fieldLabel)
				ui.TextInput(a.hgPreMin).Label("整点前断开分钟").Placeholder("3").Style(s.Width(s.Fill))
			})
		})

		ui.Divider()

		// 2. 慢充超时自动停（原「边际性价比停充」）
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text("慢充超时自动停（可选）").Style(s.FontSize(13), s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Switch(a.mgEnabled, "启用").OnChange(func() {
				on := a.mgEnabled.Peek()
				a.persistConfigNow(func(c *config.Config) {
					c.Watch.MarginalStopEnabled = on
				}, a.hgNote, map[bool]string{true: "已开启慢充超时自动停", false: "已关闭慢充超时自动停"}[on])
			})
		})
		ui.Text("电量达到起始值后，如果超过设定分钟数仍未再涨 1%（说明进入涓流慢充），就自动停单，避免最后一点电拖太久白交服务费。").Style(small)
		ui.Row().Style(s.Gap(10), s.Align(s.End), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(100)).Children(func() {
				ui.Text("起始电量 (%)").Style(fieldLabel)
				ui.TextInput(a.mgMinSOC).Label("慢充停充起始电量").Placeholder("90").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(4), s.Grow(1), s.MinWidth(120)).Children(func() {
				ui.Text("卡住多久就停 (分/1%)").Style(fieldLabel)
				ui.TextInput(a.mgMaxMinPct).Label("慢充停充分钟阈值").Placeholder("3.0").Style(s.Width(s.Fill))
			})
			ui.Button("保存策略参数").OnClick(a.saveHourGuardParams)
		})
		ui.Show(func() bool { return a.hgNote.Get() != "" }, func() {
			ui.Text(a.hgNote).Style(small)
		})

		ui.Divider()

		// 3. 充电电流挡位测算器
		ui.Text("充电电流挡位测算").Style(s.FontSize(13), s.FontWeight(s.Bold))
		ui.Text("按默认参考功率档位估算（非当前站点实时费率，电费默认 ¥0.65/度）：≤200W ¥0.25 · 200-400W ¥0.45 · 400-600W ¥0.70 · 600-800W ¥1.00 · 800-1000W ¥1.50 · ≥1000W ¥2.00 元/时。").Style(small)
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(68)).Children(func() {
				ui.Text("电压 V").Style(fieldLabel)
				ui.TextInput(a.cpVolt).Label("测算电压").Placeholder("66").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(68)).Children(func() {
				ui.Text("容量 Ah").Style(fieldLabel)
				ui.TextInput(a.cpAh).Label("测算容量").Placeholder("45").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(62)).Children(func() {
				ui.Text("起 %").Style(fieldLabel)
				ui.TextInput(a.cpFrom).Label("测算起始电量").Placeholder("30").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(62)).Children(func() {
				ui.Text("止 %").Style(fieldLabel)
				ui.TextInput(a.cpTo).Label("测算目标电量").Placeholder("90").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(68)).Children(func() {
				ui.Text("时长 h").Style(fieldLabel)
				ui.TextInput(a.cpHours).Label("测算购买时长").Placeholder("0").Style(s.Width(s.Fill))
			})
		})
		ui.Dynamic(func() {
			v, _ := strconv.ParseFloat(strings.TrimSpace(a.cpVolt.Get()), 64)
			ah, _ := strconv.ParseFloat(strings.TrimSpace(a.cpAh.Get()), 64)
			from, _ := strconv.ParseFloat(strings.TrimSpace(a.cpFrom.Get()), 64)
			to, _ := strconv.ParseFloat(strings.TrimSpace(a.cpTo.Get()), 64)
			hrs, _ := strconv.ParseFloat(strings.TrimSpace(a.cpHours.Get()), 64)
			rows := core.PlanChargingCurrents(core.CurrentPlanInput{
				VoltageV:    v,
				CapacityAh:  ah,
				StartSOC:    from,
				TargetSOC:   to,
				RemainHours: hrs,
				MinCurrentA: 8,
				MaxCurrentA: 16,
			})
			var rec *core.CurrentPlanRow
			for i := range rows {
				if rows[i].Recommended {
					rec = &rows[i]
					break
				}
			}
			if rec != nil {
				ui.Text(fmt.Sprintf("推荐：%d A（%.0f W · 参考服务费 ¥%.2f/时 · 综合约 ¥%.2f/度 · 约 %.2f h）",
					rec.CurrentA, rec.PowerW, rec.FeePerHour, rec.TotalPerKWh, rec.EstHours)).Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent)))
			}
		})
	})
}

func (a *app) saveHourGuardParams() {
	minSOC, e1 := strconv.Atoi(strings.TrimSpace(a.hgMinSOC.Peek()))
	preMin, e2 := strconv.Atoi(strings.TrimSpace(a.hgPreMin.Peek()))
	mgMinSOC, e3 := strconv.Atoi(strings.TrimSpace(a.mgMinSOC.Peek()))
	mgMax, e4 := strconv.ParseFloat(strings.TrimSpace(a.mgMaxMinPct.Peek()), 64)
	if e1 != nil || minSOC < 50 || minSOC > 100 || e2 != nil || preMin < 1 || preMin > 30 {
		a.hgNote.Set("整点守卫参数范围：最低电量 50~100，整点前 1~30 分钟")
		return
	}
	if e3 != nil || mgMinSOC < 50 || mgMinSOC > 100 || e4 != nil || mgMax < 0.5 || mgMax > 30 {
		a.hgNote.Set("慢充自动停参数范围：起始电量 50~100，阈值 0.5~30 分钟/1%")
		return
	}
	c := loadSourcesConfig()
	c.Watch.HourGuardEnabled = a.hgEnabled.Peek()
	c.Watch.HourGuardMinSOC = minSOC
	c.Watch.HourGuardPreMin = preMin
	c.Watch.MarginalStopEnabled = a.mgEnabled.Peek()
	c.Watch.MarginalStopMinSOC = mgMinSOC
	c.Watch.MarginalMaxMinPerPct = mgMax
	if err := c.Save(effectiveConfigPath()); err != nil {
		a.hgNote.Set("保存失败：" + err.Error())
		return
	}
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
	a.hgNote.Set("策略参数已保存 " + time.Now().Format("15:04:05"))
}
