package core

import "testing"

// 2026-12-26 清晨台铃量测 0.1V 量化噪声：旧规则 06:52 会误判「充电中」→ 06:57「已到顶」，此后 at_peak 挂 5h43。
// 用当天 02:51→12:41 的全部 111 个真实采样点回放，修后全程不应出现「充电中」。
var tailgNoiseSeq = [][2]float64{
	{1798224675, 66.9},
	{1798224976, 67.0},
	{1798225524, 66.8},
	{1798225864, 66.8},
	{1798226216, 66.8},
	{1798226516, 66.9},
	{1798226816, 66.9},
	{1798227116, 66.9},
	{1798227416, 66.9},
	{1798227718, 66.9},
	{1798228077, 66.9},
	{1798228437, 66.8},
	{1798228797, 66.8},
	{1798229157, 66.9},
	{1798229517, 66.9},
	{1798229877, 66.8},
	{1798230237, 66.8},
	{1798230597, 66.8},
	{1798230957, 66.8},
	{1798231317, 66.8},
	{1798231677, 66.9},
	{1798231977, 66.7},
	{1798232277, 66.7},
	{1798232577, 66.9},
	{1798232877, 66.8},
	{1798233177, 66.8},
	{1798233477, 66.9},
	{1798233777, 66.8},
	{1798234077, 66.8},
	{1798234377, 66.8},
	{1798234677, 66.8},
	{1798234977, 66.8},
	{1798235277, 66.8},
	{1798235577, 66.8},
	{1798235877, 66.8},
	{1798236177, 66.7},
	{1798236477, 66.7},
	{1798236777, 66.7},
	{1798237077, 66.8},
	{1798237377, 66.8},
	{1798237677, 66.8},
	{1798237977, 66.8},
	{1798238277, 66.8},
	{1798238577, 66.8},
	{1798238877, 66.9},
	{1798239177, 66.9},
	{1798239477, 66.9},
	{1798239777, 66.8},
	{1798240077, 66.8},
	{1798240377, 66.8},
	{1798240677, 66.9},
	{1798240977, 66.9},
	{1798241278, 66.9},
	{1798241638, 66.8},
	{1798241998, 66.8},
	{1798242358, 66.8},
	{1798242718, 66.8},
	{1798243078, 66.8},
	{1798243438, 66.7},
	{1798243798, 66.7},
	{1798244158, 66.8},
	{1798244518, 66.8},
	{1798244878, 66.8},
	{1798245238, 66.6},
	{1798245598, 66.6},
	{1798245898, 66.7},
	{1798246198, 66.7},
	{1798246498, 66.7},
	{1798246798, 66.8},
	{1798247098, 66.8},
	{1798247398, 66.8},
	{1798247698, 66.7},
	{1798247998, 66.7},
	{1798248298, 66.7},
	{1798248598, 66.6},
	{1798248898, 66.6},
	{1798249198, 66.6},
	{1798249498, 66.6},
	{1798249798, 66.6},
	{1798250098, 66.6},
	{1798250398, 66.7},
	{1798250698, 66.7},
	{1798250998, 66.7},
	{1798251298, 66.8},
	{1798251598, 66.8},
	{1798251898, 66.8},
	{1798252198, 66.5},
	{1798252498, 66.5},
	{1798252798, 66.5},
	{1798253098, 66.6},
	{1798253398, 66.6},
	{1798253698, 66.6},
	{1798253998, 66.7},
	{1798254298, 66.7},
	{1798254598, 66.7},
	{1798254898, 66.8},
	{1798255198, 66.8},
	{1798255498, 66.8},
	{1798255798, 66.6},
	{1798256099, 66.6},
	{1798256459, 66.6},
	{1798256819, 66.6},
	{1798257179, 66.6},
	{1798257539, 66.7},
	{1798257899, 66.7},
	{1798258259, 66.7},
	{1798258619, 66.6},
	{1798258979, 66.6},
	{1798259339, 66.7},
	{1798259699, 66.7},
	{1798260094, 66.6},
	{1798260395, 66.6},
	{1798260695, 66.6},
}

func TestChargeTrackerIgnoresTailgQuantizationNoise(t *testing.T) {
	tr := NewChargeTracker(&PackProfile{Chemistry: "lfp", Cells: 20}, DefaultChargeCfg())
	for i, p := range tailgNoiseSeq {
		r := tr.Update(p[0], p[1])
		if r.State == StateCharging {
			t.Fatalf("point %d %v: quantization noise must not be 充电中 (volt %.1f)", i, p, p[1])
		}
	}
	r := tr.Update(tailgNoiseSeq[len(tailgNoiseSeq)-1][0]+300, tailgNoiseSeq[len(tailgNoiseSeq)-1][1])
	if r.State != StateIdle {
		t.Fatalf("want idle after noise, got %s %s", r.State, r.Reason)
	}
}

// 同一套规则不能把 12-25 19:33→19:47 那次真实的爬升（63.5→66.5）也挡掉。
var tailgRealRiseSeq = [][2]float64{
	{1798195673, 65.0},
	{1798195973, 65.0},
	{1798196273, 65.0},
	{1798196573, 65.0},
	{1798196873, 65.0},
	{1798197173, 65.0},
	{1798197474, 65.0},
	{1798197804, 65.0},
	{1798198133, 63.5},
	{1798198384, 63.5},
	{1798198673, 63.5},
	{1798198973, 66.2},
	{1798199273, 66.5},
}

func TestChargeTrackerStillDetectsRealRise(t *testing.T) {
	tr := NewChargeTracker(&PackProfile{Chemistry: "lfp", Cells: 20}, DefaultChargeCfg())
	saw := false
	for _, p := range tailgRealRiseSeq {
		if r := tr.Update(p[0], p[1]); r.State == StateCharging {
			saw = true
		}
	}
	if !saw {
		t.Fatal("real rise should still be detected as 充电中")
	}
}

func TestChargeTrackerAtPeakTimesOutToIdle(t *testing.T) {
	cfg := DefaultChargeCfg()
	tr := NewChargeTracker(&PackProfile{Chemistry: "lfp", Cells: 20}, cfg)
	var r Reading
	for i := 0; i <= 40; i++ {
		r = tr.Update(float64(i*60), 50+float64(i)*0.1)
	}
	if r.State != StateCharging {
		t.Fatalf("setup: want charging got %s", r.State)
	}
	// 电压平住：先进入「已到顶」，30 分钟（AtPeakMaxMin 默认）后应归档为未充电
	peakV := 50 + 40*0.1
	entered := false
	for i := 41; i <= 41+300; i++ {
		r = tr.Update(float64(i*60), peakV)
		if r.State == StateAtPeak {
			entered = true
		}
		if entered && r.State == StateIdle {
			return
		}
	}
	t.Fatalf("at_peak did not time out to idle; last=%s %s flat=%.0f", r.State, r.Reason, r.FlatMin)
}

func TestChargeTrackerIgnoresRestingRebound(t *testing.T) {
	tr := NewChargeTracker(&PackProfile{Chemistry: "lfp", Cells: 20}, DefaultChargeCfg())
	// 骑行前静置 66.0V → 骑行放电拉低到 63.8V → 停车静置回弹到 65.8V 并持平
	seq := [][2]float64{
		{0, 66.0}, {300, 66.0}, {600, 66.0},
		{900, 64.5}, {1200, 63.8}, {1500, 64.0},
		{1800, 64.8}, {2100, 65.4}, {2400, 65.7}, {2700, 65.8}, {3000, 65.8},
	}
	for i, p := range seq {
		r := tr.Update(p[0], p[1])
		if r.State == StateCharging {
			t.Fatalf("point %d %v: resting rebound must not be 充电中 (volt %.1f)", i, p, p[1])
		}
	}
	// 若之后真的插枪充电，电压反超 66.0V + need 后应正常识别为充电中
	r := tr.Update(3300, 66.5)
	if r.State != StateCharging {
		t.Fatalf("real charging above pre-dip baseline should be 充电中, got %s (%s)", r.State, r.Reason)
	}
}
