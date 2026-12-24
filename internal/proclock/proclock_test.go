package proclock

import (
	"path/filepath"
	"testing"
)

func TestTryLockExclusive(t *testing.T) {
	p := filepath.Join(t.TempDir(), "d.lock")
	r1, ok1, err := TryLock(p)
	if err != nil || !ok1 {
		t.Fatalf("first lock failed: ok=%v err=%v", ok1, err)
	}
	defer r1()
	// 同一进程第二次非阻塞加锁同一 flock 文件描述符会失败（新 fd 独立描述符表项）
	_, ok2, _ := TryLock(p)
	if ok2 {
		t.Fatal("second concurrent lock should be rejected")
	}
	r1()
	_, ok3, _ := TryLock(p)
	if !ok3 {
		t.Fatal("lock not released")
	}
}
