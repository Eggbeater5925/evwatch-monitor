package main

import (
	"testing"

	"evwatch/internal/daemonrpc"
)

func TestSyncFromDaemonMergesLogsWithoutDuplicates(t *testing.T) {
	dir := t.TempDir()
	// 隔离宿主机配置目录，并在临时 SQLite 中预置 gui_snapshot，避免干净 CI 环境无快照导致返回 false
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	saveSnapshotDB(testSnapshot())

	srv, err := daemonrpc.NewServer(dir, "2.0.22-test", nil)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	srv.SetStatus(true, "active")
	srv.AddLog("提醒", "已自动结束桩侧订单 ORD-99", []string{"钉钉 ✓"}, true)

	cl := daemonrpc.Discover(dir)
	if cl == nil {
		t.Fatal("Discover returned nil")
	}

	a := &app{}
	if !a.syncFromDaemon(cl) {
		t.Fatal("syncFromDaemon should return true")
	}
	// 第二次同步同一批日志不应重复追加
	if !a.syncFromDaemon(cl) {
		t.Fatal("second syncFromDaemon should return true")
	}

	got := a.logSnapshot()
	if len(got) != 1 || got[0].Tag != "提醒" || got[0].Msg != "已自动结束桩侧订单 ORD-99" {
		t.Fatalf("unexpected logs: %+v", got)
	}

	// 新增一条后应只追加新增的那一条
	srv.AddLog("遥测状态", "小哈 68.80V", nil, false)
	if !a.syncFromDaemon(cl) {
		t.Fatal("third syncFromDaemon should return true")
	}
	got = a.logSnapshot()
	if len(got) != 2 || got[1].Tag != "遥测状态" {
		t.Fatalf("expected 2 logs, got %+v", got)
	}
}
