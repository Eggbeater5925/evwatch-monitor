//go:build !darwin && !linux && !windows

package proclock

import "time"

func Lock(path string, timeout time.Duration) (release func(), err error) {
	_ = timeout
	rel, _, err := TryLock(path)
	return rel, err
}
