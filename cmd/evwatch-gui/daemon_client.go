package main

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"time"

	"evwatch/internal/daemonrpc"
)

func (a *app) discoverDaemon() *daemonrpc.Client {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return nil
	}
	dir := filepath.Dir(effectiveConfigPath())
	return daemonrpc.Discover(dir)
}

// syncFromDaemon 从本机运行中的 evwatch daemon 同步最新状态与日志；
// 返回 false 表示 daemon 未运行或不可达，调用方应自动回退到本地轮询。
func (a *app) syncFromDaemon(cl *daemonrpc.Client) bool {
	if cl == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	st, err := cl.Status(ctx)
	cancel()
	if err != nil || !st.OK {
		return false
	}
	// 旧版 daemon 不会轮询闪充智行，也不写 sczx 的 gui_snapshot：选中 sczx
	// 电池时让 GUI 回退到本地轮询，避免守着不会更新的旧快照。
	snapshotKey := "gui_snapshot"
	if a.dashBattID != nil {
		if b, ok := a.selectedDashBattery(); ok {
			switch b.Source {
			case "sczx":
				if !st.SupportsScxz {
					return false
				}
				snapshotKey = "gui_snapshot_sczx"
			case "xiaoha":
				snapshotKey = "gui_snapshot_xiaoha"
			}
		}
	}

	// 将 daemon 增量日志合并进 GUI「日志」页（按 daemon Seq 去重）
	a.daemonMu.Lock()
	lastSeq := a.daemonLastLogSeq
	var fresh []daemonrpc.LogEntry
	for _, entry := range st.Logs {
		if entry.Seq > lastSeq {
			fresh = append(fresh, entry)
			lastSeq = entry.Seq
		}
	}
	a.daemonLastLogSeq = lastSeq
	a.daemonMu.Unlock()

	for _, entry := range fresh {
		a.appendLogItem(LogItem{
			Time:     entry.Time,
			Tag:      entry.Tag,
			Msg:      entry.Msg,
			Channels: entry.Channels,
			PushOK:   entry.PushOK,
		})
	}

	sn, ok := loadDaemonSnapshot(snapshotKey)
	if !ok {
		// 旧 daemon 只有 gui_snapshot（它是另一个电池来源的快照）：让 GUI 本地轮询。
		return false
	}
	if w := a.win; w != nil {
		root := a.root.Peek()
		w.Update(func() {
			a.snap.Set(sn)
			if sn.XVolt > 0 {
				a.xNote.Set(fmt.Sprintf("后台服务同步: %.2f V", sn.XVolt))
			}
			a.hist.Set(loadHistoryForBattery(root, 24*time.Hour, 500, sn.XBatteryNo))
			a.refreshTgStrategyState()
			a.pushAndroidBatteryWidget()
			a.pollNote.Set(fmt.Sprintf("已接管为前端视图 · 由后台服务 (PID %d) 统一轮询与停桩", st.PID))
		})
	}
	return true
}

// loadDaemonSnapshot reads the per-source key written by the new daemon. For
// a daemon that only writes the legacy gui_snapshot key, reuse it only when its
// source matches the selected battery; otherwise return false to fall back to
// local polling instead of showing the other battery's readings.
func loadDaemonSnapshot(key string) (snapshot, bool) {
	if sn, ok := loadSnapshotFromKey(key); ok {
		return sn, true
	}
	if key == "gui_snapshot" {
		return snapshot{}, false
	}
	sn, ok := loadSnapshotFromDB()
	if !ok {
		return snapshot{}, false
	}
	switch key {
	case "gui_snapshot_sczx":
		return sn, sn.XSource == "sczx"
	case "gui_snapshot_xiaoha":
		return sn, sn.XSource != "sczx"
	}
	return snapshot{}, false
}
