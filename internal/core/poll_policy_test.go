package core

import (
	"testing"

	"evwatch/internal/config"
)

func TestPollPolicyMatchesLegacyAdaptiveRules(t *testing.T) {
	p := PollPolicyFromConfig(config.WatchConfig{IntervalSec: 90})
	if sec, mode := p.BatteryInterval(0, 0); sec != 90 || mode != "idle" {
		t.Fatalf("idle got %d %s, want 90 idle", sec, mode)
	}
	// 微小噪声电流 <=0.05A 仍为静默
	if sec, mode := p.BatteryInterval(0, -0.03); sec != 90 || mode != "idle" {
		t.Fatalf("noise current should stay idle, got %d %s", sec, mode)
	}
	// chargeStatus=1 即使电流暂时 0 也进入活跃，活跃默认 90/3=30
	if sec, mode := p.BatteryInterval(1, 0); sec != 30 || mode != "active" {
		t.Fatalf("chargeStat=1 got %d %s, want 30 active", sec, mode)
	}
	// 放电 |current| > 0.05 也算活跃
	if sec, _ := p.BatteryInterval(0, -2.5); sec != 30 {
		t.Fatalf("discharge current got %d, want 30", sec)
	}
	// 小间隔配置活跃下限仍是 30s
	p60 := PollPolicyFromConfig(config.WatchConfig{IntervalSec: 60})
	if p60.ActiveSec != 30 {
		t.Fatalf("active floor should be 30, got %d", p60.ActiveSec)
	}
	// 连续失败 >=3 进入 15 分钟退避
	if sec, mode := p60.NextDelay(1, 5, 3); sec != 900 || mode != "backoff" {
		t.Fatalf("backoff got %d %s, want 900 backoff", sec, mode)
	}
	// 桩侧间隔：空闲 120s，活跃 60s
	if p60.PileInterval(false) != 120 || p60.PileInterval(true) != 60 {
		t.Fatal("pile idle/active interval mismatch")
	}
}

func TestBackoffGateRetriesAfterSleep(t *testing.T) {
	var g BackoffGate
	// 普通档位：始终允许请求。
	if !g.Allow("idle") || !g.Allow("active") {
		t.Fatal("non-backoff mode must allow refresh")
	}
	// 刚进入退避的那一轮：先睡满 900 秒，不发请求。
	if g.Allow("backoff") {
		t.Fatal("first backoff tick must not refresh (must sleep first)")
	}
	// 睡醒之后的每一轮：必须放行一次探测请求，否则 xFailCount 永远清不掉。
	if !g.Allow("backoff") {
		t.Fatal("backoff tick after the sleep must probe")
	}
	if !g.Allow("backoff") {
		t.Fatal("continued backoff must keep probing every period")
	}
	// 成功后恢复正常档位，并重新武装下一次退避。
	if !g.Allow("idle") {
		t.Fatal("idle after recovery must allow")
	}
	if g.Allow("backoff") {
		t.Fatal("new backoff must sleep first again")
	}
}
