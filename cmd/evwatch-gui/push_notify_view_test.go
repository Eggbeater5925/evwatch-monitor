package main

import (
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
	for _, want := range []string{"推送通知 · 配置中心", "钉钉群自定义机器人", "企业微信群机器人", "Bark（推送到 iPhone / iPad / Mac）", "保存推送配置", "本机推送（发本机系统通知，也是推送渠道之一）"} {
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
