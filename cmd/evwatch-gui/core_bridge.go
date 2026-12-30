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
	"evwatch/internal/store"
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
	return core.RideStatePathFor(filepath.Dir(effectiveConfigPath()), "")
}

// rideStatePathFor scopes in-progress ride state by the BMS battery SN.
func rideStatePathFor(no string) string {
	return core.RideStatePathFor(filepath.Dir(effectiveConfigPath()), no)
}

// evaluateRide 骑行记录（移植贡献提交 497a539）：车启动/关闭时返回「本次行驶」汇总文案，并将结束的行程写入 SQLite。
func (a *app) evaluateRide(sn snapshot) []string {
	cfg := core.RideConfigFromConfig(loadSourcesConfig())
	if !cfg.Enabled {
		return nil
	}
	path := rideStatePathFor(sn.XBatteryNo)
	tr := core.NewRideTracker(path, cfg)
	msgs, rec := tr.FeedResult(core.RideSample{
		TS:      time.Now().Unix(),
		Current: sn.XCurrent,
		SOC:     sn.XSOC,
		Cap:     core.ParseAh(sn.XRemain),
		Volt:    sn.XVolt,
	}, sn.XChargeStat == 1)
	if rec != nil {
		rec.BatteryNo = strings.TrimSpace(sn.XBatteryNo)
		saveRideRecordDB(*rec)
		a.rideRecords.Set(loadRideRecordsDB(200))
	}
	if a.viewingBattery(sn.XSource, sn.XBatteryNo) {
		a.rideActive.Set(core.LoadRideState(path))
	}
	return msgs
}

// settleIdleRide settles idle in-progress rides for every configured BMS
// battery independently (state files are keyed by battery SN).
func (a *app) settleIdleRide() []string {
	cfg := core.RideConfigFromConfig(loadSourcesConfig())
	if !cfg.Enabled {
		return nil
	}
	c := loadSourcesConfig()
	seen := map[string]bool{}
	var msgs []string
	for _, b := range c.Batteries {
		if b.Source != "xiaoha" && b.Source != "sczx" {
			continue
		}
		no := strings.TrimSpace(b.BatteryNo)
		if no == "" || seen[no] {
			continue
		}
		seen[no] = true
		msgs = append(msgs, a.settleIdleRideFor(no)...)
	}
	a.loadRideActiveForCurrent()
	return msgs
}

func (a *app) settleIdleRideFor(no string) []string {
	cfg := core.RideConfigFromConfig(loadSourcesConfig())
	if !cfg.Enabled {
		return nil
	}
	tr := core.NewRideTracker(rideStatePathFor(no), cfg)
	msgs, rec := tr.FinishIfIdle(time.Now().Unix())
	if rec != nil {
		rec.BatteryNo = strings.TrimSpace(no)
		saveRideRecordDB(*rec)
		a.rideRecords.Set(loadRideRecordsDB(200))
	}
	return msgs
}

func (a *app) loadRideActiveForCurrent() {
	b, ok := a.selectedDashBattery()
	if !ok || (b.Source != "xiaoha" && b.Source != "sczx") {
		a.rideActive.Set(core.RideState{})
		return
	}
	a.rideActive.Set(core.LoadRideState(rideStatePathFor(b.BatteryNo)))
}

// finishRideNow 手动立即结算当前查看电池正在进行的骑行记录。
func (a *app) finishRideNow() ([]string, *core.RideRecord) {
	cfg := core.RideConfigFromConfig(loadSourcesConfig())
	if !cfg.Enabled {
		cfg.Enabled = true
	}
	no := ""
	if b, ok := a.selectedDashBattery(); ok && (b.Source == "xiaoha" || b.Source == "sczx") {
		no = b.BatteryNo
	}
	path := rideStatePathFor(no)
	tr := core.NewRideTracker(path, cfg)
	msgs, rec := tr.FinishNow()
	if rec != nil {
		rec.BatteryNo = strings.TrimSpace(no)
		saveRideRecordDB(*rec)
		a.rideActive.Set(core.LoadRideState(path))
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

// loadHistoryForBattery restricts the voltage history to one battery SN so
// 闪充智行 (sczx) values never mix with a 小哈/台铃 battery's history.
func loadHistoryForBattery(root string, window time.Duration, maxPoints int, batteryNo string) []historyPoint {
	if strings.TrimSpace(batteryNo) == "" {
		return loadHistory(root, window, maxPoints)
	}
	st, err := store.Open("")
	if err != nil {
		return nil
	}
	defer st.Close()
	xs, err := st.BatteryHistoryFor(time.Now().Add(-window).Unix(), maxPoints, strings.TrimSpace(batteryNo))
	if err != nil {
		return nil
	}
	out := make([]historyPoint, 0, len(xs))
	for _, x := range xs {
		out = append(out, historyPoint{TS: x.TS, Volt: x.Volt})
	}
	return out
}

func isTailgOfflineErr(err error) bool {
	return errors.Is(err, tg.ErrTailgNoTelemetry)
}
