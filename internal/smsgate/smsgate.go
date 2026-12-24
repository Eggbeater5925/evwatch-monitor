// Package smsgate is a Go port of evwatch/smsgate.py: a per-phone-number,
// cross-process SMS code send throttle (same number across Xiaohua and Tower).
package smsgate

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const GapSeconds = 600
const BlockSeconds = 1800

func DefaultPath() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		d = os.TempDir()
	}
	return filepath.Join(d, "evwatch", ".sms_gate.json")
}

type record struct {
	SentAt       float64 `json:"sent_at,omitempty"`
	BlockedUntil float64 `json:"blocked_until,omitempty"`
	Count        int     `json:"count,omitempty"`
	Reason       string  `json:"reason,omitempty"`
}

func key(mobile string) string {
	var b strings.Builder
	for _, r := range mobile {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	s := b.String()
	if len(s) > 8 {
		return s[len(s)-8:]
	}
	return s
}

func load(path string) map[string]record {
	m := map[string]record{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}
func save(path string, m map[string]record) {
	if b, err := json.Marshal(m); err == nil {
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, b, 0o644)
	}
}

func Remaining(mobile string) int { return RemainingAt(DefaultPath(), mobile, time.Now()) }
func RemainingAt(path, mobile string, now time.Time) int {
	r := load(path)[key(mobile)]
	until := r.SentAt + float64(GapSeconds)
	if r.BlockedUntil > until {
		until = r.BlockedUntil
	}
	left := until - float64(now.Unix())
	if left <= 0 {
		return 0
	}
	return int(left) + 1
}
func Allow(mobile string) (bool, int) { left := Remaining(mobile); return left == 0, left }
func AllowAt(path, mobile string, now time.Time) (bool, int) {
	left := RemainingAt(path, mobile, now)
	return left == 0, left
}

func Record(mobile string) { RecordAt(DefaultPath(), mobile, time.Now()) }
func RecordAt(path, mobile string, now time.Time) {
	m := load(path)
	k := key(mobile)
	r := m[k]
	r.SentAt = float64(now.Unix())
	r.Count++
	m[k] = r
	save(path, m)
}
func Block(mobile string, seconds int, reason string) {
	BlockAt(DefaultPath(), mobile, seconds, reason, time.Now())
}
func BlockAt(path, mobile string, seconds int, reason string, now time.Time) {
	if seconds == 0 {
		seconds = BlockSeconds
	}
	m := load(path)
	k := key(mobile)
	r := m[k]
	r.BlockedUntil = float64(now.Add(time.Duration(seconds) * time.Second).Unix())
	r.Reason = reason
	m[k] = r
	save(path, m)
}
func Status(mobile string) string {
	r := load(DefaultPath())[key(mobile)]
	var bits []string
	if r.SentAt > 0 {
		bits = append(bits, "上次发码 "+time.Unix(int64(r.SentAt), 0).Format("01-02 15:04:05"))
	}
	if r.Count > 0 {
		bits = append(bits, fmt.Sprintf("累计 %d 次", r.Count))
	}
	if r.BlockedUntil > 0 {
		bits = append(bits, "限流至 "+time.Unix(int64(r.BlockedUntil), 0).Format("01-02 15:04:05"))
	}
	if left := Remaining(mobile); left > 0 {
		bits = append(bits, fmt.Sprintf("还需等 %d 分 %d 秒", left/60, left%60))
	}
	if len(bits) == 0 {
		return "无记录"
	}
	return strings.Join(bits, "，")
}
