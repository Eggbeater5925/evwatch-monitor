package core

import (
	"fmt"
	"math"

	"evwatch/internal/config"
)

// PollPolicy 自适应轮询策略（还原自旧版 evwatch/battery_watch.py 与 tower.py 的实测结论）：
//   - 小哈 BMS 静置时典型 22~23 分钟才主动上报一次云端数据，休眠时「刷新」接口也只回缓存，
//     因此静默时高频轮询纯属空转并易触发接口限流；
//   - 电池有输入输出电流或在充电时醒着、上报密，才值得加密轮询（判据 chargeStatus==1 或 |current|>0.05A）；
//   - 桩侧查询按 tower.py：有充电 60s / 空闲 120s；
//   - 连续刷新失败（含登录态失效）时退避 max(900s, 静默间隔)，避免刷接口。

type PollPolicy struct {
	IdleSec         int // 静默轮询间隔（默认取 config watch.interval_sec，60s）
	ActiveSec       int // 活跃轮询间隔（默认 max(30, idle/3)）
	PileActiveSec   int // 充电/有进行中桩单时的桩侧间隔（默认 60）
	PileIdleSec     int // 空闲时的桩侧间隔（默认 120）
	ErrorBackoffSec int // 连续失败退避（默认 900，不小于静默间隔）
}

func PollPolicyFromConfig(w config.WatchConfig) PollPolicy {
	idle := w.IntervalSec
	if idle <= 0 {
		idle = 90
	}
	active := w.IntervalActiveSec
	if active < 30 {
		// 与原 --interval-active 默认一致：max(30, interval/3)；若显式填了 <30 也钳到 30 下限
		if active > 0 {
			active = 30
		} else {
			active = idle / 3
			if active < 30 {
				active = 30
			}
		}
	}
	backoff := 900
	if idle > backoff {
		backoff = idle
	}
	return PollPolicy{
		IdleSec: idle, ActiveSec: active,
		PileActiveSec: 60, PileIdleSec: 120, ErrorBackoffSec: backoff,
	}
}

// IsBatteryActive 与原 battery_watch.py 一致：充电中或 |电流| > 0.05A（0.03A 噪声不算活跃）。
func (p PollPolicy) IsBatteryActive(chargeStat int, current float64) bool {
	return chargeStat == 1 || math.Abs(current) > 0.05
}

// BatteryInterval 返回当前电池轮询间隔秒数与档位名（active / idle）。
func (p PollPolicy) BatteryInterval(chargeStat int, current float64) (int, string) {
	if p.IsBatteryActive(chargeStat, current) {
		return p.ActiveSec, "active"
	}
	return p.IdleSec, "idle"
}

// NextDelay 计算下次循环 sleep 秒数与模式名；failStreak 为连续刷新失败次数（>=3 次进入 15 分钟退避）。
func (p PollPolicy) NextDelay(chargeStat int, current float64, failStreak int) (int, string) {
	if failStreak >= 3 {
		return p.ErrorBackoffSec, "backoff"
	}
	return p.BatteryInterval(chargeStat, current)
}

// BackoffGate 控制退避期间的「自动重试」节奏。
// NextDelay 在 failStreak>=3 时一直返回 backoff；如果调用方在 backoff 时直接跳过请求，
// xFailCount 就永远没有机会被成功清零，会永远停在退避里（每 900 秒空转一次）。
// 正确节奏：刚进入 backoff 的那一轮先睡满 ErrorBackoffSec；睡醒后的每一轮放行一次
// 探测请求，成功即恢复正常，仍失败则继续按 ErrorBackoffSec 退避。
type BackoffGate struct{ armed bool }

// Allow 返回本轮是否允许发出电池刷新请求（非 backoff 模式恒为 true）。
func (g *BackoffGate) Allow(mode string) bool {
	if mode != "backoff" {
		g.armed = false
		return true
	}
	if g.armed {
		return true
	}
	g.armed = true
	return false
}

// PileInterval 桩侧轮询间隔：电池活跃或有进行中桩单用 60s，否则空闲 120s。
func (p PollPolicy) PileInterval(pileActive bool) int {
	if pileActive {
		return p.PileActiveSec
	}
	return p.PileIdleSec
}

func (p PollPolicy) ModeText(mode string, sec int) string {
	switch mode {
	case "active":
		return fmt.Sprintf("当前：充电/有电流活跃中 · 每 %d 秒查一次电量", sec)
	case "backoff":
		return fmt.Sprintf("当前：连续拉电池接口失败，暂停自动拉取（每 %d 分钟自动重试；点「刷新」立即重试）", sec/60)
	default:
		return fmt.Sprintf("当前：平时未充电低频监听 · 每 %d 秒查一次（省请求）", sec)
	}
}
