package core

import (
	"fmt"
	"math"

	"evwatch/internal/config"
)

// HourGuardConfig 控制「整点计费守卫」可选模式（移植自旧 Python 版 hour_guard）：
// 针对按小时整档跳价的充电桩，在电量已较高时把当前小时（含宽限窗口）吃满后断开，
// 避免为了最后少量电量多花一整小时服务费。默认关闭。
type HourGuardConfig struct {
	Enabled  bool
	MinSOC   int // BMS 数据源最低触发 SOC（%），默认 90
	PreMin   int // 距整点剩余 ≤ PreMin 分钟时提前断开，默认 3
	GraceMin int // 过整点后的宽限分钟数（用满最后一轮再断），默认 2
}

func HourGuardFromConfig(c *config.Config) HourGuardConfig {
	cfg := HourGuardConfig{
		Enabled:  false,
		MinSOC:   90,
		PreMin:   3,
		GraceMin: 2,
	}
	if c == nil {
		return cfg
	}
	cfg.Enabled = c.Watch.HourGuardEnabled
	if c.Watch.HourGuardMinSOC > 0 {
		cfg.MinSOC = c.Watch.HourGuardMinSOC
	}
	if c.Watch.HourGuardPreMin > 0 {
		cfg.PreMin = c.Watch.HourGuardPreMin
	}
	if c.Watch.HourGuardGraceMin >= 0 && (c.Watch.HourGuardGraceMin > 0 || c.Watch.HourGuardEnabled) {
		cfg.GraceMin = c.Watch.HourGuardGraceMin
	}
	return cfg
}

// EvaluateHourGuard 判断当前充电时长是否应该在当前计费小时末尾断开。
//   - hasSOC=true 时要求 soc >= cfg.MinSOC（适用于小哈 / 闪充智行等 BMS 数据源）。
//   - hasSOC=false 时由调用方负责前置条件（如台铃已处于「已到顶 / 已充满」阶段）。
//   - pollSec 为活跃轮询间隔（秒），用于在过整点宽限期内把宽限用满到最后一轮。
func EvaluateHourGuard(cfg HourGuardConfig, elapsedSec, pollSec, soc float64, hasSOC bool) (bool, string) {
	if !cfg.Enabled || elapsedSec < 60 {
		return false, ""
	}
	if hasSOC && cfg.MinSOC > 0 && soc < float64(cfg.MinSOC) {
		return false, ""
	}
	if pollSec <= 0 {
		pollSec = 60
	}

	k := math.Floor(elapsedSec / 3600.0)
	over := elapsedSec - k*3600.0
	left := 3600.0 - over
	bill := int(k) + 1

	// 1) 临近整点：剩余时间 <= PreMin 分钟，直接断，防止跨入下一小时档。
	if cfg.PreMin > 0 && left <= float64(cfg.PreMin)*60 {
		return true, fmt.Sprintf("整点守卫：已充 %.0f 分钟，距 %d 小时整点只剩 %.1f 分钟，提前结束按 %d 小时结算", elapsedSec/60, bill, left/60, bill)
	}

	// 2) 刚过整点但在宽限期内：先等到最后一轮再断，把宽限吃满。
	graceSec := float64(cfg.GraceMin) * 60
	if graceSec > 0 && over <= graceSec {
		if over <= graceSec-pollSec {
			return false, ""
		}
		return true, fmt.Sprintf("整点守卫：已充 %.0f 分钟（过 %d 小时整点 %.1f 分钟，仍在 %d 分钟宽限内），现在结束按 %d 小时结算", elapsedSec/60, bill-1, over/60, cfg.GraceMin, bill-1)
	}

	// 3) 已超过宽限，跨档已成事实，继续吃满这一小时。
	return false, ""
}
