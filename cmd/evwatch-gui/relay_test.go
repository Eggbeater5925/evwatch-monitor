package main

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/core"
	"evwatch/internal/smscode"
)

func TestChargeTransitionAlert(t *testing.T) {
	if chargeTransitionAlert(0, 1, 50, 12.3, false) != "" {
		t.Fatal("no data before must not fire alert on first load")
	}
	if msg := chargeTransitionAlert(0, 1, 50, 12.3, true); !strings.Contains(msg, "开始充电") {
		t.Fatalf("want start charging alert, got %q", msg)
	}
	if msg := chargeTransitionAlert(1, 0, 98, 0, true); !strings.Contains(msg, "停止") {
		t.Fatalf("want stop charging alert, got %q", msg)
	}
	if chargeTransitionAlert(1, 1, 60, 10, true) != "" {
		t.Fatal("unchanged state must not fire alert")
	}
}

func TestAutoRelogin303RespectsCooldownAndConfig(t *testing.T) {
	c := sampleSourcesConfig()
	c.CodeRelay.AutoRelogin = true
	seedTempSourcesConfig(t, c)

	// 清掉全局防抖记录
	towerAutoReloginGate.Lock()
	towerAutoReloginGate.lastTry = map[string]time.Time{}
	towerAutoReloginGate.running = map[string]bool{}
	towerAutoReloginGate.Unlock()

	var calls atomic.Int32
	oldFn := reloginTowerFn
	reloginTowerFn = func(ctx context.Context, cfg *config.Config, src smscode.CodeSource, opts coreReloginOptsAlias) (*config.Account, error) {
		calls.Add(1)
		return cfg.PrimaryAccount("tower"), nil
	}
	defer func() { reloginTowerFn = oldFn }()

	a := newApp()
	res := []accountChargeResult{{AccID: "acc-tower-1", Text: "303", AuthExpired: true}}
	a.maybeAutoReloginExpired(loadSourcesConfig(), res, nil)
	time.Sleep(100 * time.Millisecond)
	// 再连续触发 2 次同账号 303（仍在 5 分钟冷却内）→ 不应再调登录函数
	a.maybeAutoReloginExpired(loadSourcesConfig(), res, nil)
	a.maybeAutoReloginExpired(loadSourcesConfig(), res, nil)
	time.Sleep(100 * time.Millisecond)
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected 1 relogin call (cooldown blocks duplicates), got %d", got)
	}
}

type coreReloginOptsAlias = core.ReloginOpts

func TestRegenerateNtfyTopic(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	c := loadSourcesConfig()
	if c.CodeRelay.NtfyTopic == "" {
		c.CodeRelay.NtfyTopic = "evwatch-oldtopic1234567890abcdef"
		_ = c.Save(effectiveConfigPath())
	}
	old := loadSourcesConfig().CodeRelay.NtfyTopic
	a.regenerateNtfyTopic()
	now := loadSourcesConfig().CodeRelay.NtfyTopic
	if now == old || len(now) != len("evwatch-")+24 {
		t.Fatalf("topic not regenerated: old=%q now=%q", old, now)
	}
	if !strings.HasPrefix(now, "evwatch-") {
		t.Fatalf("topic has wrong prefix: %q", now)
	}
	if !strings.Contains(a.relayNote.Peek(), "已重新生成") {
		t.Fatalf("note missing: %q", a.relayNote.Peek())
	}
}
