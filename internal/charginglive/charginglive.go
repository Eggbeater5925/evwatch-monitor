// Package charginglive posts ongoing charging progress notifications on mobile:
//   - Android: uses Android 16 (API 36) native Live Updates (ProgressStyle +
//     promoted ongoing notification) when available, without OEM whitelists.
//   - iOS: provides notification permission checks, deep-link to notification
//     settings, and a single-slot silent Notification Center / Lock Screen card.
package charginglive

import (
	"context"
	"errors"
	"runtime"

	"github.com/egoist/mygo"
)

const pluginID = "charginglive"

// Status describes notification / Live Update capability and permission state.
type Status struct {
	SDK        int    `json:"sdk"`
	CanPromote bool   `json:"canPromote"`
	Granted    bool   `json:"granted"`
	LastError  string `json:"lastError,omitempty"` // iOS: Activity.request 最近一次的真实失败原因
	LiveCount  int    `json:"liveCount,omitempty"` // iOS: 当前 Activity.activities 数量
}

func supported() bool {
	return runtime.GOOS == "android" || runtime.GOOS == "ios"
}

// Update posts or updates the ongoing charging progress notification.
// percent in [0, 100] renders a progress bar on Android; negative values omit progress.
func Update(ctx context.Context, title, body, shortText string, percent int) (Status, error) {
	if !supported() {
		return Status{}, errors.ErrUnsupported
	}
	var st Status
	err := mygo.Native(pluginID).Call(ctx, "update", map[string]any{
		"title":     title,
		"body":      body,
		"shortText": shortText,
		"percent":   percent,
	}, &st)
	return st, err
}

// Clear removes the ongoing charging notification.
func Clear(ctx context.Context) error {
	if !supported() {
		return errors.ErrUnsupported
	}
	return mygo.Native(pluginID).Call(ctx, "clear", nil, nil)
}

// GetStatus returns OS version and notification / promoted permission state.
func GetStatus(ctx context.Context) (Status, error) {
	if !supported() {
		return Status{}, errors.ErrUnsupported
	}
	var st Status
	err := mygo.Native(pluginID).Call(ctx, "status", nil, &st)
	return st, err
}

// RequestPermission requests notification permission on iOS.
func RequestPermission(ctx context.Context) (Status, error) {
	if runtime.GOOS != "ios" {
		return Status{}, errors.ErrUnsupported
	}
	var st Status
	err := mygo.Native(pluginID).Call(ctx, "requestPermission", nil, &st)
	return st, err
}

// OpenSettings opens the app's notification / Live Updates settings page.
func OpenSettings(ctx context.Context) error {
	if !supported() {
		return errors.ErrUnsupported
	}
	return mygo.Native(pluginID).Call(ctx, "openSettings", nil, nil)
}
