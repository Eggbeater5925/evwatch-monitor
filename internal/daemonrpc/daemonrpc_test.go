package daemonrpc

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestServerDiscoverStatusRefreshAndAuth(t *testing.T) {
	dir := t.TempDir()
	var refreshed atomic.Int32
	srv, err := NewServer(dir, "2.0.22-test", func() {
		refreshed.Add(1)
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	srv.SetStatus(true, "active")
	srv.AddLog("提醒", "已自动结束桩侧订单 ORD-1", []string{"钉钉 ✓"}, true)

	cl := Discover(dir)
	if cl == nil {
		t.Fatal("expected Discover to find live daemon")
	}
	if cl.Info().Version != "2.0.22-test" {
		t.Fatalf("unexpected version: %+v", cl.Info())
	}

	// Unauthenticated request must be rejected.
	resp, err := http.Get("http://" + cl.Info().Addr + "/v1/status")
	if err != nil {
		t.Fatalf("raw http get: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("want 401 without token, got %d", resp.StatusCode)
	}

	st, err := cl.Status(context.Background())
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	if !st.OK || !st.Active || st.PollMode != "active" || !st.SupportsScxz || len(st.Logs) != 1 || st.Logs[0].Tag != "提醒" {
		t.Fatalf("unexpected status: %+v", st)
	}

	if _, err := cl.Refresh(context.Background()); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	if refreshed.Load() != 1 {
		t.Fatalf("expected onRefresh called once, got %d", refreshed.Load())
	}

	srv.Close()
	if _, err := os.Stat(filepath.Join(dir, infoFileName)); !os.IsNotExist(err) {
		t.Fatalf("expected daemon_rpc.json removed on Close, got err=%v", err)
	}
	if Discover(dir) != nil {
		t.Fatal("expected Discover nil after Close")
	}
}
