package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
)

// isCurrentTabDirty 判断当前所在页面是否有尚未保存到 config.json 的表单变更。
func (a *app) isCurrentTabDirty() bool {
	if a.tab == nil {
		return false
	}
	idx := a.tab.Get()
	if idx < 0 || idx >= len(tabLabels) {
		return false
	}
	// 订阅 srcVersion：保存或重置后自动刷新脏状态
	_ = a.srcVersion.Get()
	switch tabLabels[idx] {
	case "数据源":
		return a.isSourcesDirty()
	case "电流测算":
		return isFeePlannerDirty()
	case "设置":
		return a.isSettingsDirty()
	case "推送通知":
		return a.isPushNotifyDirty()
	}
	return false
}

func (a *app) isSourcesDirty() bool {
	id := a.srcSelected.Get()
	d := a.srcDrafts[id]
	if d == nil {
		return false
	}
	// 无条件订阅全部字段，绝不因前面的字段已 dirty 而提前 return 漏掉后续字段
	curName := strings.TrimSpace(d.name.Get())
	curSrc := strings.TrimSpace(d.source.Get())
	curSrcAcc := strings.TrimSpace(d.sourceAccID.Get())
	curNo := strings.TrimSpace(d.batteryNo.Get())
	c := loadSourcesConfig()
	var saved *config.Battery
	for i := range c.Batteries {
		if c.Batteries[i].ID == id {
			saved = &c.Batteries[i]
			break
		}
	}
	dirty := false
	if saved != nil {
		if curName != strings.TrimSpace(saved.Name) ||
			curSrc != strings.TrimSpace(saved.Source) ||
			curSrcAcc != strings.TrimSpace(saved.SourceAccountID) ||
			curNo != strings.TrimSpace(saved.BatteryNo) {
			dirty = true
		}
	}
	for _, acc := range orderedAccounts(c) {
		sig := d.accs[acc.ID]
		if sig == nil {
			continue
		}
		checked := sig.Get()
		if saved != nil && checked != containsStr(saved.AccountIDs, acc.ID) {
			dirty = true
		}
	}
	return dirty
}

func isFeePlannerDirty() bool {
	// 无条件订阅全部关键信号，确保首次进入页面前也能建立响应式依赖
	_ = feePlanner.tierVersion.Get()
	curID := feePlanner.selectedID.Get()
	curName := strings.TrimSpace(feePlanner.name.Get())
	curElec := strings.TrimSpace(feePlanner.elec.Get())
	curUnit := strings.TrimSpace(feePlanner.billingUnit.Get())
	if !feePlanner.initialized {
		return false
	}
	profs := effectiveFeeProfiles(loadSourcesConfig())
	var saved *config.FeeProfile
	for i := range profs {
		if profs[i].ID == curID {
			saved = &profs[i]
			break
		}
	}
	if saved == nil {
		return false
	}
	dirty := false
	if curName != strings.TrimSpace(saved.Name) {
		dirty = true
	}
	wantUnit := strings.TrimSpace(saved.BillingUnit)
	if wantUnit != "hour" && wantUnit != "half_hour" {
		wantUnit = "minute"
	}
	if curUnit != "hour" && curUnit != "half_hour" {
		curUnit = "minute"
	}
	if curUnit != wantUnit {
		dirty = true
	}
	elec, err := strconv.ParseFloat(curElec, 64)
	savedElec := saved.ElecPerKWh
	if savedElec <= 0 {
		savedElec = 0.65
	}
	if err != nil || math.Abs(elec-savedElec) > 1e-6 {
		dirty = true
	}
	if len(feePlanner.tiers) != len(saved.Tiers) {
		dirty = true
	}
	for i, td := range feePlanner.tiers {
		minW, e1 := strconv.ParseFloat(strings.TrimSpace(td.minW.Get()), 64)
		maxW, e2 := strconv.ParseFloat(strings.TrimSpace(td.maxW.Get()), 64)
		fee, e3 := strconv.ParseFloat(strings.TrimSpace(td.feeH.Get()), 64)
		if i >= len(saved.Tiers) {
			continue
		}
		if e1 != nil || e2 != nil || e3 != nil {
			dirty = true
			continue
		}
		if math.Abs(minW-saved.Tiers[i].MinW) > 1e-6 ||
			math.Abs(maxW-saved.Tiers[i].MaxW) > 1e-6 ||
			math.Abs(fee-saved.Tiers[i].FeePerHour) > 1e-6 {
			dirty = true
		}
	}
	return dirty
}

func (a *app) isSettingsDirty() bool {
	a.ensureHourGuardSignals()
	c := loadSourcesConfig()
	dirty := false
	if a.pollIdleDraft != nil {
		if strings.TrimSpace(a.pollIdleDraft.Get()) != strconv.Itoa(c.Watch.IntervalSec) {
			dirty = true
		}
	}
	if a.pollActiveDraft != nil {
		if strings.TrimSpace(a.pollActiveDraft.Get()) != strconv.Itoa(c.Watch.IntervalActiveSec) {
			dirty = true
		}
	}
	if a.hgMinSOC != nil {
		want := c.Watch.HourGuardMinSOC
		if want <= 0 {
			want = 90
		}
		if strings.TrimSpace(a.hgMinSOC.Get()) != strconv.Itoa(want) {
			dirty = true
		}
	}
	if a.hgPreMin != nil {
		want := c.Watch.HourGuardPreMin
		if want <= 0 {
			want = 3
		}
		if strings.TrimSpace(a.hgPreMin.Get()) != strconv.Itoa(want) {
			dirty = true
		}
	}
	if a.mgMinSOC != nil {
		want := c.Watch.MarginalStopMinSOC
		if want <= 0 {
			want = 90
		}
		if strings.TrimSpace(a.mgMinSOC.Get()) != strconv.Itoa(want) {
			dirty = true
		}
	}
	if a.mgMaxMinPct != nil {
		want := c.Watch.MarginalMaxMinPerPct
		if want <= 0 {
			want = 3.0
		}
		cur, err := strconv.ParseFloat(strings.TrimSpace(a.mgMaxMinPct.Get()), 64)
		if err != nil || math.Abs(cur-want) > 1e-6 {
			dirty = true
		}
	}
	return dirty
}

func (a *app) isPushNotifyDirty() bool {
	c := loadSourcesConfig()
	dirty := false
	if a.pnDingHook != nil {
		if strings.TrimSpace(a.pnDingHook.Get()) != strings.TrimSpace(c.Notify.DingTalkWebhook) {
			dirty = true
		}
	}
	if a.pnDingSecret != nil {
		if strings.TrimSpace(a.pnDingSecret.Get()) != strings.TrimSpace(c.Notify.DingTalkSecret) {
			dirty = true
		}
	}
	if a.pnWeComHook != nil {
		if strings.TrimSpace(a.pnWeComHook.Get()) != strings.TrimSpace(c.Notify.WeComWebhook) {
			dirty = true
		}
	}
	if a.pnBarkURL != nil {
		if strings.TrimSpace(a.pnBarkURL.Get()) != strings.TrimSpace(c.Notify.BarkURL) {
			dirty = true
		}
	}
	if a.pnLowPct != nil {
		want := c.Notify.Rules.LowPercent
		if want <= 0 {
			want = c.Watch.LowPercent
		}
		if want <= 0 {
			want = 20
		}
		if strings.TrimSpace(a.pnLowPct.Get()) != strconv.Itoa(want) {
			dirty = true
		}
	}
	if a.pnMilestones != nil {
		want := strings.TrimSpace(c.Notify.Rules.MilestoneCSV)
		if want == "" && len(c.Watch.Milestones) > 0 {
			parts := make([]string, 0, len(c.Watch.Milestones))
			for _, m := range c.Watch.Milestones {
				parts = append(parts, strconv.Itoa(m))
			}
			want = strings.Join(parts, ",")
		}
		if want == "" {
			want = "80,90,100"
		}
		norm := func(s string) string {
			s = strings.ReplaceAll(s, "，", ",")
			s = strings.ReplaceAll(s, " ", "")
			return s
		}
		if norm(a.pnMilestones.Get()) != norm(want) {
			dirty = true
		}
	}
	return dirty
}

func (a *app) saveCurrentTabChanges() bool {
	idx := a.tab.Peek()
	if idx < 0 || idx >= len(tabLabels) {
		return true
	}
	switch tabLabels[idx] {
	case "数据源":
		id := a.srcSelected.Peek()
		if id != "" {
			a.saveSourceBattery(id)
		}
	case "电流测算":
		feePlanner.saveCurrentProfile(a)
	case "设置":
		a.savePollSettings()
		a.saveHourGuardParams()
		a.srcVersion.Set(a.srcVersion.Peek() + 1)
	case "推送通知":
		a.saveDingInputs()
		a.saveWeComInputs()
		a.saveBarkInputs()
		a.saveRuleInputs()
		a.srcVersion.Set(a.srcVersion.Peek() + 1)
	}
	if a.isCurrentTabDirty() {
		return false
	}
	a.unsavedWarn.Set("")
	if a.pendingGuide {
		a.openGuideForce()
		return true
	}
	if a.pendingTab >= 0 {
		target := a.pendingTab
		a.pendingTab = -1
		a.selectTabForce(target)
	}
	return true
}

func (a *app) discardCurrentTabChanges() {
	idx := a.tab.Peek()
	if idx < 0 || idx >= len(tabLabels) {
		return
	}
	c := loadSourcesConfig()
	switch tabLabels[idx] {
	case "数据源":
		id := a.srcSelected.Peek()
		delete(a.srcDrafts, id)
		a.rebuildBatteryDrafts(c)
	case "电流测算":
		curID := feePlanner.selectedID.Peek()
		for _, p := range effectiveFeeProfiles(c) {
			if p.ID == curID {
				feePlanner.loadProfile(p)
				break
			}
		}
		feePlanner.note.Set("已放弃未保存的更改")
	case "设置":
		if a.pollIdleDraft != nil {
			a.pollIdleDraft.Set(strconv.Itoa(c.Watch.IntervalSec))
		}
		if a.pollActiveDraft != nil {
			a.pollActiveDraft.Set(strconv.Itoa(c.Watch.IntervalActiveSec))
		}
		if a.hgMinSOC != nil {
			w := c.Watch.HourGuardMinSOC
			if w <= 0 {
				w = 90
			}
			a.hgMinSOC.Set(strconv.Itoa(w))
		}
		if a.hgPreMin != nil {
			w := c.Watch.HourGuardPreMin
			if w <= 0 {
				w = 3
			}
			a.hgPreMin.Set(strconv.Itoa(w))
		}
		if a.mgMinSOC != nil {
			w := c.Watch.MarginalStopMinSOC
			if w <= 0 {
				w = 90
			}
			a.mgMinSOC.Set(strconv.Itoa(w))
		}
		if a.mgMaxMinPct != nil {
			w := c.Watch.MarginalMaxMinPerPct
			if w <= 0 {
				w = 3.0
			}
			a.mgMaxMinPct.Set(strconv.FormatFloat(w, 'f', 1, 64))
		}
	case "推送通知":
		if a.pnDingHook != nil {
			a.pnDingHook.Set(strings.TrimSpace(c.Notify.DingTalkWebhook))
		}
		if a.pnDingSecret != nil {
			a.pnDingSecret.Set(strings.TrimSpace(c.Notify.DingTalkSecret))
		}
		if a.pnWeComHook != nil {
			a.pnWeComHook.Set(strings.TrimSpace(c.Notify.WeComWebhook))
		}
		if a.pnBarkURL != nil {
			a.pnBarkURL.Set(strings.TrimSpace(c.Notify.BarkURL))
		}
		if a.pnLowPct != nil {
			w := c.Notify.Rules.LowPercent
			if w <= 0 {
				w = c.Watch.LowPercent
			}
			if w <= 0 {
				w = 20
			}
			a.pnLowPct.Set(strconv.Itoa(w))
		}
		if a.pnMilestones != nil {
			w := strings.TrimSpace(c.Notify.Rules.MilestoneCSV)
			if w == "" && len(c.Watch.Milestones) > 0 {
				parts := make([]string, 0, len(c.Watch.Milestones))
				for _, m := range c.Watch.Milestones {
					parts = append(parts, strconv.Itoa(m))
				}
				w = strings.Join(parts, ", ")
			}
			if w == "" {
				w = "80, 90, 100"
			}
			a.pnMilestones.Set(w)
		}
	}
	a.unsavedWarn.Set("")
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
	if a.pendingGuide {
		a.openGuideForce()
		return
	}
	if a.pendingTab >= 0 {
		target := a.pendingTab
		a.pendingTab = -1
		a.selectTabForce(target)
	}
}

// unsavedBar 置顶显示在主内容区上方：当前页有任何未保存变更时自动出现，支持「保存并应用」或「放弃」。
func (a *app) unsavedBar() {
	ui.Show(func() bool { return a.isCurrentTabDirty() }, func() {
		ui.Row().Style(
			s.Width(s.Fill),
			s.Shrink(0),
			s.Padding(8, 14),
			s.Gap(10),
			s.Align(s.Center),
			s.Wrap(true),
			s.Background(s.Palette.Warning.Alpha(0.14)),
			s.BorderWidth(1),
			s.BorderColor(s.Palette.Warning.Alpha(0.35)),
		).Children(func() {
			ui.Text(func() string {
				if msg := strings.TrimSpace(a.unsavedWarn.Get()); msg != "" {
					return msg
				}
				return fmt.Sprintf("「%s」有未保存的更改", tabLabels[a.tab.Get()])
			}).Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Warning), s.Grow(1)))
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Button("放弃").Style(s.Height(28), s.FontSize(12), s.Padding(0, 12)).OnClick(a.discardCurrentTabChanges)
				ui.PrimaryButton("保存并应用").Style(s.Height(28), s.FontSize(12), s.Padding(0, 12)).OnClick(func() {
					a.saveCurrentTabChanges()
				})
			})
		})
	})
}
