package chargeland

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// 充电啦充电桩监控（移植自 Gitea 贡献提交 d615505 的 chargeland_watch.py 核心策略）：
// 充电状态机（开始/结束推送、免费时段/功率过载/0W 告警、进度）、费用模型、自动停（SOC 上限 / 时长 / 费用）。
const Tag = "【电池充电桩·充电啦】"

const (
	DefaultFreeMin  = 60.0
	DefaultMaxPower = 1200.0
)

type Rate struct {
	Start, End, Cost float64
	Desc             string
}

type RateInfo struct {
	Free        float64
	MaxPower    float64
	Electricity float64
	MaxCost     float64
	Rates       []Rate
	Template    string
}

func DefaultRateInfo() RateInfo {
	return RateInfo{Free: DefaultFreeMin, MaxPower: DefaultMaxPower, Electricity: 1.3}
}

func numAny(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(x), 64)
		return f
	}
	return 0
}

// ParseRateInfo 从 getChargepileInfo 的 data 解析费率模板（rateTemplate + rates）。
func ParseRateInfo(p map[string]any) RateInfo {
	out := DefaultRateInfo()
	if p == nil {
		return out
	}
	rt, _ := p["rateTemplate"].(map[string]any)
	if rt != nil {
		if v, ok := rt["freeLongtime"]; ok && v != nil {
			out.Free = numAny(v)
		}
		if v := numAny(rt["maxPower"]); v > 0 {
			out.MaxPower = v
		}
		if v, ok := rt["electricityFee"]; ok && v != nil {
			out.Electricity = numAny(v)
		}
		if v, ok := rt["maxCost"]; ok && v != nil {
			out.MaxCost = numAny(v)
		}
		if s, _ := rt["templateName"].(string); s != "" {
			out.Template = s
		}
	}
	if arr, ok := p["rates"].([]any); ok {
		for _, it := range arr {
			m, _ := it.(map[string]any)
			if m == nil {
				continue
			}
			out.Rates = append(out.Rates, Rate{Start: numAny(m["startPower"]), End: numAny(m["endPower"]), Cost: numAny(m["cost"]), Desc: fmt.Sprint(m["description"])})
		}
	}
	return out
}

// LoadRate 取桩费率模板（失败退回实测默认）。
func LoadRate(ctx context.Context, c *Client, chargeCode string) RateInfo {
	if chargeCode == "" {
		return DefaultRateInfo()
	}
	p, e := c.PileInfo(ctx, chargeCode)
	if e != nil || p == nil {
		return DefaultRateInfo()
	}
	return ParseRateInfo(p)
}

// HourlyRateFor 按功率查档位小时价（超出最高档按最高档算）。
func HourlyRateFor(power float64, rates []Rate) (float64, string) {
	if power <= 0 || len(rates) == 0 {
		return 0, ""
	}
	var bestCost float64
	var bestDesc string
	has := false
	for _, r := range rates {
		if r.Start <= power && power < r.End {
			return r.Cost, r.Desc
		}
		bestCost, bestDesc, has = r.Cost, r.Desc, true
	}
	if has {
		return bestCost, bestDesc
	}
	return 0, ""
}

func money(v float64) string { return fmt.Sprintf("¥%.2f", v) }

func FeeBits(s *Snapshot) string {
	parts := []string{}
	if s.Cost != 0 || s.ChargePower != 0 {
		parts = append(parts, "电费 "+money(s.Cost))
	}
	if s.ServiceAmount != 0 {
		parts = append(parts, "服务费 "+money(s.ServiceAmount))
	}
	total := s.TotalAmount
	if total == 0 {
		total = s.Cost + s.ServiceAmount
	}
	out := "合计 " + money(total)
	if len(parts) > 0 {
		out += "（" + strings.Join(parts, " + ") + "）"
	}
	return out
}

// ElapsedMinutes 已充分钟数：用订单 startTime（local "2006-01-02 15:04:05"）算，已结束用 endTime，否则 now。
func ElapsedMinutes(s *Snapshot, now int64) int {
	if s == nil || s.StartTime == "" {
		return -1
	}
	t0, err := time.ParseInLocation("2006-01-02 15:04:05", s.StartTime, time.Local)
	if err != nil {
		return -1
	}
	t1 := time.Unix(now, 0)
	if !s.Active && s.EndTime != "" {
		if e, err := time.ParseInLocation("2006-01-02 15:04:05", s.EndTime, time.Local); err == nil {
			t1 = e
		}
	}
	d := int(t1.Sub(t0).Minutes())
	if d < 0 {
		d = 0
	}
	return d
}

func StartText(s *Snapshot, rate RateInfo) string {
	bits := []string{fmt.Sprintf("订单 %s", s.OrderNo)}
	if s.Station != "" {
		bits = append(bits, s.Station)
	}
	if s.Gun > 0 {
		bits = append(bits, fmt.Sprintf("%d 号枪", s.Gun))
	}
	if s.Power > 0 {
		bits = append(bits, fmt.Sprintf("当前 %.0fW", s.Power))
	}
	var tail string
	if rate.Free > 0 {
		tail = fmt.Sprintf("前 %g 分钟免服务费，之后按功率档 0.5~1.4 元/时；电费 %g 元/度", rate.Free, rate.Electricity)
	} else {
		tail = fmt.Sprintf("电费 %g 元/度 + 服务费按功率档", rate.Electricity)
	}
	return fmt.Sprintf("%s开始充电：%s。%s", Tag, strings.Join(bits, "，"), tail)
}

func EndText(s *Snapshot) string {
	head := Tag + "充电结束"
	if fmt.Sprint(s.StopReason) == "11" {
		head = Tag + "充电异常结束"
	}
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
	bits = append(bits, FeeBits(s))
	return head + "：" + strings.Join(bits, "，")
}

func ProgressText(s *Snapshot, el int) string {
	extra := ""
	if s.Power > 0 {
		extra = fmt.Sprintf("%.0fW，", s.Power)
	}
	return fmt.Sprintf("%s充电中 %d 分钟，%s已充 %.3f 度，%s（订单 %s）", Tag, el, extra, s.Quantity, money(s.Cost), s.OrderNo)
}

func OverPowerText(s *Snapshot, limit float64) string {
	return fmt.Sprintf("%s功率 %.0fW 达到桩额定 %.0fW —— 实测超过会触发「充电过流」直接断电（11-12 三单都是这么结束的）。把充电器电流降一档（订单 %s）", Tag, s.Power, limit, s.OrderNo)
}

func IdleText(s *Snapshot) string {
	return fmt.Sprintf("%s已计费但没充上电：订单 %s 功率 0W，已过 %d 分钟。检查充电器有没有插好/被拔，否则白占着订单", Tag, s.OrderNo, ElapsedMinutes(s, time.Now().Unix()))
}

func FreeEndText(s *Snapshot, free float64) string {
	return fmt.Sprintf("%s免费 %g 分钟已过：之后服务费按功率档计（当前 %.0fW，约 1.0~1.4 元/时）。订单 %s", Tag, free, s.Power, s.OrderNo)
}

// WatchState 充电啦监听状态（落盘，重启不重推）。
type WatchState struct {
	Active           *bool  `json:"active"`
	OrderNo          string `json:"order_no"`
	OrderID          string `json:"order_id"`
	StartedAt        int64  `json:"started_at"`
	NoloadAlerted    bool   `json:"noload_alerted"`
	OverPowerAlerted bool   `json:"over_power_alerted"`
	FreeWarned       bool   `json:"free_warned"`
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
	st.NoloadAlerted, st.OverPowerAlerted, st.FreeWarned = false, false, false
}

// WatchOptions 充电啦监听/自动停参数（默认对齐 chargeland_watch.py）。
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

// ReadBatterySOC 读 battery.csv 最后一行的 soc/current（超过 maxAge 秒返回 ok=false）。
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

// StopReason 自动停判据（对齐 chargeland_watch.stop_reason）：SOC 上限 / 时长上限 / 费用上限。
func StopReason(s *Snapshot, el int, o WatchOptions, batSoc float64, hasBat bool) string {
	if o.NoAutoStop {
		return ""
	}
	if o.SocCap > 0 && hasBat && batSoc >= o.SocCap {
		return fmt.Sprintf("电池 SOC %g%% ≥ %g%%（%.1fA；桩端 %.0fW）", batSoc, o.SocCap, s.Current, s.Power)
	}
	if o.MaxMinutes > 0 && el >= 0 && float64(el) >= o.MaxMinutes {
		return fmt.Sprintf("已充 %d 分钟 ≥ 上限 %g 分钟", el, o.MaxMinutes)
	}
	if o.MaxCost > 0 && s.Cost >= o.MaxCost {
		return fmt.Sprintf("费用 %s ≥ 上限 %s", money(s.Cost), money(o.MaxCost))
	}
	return ""
}
