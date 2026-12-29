package ui

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/style"
)

func TestFingerTextInputFocusOnlyOnTapAndClearsOnKeyboardEnd(t *testing.T) {
	v := NewSignal("")
	var focusEvents []bool
	tt := NewTester(func() {
		TextInput(v).Label("Phone").Style(style.Width(200), style.Height(40)).OnFocus(func(in bool) {
			focusEvents = append(focusEvents, in)
		})
	}, 300, 120)

	field := accessHaving(t, tt.accessTree(), RoleTextField, "Phone")
	px, py := float64(field.Bounds.X)+20, float64(field.Bounds.Y)+15

	// 1) 手指按下后被滑动/取消（PointerCancel）：不应触发聚焦，也不应弹键盘
	tt.send(platform.SurfaceEvent{
		Kind: platform.PointerDown, Touch: true, Pointer: 1,
		X: px, Y: py, Button: 0, Clicks: 1,
	})
	if tt.e.focused != 0 {
		t.Fatalf("finger PointerDown on TextInput must not focus before lift, got focus=%d", tt.e.focused)
	}
	tt.send(platform.SurfaceEvent{
		Kind: platform.PointerCancel, Touch: true, Pointer: 1,
		X: px, Y: py + 30, Button: 0,
	})
	if tt.e.focused != 0 || len(focusEvents) != 0 {
		t.Fatalf("canceled finger press must not focus TextInput, focus=%d events=%v", tt.e.focused, focusEvents)
	}

	// 2) 手指正常轻点抬起（PointerDown -> PointerUp）：应正常聚焦
	tt.send(platform.SurfaceEvent{
		Kind: platform.PointerDown, Touch: true, Pointer: 1,
		X: px, Y: py, Button: 0, Clicks: 1,
	})
	tt.send(platform.SurfaceEvent{
		Kind: platform.PointerUp, Touch: true, Pointer: 1,
		X: px, Y: py, Button: 0,
	})
	if tt.e.focused != nodeID(field.ID) {
		t.Fatalf("tap on TextInput should focus field=%d, got focus=%d", field.ID, tt.e.focused)
	}

	// 3) 系统收起软件键盘（TextInputEnded）：应清除输入框焦点
	client := tt.TextInputState().Client
	if client == nil {
		t.Fatal("expected active TextInputClient when focused")
	}
	endHandler, ok := client.(platform.TextInputEndHandler)
	if !ok {
		t.Fatalf("expected TextInputClient to implement platform.TextInputEndHandler, got %T", client)
	}
	endHandler.TextInputEnded()
	if tt.e.focused != 0 {
		t.Fatalf("TextInputEnded should clear focus, got focus=%d", tt.e.focused)
	}
	if len(focusEvents) < 2 || !focusEvents[0] || focusEvents[len(focusEvents)-1] {
		t.Fatalf("expected OnFocus(true) then OnFocus(false), got %v", focusEvents)
	}
}
