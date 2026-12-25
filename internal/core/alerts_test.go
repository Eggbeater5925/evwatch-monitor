package core

import (
	"path/filepath"
	"strings"

	"evwatch/internal/config"
	"testing"
	"time"
)

func TestAlertEngine(t *testing.T) {
	e := NewAlertEngine(filepath.Join(t.TempDir(), "a.json"), []int{80, 90, 100}, 20)
	now := time.Unix(1700000000, 0)
	e.Now = func() time.Time { return now }
	// first observation, not charging: seeds state without messages
	if got := e.Evaluate("B1", 50, false); len(got) != 0 {
		t.Fatalf("seed: %v", got)
	}
	if got := e.Evaluate("B1", 50, true); len(got) == 0 {
		t.Fatal("start should fire")
	}
	if got := e.Evaluate("B1", 85, true); len(got) != 1 {
		t.Fatalf("milestone %v", got)
	}
	if got := e.Evaluate("B1", 85, true); len(got) != 0 {
		t.Fatalf("dup milestone %v", got)
	}
	if got := e.Evaluate("B1", 50, false); len(got) == 0 {
		t.Fatal("end should fire")
	}
	if got := e.Evaluate("B1", 15, false); len(got) == 0 {
		t.Fatal("low should fire")
	}
}

func TestAlertRichMessagesRulesAndSharedDedup(t *testing.T) {
	dir := t.TempDir()
	shared := filepath.Join(dir, "alerts_state.json")
	now := time.Unix(1700003600, 0) // 固定时间方便校验 HH:MM
	mk := func(path string) *AlertEngine {
		e := NewAlertEngine(path, []int{80, 90, 100}, 20)
		e.Now = func() time.Time { return now }
		return e
	}
	gui := mk(filepath.Join(dir, "gui-local.json"))
	daemon := mk(shared) // 模拟后台 daemon 持有旧内存状态

	// 首次观测充电中：基线，不误推
	base := AlertSample{Name: "小哈锂电 6445", Volt: 65.86, SOC: 40, Current: 10, Charging: false, Remain: "27Ah", Endurance: "58km", CapacityAh: 45, TS: now}
	if got := gui.EvaluateWith(base, ResolveAlertRules(&config.Config{}), shared); len(got) != 0 {
		t.Fatalf("seed pushed: %v", got)
	}

	// 进入充电：开始充电消息含 ETA / 电压 / 功率
	starting := base
	starting.Charging = true
	starting.ChargeStat = 1
	starting.Current = 8
	msgs := gui.EvaluateWith(starting, ResolveAlertRules(&config.Config{}), shared)
	if len(msgs) != 1 {
		t.Fatalf("start msgs=%v", msgs)
	}
	for _, want := range []string{"【电池开始充电】小哈锂电 6445", "65.86 V", "8.00 A", "预计：还需约", "充满"} {
		if !strings.Contains(msgs[0], want) {
			t.Errorf("start message missing %q:\n%s", want, msgs[0])
		}
	}

	// daemon 随后也收到同一份充电中观测（daemon 内存里还以为是未充电），共享状态下不得重复推送
	if got := daemon.EvaluateWith(starting, ResolveAlertRules(&config.Config{}), shared); len(got) != 0 {
		t.Fatalf("daemon duplicated start push: %v", got)
	}

	// 里程碑 100：标题为【电池已充满】
	s100 := starting
	s100.SOC = 100
	now = now.Add(50 * time.Minute)
	s100.TS = now
	msgs = gui.EvaluateWith(s100, ResolveAlertRules(&config.Config{}), shared)
	if len(msgs) != 1 || !strings.Contains(msgs[0], "【电池已充满】") || !strings.Contains(msgs[0], "用时") && !strings.Contains(msgs[0], "本次已充约 50 分钟") {
		t.Fatalf("milestone 100 msg wrong: %v", msgs)
	}

	// 充电结束：展示起始% → 当前%、本次用时与未满提醒开关
	sEnd := starting
	sEnd.Charging = false
	sEnd.ChargeStat = 0
	sEnd.SOC = 96
	now = now.Add(10 * time.Minute)
	sEnd.TS = now
	msgs = gui.EvaluateWith(sEnd, ResolveAlertRules(&config.Config{}), shared)
	if len(msgs) != 1 {
		t.Fatalf("end msgs: %v", msgs)
	}
	for _, want := range []string{"【电池充电结束】", "40% → 96%", "用时约", "电量未满即停止"} {
		if !strings.Contains(msgs[0], want) {
			t.Errorf("end message missing %q:\n%s", want, msgs[0])
		}
	}

	// 规则关闭「开始充电」后，下一次充电开始不再推送（但状态仍记录）
	cfg := &config.Config{}
	cfg.Notify.Rules.Start = config.BoolPtr(false)
	_ = daemon.EvaluateWith(base, ResolveAlertRules(cfg), shared) // 已不充电，无消息
	sStart2 := starting
	sStart2.SOC = 42
	now = now.Add(5 * time.Minute)
	sStart2.TS = now
	if got := daemon.EvaluateWith(sStart2, ResolveAlertRules(cfg), shared); len(got) != 0 {
		t.Fatalf("Start=false rule ignored: %v", got)
	}
}
