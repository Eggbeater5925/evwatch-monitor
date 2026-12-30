package core

import (
	"strings"
	"testing"

	"evwatch/internal/config"
)

func TestEvaluateHourGuard(t *testing.T) {
	cfg := HourGuardConfig{Enabled: true, MinSOC: 90, PreMin: 3}

	// SOC 未到门槛不触发
	if stop, _ := EvaluateHourGuard(cfg, 58*60, 60, 80, true); stop {
		t.Fatal("should not stop when SOC below MinSOC")
	}

	// 58 分钟（距 1 小时整点剩 2 分钟 <= 3 分钟），触发提前停
	if stop, reason := EvaluateHourGuard(cfg, 58*60, 60, 92, true); !stop || !strings.Contains(reason, "提前结束按 1 小时结算") {
		t.Fatalf("expected pre-hour stop, got stop=%v reason=%q", stop, reason)
	}

	// 60分30秒（已跨进第 2 小时），不应再因整点断开（避免白亏第 2 小时）
	if stop, _ := EvaluateHourGuard(cfg, 60*60+30, 60, 93, true); stop {
		t.Fatal("should not stop right after passing the hour mark")
	}

	// 118 分钟（距 2 小时整点剩 2 分钟），触发提前停按 2 小时结算
	if stop, reason := EvaluateHourGuard(cfg, 118*60, 60, 95, true); !stop || !strings.Contains(reason, "按 2 小时结算") {
		t.Fatalf("expected 2h pre-hour stop, got stop=%v reason=%q", stop, reason)
	}

	// 关闭开关不触发
	cfgOff := cfg
	cfgOff.Enabled = false
	if stop, _ := EvaluateHourGuard(cfgOff, 58*60, 60, 99, true); stop {
		t.Fatal("disabled hour guard must never stop")
	}

	// 默认配置为关闭
	if def := HourGuardFromConfig(config.Default()); def.Enabled || def.MinSOC != 90 || def.PreMin != 3 {
		t.Fatalf("unexpected defaults: %+v", def)
	}
}
