package main

import (
	"strconv"
	"strings"

	"evwatch/internal/core"

	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
)

func TestPushNotifyCenterAndSave(t *testing.T) {
	c := sampleSourcesConfig()
	c.Notify = config.NotifyConfig{}
	seedTempSourcesConfig(t, c)
	a := newApp()
	tt := ui.NewTester(a.view, 980, 1600)
	if err := tt.Click("推送通知"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"推送通知 · 配置中心", "钉钉群自定义机器人", "企业微信群机器人", "Bark（推送到 iPhone / iPad / Mac）", "保存规则参数", "保存钉钉", "保存 Bark", "本机推送（发本机系统通知，也是推送渠道之一）"} {
		if !tt.HasText(want) {
			t.Errorf("missing %q in push page: %q", want, tt.Texts())
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"code":200}`))
	}))
	defer srv.Close()

	a.pnDingHook.Set(srv.URL + "/ding")
	a.pnWeComHook.Set(srv.URL + "/wc")
	a.pnBarkURL.Set(srv.URL + "/barkkey")
	a.savePushChannels()

	saved, err := config.Load(effectiveConfigPath())
	if err != nil || saved.Notify.DingTalkWebhook != srv.URL+"/ding" || saved.Notify.BarkURL != srv.URL+"/barkkey" {
		t.Fatalf("saved notify wrong: %+v err=%v", saved.Notify, err)
	}
	// 状态标签立即更新为「已配置」
	tt.Frame()
	if !tt.HasText("已配置 · 加签模式") && !tt.HasText("已配置 · 关键词模式") {
		t.Fatalf("ding status did not refresh after save: %q", tt.Texts())
	}

	// 点击测试按钮 → 异步发送并回写结果
	if err := tt.Click("发送钉钉测试"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if a.pnDingNote.Peek() == "测试成功 ✓" {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if a.pnDingNote.Peek() != "测试成功 ✓" {
		t.Fatalf("ding test note = %q", a.pnDingNote.Peek())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals on push page: %v", u)
	}
}

func TestPushRulesSaveAndSimulatedRecentCard(t *testing.T) {
	c := sampleSourcesConfig()
	c.Notify.LocalEnabled = false
	seedTempSourcesConfig(t, c)
	a := newApp()
	tt := ui.NewTester(a.view, 980, 2000)
	if err := tt.Click("推送通知"); err != nil {
		t.Fatal(err)
	}

	// 可见输入框标题齐全
	for _, want := range []string{"低电量提醒阈值（%）", "里程碑（%，逗号分隔）", "最近推送记录", "一键测试全部已填渠道", "发送模拟充满提醒"} {
		if !tt.HasText(want) {
			t.Errorf("push page missing %q: %q", want, tt.Texts())
		}
	}

	// 规则保存：阈值、自定义里程碑、开关与台铃开关一起写回
	// 开关即点即生效（点击开关立即落盘，不把未保存的阈值草稿 33 带进去）
	a.pnLowPct.Set("33")
	if err := tt.Click("达到充电里程碑与满充 100% 时推送"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	midCfg, _ := config.Load(effectiveConfigPath())
	if core.ResolveAlertRules(midCfg).Milestones != false {
		t.Fatalf("switch should auto-save immediately without save button: %+v", midCfg.Notify.Rules)
	}
	if core.ResolveAlertRules(midCfg).LowPercent == 33 {
		t.Fatalf("switch auto-save must NOT persist unsaved input draft 33: %+v", midCfg.Notify.Rules)
	}

	// 输入框点卡片右上角「保存规则参数」才保存输入草稿
	// 台铃推送开关同样点击即生效并同步台铃策略草稿
	if err := tt.Click("台铃进入「充电中」时推送"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()

	a.pnLowPct.Set("25")
	a.pnMilestones.Set("70, 85, 100")
	if err := tt.Click("保存规则参数"); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(effectiveConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	rr := core.ResolveAlertRules(saved)
	if rr.LowPercent != 25 || rr.Milestones != false || rr.Start != true {
		t.Fatalf("rules not saved: %+v", rr)
	}
	if strings.Join(strInts(rr.MilestoneSet), ",") != "70,85,100" {
		t.Fatalf("milestones wrong: %v", rr.MilestoneSet)
	}
	if saved.Watch.LowPercent != 25 || tgBoolDefault(saved.Src("tailg"), "notify_start", true) != false {
		t.Fatalf("watch/tailg fields not synced: %+v", saved.Src("tailg"))
	}
	// 若切到台铃策略面板草稿也应同步
	if a.tgStrat.NotifyStart.Peek() != false {
		t.Error("tgStrat draft not synced after save")
	}

	// 非法阈值拒绝保存
	a.pnLowPct.Set("0")
	a.saveRuleInputs()
	if !strings.Contains(a.pnSaveNote.Peek(), "1~95") {
		t.Fatalf("invalid low pct should be rejected: %s", a.pnSaveNote.Peek())
	}
	a.pnLowPct.Set("20")

	// 发一条模拟充满提醒（无远程渠道时秒回本地合并日志），下方最近推送卡片直接展示标题与正文
	c2 := loadSourcesConfig()
	c2.Notify.LocalEnabled = false
	c2.Notify.DingTalkWebhook = ""
	c2.Notify.WeComWebhook = ""
	c2.Notify.BarkURL = ""
	_ = c2.Save(effectiveConfigPath())
	a.sendSimulatedPush(true)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if a.pnAllNote.Peek() != "" && hasPushTagLog(a.logs.Peek()) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	tt.Frame()
	foundCard := false
	for _, txt := range tt.Texts() {
		if strings.HasPrefix(txt, "【电池已充满】") {
			foundCard = true
		}
	}
	if !foundCard {
		t.Fatalf("recent push card did not render simulated title: %q", tt.Texts())
	}
}

func hasPushTagLog(items []LogItem) bool {
	for _, it := range items {
		if it.Tag == "推送" {
			return true
		}
	}
	return false
}

func strInts(in []int) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		out = append(out, strconv.Itoa(v))
	}
	return out
}

func TestPushRideRecordSwitchAutoSaves(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	tt := ui.NewTester(a.view, 980, 2000)
	if err := tt.Click("推送通知"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("骑行记录推送（车启动/关闭：推本次行驶时长与电量消耗）") {
		t.Fatalf("ride switch missing: %q", tt.Texts())
	}
	if err := tt.Click("骑行记录推送（车启动/关闭：推本次行驶时长与电量消耗）"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	saved, err := config.Load(effectiveConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	if saved.Watch.RideEnabled == nil || *saved.Watch.RideEnabled {
		t.Fatalf("ride switch click should auto-save Watch.RideEnabled=false: %+v", saved.Watch.RideEnabled)
	}
}
