package smscode

import (
	"strings"
	"sync"
	"time"
)

// Deduper 防止「实时广播 + 收件箱轮询」把同一条验证码短信重复 Push 进 Broker。
type Deduper struct {
	mu   sync.Mutex
	ttl  time.Duration
	seen map[string]time.Time
}

func NewDeduper(ttl time.Duration) *Deduper {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	return &Deduper{ttl: ttl, seen: map[string]time.Time{}}
}

// Accept 返回 true 表示这条内容在窗口期内第一次出现（应当处理），false 表示重复。
func (d *Deduper) Accept(text string) bool {
	key := strings.TrimSpace(text)
	if key == "" {
		return false
	}
	now := time.Now()
	d.mu.Lock()
	defer d.mu.Unlock()
	if last, ok := d.seen[key]; ok && now.Sub(last) < d.ttl {
		return false
	}
	d.seen[key] = now
	if len(d.seen) > 200 {
		for k, t := range d.seen {
			if now.Sub(t) >= d.ttl {
				delete(d.seen, k)
			}
		}
	}
	return true
}
