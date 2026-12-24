package main

import (
	"github.com/egoist/mygo/ui"
	"testing"
	"time"
)

func openDrawerForTest(t *testing.T, tt *ui.Tester) {
	if err := tt.Click("打开导航菜单"); err != nil {
		t.Fatal(err)
	}
	// 等滑入弹簧动画完全落定（约 600ms），再点击抽屉内的导航项
	tt.Advance(600 * time.Millisecond)
	tt.Frame()
}
