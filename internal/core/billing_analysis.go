package core

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// PowerFeeTier 描述一个充电桩功率档位的服务费单价（元/小时）。
type PowerFeeTier struct {
	MinW        float64 `json:"min_w"`
	MaxW        float64 `json:"max_w"`
	FeePerHour  float64 `json:"fee_per_hour"`
}

// DefaultPowerFeeTiers 为通用功率分档示例（未拉到站点实时费率时兜底）。
var DefaultPowerFeeTiers = []PowerFeeTier{
	{MinW: 0, MaxW: 200, FeePerHour: 0.25},
	{MinW: 200, MaxW: 400, FeePerHour: 0.45},
	{MinW: 400, MaxW: 600, FeePerHour: 0.70},
	{MinW: 600, MaxW: 800, FeePerHour: 1.00},
	{MinW: 800, MaxW: 1000, FeePerHour: 1.50},
	{MinW: 1000, MaxW: 1500, FeePerHour: 2.00},
}

// LookupTierFee 按实时功率（W）查询所属档位的服务费（元/小时）。
func LookupTierFee(tiers []PowerFeeTier, powerW float64) (float64, bool) {
	if len(tiers) == 0 {
		tiers = DefaultPowerFeeTiers
	}
	for _, t := range tiers {
		if powerW >= t.MinW && powerW < t.MaxW {
			return t.FeePerHour, true
		}
	}
	// 超出最高档时落入最高档
	last := tiers[len(tiers)-1]
	if powerW >= last.MaxW {
		return last.FeePerHour, true
	}
	return 0, false
}

// CurrentPlanInput 是电流挡位推荐的输入参数。
type CurrentPlanInput struct {
	VoltageV      float64 // 充电器输出电压 (V)
	CapacityAh    float64 // 电池容量 (Ah)
	StartSOC      float64
	TargetSOC     float64
	EfficiencyPct float64 // 充电器 AC→DC 转换效率 (%)，默认 88
	RemainHours   float64 // 购买/可用时长（小时），0 表示不限制
	ElecPerKWh    float64 // 电费单价（元/度），默认 0.65
	MinCurrentA   int     // 默认 4
	MaxCurrentA   int     // 默认 16
	BillingUnit   string  // "minute"=按分钟精确计费（默认） / "half_hour"=按半小时向上取整 / "hour"=按小时向上取整计费
	Tiers         []PowerFeeTier
}

// CurrentPlanRow 是某一安培电流的测算结果。
type CurrentPlanRow struct {
	CurrentA    int
	PowerW      float64
	FeePerHour  float64
	SvcPerKWh   float64
	TotalPerKWh float64
	EstHours    float64
	BilledHours float64 // 按计费方式折算后的收费小时数（minute=EstHours，half_hour=Ceil(2*EstHours)/2，hour=Ceil(EstHours)）
	ElecCost    float64
	SvcCost     float64
	EstCost     float64
	FitsWindow  bool
	Recommended bool
}

// PlanChargingCurrents 计算各档电流的桩端功率（已折算转换效率）、服务费档位、每度综合成本、充满耗时与推荐档。
func PlanChargingCurrents(in CurrentPlanInput) []CurrentPlanRow {
	if in.VoltageV <= 0 {
		in.VoltageV = 66
	}
	if in.CapacityAh <= 0 {
		in.CapacityAh = 45
	}
	if in.TargetSOC <= in.StartSOC {
		in.TargetSOC = 100
	}
	if in.EfficiencyPct <= 0 || in.EfficiencyPct > 100 {
		in.EfficiencyPct = 88
	}
	if in.ElecPerKWh <= 0 {
		in.ElecPerKWh = 0.65
	}
	if in.MinCurrentA <= 0 {
		in.MinCurrentA = 4
	}
	if in.MaxCurrentA < in.MinCurrentA {
		in.MaxCurrentA = in.MinCurrentA + 10
	}
	eff := in.EfficiencyPct / 100.0
	battKWh := in.VoltageV * in.CapacityAh * (in.TargetSOC - in.StartSOC) / 100.0 / 1000.0
	if battKWh < 0 {
		battKWh = 0
	}
	pileKWh := battKWh / eff

	rows := make([]CurrentPlanRow, 0, in.MaxCurrentA-in.MinCurrentA+1)
	bestIdx := -1
	bestScore := math.MaxFloat64

	for a := in.MinCurrentA; a <= in.MaxCurrentA; a++ {
		dcW := in.VoltageV * float64(a)
		acW := dcW / eff // 桩端 AC 输入功率（决定落入哪个服务费档位）
		feeH, _ := LookupTierFee(in.Tiers, acW)
		svcKWh := 0.0
		if acW > 0 {
			svcKWh = feeH / (acW / 1000.0)
		}
		estH := 0.0
		if acW > 0 {
			estH = pileKWh / (acW / 1000.0)
		}
		billedH := estH
		if estH > 0 {
			switch in.BillingUnit {
			case "hour":
				billedH = math.Ceil(estH)
			case "half_hour":
				billedH = math.Ceil(estH*2) / 2
			}
		}
		elecCost := pileKWh * in.ElecPerKWh
		svcCost := feeH * billedH
		estCost := elecCost + svcCost
		effTotalKWh := in.ElecPerKWh + svcKWh
		if pileKWh > 0 {
			effTotalKWh = estCost / pileKWh
		}
		fits := in.RemainHours <= 0 || estH <= in.RemainHours
		row := CurrentPlanRow{
			CurrentA:    a,
			PowerW:      acW,
			FeePerHour:  feeH,
			SvcPerKWh:   svcKWh,
			TotalPerKWh: effTotalKWh,
			EstHours:    estH,
			BilledHours: billedH,
			ElecCost:    elecCost,
			SvcCost:     svcCost,
			EstCost:     estCost,
			FitsWindow:  fits,
		}
		rows = append(rows, row)
		if fits {
			// 在能按时充满的电流里优先选预计总花费最低（按小时取整时会避开刚跨整点的档位），接近时选更快（更高电流）。
			score := estCost - float64(a)*1e-5
			if pileKWh <= 0 {
				score = effTotalKWh - float64(a)*1e-5
			}
			if score < bestScore {
				bestScore = score
				bestIdx = len(rows) - 1
			}
		}
	}
	if bestIdx >= 0 {
		rows[bestIdx].Recommended = true
	} else if len(rows) > 0 {
		rows[len(rows)-1].Recommended = true
	}
	return rows
}

// BillingOrderSummary 描述一笔已完成的历史充电订单，用于计费模型反推、损耗核对与分时电价统计。
type BillingOrderSummary struct {
	OrderID       string
	StartTS       int64
	DurationMin   float64
	PileKWh       float64 // 桩端计费度数
	BatteryKWh    float64 // 电池端实充度数（可选）
	ElecFee       float64 // 电费（元）
	ServiceFee    float64 // 服务费（元）
}

// BillingModelReport 是计费模型反推与账单核对的结果。
type BillingModelReport struct {
	SampleCount        int
	Model              string  // "按度" | "按分钟/小时折算" | "按小时整档跳价" | "样本不足"
	RecommendHourGuard bool
	Summary            string
	FeePerKWhMean      float64
	FeePerKWhCV        float64 // 变异系数（%）
	FeePerHourMean     float64
	FeePerHourCV       float64
	FeePerCeilHourMean float64
	FeePerCeilHourCV   float64
	EfficiencyPct      float64 // 电池实充 / 桩端计费（%）
}

func meanAndCV(xs []float64) (mean, cv float64) {
	if len(xs) == 0 {
		return 0, 0
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	mean = sum / float64(len(xs))
	if mean == 0 {
		return 0, 0
	}
	var variance float64
	for _, x := range xs {
		d := x - mean
		variance += d * d
	}
	std := math.Sqrt(variance / float64(len(xs)))
	cv = (std / mean) * 100.0
	return mean, cv
}

// AnalyzeBillingModel 根据多笔历史订单拟合服务费计费模型（按度 / 按分钟 / 按整小时）。
func AnalyzeBillingModel(orders []BillingOrderSummary) BillingModelReport {
	var perKWh, perHour, perCeilHour []float64
	var sumBatt, sumPile float64

	for _, o := range orders {
		if o.ServiceFee <= 0 || o.DurationMin <= 0 {
			continue
		}
		if o.PileKWh > 0 {
			perKWh = append(perKWh, o.ServiceFee/o.PileKWh)
		}
		perHour = append(perHour, o.ServiceFee/(o.DurationMin/60.0))
		ceilH := math.Ceil(o.DurationMin / 60.0)
		if ceilH < 1 {
			ceilH = 1
		}
		perCeilHour = append(perCeilHour, o.ServiceFee/ceilH)
		if o.BatteryKWh > 0 && o.PileKWh > 0 {
			sumBatt += o.BatteryKWh
			sumPile += o.PileKWh
		}
	}

	n := len(perHour)
	rep := BillingModelReport{SampleCount: n}
	if sumPile > 0 {
		rep.EfficiencyPct = (sumBatt / sumPile) * 100.0
	}
	if n < 3 {
		rep.Model = "样本不足"
		rep.Summary = fmt.Sprintf("有效订单仅 %d 笔（至少需要 3 笔才能反推计费模型）", n)
		return rep
	}

	rep.FeePerKWhMean, rep.FeePerKWhCV = meanAndCV(perKWh)
	rep.FeePerHourMean, rep.FeePerHourCV = meanAndCV(perHour)
	rep.FeePerCeilHourMean, rep.FeePerCeilHourCV = meanAndCV(perCeilHour)

	best := "per_hour"
	bestCV := rep.FeePerHourCV
	if len(perKWh) >= 3 && rep.FeePerKWhCV < bestCV {
		best = "per_kwh"
		bestCV = rep.FeePerKWhCV
	}
	if rep.FeePerCeilHourCV < bestCV {
		best = "per_ceil_hour"
	}

	switch best {
	case "per_kwh":
		rep.Model = "按度计费"
		rep.RecommendHourGuard = false
		rep.Summary = fmt.Sprintf("服务费/度波动仅 %.1f%%（均值 ¥%.2f/度），按度计费，无需开启整点守卫。", rep.FeePerKWhCV, rep.FeePerKWhMean)
	case "per_ceil_hour":
		rep.Model = "按小时整档跳价"
		rep.RecommendHourGuard = true
		rep.Summary = fmt.Sprintf("服务费/整小时波动最小（%.1f%%，均值 ¥%.2f/小时），建议开启「整点计费守卫」。", rep.FeePerCeilHourCV, rep.FeePerCeilHourMean)
	default:
		rep.Model = "按分钟折算"
		rep.RecommendHourGuard = false
		rep.Summary = fmt.Sprintf("服务费/小时波动最小（%.1f%%，均值 ¥%.2f/小时），跨整点不跳档，无需整点守卫。", rep.FeePerHourCV, rep.FeePerHourMean)
	}
	if rep.EfficiencyPct > 0 {
		rep.Summary += fmt.Sprintf(" 平均充电效率约 %.1f%%。", rep.EfficiencyPct)
	}
	return rep
}

// TimeOfUseBucket 是某个 6 小时时段的分时电价统计结果。
type TimeOfUseBucket struct {
	Label       string
	Count       int
	ElecPerKWh  float64
	SvcPerKWh   float64
	TotalPerKWh float64
}

// AnalyzeTimeOfUsePrices 按时段（00–06 / 06–12 / 12–18 / 18–24）统计电费与服务费单价。
func AnalyzeTimeOfUsePrices(orders []BillingOrderSummary) []TimeOfUseBucket {
	type acc struct {
		label            string
		count            int
		elecSum, svcSum  float64
		kwhSum           float64
	}
	buckets := []*acc{
		{label: "00–06"},
		{label: "06–12"},
		{label: "12–18"},
		{label: "18–24"},
	}
	for _, o := range orders {
		if o.PileKWh <= 0 || o.StartTS <= 0 {
			continue
		}
		hr := time.Unix(o.StartTS, 0).Hour()
		idx := hr / 6
		if idx < 0 || idx > 3 {
			continue
		}
		b := buckets[idx]
		b.count++
		b.elecSum += o.ElecFee
		b.svcSum += o.ServiceFee
		b.kwhSum += o.PileKWh
	}
	var out []TimeOfUseBucket
	for _, b := range buckets {
		if b.count == 0 || b.kwhSum <= 0 {
			continue
		}
		e := b.elecSum / b.kwhSum
		sv := b.svcSum / b.kwhSum
		out = append(out, TimeOfUseBucket{
			Label:       b.label,
			Count:       b.count,
			ElecPerKWh:  e,
			SvcPerKWh:   sv,
			TotalPerKWh: e + sv,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}
