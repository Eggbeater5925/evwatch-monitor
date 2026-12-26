package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"evwatch/internal/config"
	"evwatch/internal/proclock"
)

// 把已有的 ChargeTracker（charge_state.go，Python charge_state.py 的移植）接到配置与持久化上。
// GUI 与后台 daemon 共用同一状态文件与跨进程文件锁；持久化最近样本点，加载时一次性重放恢复内部状态。
// 原版策略只输出「充电阶段」，不给 SoC 百分比。

type TgStrategyConfig struct {
	Chemistry   string
	Cells       int
	NominalV    float64
	CapacityAh  float64
	IntervalSec int // 原 tailg_watch 默认 300 秒
	NotifyFull  bool
	NotifyStart bool
	Cfg         *ChargeCfg
}

func tgMapNum(m map[string]any, k string, def float64) float64 {
	if m == nil {
		return def
	}
	switch v := m[k].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	}
	return def
}

func tgMapBoolDef(m map[string]any, k string, def bool) bool {
	if m == nil {
		return def
	}
	if b, ok := m[k].(bool); ok {
		return b
	}
	return def
}

func TgStrategyFromConfig(c *config.Config) TgStrategyConfig {
	m := map[string]any{}
	if c != nil {
		m = c.Src("tailg")
	}
	cfg := DefaultChargeCfg()
	cfg.AllowHoldUnknown = tgMapBoolDef(m, "allow_hold_unknown", false)
	cfg.FlatConfirmMin = tgMapNum(m, "flat_confirm_min", cfg.FlatConfirmMin)
	cfg.HoldMinutes = tgMapNum(m, "hold_minutes", cfg.HoldMinutes)
	cfg.DropTol = tgMapNum(m, "full_drop_tol", cfg.DropTol)
	cfg.FullHoldMaxH = tgMapNum(m, "full_hold_max_h", cfg.FullHoldMaxH)
	cfg.AtPeakMaxMin = tgMapNum(m, "at_peak_timeout_min", cfg.AtPeakMaxMin)
	interval := int(tgMapNum(m, "interval_sec", 300))
	if interval < 60 {
		interval = 60
	}
	chem := NormChem(strFromTgMap(m, "chemistry"))
	if chem == "" {
		chem = "unknown"
	}
	return TgStrategyConfig{
		Chemistry:   chem,
		Cells:       int(tgMapNum(m, "cells", 20)),
		NominalV:    tgMapNum(m, "nominal_v", 0),
		CapacityAh:  tgMapNum(m, "capacity_ah", 0),
		IntervalSec: interval,
		NotifyFull:  tgMapBoolDef(m, "notify_full", true),
		NotifyStart: tgMapBoolDef(m, "notify_start", true),
		Cfg:         cfg,
	}
}

func strFromTgMap(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

type tgPersistFile struct {
	Points [][2]float64 `json:"points"` // [unix_sec, volt]
}

var tgPersistMu sync.Mutex

func tgStateFile(configDir string) string {
	return filepath.Join(configDir, "tailg_strategy_points.json")
}

func loadTgPointsUnlocked(configDir string) [][2]float64 {
	b, err := os.ReadFile(tgStateFile(configDir))
	if err != nil {
		return nil
	}
	var f tgPersistFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil
	}
	return f.Points
}

func saveTgPointsUnlocked(configDir string, pts [][2]float64) error {
	if len(pts) > 1500 {
		pts = pts[len(pts)-1500:]
	}
	b, err := json.Marshal(tgPersistFile{Points: pts})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return err
	}
	tmp := tgStateFile(configDir) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, tgStateFile(configDir))
}

// replayAll 从空档案按时间顺序重放全部样本点，精确重建 ChargeTracker 内部会话状态。
func replayAll(sc TgStrategyConfig, pts [][2]float64) (*ChargeTracker, Reading) {
	prof := &PackProfile{PackID: "tailg", Chemistry: sc.Chemistry, Cells: sc.Cells}
	tr := NewChargeTracker(prof, sc.Cfg)
	var last Reading
	for _, p := range pts {
		last = tr.Update(p[0], p[1])
	}
	if len(pts) > 0 {
		sug, conf := tr.InferChem()
		tr.P.Suggest, tr.P.SuggestConf = sug, conf
	}
	return tr, last
}

// StepTailgWithVoltage 喂入一个新电压样本并持久化，返回 (本次读数, 上一次状态, error)。
func StepTailgWithVoltage(configDir string, sc TgStrategyConfig, ts, volt float64) (Reading, string, error) {
	tgPersistMu.Lock()
	defer tgPersistMu.Unlock()
	rel, ok, err := proclock.TryLock(filepath.Join(configDir, "tailg_strategy.lock"))
	if err == nil && ok {
		defer rel()
	}
	oldPts := loadTgPointsUnlocked(configDir)
	prevState := ""
	if len(oldPts) > 0 {
		trOld, prevLast := replayAll(sc, oldPts)
		prevState = prevLast.State
		// 跨客户端最小采样间隔去抖：60 秒内的重复喂点只返回已有结果，不改会话统计也不重复触发迁移
		if ts-oldPts[len(oldPts)-1][0] < 60 {
			_ = trOld
			return prevLast, prevState, nil
		}
	}
	pts := append(oldPts, [2]float64{ts, volt})
	_, last := replayAll(sc, pts)
	if err := saveTgPointsUnlocked(configDir, pts); err != nil {
		return last, prevState, err
	}
	return last, prevState, nil
}

// SeedTailgPointsIfEmpty 首次使用状态文件还没有样本点时，用历史 CSV 点暖启动。
func SeedTailgPointsIfEmpty(configDir string, sc TgStrategyConfig, pts [][2]float64) {
	if len(pts) == 0 {
		return
	}
	tgPersistMu.Lock()
	defer tgPersistMu.Unlock()
	rel, ok, err := proclock.TryLock(filepath.Join(configDir, "tailg_strategy.lock"))
	if err == nil && ok {
		defer rel()
	}
	if len(loadTgPointsUnlocked(configDir)) > 0 {
		return
	}
	_ = saveTgPointsUnlocked(configDir, pts)
}

// LastTailgStrategyState 只读当前持久化状态：返回最新读数、档案统计与最后样本时间。
func LastTailgStrategyState(configDir string, sc TgStrategyConfig) (Reading, *PackProfile, float64, bool) {
	tgPersistMu.Lock()
	defer tgPersistMu.Unlock()
	rel, ok, err := proclock.TryLock(filepath.Join(configDir, "tailg_strategy.lock"))
	if err == nil && ok {
		defer rel()
	}
	pts := loadTgPointsUnlocked(configDir)
	if len(pts) == 0 {
		return Reading{}, nil, 0, false
	}
	tr, last := replayAll(sc, pts)
	return last, tr.P, pts[len(pts)-1][0], true
}
