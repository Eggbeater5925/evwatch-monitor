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

	if w := a.win; w != nil {
		root := a.root.Peek()
		w.Update(func() {
			if sn, ok := loadSnapshotFromDB(); ok {
				a.snap.Set(sn)
				if sn.XVolt > 0 {
					a.xNote.Set(fmt.Sprintf("后台服务同步: %.2f V", sn.XVolt))
				}
			}
			a.hist.Set(loadHistory(root, 24*time.Hour, 500))
			a.refreshTgStrategyState()
			a.pollNote.Set(fmt.Sprintf("已接管为前端视图 · 由后台服务 (PID %d) 统一轮询与停桩", st.PID))
		})
	}
	return true
}
