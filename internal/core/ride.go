package core

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/proclock"
)

// 骑行记录（移植自 Gitea 贡献提交 497a539 + 241d4e5 的 RideState）：
// 小哈 BMS 电流放电为负（-6 ~ -35A），静止 0A，待机 -0.1~-0.2A，充电为正。
//   - 车启动：current <= -ride_current（默认 2A）
//   - 车关闭：连续 ride_silence（默认 600s）没再放电，或充电状态确认（防抖后）
//
// 结束时推「本次行驶 HH:MM → HH:MM，共 X 分；电量 s0% → s1%（耗 d%）；耗电 x.xxAh ≈ y.yy 度」。
type RideConfig struct {
	Enabled     bool
	RideCurrent float64 // 放电电流阈值 A（默认 2.0）
	Silence     int     // 静默秒数（默认 600）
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
	return RideConfig{Enabled: enabled, RideCurrent: cur, Silence: sil}
}

type RideState struct {
	Riding     bool    `json:"riding"`
	StartTS    int64   `json:"start_ts,omitempty"`
	StartSOC   float64 `json:"start_soc"`
	StartCap   float64 `json:"start_cap"`
	StartVolt  float64 `json:"start_volt"`
	LastMoveTS int64   `json:"last_move_ts,omitempty"`
	LastSOC    float64 `json:"last_soc"`
	LastCap    float64 `json:"last_cap"`
	LastVolt   float64 `json:"last_volt"`
	LastSeenTS int64   `json:"last_seen_ts,omitempty"`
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

func rideDurText(sec int64) string {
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

// Feed 喂一次快照，返回要推送的消息（通常为空；车关闭时一条）。
// charging 为「已确认的充电状态」（防抖后）。
func (t *RideTracker) Feed(s RideSample, charging bool) []string {
	if !t.Cfg.Enabled {
		return nil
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
	now := s.TS
	if now == 0 {
		now = time.Now().Unix()
	}
	move := s.Current <= -t.Cfg.RideCurrent
	if move {
		if !st.Riding {
			st.Riding = true
			st.StartTS, st.StartSOC, st.StartCap, st.StartVolt = now, s.SOC, s.Cap, s.Volt
		}
		st.LastMoveTS, st.LastSOC, st.LastCap, st.LastVolt = now, s.SOC, s.Cap, s.Volt
		st.LastSeenTS = now
	} else if st.Riding {
		idle := now - st.LastSeenTS
		if charging || idle >= int64(t.Cfg.Silence) {
			if st.StartTS > 0 && st.LastMoveTS > 0 {
				out = append(out, RideEndText(st))
			}
			st.reset()
		}
	}
	rideSave(t.Path, st)
	return out
}
