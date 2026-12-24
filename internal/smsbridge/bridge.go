// Package smsbridge 连接 Android 原生短信读取插件（本机直读，不走公网中转）。
// 在非 Android 平台上 Supported() 为 false，所有调用返回 errors.ErrUnsupported。
package smsbridge

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"

	"github.com/egoist/mygo"
)

const pluginID = "smsbridge"

func Supported() bool {
	return runtime.GOOS == "android" && mygo.Native(pluginID).Available()
}

type Status struct {
	Receive      bool   `json:"receive"`
	Read         bool   `json:"read"`
	Granted      bool   `json:"granted"`
	Listening    bool   `json:"listening"`
	NotifAccess  bool   `json:"notifAccess"` // 通知使用权已开启
	BatteryOpt   bool   `json:"batteryOpt"`  // 已加入电池优化白名单
	Brand        string `json:"brand"`
	Manufacturer string `json:"manufacturer"`
	Model        string `json:"model"`
}

func call(ctx context.Context, method string, args, out any) error {
	if !Supported() {
		return errors.ErrUnsupported
	}
	return mygo.Native(pluginID).Call(ctx, method, args, out)
}

func QueryStatus(ctx context.Context) (Status, error) {
	var s Status
	err := call(ctx, "status", nil, &s)
	return s, err
}

func RequestPermission(ctx context.Context) (Status, error) {
	var s Status
	err := call(ctx, "requestPermission", nil, &s)
	return s, err
}

func Start(ctx context.Context) (Status, error) {
	var s Status
	err := call(ctx, "start", nil, &s)
	return s, err
}

func Stop(ctx context.Context) (Status, error) {
	var s Status
	err := call(ctx, "stop", nil, &s)
	return s, err
}

func OpenSettings(ctx context.Context) error {
	return call(ctx, "openSettings", nil, nil)
}

// ReadInbox 读 sinceMillis（毫秒）之后的收件箱短信正文（新→旧，最多 60 条）。
func ReadInbox(ctx context.Context, sinceMillis int64) ([]string, error) {
	var r struct {
		Texts []string `json:"texts"`
	}
	err := call(ctx, "readInbox", map[string]int64{"since": sinceMillis}, &r)
	return r.Texts, err
}

func OpenNotificationSettings(ctx context.Context) error {
	return call(ctx, "openNotificationSettings", nil, nil)
}

func RequestBatteryWhitelist(ctx context.Context) (string, error) {
	var r struct {
		Opened string `json:"opened"`
	}
	err := call(ctx, "requestBatteryWhitelist", nil, &r)
	return r.Opened, err
}

func OpenAutostart(ctx context.Context) (string, error) {
	var r struct {
		Opened string `json:"opened"`
	}
	err := call(ctx, "openAutostart", nil, &r)
	return r.Opened, err
}

func OpenAppDetails(ctx context.Context) error {
	return call(ctx, "openAppDetails", nil, nil)
}

// OnSMS 注册实时短信事件回调（短信正文）。返回取消订阅函数。
func OnSMS(fn func(text string)) func() {
	return mygo.Native(pluginID).On("sms", func(data []byte) {
		var ev struct {
			Text string `json:"text"`
		}
		if json.Unmarshal(data, &ev) == nil && ev.Text != "" {
			fn(ev.Text)
		}
	})
}
