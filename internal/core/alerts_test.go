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
	if got := gui.EvaluateWith(base, ResolveAlertRules(noDebounceCfg()), shared); len(got) != 0 {
		t.Fatalf("seed pushed: %v", got)
	}

	// 进入充电：开始充电消息含 ETA / 电压 / 功率
	starting := base
	starting.Charging = true
	starting.ChargeStat = 1
	starting.Current = 8
	msgs := gui.EvaluateWith(starting, ResolveAlertRules(noDebounceCfg()), shared)
	if len(msgs) != 1 {
		t.Fatalf("start msgs=%v", msgs)
	}
	for _, want := range []string{"【电池开始充电】小哈锂电 6445", "65.86 V", "8.00 A", "预计：还需约", "充满"} {
		if !strings.Contains(msgs[0], want) {
			t.Errorf("start message missing %q:\n%s", want, msgs[0])
		}
	}

	// daemon 随后也收到同一份充电中观测（daemon 内存里还以为是未充电），共享状态下不得重复推送
	if got := daemon.EvaluateWith(starting, ResolveAlertRules(noDebounceCfg()), shared); len(got) != 0 {
		t.Fatalf("daemon duplicated start push: %v", got)
	}

	// 里程碑 100：标题为【电池已充满】
	s100 := starting
	s100.SOC = 100
	now = now.Add(50 * time.Minute)
	s100.TS = now
	msgs = gui.EvaluateWith(s100, ResolveAlertRules(noDebounceCfg()), shared)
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
	msgs = gui.EvaluateWith(sEnd, ResolveAlertRules(noDebounceCfg()), shared)
	if len(msgs) != 1 {
		t.Fatalf("end msgs: %v", msgs)
	}
	for _, want := range []string{"【电池充电结束】", "40% → 96%", "用时约", "电量未满即停止"} {
		if !strings.Contains(msgs[0], want) {
			t.Errorf("end message missing %q:\n%s", want, msgs[0])
		}
	}

	// 规则关闭「开始充电」后，下一次充电开始不再推送（但状态仍记录）
	cfg := noDebounceCfg()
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

func noDebounceCfg() *config.Config {
	c := &config.Config{}
	c.Watch.FlipConfirm = 1 // 关闭防抖（旧行为），专测规则文案与共享去重
	return c
}

// 充电状态防抖（移植自 Gitea 贡献提交 a735db6）：单次 chargeStatus 抖动不得造成「开始/结束」刷屏。
func TestAlertChargingDebounce(t *testing.T) {
	dir := t.TempDir()
	shared := filepath.Join(dir, "alerts_state.json")
	now := time.Unix(1700003600, 0)
	e := NewAlertEngine(shared, []int{80, 90, 100}, 20)
	e.Now = func() time.Time { return now }
	cfg := &config.Config{} // 默认 FlipConfirm=2 / FlipHold=180

	mk := func(soc float64, charging bool) AlertSample {
		return AlertSample{Name: "小哈锂电 6445", Volt: 65.86, SOC: soc, Current: 8, Charging: charging, ChargeStat: map[bool]int{true: 1, false: 0}[charging], TS: now}
	}
	// 基线：不充电
	if got := e.EvaluateWith(mk(40, false), ResolveAlertRules(cfg), shared); len(got) != 0 {
		t.Fatalf("seed: %v", got)
	}
	// 第一次见「在充」→ 进入待确认，不推
	if got := e.EvaluateWith(mk(40, true), ResolveAlertRules(cfg), shared); len(got) != 0 {
		t.Fatalf("1st charging sample should not push: %v", got)
	}
	if st := e.State; st.Charging || st.PendN != 1 {
		t.Fatalf("pending state wrong: %+v", st)
	}
	// 30 秒后第 2 次连续在充：次数够但还没 hold 满 180 秒 → 仍不推
	now = now.Add(30 * time.Second)
	if got := e.EvaluateWith(mk(41, true), ResolveAlertRules(cfg), shared); len(got) != 0 {
		t.Fatalf("hold not reached, should not push: %v", got)
	}
	// 再来一次「不在充」的抖动 → 待确认清零（不产生消息）
	now = now.Add(30 * time.Second)
	if got := e.EvaluateWith(mk(41, false), ResolveAlertRules(cfg), shared); len(got) != 0 {
		t.Fatalf("brief flip back should not push: %v", got)
	}
	// 持续在充到 hold 满：第 1 次(此时 t=60s) 待确认，... 到 180 秒+2次确认才认
	now = now.Add(30 * time.Second)
	if got := e.EvaluateWith(mk(41, true), ResolveAlertRules(cfg), shared); len(got) != 0 {
		t.Fatalf("resume pending should not push: %v", got)
	}
	now = now.Add(180 * time.Second) // 从首次待确认起，hold ≥180 且 PendN=2
	got := e.EvaluateWith(mk(42, true), ResolveAlertRules(cfg), shared)
	if len(got) != 1 || !strings.Contains(got[0], "【电池开始充电】") {
		t.Fatalf("expected start notice after debounce confirmed, got %v", got)
	}

	// 开充时已越过的里程碑直接标成已推：不会马上补一条「已充到 85%（本次充电约 0 分钟）」
	if st := e.State; len(st.Fired) != 0 {
		t.Fatalf("fired should be empty at 42%%: %v", st.Fired)
	}
	// 直接冲到 85：80 已经 pre-mark（若没 premark 会推）。这里按正常逻辑：在充电中 85 → 应推 85 档。
	now = now.Add(30 * time.Second)
	got = e.EvaluateWith(mk(85, true), ResolveAlertRules(cfg), shared)
	if len(got) != 1 || !strings.Contains(got[0], "【电池充电进度】") {
		t.Fatalf("milestone 85 should push: %v", got)
	}
	// 一次抖动「不在充」→ 待确认，不推结束；再持续 hold 才认结束
	now = now.Add(30 * time.Second)
	if got := e.EvaluateWith(mk(85, false), ResolveAlertRules(cfg), shared); len(got) != 0 {
		t.Fatalf("1st not-charging sample should not end-push: %v", got)
	}
	now = now.Add(200 * time.Second)
	got = e.EvaluateWith(mk(85, false), ResolveAlertRules(cfg), shared)
	if len(got) != 1 || !strings.Contains(got[0], "【电池充电结束】") {
		t.Fatalf("debounced end expected: %v", got)
	}
}
