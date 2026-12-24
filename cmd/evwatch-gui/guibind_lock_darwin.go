//go:build darwin

package main

import (
	"path/filepath"

	"evwatch/internal/config"
	"evwatch/internal/proclock"
)

// acquireGUILock 保证同一配置目录下最多只有一个 GUI 图形界面实例（LaunchAgent 重复拉起时直接退出）。
func acquireGUILock() (func(), bool) {
	p := filepath.Join(filepath.Dir(config.DefaultPath()), "gui.lock")
	rel, ok, err := proclock.TryLock(p)
	if err != nil {
		// 锁文件暂不可写时宁可允许启动，不阻塞正常使用
		return func() {}, true
	}
	return rel, ok
}
