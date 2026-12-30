package core

import (
	"fmt"
	"sync"

	"evwatch/internal/config"
)

// MarginalStopConfig 控制高电量阶段的「边际性价比停充」可选模式：
// 当 SOC >= MinSOC 后，若实测最近每充 1% 的耗时超过 MaxMinPerPct 分钟，
// 说明已经进入低效慢充/涓流阶段，继续充的时间与服务费性价比过低，可提前停单。
type MarginalStopConfig struct {
	Enabled      bool
	MinSOC       int     // 默认 90
	MaxMinPerPct float64 // 默认 3.0 分钟 / 1%
}

func MarginalStopFromConfig(c *config.Config) MarginalStopConfig {
	cfg := MarginalStopConfig{
		Enabled:      false,
		MinSOC:       90,
		MaxMinPerPct: 3.0,
	}
	if c == nil {
		return cfg
	}
	cfg.Enabled = c.Watch.MarginalStopEnabled
	if c.Watch.MarginalStopMinSOC > 0 {
		cfg.MinSOC = c.Watch.MarginalStopMinSOC
	}
	if c.Watch.MarginalMaxMinPerPct > 0 {
		cfg.MaxMinPerPct = c.Watch.MarginalMaxMinPerPct
	}
	return cfg
}

type marginalProgress struct {
	OrderID   string
	LastSOC   int
	LastSOCAt int64 // unix seconds
}

// MarginalStopTracker 按订单跟踪 SOC 上升速度，计算「再充 1% 需要几分钟」。
type MarginalStopTracker struct {
	mu     sync.Mutex
	orders map[string]*marginalProgress
}

func NewMarginalStopTracker() *MarginalStopTracker {
	return &MarginalStopTracker{orders: map[string]*marginalProgress{}}
}

// Reset 移除已结束的订单进度。
func (t *MarginalStopTracker) Reset(accountID string) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.orders, accountID)
}

// Feed 记录一次 SOC 采样并评估边际性价比；返回 stop=true 表示建议停单。
func (t *MarginalStopTracker) Feed(accountID, orderID string, soc int, nowUnix int64, cfg MarginalStopConfig) (stop bool, minPerPct float64, reason string) {
	if t == nil || !cfg.Enabled || soc <= 0 || nowUnix <= 0 || orderID == "" {
		return false, 0, ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()

	p := t.orders[accountID]
	if p == nil || p.OrderID != orderID {
		t.orders[accountID] = &marginalProgress{
			OrderID:   orderID,
			LastSOC:   soc,
			LastSOCAt: nowUnix,
		}
		return false, 0, ""
	}

	if soc > p.LastSOC {
		// 有新进展：刷新基准点
		p.LastSOC = soc
		p.LastSOCAt = nowUnix
		return false, 0, ""
	}

	// SOC 未到达门槛前不触发
	if soc < cfg.MinSOC {
		return false, 0, ""
	}

	// 已经在同一整数 SOC 停留了多久（分钟）
	stalledMin := float64(nowUnix-p.LastSOCAt) / 60.0
	if stalledMin <= cfg.MaxMinPerPct {
		return false, stalledMin, ""
	}
	return true, stalledMin, fmt.Sprintf("慢充超时自动停：SOC %d%% 已停留 %.1f 分钟仍未涨到 %d%%（超过阈值 %.1f 分钟/1%%）", soc, stalledMin, soc+1, cfg.MaxMinPerPct)
}
