// Package ioskeepalive provides an on-demand background keepalive bridge for
// self-signed iOS builds via MyGo's native plugin host, supporting:
//   - ModeLocation: low-power 3km CoreLocation (no indicator when Always is granted)
//   - ModeAudio: silent mixed-mode AVAudioPlayer (zero status-bar indicator)
package ioskeepalive

import (
	"context"
	"errors"
	"runtime"

	"github.com/egoist/mygo"
)

const pluginID = "ioskeepalive"

const (
	ModeLocation = "location"
	ModeAudio    = "audio"
)

// Status describes the current iOS background keepalive state.
type Status struct {
	Active bool   `json:"active"`
	Mode   string `json:"mode"`
	Status string `json:"status"`
	Always bool   `json:"always"`
}

// Start starts background keepalive using mode ("location" or "audio").
func Start(ctx context.Context, mode string) (Status, error) {
	if runtime.GOOS != "ios" {
		return Status{}, errors.ErrUnsupported
	}
	if mode != ModeAudio {
		mode = ModeLocation
	}
	var st Status
	err := mygo.Native(pluginID).Call(ctx, "start", map[string]any{"mode": mode}, &st)
	return st, err
}

// Stop stops background keepalive.
func Stop(ctx context.Context) (Status, error) {
	if runtime.GOOS != "ios" {
		return Status{}, errors.ErrUnsupported
	}
	var st Status
	err := mygo.Native(pluginID).Call(ctx, "stop", nil, &st)
	return st, err
}

// GetStatus returns the current keepalive and location authorization status.
func GetStatus(ctx context.Context) (Status, error) {
	if runtime.GOOS != "ios" {
		return Status{}, errors.ErrUnsupported
	}
	var st Status
	err := mygo.Native(pluginID).Call(ctx, "status", nil, &st)
	return st, err
}

// OpenSettings opens iOS Settings for this app so the user can switch location
// permission to "Always".
func OpenSettings(ctx context.Context) error {
	if runtime.GOOS != "ios" {
		return errors.ErrUnsupported
	}
	return mygo.Native(pluginID).Call(ctx, "openSettings", nil, nil)
}
