//go:build windows

package proclock

import "time"

// Lock Windows 下保持与 TryLock 一致的行为（GUI/daemon 由计划任务 IgnoreNew 防重）。
func Lock(path string, timeout time.Duration) (release func(), err error) {
	_ = timeout
	rel, _, err := TryLock(path)
	return rel, err
}
