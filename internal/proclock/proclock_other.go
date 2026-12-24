//go:build !darwin && !linux && !windows

package proclock

func TryLock(path string) (release func(), ok bool, err error) {
	return func() {}, true, nil
}
