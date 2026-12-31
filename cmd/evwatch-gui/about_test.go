package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/update"
)

func TestAboutPageCheckUpdateAndDownload(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.notifyOn.Set(false)

	notesMd := "## 2.1 更新\n- 优化通知\n- 新增检查更新"
	// 用支持完整 URL 的 mock server
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/pkg.bin") {
			_, _ = w.Write([]byte("fake-installer-binary-content"))
			return
		}
		// 按当前测试宿主平台给一个能匹配的附件名（GitHub/Gitea CI 是 linux/amd64）
		assetName := "evwatch-2.1-linux-amd64.tar.gz"
		switch runtime.GOOS {
		case "darwin":
			if runtime.GOARCH == "arm64" {
				assetName = "evwatch-2.1-macos-AppleSilicon-arm64.dmg"
			} else {
				assetName = "evwatch-2.1-macos-Intel-amd64.dmg"
			}
		case "windows":
			assetName = "evwatch-2.1-windows-" + runtime.GOARCH + ".zip"
		case "android":
			assetName = "evwatch-2.1-android-arm64.apk"
		}
		fmt.Fprintf(w, `{"tag_name":"v2.1","name":"evwatch 电巡 2.1","body":%q,"published_at":"2026-12-25T08:00:00Z","html_url":"https://example.com/releases/v2.1","assets":[
			{"name":%q,"browser_download_url":"%s/pkg.bin","size":123456}
		]}`, notesMd, assetName, "http://"+r.Host)
	}))
	defer srv.Close()
	_ = update.CurrentVersion

	a.updAPIURL = srv.URL
	a.downloadDir = t.TempDir()

	tt := ui.NewTester(a.view, 1100, 1400)
	if err := tt.Click("关于"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	for _, want := range []string{"evwatch 电巡", "电动车电池与充电桩全平台监控工具", "支持小哈 / 闪充智行 / 台铃多车与多平台充电桩主动停充、电流测算及桌面小组件。", "检查更新", "立即检查更新", "GitHub 项目主页", "MIT 许可证全文"} {
		if !tt.HasText(want) {
			t.Errorf("about page missing %q: %q", want, tt.Texts())
		}
	}
	// 版本号 v2.0 展示
	foundVer := false
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "版本 v"+update.CurrentVersion) {
			foundVer = true
		}
	}
	if !foundVer {
		t.Errorf("about page should show current version v%s: %q", update.CurrentVersion, tt.Texts())
	}

	if err := tt.Click("立即检查更新"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if a.upd.Peek().Checked {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	tt.Frame()
	st := a.upd.Peek()
	if !st.HasUpdate || st.IsErr {
		t.Fatalf("expected update found: %+v", st)
	}
	if st.AssetName == "" {
		t.Fatalf("expected platform asset matched on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if !tt.HasText("更新内容") {
		t.Errorf("release notes not shown: %q", tt.Texts())
	}

	if err := tt.Click("下载安装包"); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if a.upd.Peek().SavedPath != "" || a.upd.Peek().IsErr {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	tt.Frame()
	st = a.upd.Peek()
	if st.SavedPath == "" || st.IsErr {
		t.Fatalf("download failed: %+v", st)
	}
	b, err := os.ReadFile(st.SavedPath)
	if err != nil || string(b) != "fake-installer-binary-content" {
		t.Fatalf("downloaded file content mismatch: %q err=%v", b, err)
	}
	if !tt.HasText("打开安装包") {
		t.Errorf("open installer button missing after download: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals on about page: %v", u)
	}
}

func TestAboutPageAlreadyLatest(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v%s","name":"latest","html_url":"https://example.com","assets":[]}`, update.CurrentVersion)
	}))
	defer srv.Close()
	a.updAPIURL = srv.URL

	tt := ui.NewTester(a.view, 1100, 1400)
	if err := tt.Click("关于"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("立即检查更新"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if a.upd.Peek().Checked {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	st := a.upd.Peek()
	if st.HasUpdate || st.IsErr || !st.Checked {
		t.Fatalf("should be latest: %+v", st)
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals: %v", u)
	}
}

// 高频切换状态压力回归测试：模拟网络推送回包、规则文字变化、更新检查/下载进度同时变动与切页/滚动，
// 防止条件子节点增删导致 MyGo 上下文栈不平衡（之前实机连点模拟推送后 panic pop 栈下溢）。
func TestPushAndAboutHighFrequencyStateStress(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	a.notifyOn.Set(false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Millisecond)
		fmt.Fprint(w, `{"errcode":0,"code":200}`)
	}))
	defer srv.Close()

	a.pnDingHook.Set(srv.URL + "/ding")
	a.pnLowPct.Set("20")
	tt := ui.NewTester(a.view, 1200, 980)
	a.selectTab(tabIndex("推送通知"))
	tt.Frame()

	doneCh := make(chan struct{})
	go func() {
		defer close(doneCh)
		for i := 0; i < 60; i++ {
			a.logPush(fmt.Sprintf("【电池已充满】模拟 %d\n电量：100%%", i), []string{"钉钉 ✓"}, true)
			time.Sleep(1 * time.Millisecond)
		}
	}()

	for i := 0; i < 120; i++ {
		a.pnAllNote.Set(fmt.Sprintf("正在投递第 %d 次…", i%3))
		if i%2 == 0 {
			a.pnAllNote.Set("已触发模拟提醒推送，正在投递到已配置渠道，结果见下方「最近推送记录」…")
		}
		a.pnDingNote.Set("")
		if i%3 == 0 {
			a.pnDingNote.Set("测试成功 ✓")
		}
		tt.Scroll(ui.Point{X: 600, Y: 450}, 0, 1200)
		tt.Frame()
		if i%20 == 0 {
			a.selectTab(tabIndex("关于"))
			tt.Frame()
			a.updateUpd(func(s *updateState) {
				s.HasUpdate = !s.HasUpdate
				s.Checked = true
				s.AssetName = map[bool]string{true: "evwatch-2.1-macos-universal.dmg", false: ""}[s.HasUpdate]
				s.AssetURL = "http://127.0.0.1:1/pkg.dmg"
				s.Notes = map[bool]string{true: "更新说明\n- 测试", false: ""}[s.HasUpdate]
				s.LastCheck = "2026-12-25 09:20:00"
				s.Percent = i
				s.Downloading = i%40 == 0
			})
			tt.Frame()
			tt.Scroll(ui.Point{X: 600, Y: 450}, 0, 900)
			tt.Frame()
			a.selectTab(tabIndex("推送通知"))
			tt.Frame()
		}
	}
	<-doneCh
	tt.Frame()
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals after stress: %v", u)
	}
}
