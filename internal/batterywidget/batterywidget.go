// Package batterywidget pushes battery summaries to Android home-screen
// widgets. On Android the Kotlin plugin renders ColorOS/HyperOS friendly
// AppWidgets and falls back to the standard Android AppWidget channel.
package batterywidget

import (
	"context"
	"errors"
	"runtime"

	"github.com/egoist/mygo"
)

const pluginID = "batterywidget"

// Battery is one entry shown by the widget. Tailg has no exact SOC, so
// HasSOC=false and Volt/Status carry the voltage-only stage.
type Battery struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Source     string  `json:"source"`
	SourceName string  `json:"sourceName"`
	Available  bool    `json:"available"`
	HasSOC     bool    `json:"hasSoc"`
	SOC        float64 `json:"soc"`
	Volt       float64 `json:"volt"`
	Current    float64 `json:"current"`
	Status     string  `json:"status"`
	Charging   bool    `json:"charging"`
}

type Payload struct {
	Selected    string    `json:"selected"`
	IOSSelected string    `json:"iosSelected,omitempty"`
	Batteries   []Battery `json:"batteries"`
	UpdatedAt   int64     `json:"updatedAt"`
}

func supported() bool {
	return runtime.GOOS == "android" || runtime.GOOS == "ios"
}

func Update(ctx context.Context, p Payload) error {
	if !supported() {
		return errors.ErrUnsupported
	}
	var st struct {
		Widgets int `json:"widgets"`
	}
	return mygo.Native(pluginID).Call(ctx, "update", map[string]any{
		"selected":  p.Selected,
		"batteries": p.Batteries,
		"updatedAt": p.UpdatedAt,
	}, &st)
}
