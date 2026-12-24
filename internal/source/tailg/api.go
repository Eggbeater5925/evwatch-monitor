package tailg

import (
	"context"
	"fmt"

	"evwatch/internal/config"
)

type Credentials struct {
	Authorization string
	Mobile        string
	MacCode       string
}

func CredentialsFromConfig(c *config.Config) Credentials {
	m := c.Src("tailg")
	s := func(k string) string { v, _ := m[k].(string); return v }
	return Credentials{Authorization: s("authorization"), Mobile: s("mobile"), MacCode: s("mac_code")}
}

// FetchVoltage calls batteryInfo (the only live quantity Tailg gives: voltage).
func FetchVoltage(ctx context.Context, c Credentials) (float64, error) {
	if c.Authorization == "" {
		return 0, fmt.Errorf("tailg: authorization 未配置")
	}
	return fetchTailgVoltage(ctx, tailgBatteryURL, c.Authorization)
}

// LoginWithCode calls app/login and returns the new Authorization and uid.
// The caller writes them into its config.
func LoginWithCode(ctx context.Context, c Credentials, code string) (token, uid string, err error) {
	if c.Mobile == "" {
		return "", "", fmt.Errorf("tailg: mobile 未配置")
	}
	return tailgLoginRequest(ctx, tailgLoginURL, c.Mobile, code, c.MacCode)
}

// BatteryURL is the batteryInfo endpoint; FetchVoltageAt exists for test/legacy callers.
const BatteryURL = tailgBatteryURL

func FetchVoltageAt(ctx context.Context, endpoint, auth string) (float64, error) {
	return fetchTailgVoltage(ctx, endpoint, auth)
}
