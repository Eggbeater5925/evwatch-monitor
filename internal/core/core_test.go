package core

import (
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
