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

// FetchVoltage reads the only live quantity Tailg gives: voltage.
//
// 2026-12-25 vphone 实测：app/mine/batteryInfo 是服务端缓存，可能一直返回同一个旧值
// （甚至 voltage 字段缺失，报 ErrTailgNoTelemetry）；同 token 的
// app/centralControl/carStatus 的 voltage 才是新的（无需 App 主页下拉）。所以先读
// carStatus，失败再回退 batteryInfo。
func FetchVoltage(ctx context.Context, c Credentials) (float64, error) {
	if c.Authorization == "" {
		return 0, fmt.Errorf("tailg: authorization 未配置")
	}
	return fetchTailgVoltageWithURLs(ctx, c.Authorization, tailgCarStatusURL, tailgBatteryURL)
}

func fetchTailgVoltageWithURLs(ctx context.Context, auth, carStatusURL, batteryURL string) (float64, error) {
	v, err := fetchTailgCarStatusVoltage(ctx, carStatusURL, auth)
	if err == nil {
		return v, nil
	}
	v2, err2 := fetchTailgVoltage(ctx, batteryURL, auth)
	if err2 == nil {
		return v2, nil
	}
	return 0, fmt.Errorf("tailg carStatus: %w; batteryInfo: %w", err, err2)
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
