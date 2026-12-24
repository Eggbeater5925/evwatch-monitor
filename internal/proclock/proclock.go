//go:build darwin || linux

// Package proclock 提供跨进程单实例文件锁（flock），防止 GUI 或 daemon 重复运行。
package proclock

import (
	"os"
	"syscall"
)

// TryLock 尝试对 path 加排他非阻塞锁；已被其它进程持有时返回 ok=false（不报错）。
func TryLock(path string) (release func(), ok bool, err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if err == syscall.EWOULDBLOCK || err == syscall.EAGAIN {
			return func() {}, false, nil
		}
		return nil, false, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, true, nil
}
