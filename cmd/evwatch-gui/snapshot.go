package main

import (
	"os"
	"path/filepath"
)

// snapshot is the dashboard's state: the newest reading of each source and
// the voltage difference between them. It is a comparable value so it can
// live in one ui.Signal.
type snapshot struct {
	OK  bool
	Err string

	// 小哈智电 snapshot
	XVolt       float64
	XSOC        float64
	XCurrent    float64
	XChargeStat int
	XRemain     string
	XEndurance  string
	XBatteryNo  string
	XReport     string
	// Extended fields for BMS sources whose native state differs from xiaoha
	// (currently 闪充智行 sczx). Zero values keep old snapshots compatible.
	XSource     string
	XStatusRaw  int
	XStatusText string
	XOnline     bool
	XUploadUnix int64
	XBatteryID  int64
	XBmsSn      string
	XProviderID int
	XBmsType    int

	// 台铃 snapshot
	TVolt  float64
	TTime  string
	TSpec  string
	TState string

	// 对比
	Diff    float64 // 台铃 - 小哈
	DiffPct float64
	Match   string
}

func appDataRoot() string {
	if d, err := os.UserConfigDir(); err == nil && d != "" {
		return filepath.Join(d, "evwatch-gui")
	}
	return filepath.Join(os.TempDir(), "evwatch-gui")
}

func recalc(s *snapshot) {
	if s.XVolt > 0 && s.TVolt > 0 {
		s.Diff = s.TVolt - s.XVolt
		s.DiffPct = s.Diff / s.XVolt * 100
		abs := s.Diff
		if abs < 0 {
			abs = -abs
		}
		switch {
		case abs <= 0.2:
			s.Match = "电压匹配 ✓"
		case abs <= 0.5:
			s.Match = "基本一致"
		default:
			s.Match = "偏差较大 ⚠"
		}
	}
}

// loadSnapshot reads the last persisted dashboard snapshot from SQLite. There
// is no CSV reader any more: all platforms use store.DefaultPath() evwatch.db.
func loadSnapshot(root string) snapshot {
	if sn, ok := loadSnapshotFromDB(); ok {
		return sn
	}
	return snapshot{}
}
