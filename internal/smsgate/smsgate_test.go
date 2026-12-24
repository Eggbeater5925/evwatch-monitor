package smsgate

import (
	"testing"
	"time"
)

func TestGate(t *testing.T) {
	p := t.TempDir() + "/gate.json"
	now := time.Unix(1700000000, 0)
	if ok, _ := AllowAt(p, "13800138000", now); !ok {
		t.Fatal("first allow")
	}
	RecordAt(p, "13800138000", now)
	if ok, left := AllowAt(p, "13800138000", now.Add(60*time.Second)); ok || left <= 0 {
		t.Fatal("should block after record")
	}
	if ok, _ := AllowAt(p, "13800138000", now.Add(601*time.Second)); !ok {
		t.Fatal("after gap should allow")
	}
	BlockAt(p, "13800138000", 1800, "平台限流", now)
	if ok, _ := AllowAt(p, "13800138000", now.Add(100*time.Second)); ok {
		t.Fatal("blocked")
	}
}
