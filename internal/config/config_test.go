package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestImportLegacy(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "config"), 0o755)
	os.WriteFile(filepath.Join(root, "config", "session.json"), []byte(`{"token":"tok","ticket":"tic","mobile":"13800138000","dingtalk_webhook":"https://h","_说明":"x"}`), 0o644)
	os.WriteFile(filepath.Join(root, "config", "tailg.json"), []byte(`{"authorization":"auth","chemistry":"lfp"}`), 0o644)
	os.WriteFile(filepath.Join(root, "config", "tower_session.json"), []byte(`{"authorization":"bearer","device_id":"abc"}`), 0o644)
	c, err := ImportLegacy(root)
	if err != nil {
		t.Fatal(err)
	}
	if c.Str("xiaoha", "token") != "tok" || c.Str("tailg", "authorization") != "auth" || c.Str("tower", "device_id") != "abc" {
		t.Fatalf("%+v", c.Sources)
	}
	if c.Notify.DingTalkWebhook != "https://h" {
		t.Fatal("notify")
	}
	if _, has := c.Sources["xiaoha"]["_说明"]; has {
		t.Fatal("_说明 leaked")
	}
	if c.Watch.IntervalSec != 60 || len(c.Watch.Milestones) != 3 {
		t.Fatal("watch defaults")
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	c := Default()
	c.Sources["tailg"] = map[string]any{"authorization": "x"}
	if err := c.Save(p); err != nil {
		t.Fatal(err)
	}
	c2, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c2.Str("tailg", "authorization") != "x" {
		t.Fatal("roundtrip")
	}
}
