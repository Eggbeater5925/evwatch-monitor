package lfcharge

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 雷风充电桩监控（移植自 Gitea 贡献提交 78dbee1/0b3647f 的 lfcharge_watch.py 核心策略）：
// 规则解析、费用估算、状态机、告警、自动停（SOC 上限 / 时长 / 费用）与失败重试。
const Tag = "【电池充电桩·雷风】"

const (
	DefaultMaxPower    = 1500.0
	DefaultElectricity = 0.8
)

type Rule struct {
	Start, End, Cost float64
	Desc             string
}

type Rules struct {
	Electricity float64
	Rates       []Rule
	Settling    float64
	Name        string
	MaxPower    float64
}

func DefaultRules() Rules {
	return Rules{Electricity: DefaultElectricity, Settling: 0.1, MaxPower: DefaultMaxPower}
}

// ParseRules 从 QuerySateService 的 chargingRulesVO 解析 {电费单价, 功率档列表, 结算精度}。
func ParseRules(site map[string]any) Rules {
	out := DefaultRules()
	if site == nil {
		return out
	}
	cr, _ := site["chargingRulesVO"].(map[string]any)
	if cr == nil {
		return out
	}
	if arr, ok := cr["chargingComponentList"].([]any); ok {
		for _, it := range arr {
			c, _ := it.(map[string]any)
			if c == nil {
				continue
			}
			price := fnum(c["price"])
			switch sstr(c["chargeStrategy"]) {
			case "10":
				out.Electricity = price / 100.0
			case "9":
				out.Rates = append(out.Rates, Rule{Start: fnum(c["start"]), End: fnum(c["ending"]), Cost: round4(price / 100.0)})
			}
		}
	}
	sort.Slice(out.Rates, func(i, j int) bool { return out.Rates[i].Start < out.Rates[j].Start })
	if s := fnum(cr["settlingVolume"]); s > 0 {
		out.Settling = s / 100.0
	}
	out.Name = sstr(cr["chargingRulesName"])
	return out
}

func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

// HourlyRateFor 按功率落服务费档位（start <= p <= end，超出最高档按最高档）。
func HourlyRateFor(power float64, rates []Rule) (float64, string) {
	if power <= 0 || len(rates) == 0 {
		return 0, ""
	}
	var bestCost float64
	var bestDesc string
	has := false
	for _, r := range rates {
		desc := fmt.Sprintf("%g-%gW %g元/时", r.Start, r.End, r.Cost)
		if r.Start <= power && power <= r.End {
			return r.Cost, desc
		}
		bestCost, bestDesc, has = r.Cost, desc, true
	}
	if has {
		return bestCost, bestDesc
	}
	return 0, ""
}

func moneyStr(v float64) string { return fmt.Sprintf("¥%.2f", v) }

// ElapsedSeconds 实际秒数：结束用 endTime-startTime，在充用 now-startTime（时间戳是毫秒）。
func ElapsedSeconds(s *Snapshot, now int64) float64 {
	if s.StartTime <= 0 {
		return 0
	}
	t0 := float64(s.StartTime) / 1000.0
	t1 := float64(now)
	if s.OrderState == "2" && s.EndTime > 0 {
		t1 = float64(s.EndTime) / 1000.0
	}
	if t1 < t0 {
		return 0
	}
	return t1 - t0
}

type EstFee struct {
	Elec, Service, Raw, Total, Hourly float64
	Desc                              string
	Seconds                           int
}

// EstimateFee 按实测模型估算费用：电费=度×单价；服务费=档位小时价×秒数/3600；合计四舍五入到 settling(0.1元)。
func EstimateFee(s *Snapshot, r Rules, now int64) EstFee {
	q := s.Quantity
	elec := q * r.Electricity
	secs := ElapsedSeconds(s, now)
	hourly, desc := HourlyRateFor(s.Power, r.Rates)
	svc := hourly * secs / 3600.0
	step := r.Settling
	if step <= 0 {
		step = 0.1
	}
	raw := elec + svc
	total := 0.0
	if raw > 0 {
		total = math.Round(math.Round(raw/step)*step*100) / 100
	}
	return EstFee{Elec: round4(elec), Service: round4(svc), Raw: round4(raw), Total: total, Hourly: hourly, Desc: desc, Seconds: int(secs)}
}

func FeeBits(s *Snapshot, est *EstFee) string {
	amt := s.Actual
	if s.Active {
		amt = 0
	}
	if amt == 0 && est != nil {
		amt = est.Total
	}
	ca, sa := s.ChargeCost, s.ServiceFee
	if ca == 0 && est != nil {
		ca = est.Elec
	}
	if sa == 0 && est != nil {
		sa = est.Service
	}
	parts := []string{}
	if ca != 0 || est != nil {
		parts = append(parts, "电费 "+moneyStr(ca))
	}
	if sa != 0 || est != nil {
		parts = append(parts, "服务费 "+moneyStr(sa))
	}
	out := "合计 " + moneyStr(amt)
	if len(parts) > 0 {
		out += "（" + strings.Join(parts, " + ") + "）"
	}
	return out
}

func ElapsedMinutes(s *Snapshot, now int64) int {
	secs := ElapsedSeconds(s, now)
	return int(secs / 60)
}

func StartText(s *Snapshot, rules Rules) string {
	bits := []string{fmt.Sprintf("订单 %s", s.OrderNo)}
	if s.Station != "" {
		bits = append(bits, s.Station)
	}
	if s.Power > 0 {
		bits = append(bits, fmt.Sprintf("当前 %.0fW", s.Power))
	}
	svc := "服务费按功率档（无免费时长）"
	if len(rules.Rates) > 0 {
		lo, hi := rules.Rates[0].Cost, rules.Rates[0].Cost
		for _, r := range rules.Rates {
			if r.Cost < lo {
				lo = r.Cost
			}
			if r.Cost > hi {
				hi = r.Cost
			}
		}
		svc = fmt.Sprintf("服务费按功率档 %g~%g 元/时（无免费时长）", lo, hi)
	}
	return fmt.Sprintf("%s开始充电：%s。电费 %g 元/度 + %s，合计四舍五入到 0.1 元", Tag, strings.Join(bits, "，"), rules.Electricity, svc)
}

func EndText(s *Snapshot, est *EstFee) string {
	bits := []string{fmt.Sprintf("订单 %s", s.OrderNo)}
	reason := s.StopText
	if reason == "" {
		reason = "未知"
	}
	bits = append(bits, "原因："+reason)
	if m := ElapsedMinutes(s, time.Now().Unix()); m >= 0 {
		bits = append(bits, fmt.Sprintf("时长 %d 分", m))
	}
	if s.Quantity > 0 {
		bits = append(bits, fmt.Sprintf("用电 %.3f 度", s.Quantity))
	}
	bits = append(bits, FeeBits(s, est))
	if s.PayMoney > 0 && s.Actual > 0 {
		if diff := math.Round((s.PayMoney-s.Actual)*100) / 100; diff > 0.001 {
			bits = append(bits, fmt.Sprintf("预付 %s 退 %s", moneyStr(s.PayMoney), moneyStr(diff)))
		}
	}
	return Tag + "充电结束：" + strings.Join(bits, "，")
}

func ProgressText(s *Snapshot, el int, est *EstFee) string {
	extra := ""
	if s.Power > 0 {
		extra = fmt.Sprintf("%.0fW，", s.Power)
	}
	cost := s.Actual
	if s.Active {
		cost = 0
	}
	if cost == 0 && est != nil {
		cost = est.Total
	}
	return fmt.Sprintf("%s充电中 %d 分钟，%s已充 %.3f 度，%s（订单 %s）", Tag, el, extra, s.Quantity, moneyStr(cost), s.OrderNo)
}

func OverPowerText(s *Snapshot, limit float64) string {
	return fmt.Sprintf("%s功率 %.0fW 达到桩额定 %.0fW —— 费率最高档只到 1500W，超过可能被桩限流/断电。把充电器电流降一档（订单 %s）", Tag, s.Power, limit, s.OrderNo)
}

func IdleText(s *Snapshot) string {
	return fmt.Sprintf("%s已计费但没充上电：订单 %s 功率 0W，已过 %d 分钟。检查充电器有没有插好/被拔，否则白占着订单", Tag, s.OrderNo, ElapsedMinutes(s, time.Now().Unix()))
}

// WatchState 雷风监听状态（含自动停失败重试计数）。
type WatchState struct {
	Active           *bool  `json:"active"`
	OrderNo          string `json:"order_no"`
	OrderID          string `json:"order_id"`
	StartedAt        int64  `json:"started_at"`
	NoloadAlerted    bool   `json:"noload_alerted"`
	OverPowerAlerted bool   `json:"over_power_alerted"`
	SocWarned        bool   `json:"soc_warned"`
	StopFail         int    `json:"stop_fail"`
	LastEndNo        string `json:"last_end_no"`
}

func LoadWatchState(path string) *WatchState {
	st := &WatchState{}
	if b, e := os.ReadFile(path); e == nil {
		_ = json.Unmarshal(b, st)
	}
	return st
}

func (st *WatchState) Save(path string) {
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	if b, e := json.Marshal(st); e == nil {
		_ = os.WriteFile(path, b, 0o600)
	}
}

func (st *WatchState) ResetRound(no, id string, ts int64) {
	st.OrderNo, st.OrderID, st.StartedAt = no, id, ts
	st.NoloadAlerted, st.OverPowerAlerted, st.SocWarned = false, false, false
	st.StopFail = 0
}

type WatchOptions struct {
	Interval       int
	IntervalActive int
	SocCap         float64
	MaxMinutes     float64
	MaxCost        float64
	NoAutoStop     bool
	NoloadAfter    int
	MaxPower       float64
	ProgressMin    int
	BatteryCSV     string
	BatteryMaxAge  float64
}

func DefaultWatchOptions() WatchOptions {
	return WatchOptions{Interval: 300, IntervalActive: 60, SocCap: 100, NoloadAfter: 180, MaxPower: DefaultMaxPower, ProgressMin: 30, BatteryMaxAge: 300}
}

// ReadBatterySOC 读 battery.csv 最后一行 soc/current（超过 maxAge 秒返回 ok=false）。
func ReadBatterySOC(path string, maxAge float64) (soc, current float64, ok bool) {
	if path == "" {
		return 0, 0, false
	}
	f, e := os.Open(path)
	if e != nil {
		return 0, 0, false
	}
	defer f.Close()
	rr := csv.NewReader(f)
	rr.FieldsPerRecord = -1
	rows, e := rr.ReadAll()
	if e != nil || len(rows) < 2 {
		return 0, 0, false
	}
	for i := len(rows) - 1; i >= 1; i-- {
		q := rows[i]
		if len(q) < 5 || q[0] == "ts" {
			continue
		}
		ts, e1 := strconv.ParseFloat(strings.TrimSpace(q[0]), 64)
		socv, e2 := strconv.ParseFloat(strings.TrimSpace(q[2]), 64)
		if e1 != nil || e2 != nil {
			continue
		}
		if maxAge > 0 && float64(time.Now().Unix())-ts > maxAge {
			return 0, 0, false
		}
		cur, _ := strconv.ParseFloat(strings.TrimSpace(q[4]), 64)
		return socv, cur, true
	}
	return 0, 0, false
}

// StopReason 自动停判据（对齐 lfcharge_watch.stop_reason）。
func StopReason(s *Snapshot, el int, o WatchOptions, batSoc float64, hasBat bool, est *EstFee) string {
	if o.NoAutoStop {
		return ""
	}
	if o.SocCap > 0 && hasBat && batSoc >= o.SocCap {
		return fmt.Sprintf("电池 SOC %g%% ≥ %g%%（%.1fA；桩端 %.0fW）", batSoc, o.SocCap, s.Current, s.Power)
	}
	if o.MaxMinutes > 0 && el >= 0 && float64(el) >= o.MaxMinutes {
		return fmt.Sprintf("已充 %d 分钟 ≥ 上限 %g 分钟", el, o.MaxMinutes)
	}
	cost := s.Actual
	if cost == 0 && est != nil {
		cost = est.Total
	}
	if o.MaxCost > 0 && cost >= o.MaxCost {
		return fmt.Sprintf("费用 %s ≥ 上限 %s", moneyStr(cost), moneyStr(o.MaxCost))
	}
	return ""
}

// LoadRules 取站点计费规则；取不到用实测默认值（cfgElectricity>0 时覆盖电价）。
func LoadRules(ctx context.Context, c *Client, deviceQrNo string, cfgElectricity float64) Rules {
	base := DefaultRules()
	if cfgElectricity > 0 {
		base.Electricity = cfgElectricity
	}
	if deviceQrNo == "" {
		return base
	}
	site, e := c.SiteInfo(ctx, deviceQrNo)
	if e != nil || site == nil {
		return base
	}
	r := ParseRules(site)
	if cfgElectricity > 0 {
		r.Electricity = cfgElectricity
	}
	return r
}
