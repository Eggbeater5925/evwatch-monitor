package main

import "testing"

func TestParseBleName(t *testing.T) {
	for _, c := range []struct {
		in, id string
		pct    int
		ok     bool
	}{
		{"HBB8900000000SOC54", "HBB8900000000", 54, true},
		{"hbbsoc100", "hbb", 100, true},
		{"HBB123SOC0", "HBB123", 0, true},
		{"HBB123SOC101", "", 0, false},
		{"nonsense", "", 0, false},
	} {
		id, p, ok := parseBleName(c.in)
		if ok != c.ok || (c.ok && (id != c.id || p != c.pct)) {
			t.Fatalf("%q -> %q %d %v", c.in, id, p, ok)
		}
	}
}
