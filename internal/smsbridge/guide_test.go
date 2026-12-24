package smsbridge

import (
	"strings"
	"testing"
)

func TestBrandGuidesMatchExpectedROM(t *testing.T) {
	if g := OTPGuide("OPPO", "OPPO"); !strings.Contains(g, "验证码安全保护") || !strings.Contains(g, "通知读取") {
		t.Fatalf("OPPO guide wrong: %s", g)
	}
	if g := OTPGuide("Redmi", "Xiaomi"); !strings.Contains(g, "通知类短信") {
		t.Fatalf("Xiaomi guide should mention 通知类短信: %s", g)
	}
	if g := OTPGuide("OnePlus", "OnePlus"); g != OTPGuide("OPPO", "OPPO") {
		t.Fatal("OnePlus should share OPPO ColorOS guide")
	}
	if g := KeepAliveTip("OPPO", "OPPO"); !strings.Contains(g, "加锁") {
		t.Fatalf("OPPO keepalive should mention 加锁: %s", g)
	}
}
