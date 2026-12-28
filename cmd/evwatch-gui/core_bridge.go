package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/core"
	tg "evwatch/internal/source/tailg"
	xs "evwatch/internal/source/xiaoha"
)

// bridge from the (still old-shaped) GUI to internal/core + internal/source.
// This is the start of removing the duplicated implementations in this package.

type xiaohaLive = xs.Snapshot
type chargeLimit = xs.ChargeLimit
type gpsPoint = xs.GPSPoint

func guiConfig(root string) *config.Config {
	if c, err := config.Load(""); err == nil && len(c.Sources) > 0 {
		return c
	}
	if c, err := config.ImportLegacy(root); err == nil {
		return c
	}
	return config.Default()
}

func fetchXiaohaBatteryList(ctx context.Context, root string) ([]string, error) {
	return xs.CredentialsFromConfig(guiConfig(root)).List(ctx)
}

func fetchXiaohaLive(ctx context.Context, root, batteryNo string) (xiaohaLive, error) {
	return xs.CredentialsFromConfig(guiConfig(root)).Snapshot(ctx, batteryNo)
}

func fetchChargeLimit(ctx context.Context, root, batteryNo string) (chargeLimit, error) {
	return xs.CredentialsFromConfig(guiConfig(root)).ChargeLimit(ctx, batteryNo)
}

func setChargeLimit(ctx context.Context, root, batteryNo string, amps int) error {
	return xs.CredentialsFromConfig(guiConfig(root)).SetChargeLimit(ctx, batteryNo, amps)
}

func fetchGpsPoint(ctx context.Context, root, batteryNo string) (gpsPoint, error) {
	return xs.CredentialsFromConfig(guiConfig(root)).GPS(ctx, batteryNo)
}

const tailgBatteryURL = tg.BatteryURL

func tailgAuthorization(root string) (string, error) {
	c := tg.CredentialsFromConfig(guiConfig(root))
	if c.Authorization == "" {
		return "", fmt.Errorf("config 里没有 tailg authorization")
	}
	return c.Authorization, nil
}

func fetchTailgVoltage(ctx context.Context, endpoint, auth string) (float64, error) {
	_ = endpoint
	return tg.FetchVoltage(ctx, tg.Credentials{Authorization: auth})
}

type tailgLoginInfo struct {
	Configured bool
	Mobile     string
	ObtainedAt string
	UID        string
	AuthLen    int
}

func loadTailgLoginInfo(root string) tailgLoginInfo {
	m := loadSourcesConfig().Src("tailg")
	s := func(k string) string { v, _ := m[k].(string); return v }
	if s("authorization") == "" {
		return tailgLoginInfo{}
	}
	return tailgLoginInfo{Configured: true, Mobile: s("mobile"), ObtainedAt: s("obtained_at"), UID: s("uid"), AuthLen: len(s("authorization"))}
}

func maskPhone(p string) string {
	r := []rune(strings.TrimSpace(p))
	if len(r) < 7 {
		return strings.Repeat("*", len(r))
	}
	return string(r[:3]) + "****" + string(r[len(r)-4:])
}

func tailgLoginWithCode(ctx context.Context, root, code, mobile string) (string, error) {
	c := loadSourcesConfig()
	if strings.TrimSpace(mobile) != "" {
		c.Src("tailg")["mobile"] = strings.TrimSpace(mobile)
	}
	cred := tg.CredentialsFromConfig(c)
	token, uid, err := tg.LoginWithCode(ctx, cred, code)
	if err != nil {
		return "", err
	}
	m := c.Src("tailg")
	m["authorization"] = token
	if uid != "" {
		m["uid"] = uid
	}
	m["obtained_at"] = time.Now().Format("2006-01-02 15:04:05")
	if err := c.Save(effectiveConfigPath()); err != nil {
		return "", err
	}
	return uid, nil
}

// keep core imported for callers to use gradually
var _ = core.New

func sharedAlertStatePath() string {
	return filepath.Join(filepath.Dir(effectiveConfigPath()), "alerts_state.json")
}

func (a *app) evaluateAlerts(sn snapshot) []string {
	c := loadSourcesConfig()
	rules := core.ResolveAlertRules(c)
	capAh := estimateCapacityAh(sn.XRemain, sn.XSOC)
	sample := core.AlertSample{
		Name:       a.batteryAliasFor(sn.XBatteryNo),
		BatteryNo:  sn.XBatteryNo,
		Volt:       sn.XVolt,
		SOC:        sn.XSOC,
		Current:    sn.XCurrent,
		ChargeStat: sn.XChargeStat,
		Charging:   sn.XChargeStat == 1,
		Remain:     sn.XRemain,
		Endurance:  sn.XEndurance,
		CapacityAh: capAh,
	}
	return a.alerts.EvaluateWith(sample, rules, sharedAlertStatePath())
}

func sharedRideStatePath() string {
	return filepath.Join(filepath.Dir(effectiveConfigPath()), "ride_state.json")
}

// evaluateRide 骑行记录（移植贡献提交 497a539）：车启动/关闭时返回「本次行驶」汇总文案，并将结束的行程写入 SQLite。
func (a *app) evaluateRide(sn snapshot) []string {
	cfg := core.RideConfigFromConfig(loadSourcesConfig())
	if !cfg.Enabled {
		return nil
	}
	tr := core.NewRideTracker(sharedRideStatePath(), cfg)
	msgs, rec := tr.FeedResult(core.RideSample{
		TS:      time.Now().Unix(),
		Current: sn.XCurrent,
		SOC:     sn.XSOC,
		Cap:     core.ParseAh(sn.XRemain),
		Volt:    sn.XVolt,
	}, sn.XChargeStat == 1)
	if rec != nil {
		saveRideRecordDB(*rec)
		a.rideRecords.Set(loadRideRecordsDB(200))
	}
	a.rideActive.Set(core.LoadRideState(sharedRideStatePath()))
	return msgs
}

// settleIdleRide 当电池离线/休眠导致长期无新采样时，按最后观测时间检查是否已超过静默阈值并自动结算。
func (a *app) settleIdleRide() []string {
	cfg := core.RideConfigFromConfig(loadSourcesConfig())
	if !cfg.Enabled {
		return nil
	}
	tr := core.NewRideTracker(sharedRideStatePath(), cfg)
	msgs, rec := tr.FinishIfIdle(time.Now().Unix())
	if rec != nil {
		saveRideRecordDB(*rec)
		a.rideActive.Set(core.LoadRideState(sharedRideStatePath()))
		a.rideRecords.Set(loadRideRecordsDB(200))
	}
	return msgs
}

// finishRideNow 手动立即结算当前进行中的骑行记录。
func (a *app) finishRideNow() ([]string, *core.RideRecord) {
	cfg := core.RideConfigFromConfig(loadSourcesConfig())
	if !cfg.Enabled {
		cfg.Enabled = true
	}
	tr := core.NewRideTracker(sharedRideStatePath(), cfg)
	msgs, rec := tr.FinishNow()
	if rec != nil {
		saveRideRecordDB(*rec)
		a.rideActive.Set(core.LoadRideState(sharedRideStatePath()))
		a.rideRecords.Set(loadRideRecordsDB(200))
	}
	return msgs, rec
}

// estimateCapacityAh 由剩余容量与当前 SOC 反推满充容量，用于估算还需多久充满（误差比固定默认更小）。
func estimateCapacityAh(remainStr string, soc float64) float64 {
	s := strings.TrimSpace(strings.TrimSuffix(strings.ToUpper(strings.TrimSpace(remainStr)), "AH"))
	remainAh, err := strconv.ParseFloat(s, 64)
	if err == nil && remainAh > 0 && soc >= 5 && soc <= 100 {
		return remainAh / (soc / 100)
	}
	return 0
}

type historyPoint = core.HistoryPoint

func loadHistory(root string, window time.Duration, maxPoints int) []historyPoint {
	return loadHistoryDB(window, maxPoints)
}

func isTailgOfflineErr(err error) bool {
	return errors.Is(err, tg.ErrTailgNoTelemetry)
}
