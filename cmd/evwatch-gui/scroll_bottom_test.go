package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestSettingsAndPushScrollAllTheWayToBottom(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	for _, size := range [][2]float32{{980, 720}, {898, 1059}, {360, 800}} {
		a := newApp()
		a.snap.Set(testSnapshot())
		tt := ui.NewTester(a.view, size[0], size[1])
		a.selectTab(tabIndex("设置"))
		tt.Frame()
		for i := 0; i < 25; i++ {
			tt.Scroll(ui.Point{X: size[0] / 2, Y: 400}, 0, 1500)
			tt.Frame()
		}
		// 设置页最后一个文本段
		// Find 用完整文本查找
		lastText := "iPhone 快捷指令配法：自动化「信息包含验证码」→「获取 URL 内容」→ 方法 POST、URL 填公网地址、请求体文本填变量「内容」。手机随时能发，电脑只在等码窗口才拉取。"
		r, ok := tt.Find(lastText)
		if !ok {
			t.Fatalf("size=%v bottom text not found at all: %q", size, tt.Texts())
		}
		if r.Y+r.H > size[1] {
			t.Errorf("settings bottom clipped: size=%v lastBottom=%.1f windowH=%.1f", size, r.Y+r.H, size[1])
		} else {
			t.Logf("settings OK size=%v lastBottom=%.1f windowH=%.1f (gap=%.1f)", size, r.Y+r.H, size[1], size[1]-(r.Y+r.H))
		}

		// 推送通知页也测滚到底
		a.selectTab(tabIndex("推送通知"))
		for i := 0; i < 25; i++ {
			tt.Scroll(ui.Point{X: size[0] / 2, Y: 400}, 0, 1500)
			tt.Frame()
		}
		rp, ok := tt.Find("测试按钮测的是当前输入框草稿；点「保存推送配置」后才会写入 config.json 并生效。")
		if !ok || rp.Y+rp.H > size[1] {
			t.Errorf("push page bottom clipped: size=%v found=%v bottom=%.1f windowH=%.1f", size, ok, rp.Y+rp.H, size[1])
		} else {
			t.Logf("push OK size=%v lastBottom=%.1f windowH=%.1f (gap=%.1f)", size, rp.Y+rp.H, size[1], size[1]-(rp.Y+rp.H))
		}
	}
}
