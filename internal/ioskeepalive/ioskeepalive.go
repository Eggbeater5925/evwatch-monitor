// Package ioskeepalive provides an on-demand low-power CoreLocation background
// keepalive bridge for self-signed iOS builds via MyGo's native plugin host.
package ioskeepalive

import (
	"context"
	"errors"
	"runtime"

	"github.com/egoist/mygo"
)

const pluginID = "ioskeepalive"

// Status describes the current iOS background keepalive state.
type Status struct {
	Active bool   `json:"active"`
	Status string `json:"status"`
	Always bool   `json:"always"`
}

// Start requests location permission if needed and starts low-power background
// location updates so iOS does not suspend Go's polling goroutines.
func Start(ctx context.Context) (Status, error) {
	if runtime.GOOS != "ios" {
		return Status{}, errors.ErrUnsupported
	}
	var st Status
	err := mygo.Native(pluginID).Call(ctx, "start", nil, &st)
	return st, err
}

// Stop stops background location updates.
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
