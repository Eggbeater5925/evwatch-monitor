package core

import (
	"fmt"
	"math"

	"evwatch/internal/config"
)

// HourGuardConfig 控制「整点计费守卫」可选模式：
// 针对按小时整档跳价的充电桩，在高电量且临近下一个整点（剩余 ≤ PreMin 分钟）时提前断开，
// 避免为了最后少量电量跨入下一计费小时多花一整小时服务费。默认关闭。
type HourGuardConfig struct {
	Enabled bool
	MinSOC  int // BMS 数据源最低触发 SOC（%），默认 90
	PreMin  int // 距整点剩余 ≤ PreMin 分钟时提前断开，默认 3
}

func HourGuardFromConfig(c *config.Config) HourGuardConfig {
	cfg := HourGuardConfig{
		Enabled: false,
		MinSOC:  90,
		PreMin:  3,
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
	return cfg
}

// EvaluateHourGuard 判断当前充电时长是否应该在下一个整点前提前断开。
//   - hasSOC=true 时要求 soc >= cfg.MinSOC（适用于小哈 / 闪充智行等 BMS 数据源）。
//   - hasSOC=false 时由调用方负责前置条件（如台铃已处于「已到顶 / 已充满」阶段）。
//   - 只有临近整点（left <= PreMin）时才断开；已跨过整点则不再因整点打断，继续把本小时用完。
func EvaluateHourGuard(cfg HourGuardConfig, elapsedSec, _ float64, soc float64, hasSOC bool) (bool, string) {
	if !cfg.Enabled || elapsedSec < 60 {
		return false, ""
	}
	if hasSOC && cfg.MinSOC > 0 && soc < float64(cfg.MinSOC) {
		return false, ""
	}
	if cfg.PreMin <= 0 {
		return false, ""
	}

	k := math.Floor(elapsedSec / 3600.0)
	over := elapsedSec - k*3600.0
	left := 3600.0 - over
	bill := int(k) + 1

	if left <= float64(cfg.PreMin)*60 {
		return true, fmt.Sprintf("整点守卫：已充 %.0f 分钟，距 %d 小时整点只剩 %.1f 分钟，提前结束按 %d 小时结算", elapsedSec/60, bill, left/60, bill)
	}
	return false, ""
}
