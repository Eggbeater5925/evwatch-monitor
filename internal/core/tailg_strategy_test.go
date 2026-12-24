package core

import (
	"testing"

	"evwatch/internal/config"
)

func TestStepTailgPersistenceMatchesContinuousReplay(t *testing.T) {
	dir := t.TempDir()
	c2 := config.Default()
	c2.Src("tailg")["chemistry"] = "lfp"
	sc2 := TgStrategyFromConfig(c2)
	trRef := NewChargeTracker(&PackProfile{PackID: "tailg", Chemistry: "lfp", Cells: 20}, sc2.Cfg)
	var lastReplay Reading
	for i := 0; i < 260; i++ {
		v := 56.0 + float64(i)*0.06
		if i > 150 {
			v = 73.0 - float64(i-150)*0.012
		}
		want := trRef.Update(float64(i*60), v)
		got, _, err := StepTailgWithVoltage(dir, sc2, float64(i*60), v)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("mismatch at i=%d:\n got %+v\nwant %+v", i, got, want)
		}
		lastReplay = got
	}
	r2, _, lastTS, ok := LastTailgStrategyState(dir, sc2)
	if !ok || lastTS != 259*60 || r2 != lastReplay {
		t.Fatalf("LastTailgStrategyState differs: %+v vs %+v", r2, lastReplay)
	}
}

func TestTgStrategyConfigDefaults(t *testing.T) {
	sc := TgStrategyFromConfig(nil)
	if sc.IntervalSec != 300 || !sc.NotifyFull || !sc.NotifyStart || sc.Cfg.DropTol != 0.8 {
		t.Fatalf("defaults wrong: %+v", sc)
	}
	c := config.Default()
	c.Src("tailg")["interval_sec"] = float64(30) // 过小间隔被钳到 60
	sc2 := TgStrategyFromConfig(c)
	if sc2.IntervalSec != 60 {
		t.Fatalf("min interval clamp wrong: %d", sc2.IntervalSec)
	}
}

func TestStepTailgDedupesCloseTimestamps(t *testing.T) {
	dir := t.TempDir()
	sc := TgStrategyFromConfig(nil)
	r1, prev1, err := StepTailgWithVoltage(dir, sc, 1000, 65.0)
	if err != nil || prev1 != "" {
		t.Fatalf("first step unexpected: %+v %q %v", r1, prev1, err)
	}
	// 5 秒后另一客户端喂一个不同值：应被 60s 最小间隔拦截，读数仍是第一次的 65.0，且 prevState==State（不触发迁移推送）
	r2, prev2, err := StepTailgWithVoltage(dir, sc, 1005, 66.5)
	if err != nil {
		t.Fatal(err)
	}
	if r2.Volt != 65.0 || prev2 != r2.State {
		t.Fatalf("close-timestamp sample not deduped: r2=%+v prev2=%q", r2, prev2)
	}
	// 超过 60 秒后可正常喂入新点
	r3, _, err := StepTailgWithVoltage(dir, sc, 1070, 65.5)
	if err != nil || r3.Volt != 65.5 {
		t.Fatalf("post-gap sample should pass: %+v %v", r3, err)
	}
}
