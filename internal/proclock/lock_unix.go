//go:build darwin || linux

package proclock

import (
	"fmt"
	"time"
)

// Lock 阻塞（带超时）获取跨进程排他锁，用于保护需要串行读写的共享状态文件。
func Lock(path string, timeout time.Duration) (release func(), err error) {
	deadline := time.Now().Add(timeout)
	for {
		rel, ok, err := TryLock(path)
		if err != nil {
			return nil, err
		}
		if ok {
			return rel, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("等待文件锁超时: %s", path)
		}
		time.Sleep(15 * time.Millisecond)
	}
}
