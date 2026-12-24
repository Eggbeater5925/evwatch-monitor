//go:build windows

package proclock

// TryLock Windows 下由 Task Scheduler MultipleInstancesPolicy=IgnoreNew 防重，保持无操作实现保证编译。
func TryLock(path string) (release func(), ok bool, err error) {
	return func() {}, true, nil
}
