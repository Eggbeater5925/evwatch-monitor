package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestPushAlertMergesChannelsIntoSingleLogEntry(t *testing.T) {
	srvOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":0,"code":200}`))
	}))
	defer srvOK.Close()
	srvBad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":400,"message":"bad key"}`))
	}))
	defer srvBad.Close()

	c := sampleSourcesConfig()
	c.Notify.DingTalkWebhook = srvOK.URL + "/ding"
	c.Notify.WeComWebhook = "" // 未配置的不应出现在渠道结果里
	c.Notify.BarkURL = srvBad.URL + "/badkey"
	c.Notify.LocalEnabled = false // 测试环境关本机避免系统通知弹窗
	seedTempSourcesConfig(t, c)

	a := newApp()
	a.pushAlert("电池推送测试：SOC 达到 90%")
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		items := a.logSnapshot()
		if len(items) > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	items := a.logSnapshot()
	pushCnt := 0
	var got LogItem
	for _, it := range items {
		if it.Tag == "推送" {
			pushCnt++
			got = it
		}
	}
	if pushCnt != 1 {
		t.Fatalf("expected exactly 1 merged push log entry, got %d (%+v)", pushCnt, items)
	}
	joined := strings.Join(got.Channels, " | ")
	if !strings.Contains(joined, "钉钉 ✓") || !strings.Contains(joined, "Bark ✗") {
		t.Fatalf("merged channel results wrong: %s", joined)
	}
	if strings.Contains(joined, "企业微信") {
		t.Fatalf("unconfigured WeCom should be omitted: %s", joined)
	}
	if got.PushOK {
		t.Fatal("Bark failed so PushOK should be false")
	}

	// 日志页渲染与筛选
	tt := ui.NewTester(a.view, 980, 900)
	if err := tt.Click("日志"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("渠道结果：") {
		t.Fatalf("merged channel line not rendered: %q", tt.Texts())
	}
	a.logf("遥测", "普通心跳数据行ABC")
	tt.Frame()
	if err := tt.Click("只看推送记录"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("普通心跳数据行ABC") {
		t.Error("filter 只看推送记录 leaked normal log")
	}
	if !tt.HasText("电池推送测试：SOC 达到 90%") {
		t.Error("push entry missing under 只看推送记录")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals on log page: %v", u)
	}
}
