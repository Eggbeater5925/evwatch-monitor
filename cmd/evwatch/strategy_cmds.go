package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"evwatch/internal/core"
)

func cmdPlanCurrent(args []string) int {
	fs := flag.NewFlagSet("plan-current", flag.ContinueOnError)
	volt := fs.Float64("volt", 71.4, "充电器输出电压 (V)")
	capAh := fs.Float64("ah", 45, "电池容量 (Ah)")
	eff := fs.Float64("eff", 88, "充电器转换效率 (%)")
	startSOC := fs.Float64("from", 30, "起始电量 (%)")
	targetSOC := fs.Float64("to", 90, "目标电量 (%)")
	hours := fs.Float64("hours", 0, "购买/可用时长 (小时, 0=不限)")
	elec := fs.Float64("elec", 0.65, "电费单价 (元/度)")
	minA := fs.Int("min-a", 4, "最小电流 (A)")
	maxA := fs.Int("max-a", 16, "最大电流 (A)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rows := core.PlanChargingCurrents(core.CurrentPlanInput{
		VoltageV:      *volt,
		CapacityAh:    *capAh,
		EfficiencyPct: *eff,
		StartSOC:      *startSOC,
		TargetSOC:     *targetSOC,
		RemainHours:   *hours,
		ElecPerKWh:    *elec,
		MinCurrentA:   *minA,
		MaxCurrentA:   *maxA,
	})
	fmt.Printf("充电器 %.1fV · 容量 %.0fAh · 效率 %.0f%% · %.0f%% → %.0f%% · 电价 ¥%.2f/度（服务费按默认参考功率档位估算，非站点实时费率）\n", *volt, *capAh, *eff, *startSOC, *targetSOC, *elec)
	fmt.Printf("%-6s %-10s %-10s %-10s %-10s %-8s %s\n", "电流", "桩端功率", "服务费/时", "综合/度", "预计耗时", "预计花费", "建议")
	for _, r := range rows {
		tag := ""
		if r.Recommended {
			tag = "★ 推荐"
		} else if !r.FitsWindow {
			tag = "超时"
		}
		fmt.Printf("%2d A   %5.0f W  ¥%5.2f     ¥%5.2f     %5.2f h    ¥%5.2f   %s\n",
			r.CurrentA, r.PowerW, r.FeePerHour, r.TotalPerKWh, r.EstHours, r.EstCost, tag)
	}
	return 0
}

func cmdFee(args []string) int {
	fs := flag.NewFlagSet("fee", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	fmt.Println("功率档位服务费参考表（未拉取站点实时费率时使用默认档）：")
	for _, t := range core.DefaultPowerFeeTiers {
		fmt.Printf("  %4.0fW ~ %4.0fW  →  ¥%.2f / 小时\n", t.MinW, t.MaxW, t.FeePerHour)
	}
	return 0
}

func cmdBillingCheck(args []string) int {
	fs := flag.NewFlagSet("billing-check", flag.ContinueOnError)
	file := fs.String("file", "", "历史订单 JSON 文件路径（数组元素含 duration_min/pile_kwh/battery_kwh/elec_fee/service_fee/start_ts）")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *file == "" {
		fmt.Fprintln(os.Stderr, "请指定 --file <orders.json>")
		return 2
	}
	b, err := os.ReadFile(*file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "读取文件失败:", err)
		return 1
	}
	var raw []struct {
		OrderID     string  `json:"order_id"`
		StartTS     int64   `json:"start_ts"`
		DurationMin float64 `json:"duration_min"`
		PileKWh     float64 `json:"pile_kwh"`
		BatteryKWh  float64 `json:"battery_kwh"`
		ElecFee     float64 `json:"elec_fee"`
		ServiceFee  float64 `json:"service_fee"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		fmt.Fprintln(os.Stderr, "解析 JSON 失败:", err)
		return 1
	}
	orders := make([]core.BillingOrderSummary, 0, len(raw))
	for _, x := range raw {
		orders = append(orders, core.BillingOrderSummary{
			OrderID:     x.OrderID,
			StartTS:     x.StartTS,
			DurationMin: x.DurationMin,
			PileKWh:     x.PileKWh,
			BatteryKWh:  x.BatteryKWh,
			ElecFee:     x.ElecFee,
			ServiceFee:  x.ServiceFee,
		})
	}
	rep := core.AnalyzeBillingModel(orders)
	fmt.Printf("计费模型：%s（样本 %d 笔）\n", rep.Model, rep.SampleCount)
	fmt.Println(rep.Summary)
	if rep.RecommendHourGuard {
		fmt.Println("建议：开启「整点计费守卫」可避免多花整小时服务费。")
	}
	tou := core.AnalyzeTimeOfUsePrices(orders)
	if len(tou) > 0 {
		fmt.Println("\n分时电价统计：")
		for _, tb := range tou {
			fmt.Printf("  %s（%d 单）  电费 ¥%.2f/度 · 服务费 ¥%.2f/度 · 综合 ¥%.2f/度\n",
				tb.Label, tb.Count, tb.ElecPerKWh, tb.SvcPerKWh, tb.TotalPerKWh)
		}
	}
	return 0
}

func cmdSim(args []string) int {
	fs := flag.NewFlagSet("sim", flag.ContinueOnError)
	minSOC := fs.Int("min-soc", 90, "触发策略最低 SOC (%)")
	preMin := fs.Int("pre-min", 3, "整点前断开分钟")
	maxMinPct := fs.Float64("max-min-per-pct", 3.0, "慢充超时自动停阈值（分钟/1%）")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	hgCfg := core.HourGuardConfig{Enabled: true, MinSOC: *minSOC, PreMin: *preMin}
	mgCfg := core.MarginalStopConfig{Enabled: true, MinSOC: *minSOC, MaxMinPerPct: *maxMinPct}
	tr := core.NewMarginalStopTracker()

	samples := []struct {
		min int
		soc int
	}{
		{10, 60}, {30, 78}, {50, 90}, {55, 92}, {58, 92}, {61, 93}, {62, 93},
	}
	fmt.Println("离线策略回放（整点守卫 + 慢充超时自动停）：")
	for _, sp := range samples {
		hgStop, hgReason := core.EvaluateHourGuard(hgCfg, float64(sp.min*60), 60, float64(sp.soc), true)
		mgStop, _, mgReason := tr.Feed("sim", "ord-sim", sp.soc, int64(sp.min*60), mgCfg)
		status := "继续充电"
		if hgStop {
			status = "停单 → " + hgReason
		} else if mgStop {
			status = "停单 → " + mgReason
		}
		fmt.Printf("  %02d 分  SOC %2d%%  →  %s\n", sp.min, sp.soc, status)
	}
	return 0
}
