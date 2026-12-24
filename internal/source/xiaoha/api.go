package xiaoha

import (
	"context"
	"fmt"

	"evwatch/internal/config"
)

// Credentials are the Xiaoha source fields of the unified config.
type Credentials = hbSession

func val(m map[string]any, k string) string { s, _ := m[k].(string); return s }

// CredentialsFromConfig builds the legacy hbSession from config.Sources["xiaoha"].
func CredentialsFromConfig(c *config.Config) Credentials {
	m := c.Src("xiaoha")
	s := hbSession{
		Token: val(m, "token"), Ticket: val(m, "ticket"), CityCode: val(m, "city_code"),
		Env: val(m, "env"), SystemCode: val(m, "system_code"), Version: val(m, "version"),
		AppVersion: val(m, "app_version"), ChaosEnv: val(m, "chaos_env"),
	}
	if s.Env == "" {
		s.Env = "pro"
	}
	if s.SystemCode == "" {
		s.SystemCode = "LB64"
	}
	if s.Version == "" {
		s.Version = "2.1.1"
	}
	if s.AppVersion == "" {
		s.AppVersion = "8.0.79"
	}
	if s.CityCode == "" {
		s.CityCode = "0755"
	}
	if s.ChaosEnv == "" {
		s.ChaosEnv = "pro-1.1.3-beta.1"
	}
	return s
}

// CredentialsFromRoot reads legacy config/session.json (for migration / CLI --root).
func CredentialsFromRoot(root string) (Credentials, error) { return loadHBSession(root) }

// Snapshot is the full Xiaoha battery snapshot.
type Snapshot = xiaohaLive

// ChargeLimit is the charging current cap (A).
type ChargeLimit = chargeLimit

// GPSPoint is a battery.track result.
type GPSPoint = gpsPoint

func (c Credentials) List(ctx context.Context) ([]string, error) {
	if c.Token == "" || c.Ticket == "" {
		return nil, fmt.Errorf("xiaoha: token/ticket 未配置")
	}
	return fetchXiaohaBatteryList(ctx, c)
}

func (c Credentials) Snapshot(ctx context.Context, batteryNo string) (Snapshot, error) {
	if c.Token == "" || c.Ticket == "" {
		return Snapshot{}, fmt.Errorf("xiaoha: token/ticket 未配置")
	}
	return fetchXiaohaLive(ctx, c, batteryNo)
}

func (c Credentials) ChargeLimit(ctx context.Context, batteryNo string) (ChargeLimit, error) {
	return fetchChargeLimit(ctx, c, batteryNo)
}
func (c Credentials) SetChargeLimit(ctx context.Context, batteryNo string, amps int) error {
	return setChargeLimit(ctx, c, batteryNo, amps)
}
func (c Credentials) GPS(ctx context.Context, batteryNo string) (GPSPoint, error) {
	return fetchGpsPoint(ctx, c, batteryNo)
}
