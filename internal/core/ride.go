package core

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/proclock"
)

// 骑行记录（移植自 Gitea 贡献提交 497a539 + 241d4e5 的 RideState）：
// 小哈 BMS 电流放电为负（-6 ~ -35A），静止 0A，待机 -0.1~-0.2A，充电/动能回收为正。
//   - 车启动：current <= -ride_current（默认 2A）
//   - 骑行途中遇到动能回收（charging=true 或正电流）：不立刻截断行程，而是继续保持骑行；
//     若后续恢复放电则清零持续充电计时并无缝续接；仅当连续充电满 ChargeEndHold（默认 180s）
//     且期间无放电，或连续静默满 ride_silence（默认 600s）时，才判定车关闭并结算行程。
//
// 结束时推「本次行驶 HH:MM → HH:MM，共 X 分；电量 s0% → s1%（耗 d%）；耗电 x.xxAh ≈ y.yy 度」。
type RideConfig struct {
	Enabled       bool
	RideCurrent   float64 // 放电电流阈值 A（默认 2.0）
	Silence       int     // 静默秒数（默认 600）
	ChargeEndHold int     // 骑行中连续充电确认停车秒数（默认 180，防动能回收误截断）
}

func RideConfigFromConfig(c *config.Config) RideConfig {
	enabled := true
	cur := 2.0
	sil := 600
	if c != nil {
		if c.Watch.RideEnabled != nil {
			enabled = *c.Watch.RideEnabled
		}
		if c.Watch.RideCurrent > 0 {
			cur = c.Watch.RideCurrent
		}
		if c.Watch.RideSilence > 0 {
			sil = c.Watch.RideSilence
		}
	}
	return RideConfig{Enabled: enabled, RideCurrent: cur, Silence: sil, ChargeEndHold: 180}
}

// RideStatePathFor scopes the in-progress ride state to one battery SN so
// switching the dashboard between 小哈/闪充 never feeds a 85%->70% SOC jump
// from another battery into the same ride. Empty SN keeps the legacy path.
func RideStatePathFor(configDir, batteryNo string) string {
	no := strings.TrimSpace(batteryNo)
	if no == "" {
		return filepath.Join(configDir, "ride_state.json")
	}
	sum := sha1.Sum([]byte(no))
	return filepath.Join(configDir, "ride_state_"+hex.EncodeToString(sum[:6])+".json")
}

type RideState struct {
	Riding      bool    `json:"riding"`
	StartTS     int64   `json:"start_ts,omitempty"`
	StartSOC    float64 `json:"start_soc"`
	StartCap    float64 `json:"start_cap"`
	StartVolt   float64 `json:"start_volt"`
	LastMoveTS  int64   `json:"last_move_ts,omitempty"`
	LastSOC     float64 `json:"last_soc"`
	LastCap     float64 `json:"last_cap"`
	LastVolt    float64 `json:"last_volt"`
	LastSeenTS  int64   `json:"last_seen_ts,omitempty"`
	ChargeSince int64   `json:"charge_since,omitempty"`
	RefTS       int64   `json:"ref_ts,omitempty"`
	RefSOC      float64 `json:"ref_soc,omitempty"`
	RefCap      float64 `json:"ref_cap,omitempty"`
	RefVolt     float64 `json:"ref_volt,omitempty"`
}

func (r *RideState) reset() {
	*r = RideState{}
}

// RideSample 一次小哈 BMS 采样（ts 为采样时间 Unix 秒）。
type RideSample struct {
	TS      int64
	Current float64
	SOC     float64
	Cap     float64 // 剩余容量 Ah（从 XRemain 解析）
	Volt    float64
}

var reNum = regexp.MustCompile(`-?\d+(?:\.\d+)?`)

// ParseAh 从 "17.10Ah" / "17.1" 解析剩余容量数值；失败返回 0。
func ParseAh(v string) float64 {
	m := reNum.FindString(strings.TrimSpace(v))
	if m == "" {
		return 0
	}
	f, err := strconv.ParseFloat(m, 64)
	if err != nil {
		return 0
	}
	return f
}

// RideDurText 将秒数格式化为可读时长（如 "25 分 10 秒"、"1 小时 12 分"）。
func RideDurText(sec int64) string {
	if sec < 0 {
		sec = 0
	}
	h := sec / 3600
	m := sec % 3600 / 60
	s := sec % 60
	if h > 0 {
		return fmt.Sprintf("%d 小时 %d 分", h, m)
	}
	if m > 0 {
		return fmt.Sprintf("%d 分 %d 秒", m, s)
	}
	return fmt.Sprintf("%d 秒", s)
}

func rideDurText(sec int64) string {
	return RideDurText(sec)
}

// RideRecord 一条已完成的骑行记录（用于持久化展示与统计）。
type RideRecord struct {
	ID        int64   `json:"id,omitempty"`
	StartTS   int64   `json:"start_ts"`
	EndTS     int64   `json:"end_ts"`
	Duration  int64   `json:"duration_sec"`
	StartSOC  float64 `json:"start_soc"`
	EndSOC    float64 `json:"end_soc"`
	StartCap  float64 `json:"start_cap"`
	EndCap    float64 `json:"end_cap"`
	StartVolt float64 `json:"start_volt"`
	EndVolt   float64 `json:"end_volt"`
	UsedAh    float64 `json:"used_ah"`
	UsedKWh   float64 `json:"used_kwh"`
	BatteryNo string  `json:"battery_no,omitempty"`
}

// RideRecordFromState 由结束时的 RideState 计算一条 RideRecord。
func RideRecordFromState(r RideState) RideRecord {
	secs := r.LastMoveTS - r.StartTS
	if secs < 0 {
		secs = 0
	}
	var usedAh, usedKWh float64
	if r.StartCap > 0 && r.LastCap > 0 {
		usedAh = math.Abs(r.StartCap - r.LastCap)
		if r.StartVolt > 0 && r.LastVolt > 0 {
			usedKWh = usedAh * (r.StartVolt + r.LastVolt) / 2 / 1000
		}
	}
	return RideRecord{
		StartTS:   r.StartTS,
		EndTS:     r.LastMoveTS,
		Duration:  secs,
		StartSOC:  r.StartSOC,
		EndSOC:    r.LastSOC,
		StartCap:  r.StartCap,
		EndCap:    r.LastCap,
		StartVolt: r.StartVolt,
		EndVolt:   r.LastVolt,
		UsedAh:    usedAh,
		UsedKWh:   usedKWh,
	}
}

// RideEndText 本次行驶汇总文案（移植 ride_end_text）。
func RideEndText(r RideState) string {
	secs := r.LastMoveTS - r.StartTS
	if secs < 0 {
		secs = 0
	}
	bits := []string{fmt.Sprintf("本次行驶 %s → %s，共 %s",
		time.Unix(r.StartTS, 0).Format("15:04"), time.Unix(r.LastMoveTS, 0).Format("15:04"), rideDurText(secs))}
	d := r.StartSOC - r.LastSOC
	verb := "耗"
	if d < 0 {
		verb = "增"
	}
	bits = append(bits, fmt.Sprintf("电量 %s%% → %s%%（%s %s%%）", fmtPct(r.StartSOC), fmtPct(r.LastSOC), verb, fmtPct(math.Abs(d))))
	if r.StartCap > 0 && r.LastCap > 0 {
		dah := math.Abs(r.StartCap - r.LastCap)
		line := fmt.Sprintf("耗电 %.2fAh", dah)
		if r.StartVolt > 0 && r.LastVolt > 0 {
			wh := dah * (r.StartVolt + r.LastVolt) / 2
			line += fmt.Sprintf(" ≈ %.2f 度", wh/1000)
		}
		bits = append(bits, line)
	}
	return "【电池】" + strings.Join(bits, "；")
}

func fmtPct(f float64) string {
	if math.Abs(f-math.Round(f)) < 0.05 {
		return strconv.FormatFloat(math.Round(f), 'f', 0, 64)
	}
	return strconv.FormatFloat(f, 'f', 1, 64)
}

var rideMu sync.Mutex

// RideTracker 负责读取/保存 RideState，并跨进程加锁（GUI 与 daemon 共用一份状态文件）。
type RideTracker struct {
	Path string
	Cfg  RideConfig
}

func NewRideTracker(path string, cfg RideConfig) *RideTracker {
	return &RideTracker{Path: path, Cfg: cfg}
}

func rideLoad(path string) RideState {
	var st RideState
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func rideSave(path string, st RideState) {
	if path == "" {
		return
	}
	b, err := json.Marshal(st)
	if err != nil {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	tmp := path + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, path)
	}
}

// LoadRideState 读取当前骑行状态（供 GUI 展示「正在骑行中」）。
func LoadRideState(path string) RideState {
	if path == "" {
		return RideState{}
	}
	rideMu.Lock()
	defer rideMu.Unlock()
	return rideLoad(path)
}

// Feed 喂一次快照，返回要推送的消息（通常为空；车关闭时一条）。
// charging 为「已确认的充电状态」（防抖后）。
func (t *RideTracker) Feed(s RideSample, charging bool) []string {
	msgs, _ := t.FeedResult(s, charging)
	return msgs
}

func stepRideState(st *RideState, s RideSample, charging bool, cfg RideConfig) (bool, RideRecord) {
	now := s.TS
	if now == 0 {
		now = time.Now().Unix()
	}
	chargeHold := cfg.ChargeEndHold
	if chargeHold <= 0 {
		chargeHold = 180
	}
	if cfg.Silence > 0 && chargeHold > cfg.Silence {
		chargeHold = cfg.Silence
	}

	move := s.Current <= -cfg.RideCurrent
	if move {
		if !st.Riding {
			st.Riding = true
			if st.RefTS > 0 && now-st.RefTS <= 600 && st.RefSOC > s.SOC {
				st.StartTS, st.StartSOC, st.StartCap, st.StartVolt = st.RefTS, st.RefSOC, st.RefCap, st.RefVolt
			} else {
				st.StartTS, st.StartSOC, st.StartCap, st.StartVolt = now, s.SOC, s.Cap, s.Volt
			}
		}
		st.LastMoveTS, st.LastSOC, st.LastCap, st.LastVolt = now, s.SOC, s.Cap, s.Volt
		st.LastSeenTS = now
		st.ChargeSince = 0
		return false, RideRecord{}
	}
	if !st.Riding {
		if charging || s.Current >= cfg.RideCurrent || st.RefTS == 0 || s.SOC > st.RefSOC || now-st.RefTS > 900 {
			st.RefTS, st.RefSOC, st.RefCap, st.RefVolt = now, s.SOC, s.Cap, s.Volt
			return false, RideRecord{}
		}
		socDrop := st.RefSOC - s.SOC
		capDrop := 0.0
		if st.RefCap > 0 && s.Cap > 0 {
			capDrop = st.RefCap - s.Cap
		}
		weakDischarge := s.Current <= -0.5 && (socDrop >= 1.0 || capDrop >= 0.2)
		fastDrop := s.Current <= 0 && now-st.RefTS <= 600 && (socDrop >= 2.0 || capDrop >= 0.3)
		if weakDischarge || fastDrop {
			st.Riding = true
			if now-st.RefTS <= 600 {
				st.StartTS, st.StartSOC, st.StartCap, st.StartVolt = st.RefTS, st.RefSOC, st.RefCap, st.RefVolt
			} else {
				st.StartTS, st.StartSOC, st.StartCap, st.StartVolt = now, s.SOC, s.Cap, s.Volt
			}
			st.LastMoveTS, st.LastSOC, st.LastCap, st.LastVolt = now, s.SOC, s.Cap, s.Volt
			st.LastSeenTS = now
			st.ChargeSince = 0
		}
		return false, RideRecord{}
	}
	if st.Riding {
		if charging || s.Current >= cfg.RideCurrent {
			st.LastSeenTS = now
			if st.ChargeSince == 0 {
				st.ChargeSince = now
			}
			if now-st.ChargeSince >= int64(chargeHold) {
				var rec RideRecord
				ended := st.StartTS > 0 && st.LastMoveTS > 0
				if ended {
					rec = RideRecordFromState(*st)
				}
				st.reset()
				return ended, rec
			}
			return false, RideRecord{}
		}
		socDrop := st.LastSOC - s.SOC
		capDrop := 0.0
		if st.LastCap > 0 && s.Cap > 0 {
			capDrop = st.LastCap - s.Cap
		}
		if (s.Current <= -0.5 && (socDrop >= 1.0 || capDrop >= 0.2)) || (s.Current <= 0 && (socDrop >= 2.0 || capDrop >= 0.3)) {
			st.LastMoveTS, st.LastSOC, st.LastCap, st.LastVolt = now, s.SOC, s.Cap, s.Volt
			st.LastSeenTS = now
			st.ChargeSince = 0
			return false, RideRecord{}
		}
		st.ChargeSince = 0
		idle := now - st.LastSeenTS
		if idle >= int64(cfg.Silence) {
			var rec RideRecord
			ended := st.StartTS > 0 && st.LastMoveTS > 0
			if ended {
				rec = RideRecordFromState(*st)
			}
			st.reset()
			return ended, rec
		}
	}
	return false, RideRecord{}
}

// FeedResult 喂一次快照，除返回推送消息外，若本次骑行刚结束还返回对应的 RideRecord。
func (t *RideTracker) FeedResult(s RideSample, charging bool) ([]string, *RideRecord) {
	if !t.Cfg.Enabled {
		return nil, nil
	}
	rideMu.Lock()
	defer rideMu.Unlock()

	var unlock func()
	if t.Path != "" {
		if rel, err := proclock.Lock(t.Path+".lock", 4*time.Second); err == nil {
			unlock = rel
		}
	}
	if unlock != nil {
		defer unlock()
	}

	st := rideLoad(t.Path)
	out := []string{}
	var rec *RideRecord
	snapBefore := st
	if ended, r := stepRideState(&st, s, charging, t.Cfg); ended {
		out = append(out, RideEndText(snapBefore))
		rec = &r
	}
	rideSave(t.Path, st)
	return out, rec
}

func (t *RideTracker) finishLocked(shouldEnd func(st *RideState) bool) ([]string, *RideRecord) {
	if !t.Cfg.Enabled {
		return nil, nil
	}
	rideMu.Lock()
	defer rideMu.Unlock()

	var unlock func()
	if t.Path != "" {
		if rel, err := proclock.Lock(t.Path+".lock", 4*time.Second); err == nil {
			unlock = rel
		}
	}
	if unlock != nil {
		defer unlock()
	}

	st := rideLoad(t.Path)
	if !st.Riding || st.StartTS <= 0 || st.LastMoveTS <= 0 || !shouldEnd(&st) {
		return nil, nil
	}
	rec := RideRecordFromState(st)
	msg := RideEndText(st)
	st.reset()
	rideSave(t.Path, st)
	return []string{msg}, &rec
}

// FinishIfIdle 若当前处于骑行中且距上次观测已超过 Silence 静默阈值（例如电池离线/休眠导致无新采样），则按最后放电时刻结算。
func (t *RideTracker) FinishIfIdle(now int64) ([]string, *RideRecord) {
	if now == 0 {
		now = time.Now().Unix()
	}
	silence := int64(t.Cfg.Silence)
	if silence <= 0 {
		silence = 600
	}
	return t.finishLocked(func(st *RideState) bool {
		ref := st.LastSeenTS
		if ref <= 0 {
			ref = st.LastMoveTS
		}
		return ref > 0 && now-ref >= silence
	})
}

// FinishNow 立即手动结算当前进行中的骑行并重置状态。
func (t *RideTracker) FinishNow() ([]string, *RideRecord) {
	return t.finishLocked(func(*RideState) bool { return true })
}

// RideHistorySample 历史采样与充电状态（供 ExtractRidesFromSamples 批量提取骑行记录）。
type RideHistorySample struct {
	Sample    RideSample
	Charging  bool
	BatteryNo string
}

// ExtractRidesFromSamples 从按时间升序排列的历史采样中按电池分组提取已完成的骑行记录。
func ExtractRidesFromSamples(samples []RideHistorySample, cfg RideConfig) []RideRecord {
	if cfg.RideCurrent <= 0 {
		cfg.RideCurrent = 2.0
	}
	if cfg.Silence <= 0 {
		cfg.Silence = 600
	}
	states := map[string]*RideState{}
	var out []RideRecord
	for _, item := range samples {
		if item.Sample.TS == 0 {
			continue
		}
		no := strings.TrimSpace(item.BatteryNo)
		st := states[no]
		if st == nil {
			st = &RideState{}
			states[no] = st
		}
		if ended, r := stepRideState(st, item.Sample, item.Charging, cfg); ended {
			r.BatteryNo = no
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].StartTS < out[j].StartTS
	})
	return out
}
