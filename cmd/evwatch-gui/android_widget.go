package main

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"time"

	"evwatch/internal/batterywidget"
	"evwatch/internal/core"
)

// pushAndroidBatteryWidget sends every configured battery's latest summary to
// the Android AppWidget plugin. The payload signature is cached so polling
// loops do not touch the widget process when nothing changed.
func (a *app) pushAndroidBatteryWidget() {
	if runtime.GOOS != "android" && runtime.GOOS != "ios" {
		return
	}
	c := loadSourcesConfig()
	cur, _ := a.selectedDashBattery()
	iosSelected := strings.TrimSpace(c.Str("ui", "ios_widget_battery_id"))
	items := make([]batterywidget.Battery, 0, len(c.Batteries))
	for _, b := range c.Batteries {
		item := batterywidget.Battery{ID: b.ID, Name: b.Name, Source: b.Source, SourceName: trayPanelSourceName(b.Source)}
		switch b.Source {
		case "xiaoha", "sczx":
			s, ok := loadSnapshotFromKey("gui_snapshot_" + b.Source)
			if ok && b.BatteryNo != "" && s.XBatteryNo != "" && b.BatteryNo != s.XBatteryNo {
				ok = false
			}
			if !ok {
				cur := a.snap.Peek()
				if cur.XSource == b.Source && (b.BatteryNo == "" || cur.XBatteryNo == b.BatteryNo) && (cur.OK || cur.XVolt > 0) {
					s, ok = cur, true
				}
			}
			if ok && (s.OK || s.XVolt > 0) {
				item.Available = true
				item.HasSOC = true
				item.SOC = s.XSOC
				item.Volt = s.XVolt
				item.Current = s.XCurrent
				item.Status = bmsStatusTitle(s)
				item.Charging = s.XChargeStat == 1
			}
		case "tailg":
			td := a.tgDash.Peek()
			if td.Has && td.R.Volt > 0 {
				item.Available = true
				item.Volt = td.R.Volt
				item.Status = td.R.Label()
				item.Charging = td.R.State == core.StateCharging
			}
		}
		items = append(items, item)
	}
	payload := batterywidget.Payload{Selected: cur.ID, IOSSelected: iosSelected, Batteries: items, UpdatedAt: time.Now().Unix()}
	sig, _ := json.Marshal(struct {
		Selected    string
		IOSSelected string
		Batteries   []batterywidget.Battery
	}{cur.ID, iosSelected, items})
	a.widgetMu.Lock()
	if string(sig) == a.widgetSig {
		a.widgetMu.Unlock()
		return
	}
	a.widgetSig = string(sig)
	a.widgetMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = batterywidget.Update(ctx, payload)
	}()
}
