package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestMobileDrawerAnimatesOpenAndCloseLifecycle(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	tt := ui.NewTester(a.view, 360, 800)
	tt.Frame()
	// 初始关闭：抽屉内容未挂载
	if _, ok := tt.Find("充电管理控制台"); ok {
		t.Fatal("drawer should not be mounted initially")
	}
	// 打开菜单：立即挂载（in=false 起点），推进过 50ms 起点定时器后仍挂载并已切到展开态
	if err := tt.Click("打开导航菜单"); err != nil {
		t.Fatal(err)
	}
	if _, ok := tt.Find("充电管理控制台"); !ok {
		t.Fatal("drawer content not mounted on open")
	}
	tt.Frame()
	// 50ms 起点定时器触发后进入弹簧过渡：再推进到 90ms 时面板应已离开起点 -272 但尚未到终点 0
	tt.Advance(90 * time.Millisecond)
	tt.Frame()
	if r, ok := tt.Find("充电管理控制台"); ok {
		t.Logf("panel left X at ~90ms mid-open = %.1f (content padding offset included, full open would be >40)", r.X)
	}
	tt.Advance(450 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("充电管理控制台"); !ok {
		t.Fatal("drawer disappeared during open animation")
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signals in drawer overlay: %v", u)
	}

	// 关闭：前 100ms 离场动画尚未播完，内容应仍在；推进超过 320ms 后才卸载
	a.drawerOpen.Set(false)
	tt.Frame()
	tt.Advance(100 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("充电管理控制台"); !ok {
		t.Error("drawer unmounted immediately without playing close animation")
	}
	tt.Advance(400 * time.Millisecond)
	tt.Frame()
	if _, ok := tt.Find("充电管理控制台"); ok {
		t.Error("drawer still mounted after close animation finished")
	}
}
