package autostart

import "testing"

func TestRender(t *testing.T) {
	d, err := Render("darwin", "/usr/local/bin/evwatch")
	if err != nil || d == "" {
		t.Fatal(err)
	}
	if !contains(d, "com.evwatch.agent") || !contains(d, "daemon") {
		t.Fatal(d)
	}
	l, _ := Render("linux", "/usr/bin/evwatch")
	if !contains(l, "ExecStart=/usr/bin/evwatch daemon") {
		t.Fatal(l)
	}
	if _, err := Render("android", "x"); err == nil {
		t.Fatal("android should error")
	}
}
func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
