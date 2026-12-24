package core

import (
	"path/filepath"
	"testing"
	"time"
)

func TestAlertEngine(t *testing.T) {
	e := NewAlertEngine(filepath.Join(t.TempDir(), "a.json"), []int{80, 90, 100}, 20)
	now := time.Unix(1700000000, 0)
	e.Now = func() time.Time { return now }
	// first observation, not charging: seeds state without messages
	if got := e.Evaluate("B1", 50, false); len(got) != 0 {
		t.Fatalf("seed: %v", got)
	}
	if got := e.Evaluate("B1", 50, true); len(got) == 0 {
		t.Fatal("start should fire")
	}
	if got := e.Evaluate("B1", 85, true); len(got) != 1 {
		t.Fatalf("milestone %v", got)
	}
	if got := e.Evaluate("B1", 85, true); len(got) != 0 {
		t.Fatalf("dup milestone %v", got)
	}
	if got := e.Evaluate("B1", 50, false); len(got) == 0 {
		t.Fatal("end should fire")
	}
	if got := e.Evaluate("B1", 15, false); len(got) == 0 {
		t.Fatal("low should fire")
	}
}
