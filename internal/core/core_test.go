package core

import (
	"context"
	"testing"

	"evwatch/internal/config"
)

func TestXiaohaCredentialsFromConfig(t *testing.T) {
	c := config.Default()
	c.Sources["xiaoha"] = map[string]any{"token": "tok", "ticket": "tic"}
	a := New(c)
	if !a.XiaohaConfigured() {
		t.Fatal("want configured")
	}
	cr := a.XiaohaCredentials()
	if cr.Token != "tok" || cr.Ticket != "tic" || cr.Env != "pro" {
		t.Fatalf("%+v", cr)
	}
}

func TestXiaohaBatteryNoFromConfig(t *testing.T) {
	c := config.Default()
	c.Sources["xiaoha"] = map[string]any{"token": "tok", "ticket": "tic", "battery_no": "8900000000"}
	a := New(c)
	no, err := a.XiaohaBatteryNo(nil)
	if err != nil || no != "8900000000" {
		t.Fatalf("%q %v", no, err)
	}
}

func TestSczxConfiguredAndBatteryNoPrecedence(t *testing.T) {
	c := config.Default()
	c.Sources["sczx"] = map[string]any{"token": "tok", "battery_sn": "SRC-SN"}
	c.Batteries = []config.Battery{{ID: "b-1", Name: "闪充智行", Source: "sczx", BatteryNo: "BATTERY-SN"}}
	a := New(c)
	if !a.SczxConfigured() {
		t.Fatal("want configured")
	}
	if got, err := a.SczxBatteryNo(context.Background()); err != nil || got != "SRC-SN" {
		t.Fatalf("sources.sczx.battery_sn should win: %q %v", got, err)
	}
	delete(c.Sources["sczx"], "battery_sn")
	if got, err := a.SczxBatteryNo(context.Background()); err != nil || got != "BATTERY-SN" {
		t.Fatalf("Battery.BatteryNo fallback: %q %v", got, err)
	}
}

func TestSczxNotConfigured(t *testing.T) {
	a := New(config.Default())
	if a.SczxConfigured() {
		t.Fatal("empty token must not count as configured")
	}
}
