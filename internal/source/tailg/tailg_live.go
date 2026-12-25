package tailg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const tailgBatteryURL = "https://www.tailgdd.com/v1/api/app/mine/batteryInfo"
const tailgCarStatusURL = "https://www.tailgdd.com/v1/api/app/centralControl/carStatus"
const tailgCarStatusBody = `{"phoneMode:":"台铃智能"}`
const tailgUA = "TLSmartBike/3.5.6 (iPhone; iOS 26.6.2; Scale/3.00)"

// tailgAuthorization reads config/tailg.json's authorization (already percent-encoded).
func tailgAuthorization(root string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, "config", "tailg.json"))
	if err != nil {
		return "", fmt.Errorf("读 config/tailg.json 失败: %w", err)
	}
	var c struct {
		Authorization string `json:"authorization"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return "", err
	}
	t := strings.TrimSpace(c.Authorization)
	if t == "" {
		return "", fmt.Errorf("未配置台铃登录态 authorization（请先在「登录中心」完成台铃登录，或配置 authorization）")
	}
	return t, nil
}

func fetchTailgVoltage(ctx context.Context, endpoint, auth string) (float64, error) {
	return fetchTailgVoltageBody(ctx, endpoint, "{}", auth)
}

// fetchTailgCarStatusVoltage reads voltage from centralControl/carStatus.
// 2026-12-25 实测：batteryInfo 可能长期返回旧缓存（甚至没有 voltage 字段），
// 而 carStatus 的 voltage 是新的（不靠 App 下拉刷新）。这是主读法。
func fetchTailgCarStatusVoltage(ctx context.Context, endpoint, auth string) (float64, error) {
	return fetchTailgVoltageBody(ctx, endpoint, tailgCarStatusBody, auth)
}

func fetchTailgVoltageBody(ctx context.Context, endpoint, body, auth string) (float64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "*/*")
	req.Header.Set("language", "zh_CN")
	req.Header.Set("user-agent", tailgUA)
	req.Header.Set("authorization", tokenHeader(auth))

	cl := &http.Client{Timeout: 15 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		io.Copy(io.Discard, resp.Body)
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return 0, err
	}
	var obj struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			Voltage float64 `json:"voltage"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBody, &obj); err != nil {
		return 0, err
	}
	if obj.Code != 0 {
		return 0, fmt.Errorf("code=%d msg=%s", obj.Code, obj.Msg)
	}
	if obj.Data.Voltage <= 0 {
		return 0, ErrTailgNoTelemetry
	}
	return obj.Data.Voltage, nil
}

// ErrTailgNoTelemetry 表示登录态正常（code=0），但电池当前离线/休眠，服务端未返回实时 voltage。
var ErrTailgNoTelemetry = errors.New("台铃电池离线/休眠未上报电压（登录态正常，非掉登录）")

// tokenHeader 与 Python tailg.py 一致：先 unquote 再按 RFC3986 unreserved 做 percent-encode，
// 兼容配置里粘的是已编码串或未编码 base64 串两种情况。
func tokenHeader(tok string) string {
	t := strings.TrimSpace(tok)
	if u, err := url.PathUnescape(t); err == nil {
		t = u
	}
	const hexChars = "0123456789ABCDEF"
	var b strings.Builder
	b.Grow(len(t))
	for i := 0; i < len(t); i++ {
		c := t[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			b.WriteByte('%')
			b.WriteByte(hexChars[c>>4])
			b.WriteByte(hexChars[c&15])
		}
	}
	return b.String()
}
