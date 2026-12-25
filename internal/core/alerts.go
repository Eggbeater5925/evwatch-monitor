package core

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/proclock"
)

// AlertState 充电告警状态（充电起止、起始电量、本次里程碑与低电锁存）。
type AlertState struct {
	HasPrev     bool  `json:"has_prev"`
	Charging    bool  `json:"charging"`
	LastSoc     int   `json:"last_soc"`
	ChargeStart int64 `json:"charge_start"` // 本次充电开始时间（Unix 毫秒）
	StartSoc    int   `json:"start_soc"`    // 本次充电开始时的 SOC %
	Fired       []int `json:"fired_milestones,omitempty"`
	LowFired    bool  `json:"low_fired"`

	// 充电状态防抖（a735db6 移植）：连续 PendN 次同结果且持续 FlipHold 秒才认翻转。
	PendHas      bool  `json:"pend_has,omitempty"`
	PendCharging bool  `json:"pend_charging,omitempty"`
	PendN        int   `json:"pend_n,omitempty"`
	PendSince    int64 `json:"pend_since,omitempty"`
}

type AlertEngine struct {
	State      AlertState
	Path       string
	Milestones []int
	LowPercent int
	Now        func() time.Time
}

// AlertRules 告警推送规则（各开关与阈值，GUI 与后台 daemon 共用同一份解析结果）。
type AlertRules struct {
	Start        bool
	End          bool
	Milestones   bool
	Low          bool
	LowPercent   int
	MilestoneSet []int
	// 充电状态翻转防抖：连续 FlipConfirm 次同结果且持续 FlipHold 秒才认翻转。
	// FlipConfirm<=1 或 FlipHold<=0 时关闭防抖（立即生效，兼容旧行为）。
	FlipConfirm int
	FlipHold    int
}

func boolOrDefault(p *bool, def bool) bool {
	if p == nil {
		return def
	}
	return *p
}

// ParseMilestoneCSV 解析 "80,90,100" 为用户自定义里程碑列表（排序去重，范围 1~100）。
func ParseMilestoneCSV(raw string) []int {
	seen := map[int]bool{}
	var out []int
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(strings.TrimSuffix(part, "%"))
		if part == "" {
			continue
		}
		v, err := strconv.Atoi(part)
		if err != nil || v < 1 || v > 100 || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	if len(out) == 0 {
		return nil
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j] < out[i] {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

// ResolveAlertRules 从统一配置解析告警规则：Rules 覆盖优先，其次兼容 watch.low_percent / milestones。
func ResolveAlertRules(c *config.Config) AlertRules {
	low := 20
	if c.Watch.LowPercent > 0 && c.Watch.LowPercent <= 95 {
		low = c.Watch.LowPercent
	}
	miles := []int{80, 90, 100}
	if len(c.Watch.Milestones) > 0 {
		seen := map[int]bool{}
		ms := []int{}
		for _, m := range c.Watch.Milestones {
			if m >= 1 && m <= 100 && !seen[m] {
				seen[m] = true
				ms = append(ms, m)
			}
		}
		if len(ms) > 0 {
			for i := 0; i < len(ms); i++ {
				for j := i + 1; j < len(ms); j++ {
					if ms[j] < ms[i] {
						ms[i], ms[j] = ms[j], ms[i]
					}
				}
			}
			miles = ms
		}
	}
	r := c.Notify.Rules
	if r.LowPercent > 0 && r.LowPercent <= 95 {
		low = r.LowPercent
	}
	if ms := ParseMilestoneCSV(r.MilestoneCSV); len(ms) > 0 {
		miles = ms
	}
	flipConfirm, flipHold := 2, 180
	if c.Watch.FlipConfirm > 0 {
		flipConfirm = c.Watch.FlipConfirm
	}
	if c.Watch.FlipHold > 0 {
		flipHold = c.Watch.FlipHold
	}
	return AlertRules{
		Start:        boolOrDefault(r.Start, true),
		End:          boolOrDefault(r.End, true),
		Milestones:   boolOrDefault(r.Milestones, true),
		Low:          boolOrDefault(r.Low, true),
		LowPercent:   low,
		MilestoneSet: miles,
		FlipConfirm:  flipConfirm,
		FlipHold:     flipHold,
	}
}

func NewAlertEngine(path string, milestones []int, lowPercent int) *AlertEngine {
	e := &AlertEngine{Path: path, Milestones: milestones, LowPercent: lowPercent, Now: time.Now}
	if e.LowPercent == 0 {
		e.LowPercent = 20
	}
	if len(e.Milestones) == 0 {
		e.Milestones = []int{80, 90, 100}
	}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &e.State)
	}
	if e.State.LastSoc == 0 {
		e.State.LastSoc = -1
	}
	return e
}

func (e *AlertEngine) save() {
	if e.Path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(e.Path), 0o755)
	if b, err := json.Marshal(e.State); err == nil {
		tmp := e.Path + ".tmp"
		if err := os.WriteFile(tmp, b, 0o600); err == nil {
			_ = os.Rename(tmp, e.Path)
		}
	}
}

// AlertSample 一次电池采样（用于拼出直观的多行推送内容）。
type AlertSample struct {
	Name       string // 展示名称（建议传别名，避免把长编号发到外部群）
	BatteryNo  string
	Volt       float64
	SOC        float64
	Current    float64
	ChargeStat int
	Charging   bool
	Remain     string
	Endurance  string
	CapacityAh float64
	EnvTemp    float64
	MosTemp    float64
	HasTemp    bool
	TS         time.Time
}

func (s AlertSample) label() string {
	if strings.TrimSpace(s.Name) != "" {
		return s.Name
	}
	if s.BatteryNo != "" {
		return s.BatteryNo
	}
	return "当前电池"
}

func (s AlertSample) tsOrNow() time.Time {
	if !s.TS.IsZero() {
		return s.TS
	}
	return time.Now()
}

func socText(soc float64) string {
	if math.Abs(soc-math.Round(soc)) < 0.01 {
		return fmt.Sprintf("%.0f%%", soc)
	}
	return fmt.Sprintf("%.1f%%", soc)
}

func chargeStateWord(st int) string {
	switch st {
	case 1:
		return "正在充电"
	case -1:
		return "已断电"
	default:
		return "未充电"
	}
}

func absf(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

// sampleDetailLines 拼出带电压/电流/功率/温度/剩余/续航的分行信息。
func sampleDetailLines(s AlertSample) []string {
	l1 := fmt.Sprintf("电量：%s  ·  电压：%.2f V", socText(s.SOC), s.Volt)
	cur := absf(s.Current)
	l2 := fmt.Sprintf("电流：%.2f A", cur)
	if cur >= 0.05 && s.Volt > 0 {
		l2 += fmt.Sprintf("  ·  功率：%.0f W", s.Volt*cur)
	}
	if s.HasTemp {
		l2 += fmt.Sprintf("  ·  温度：环境 %.0f℃ / MOS %.0f℃", s.EnvTemp, s.MosTemp)
	}
	out := []string{l1, l2}
	if s.Remain != "" || s.Endurance != "" {
		parts := []string{}
		if s.Remain != "" {
			parts = append(parts, "剩余 "+s.Remain)
		}
		if s.Endurance != "" {
			parts = append(parts, "续航 "+s.Endurance)
		}
		out = append(out, "剩余与续航："+strings.Join(parts, "  ·  "))
	}
	return out
}

// EstimateFullMinutes 估算距离充满还需多少分钟（current < 0.3A 或已满时不估，避免失真）。
func EstimateFullMinutes(soc, current, capacityAh float64) (int, bool) {
	if current < 0.3 || soc >= 100 {
		return 0, false
	}
	if capacityAh <= 0 {
		capacityAh = 45
	}
	remainAh := capacityAh * (100 - soc) / 100
	mins := int(math.Round(remainAh / current * 60))
	if mins < 1 {
		mins = 1
	}
	if mins > 24*60 {
		return 0, false
	}
	return mins, true
}

func durationCN(mins int) string {
	if mins < 1 {
		return "不足 1 分钟"
	}
	h, m := mins/60, mins%60
	if h == 0 {
		return fmt.Sprintf("%d 分钟", m)
	}
	if m == 0 {
		return fmt.Sprintf("%d 小时", h)
	}
	return fmt.Sprintf("%d 小时 %d 分钟", h, m)
}

func etaLine(s AlertSample) string {
	mins, ok := EstimateFullMinutes(s.SOC, absf(s.Current), s.CapacityAh)
	if !ok {
		return ""
	}
	return fmt.Sprintf("预计：还需约 %s充满（约 %s 充满）", durationCN(mins), s.tsOrNow().Add(time.Duration(mins)*time.Minute).Format("15:04"))
}

// FormatStartNotice 开始充电：带 ETA 与关键实时指标，一眼看清多久充满。
func FormatStartNotice(s AlertSample) string {
	lines := []string{fmt.Sprintf("【电池开始充电】%s", s.label())}
	lines = append(lines, sampleDetailLines(s)...)
	if e := etaLine(s); e != "" {
		lines = append(lines, e)
	} else {
		lines = append(lines, "预计：电流较小或接近满电，暂不估算充满时间")
	}
	return strings.Join(lines, "\n")
}

// FormatEndNotice 充电结束/断电：起始% → 当前%、本次时长，并提示非满中断自查插座/桩。
func FormatEndNotice(s AlertSample, startSoc, minutes int) string {
	lines := []string{fmt.Sprintf("【电池充电结束】%s", s.label())}
	progress := fmt.Sprintf("当前电量：%s（%s）", socText(s.SOC), chargeStateWord(s.ChargeStat))
	if startSoc >= 0 && startSoc != int(math.Round(s.SOC)) {
		progress = fmt.Sprintf("本次电量：%d%% → %s（%s）", startSoc, socText(s.SOC), chargeStateWord(s.ChargeStat))
	}
	if minutes > 0 {
		progress += fmt.Sprintf("  ·  用时约 %s", durationCN(minutes))
	}
	lines = append(lines, progress)
	if s.Volt > 0 {
		lines = append(lines, fmt.Sprintf("当前电压：%.2f V", s.Volt))
	}
	if s.SOC < 98 {
		lines = append(lines, "提示：电量未满即停止，若非手动断电请检查插座、充电器或桩侧订单是否异常结束")
	}
	return strings.Join(lines, "\n")
}

// FormatMilestoneNotice 里程碑 / 已充满文案。
func FormatMilestoneNotice(s AlertSample, milestone, minutes int) string {
	head := "【电池充电进度】"
	if milestone >= 100 {
		head = "【电池已充满】"
	}
	lines := []string{fmt.Sprintf("%s%s", head, s.label())}
	row := fmt.Sprintf("当前电量：%s（达成 %d%% 里程碑）", socText(s.SOC), milestone)
	if milestone >= 100 {
		row = fmt.Sprintf("当前电量：%s", socText(s.SOC))
	}
	if minutes > 0 {
		row += fmt.Sprintf("  ·  本次已充约 %s", durationCN(minutes))
	}
	lines = append(lines, row, sampleDetailLines(s)[1])
	if milestone < 100 {
		if e := etaLine(s); e != "" {
			lines = append(lines, e)
		}
	}
	return strings.Join(lines, "\n")
}

// FormatLowNotice 低电量告警。
func FormatLowNotice(s AlertSample, lowPercent int) string {
	lines := []string{
		fmt.Sprintf("【电池低电量】%s", s.label()),
		fmt.Sprintf("当前状态：%s  ·  提醒阈值：%d%%", chargeStateWord(s.ChargeStat), lowPercent),
	}
	lines = append(lines, sampleDetailLines(s)...)
	lines = append(lines, "建议：尽快安排充电，避免骑行中途亏电")
	return strings.Join(lines, "\n")
}

func FormatTailgFullNotice(volt float64, reason string) string {
	return strings.Join([]string{
		"【台铃已充满】整车电压策略判定",
		fmt.Sprintf("当前电压：%.2f V", volt),
		"判据：" + reason,
	}, "\n")
}

func FormatTailgStartNotice(volt float64) string {
	return strings.Join([]string{
		"【台铃开始充电】整车电压在上升",
		fmt.Sprintf("当前电压：%.2f V", volt),
	}, "\n")
}

var alertStateMu sync.Mutex

// Evaluate 兼容旧签名：按引擎自带里程碑和低电阈值评估（无丰富电流/温度指标时只显示电压与 SOC）。
func (e *AlertEngine) Evaluate(batteryNo string, soc int, charging bool) []string {
	cs := 0
	if charging {
		cs = 1
	}
	rules := AlertRules{Start: true, End: true, Milestones: true, Low: true, LowPercent: e.LowPercent, MilestoneSet: append([]int(nil), e.Milestones...)}
	// 兼容旧签名：无时间戳序列，关闭防抖（立即生效）
	rules.FlipConfirm = 1
	return e.EvaluateWith(AlertSample{BatteryNo: batteryNo, SOC: float64(soc), Charging: charging, ChargeStat: cs}, rules, "")
}

// EvaluateWith 按规则与采样评估；传入共享文件路径时（为空则用 e.Path），在跨进程文件锁内
// 先重读最新磁盘状态再评估落盘，确保 GUI 与后台 daemon 对同一次事件只推一次。
func (e *AlertEngine) EvaluateWith(s AlertSample, rules AlertRules, sharedPath string) []string {
	alertStateMu.Lock()
	defer alertStateMu.Unlock()

	path := sharedPath
	if path == "" {
		path = e.Path
	}
	var unlock func()
	if path != "" {
		rel, err := proclock.Lock(path+".lock", 4*time.Second)
		if err == nil {
			unlock = rel
		}
	}
	defer func() {
		if unlock != nil {
			unlock()
		}
	}()

	if path != "" {
		if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
			var disk AlertState
			if json.Unmarshal(b, &disk) == nil {
				e.State = disk
			}
		}
	}

	nowT := s.TS
	if nowT.IsZero() {
		if e.Now != nil {
			nowT = e.Now()
		} else {
			nowT = time.Now()
		}
		nowT = nowT.Truncate(0)
	}
	s.TS = nowT
	nowMs := nowT.UnixMilli()
	socInt := int(math.Round(s.SOC))
	st := &e.State
	var msgs []string

	isFirst := !st.HasPrev

	// 充电状态防抖：raw 是 BMS 原始判定，effCharging 是防抖后采用的状态。
	// 连续 FlipConfirm 次同结果、且首次出现后持续 FlipHold 秒，才认作翻转（对齐 Python a735db6）。
	effCharging := s.Charging
	if !isFirst && rules.FlipConfirm > 1 {
		if s.Charging == st.Charging {
			st.PendHas, st.PendN = false, 0
		} else {
			if st.PendHas && st.PendCharging == s.Charging {
				st.PendN++
			} else {
				st.PendHas, st.PendCharging, st.PendN, st.PendSince = true, s.Charging, 1, nowT.Unix()
			}
			held := nowT.Unix()-st.PendSince >= int64(rules.FlipHold)
			if st.PendN >= rules.FlipConfirm && held {
				effCharging = s.Charging
			} else {
				effCharging = st.Charging
			}
		}
	}

	justStarted := false
	if isFirst {
		// 首次观测只记录基线，不因打开软件或重启服务误推一次“开始充电/里程碑”
		st.HasPrev, st.Charging, st.LastSoc = true, effCharging, socInt
		if effCharging {
			st.ChargeStart, st.StartSoc = nowMs, socInt
		}
	} else if st.Charging != effCharging {
		if effCharging {
			justStarted = true
			st.ChargeStart, st.StartSoc = nowMs, socInt
			// 已经越过的里程碑直接标成已推，否则一开充就补一条「已充到 82%（本次充电约 0 分钟）」
			pre := make([]int, 0, len(rules.MilestoneSet))
			for _, m := range rules.MilestoneSet {
				if s.SOC >= float64(m) {
					pre = append(pre, m)
				}
			}
			st.Fired = pre
			st.LowFired = false
			if rules.Start {
				msgs = append(msgs, FormatStartNotice(s))
			}
		} else {
			mins := 0
			if st.ChargeStart > 0 {
				mins = int((nowMs - st.ChargeStart) / 60000)
			}
			startSoc := st.StartSoc
			if startSoc == 0 {
				startSoc = st.LastSoc
			}
			st.LowFired = false
			st.ChargeStart = 0
			if rules.End {
				msgs = append(msgs, FormatEndNotice(s, startSoc, mins))
			}
		}
	}

	if rules.Milestones && len(rules.MilestoneSet) > 0 && !isFirst {
		fired := map[int]bool{}
		for _, m := range st.Fired {
			fired[m] = true
		}
		var newly []int
		for _, m := range rules.MilestoneSet {
			if s.SOC >= float64(m) && !fired[m] {
				newly = append(newly, m)
			}
		}
		if len(newly) > 0 {
			top := newly[len(newly)-1]
			maxM := rules.MilestoneSet[len(rules.MilestoneSet)-1]
			shouldPush := (effCharging && (st.LastSoc < top || justStarted)) || (!effCharging && top == maxM)
			if shouldPush {
				mins := 0
				if st.ChargeStart > 0 {
					mins = int((nowMs - st.ChargeStart) / 60000)
				}
				msgs = append(msgs, FormatMilestoneNotice(s, top, mins))
			}
			// 无论该开关/是否应推送，都记录已达成的里程碑档位，避免后续重复触发
			st.Fired = append(st.Fired, newly...)
		}
	}

	if rules.LowPercent > 0 {
		if !st.LowFired && !effCharging && s.SOC <= float64(rules.LowPercent) {
			if rules.Low {
				msgs = append(msgs, FormatLowNotice(s, rules.LowPercent))
			}
			st.LowFired = true
		} else if st.LowFired && s.SOC > float64(rules.LowPercent+5) {
			st.LowFired = false
		}
	}

	st.Charging, st.LastSoc = effCharging, socInt
	e.save()
	return msgs
}
