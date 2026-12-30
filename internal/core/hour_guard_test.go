package core

import (
	"strings"
	"testing"

	"evwatch/internal/config"
)

func TestEvaluateHourGuard(t *testing.T) {
	cfg := HourGuardConfig{Enabled: true, MinSOC: 90, PreMin: 3, GraceMin: 2}

	// SOC 未到门槛不触发
	if stop, _ := EvaluateHourGuard(cfg, 58*60, 60, 80, true); stop {
		t.Fatal("should not stop when SOC below MinSOC")
	}

	// 58 分钟（距 1 小时整点剩 2 分钟 <= 3 分钟），触发提前停
	if stop, reason := EvaluateHourGuard(cfg, 58*60, 60, 92, true); !stop || !strings.Contains(reason, "提前结束按 1 小时结算") {
		t.Fatalf("expected pre-hour stop, got stop=%v reason=%q", stop, reason)
	}

	// 60分30秒（过整点 0.5 分钟 <= 宽限 2 分钟 - 轮询 1 分钟），再等一轮
	if stop, _ := EvaluateHourGuard(cfg, 60*60+30, 60, 93, true); stop {
		t.Fatal("should wait inside grace window until final poll")
	}

	// 61分30秒（过整点 1.5 分钟，已到宽限最后一轮），触发停
	if stop, reason := EvaluateHourGuard(cfg, 61*60+30, 60, 93, true); !stop || !strings.Contains(reason, "宽限内") {
		t.Fatalf("expected grace-end stop, got stop=%v reason=%q", stop, reason)
	}

	// 65 分钟（已超出宽限，跨档已成事实），继续吃满本小时
	if stop, _ := EvaluateHourGuard(cfg, 65*60, 60, 95, true); stop {
		t.Fatal("should not stop after grace window has already passed")
	}

	// 关闭开关不触发
	cfgOff := cfg
	cfgOff.Enabled = false
	if stop, _ := EvaluateHourGuard(cfgOff, 58*60, 60, 99, true); stop {
		t.Fatal("disabled hour guard must never stop")
	}

	// 默认配置为关闭
	if def := HourGuardFromConfig(config.Default()); def.Enabled || def.MinSOC != 90 || def.PreMin != 3 || def.GraceMin != 2 {
		t.Fatalf("unexpected defaults: %+v", def)
	}
}
