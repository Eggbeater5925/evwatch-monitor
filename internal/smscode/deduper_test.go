package smscode

import "testing"

func TestDeduperBlocksDuplicateText(t *testing.T) {
	d := NewDeduper(0)
	if !d.Accept("验证码 123456") || d.Accept("验证码 123456") || d.Accept("  验证码 123456 ") {
		t.Fatal("deduper failed on duplicate/whitespace variant")
	}
	if !d.Accept("验证码 654321") {
		t.Fatal("distinct message should pass")
	}
}
