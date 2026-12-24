package main

import (
	"context"
	"errors"
	"fmt"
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
	return tg.FetchVoltageAt(ctx, endpoint, auth)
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

func (a *app) evaluateAlerts(sn snapshot) []string {
	msgs := a.alerts.Evaluate(sn.XBatteryNo, int(sn.XSOC), sn.XChargeStat == 1)
	saveStateDB("alert_state", a.alerts.State)
	return msgs
}

type historyPoint = core.HistoryPoint

func loadHistory(root string, window time.Duration, maxPoints int) []historyPoint {
	return loadHistoryDB(window, maxPoints)
}

func isTailgOfflineErr(err error) bool {
	return errors.Is(err, tg.ErrTailgNoTelemetry)
}
