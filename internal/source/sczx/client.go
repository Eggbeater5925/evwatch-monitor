// Package sczx reads 闪充智行（闪充电动之家）battery BMS snapshots.
//
// The API is plain JSON over HTTPS. Auth is a captured token sent in the
// misspelled header "Authori-zation: TOKEN_USER:<token>". The endpoint only
// returns the cloud's latest BMS report; uploadtime is the sample timestamp.
package sczx

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"evwatch/internal/config"
)

const (
	BaseURL = "https://mallmge.sczxnet.com"

	bmsSNPath    = "/api/front/battery/bms/bms/sn"
	bindListPath = "/api/front/battery/user/bind/list"
	gpsPath      = "/api/front/battery/bms/bms/gps"

	referer   = "https://servicewechat.com/wxd49e5de399dd9f82/76/page-frame.html"
	userAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/144.0.0.0 Safari/537.36 MicroMessenger/7.0.20.1781(0x6700143B) NetType/WIFI MiniProgramEnv/Mac MacWechat/WMPF MacWechat/3.8.7(0x13080712) UnifiedPCMacWechat(0xf2642163) XWEB/26380"
)

// ErrTokenInvalid marks HTTP 401 or business code 401. Callers should stop
// retrying automatically and ask for a fresh captured token.
var ErrTokenInvalid = errors.New("闪充智行: token 无效或已过期")

// ErrNoBatteryData means the response envelope was fine but the battery
// snapshot (or batteryData) was null/missing.
var ErrNoBatteryData = errors.New("闪充智行: 响应没有 batteryData")

// APIError is a non-200 business envelope (code/message from the server).
type APIError struct {
	Code    int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("闪充智行: API code=%d message=%s", e.Code, e.Message)
}

// Credentials are the sczx fields of the unified config.
type Credentials struct {
	Token     string
	BatterySN string // optional; per-battery BatteryNo takes precedence in the GUI
}

func strVal(m map[string]any, k string) string {
	if m == nil {
		return ""
	}
	s, _ := m[k].(string)
	return strings.TrimSpace(s)
}

// CredentialsFromConfig reads Sources["sczx"]. It does not derive the battery
// SN from Batteries; core.App.SczxBatteryNo handles that precedence.
func CredentialsFromConfig(c *config.Config) Credentials {
	if c == nil {
		return Credentials{}
	}
	m := c.Src("sczx")
	return Credentials{Token: strVal(m, "token"), BatterySN: strVal(m, "battery_sn")}
}

// Client is a stateless sczx API client. It is safe for concurrent use.
type Client struct {
	Token   string
	HTTP    *http.Client
	BaseURL string
}

// New builds a client from config. It never performs network I/O.
func New(c *config.Config) *Client {
	return &Client{
		Token:   CredentialsFromConfig(c).Token,
		HTTP:    &http.Client{Timeout: 15 * time.Second},
		BaseURL: BaseURL,
	}
}

func (c *Client) baseURL() string {
	if c != nil && strings.TrimSpace(c.BaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	}
	return BaseURL
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 15 * time.Second}
}

type envelope struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Msg     string          `json:"msg"`
	Data    json.RawMessage `json:"data"`
	Success bool            `json:"success"`
}

func (c *Client) do(ctx context.Context, method, path string, q url.Values, body []byte, contentType string, withToken bool) (json.RawMessage, error) {
	if withToken && (c == nil || strings.TrimSpace(c.Token) == "") {
		return nil, errors.New("闪充智行: token 未配置")
	}
	u := c.baseURL() + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return nil, fmt.Errorf("闪充智行: 构造请求: %w", err)
	}
	req.Header.Set("content-type", contentType)
	req.Header.Set("APP", "scw")
	req.Header.Set("channel", "mini_wx")
	req.Header.Set("xweb_xhr", "1")
	req.Header.Set("referer", referer)
	req.Header.Set("accept", "*/*")
	req.Header.Set("user-agent", userAgent)
	if withToken {
		// Deliberately the client's exact spelling (not Authorization).
		req.Header.Set("Authori-zation", "TOKEN_USER:"+strings.TrimSpace(c.Token))
	}

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("闪充智行: %s %s: %w", method, path, err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, fmt.Errorf("闪充智行: 读取响应: %w", err)
	}
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, ErrTokenInvalid
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("闪充智行: HTTP %d（%s %s）", resp.StatusCode, method, path)
	}
	var env envelope
	if err := json.Unmarshal(respBody, &env); err != nil {
		return nil, fmt.Errorf("闪充智行: 响应不是 JSON: %w", err)
	}
	if env.Code == http.StatusUnauthorized {
		return nil, ErrTokenInvalid
	}
	if env.Code != http.StatusOK {
		msg := env.Message
		if msg == "" {
			msg = env.Msg
		}
		return nil, &APIError{Code: env.Code, Message: msg}
	}
	return env.Data, nil
}

func (c *Client) get(ctx context.Context, path string, q url.Values) (json.RawMessage, error) {
	return c.do(ctx, http.MethodGet, path, q, nil, "application/json", true)
}

// SendCode sends the SMS verification code to mobile. This endpoint is
// unauthenticated in the mini program (headers.isToken=false).
func (c *Client) SendCode(ctx context.Context, mobile string) error {
	mobile = strings.TrimSpace(mobile)
	if mobile == "" {
		return errors.New("闪充智行: 手机号不能为空")
	}
	form := url.Values{}
	form.Set("phone", mobile)
	if _, err := c.do(ctx, http.MethodPost, "/api/front/sendCode", nil, []byte(form.Encode()), "application/x-www-form-urlencoded", false); err != nil {
		return err
	}
	return nil
}

// LoginResult is the subset of POST /api/front/login/mobile data we store.
type LoginResult struct {
	Token    string `json:"token"`
	UID      int64  `json:"uid"`
	Nickname string `json:"nikeName"`
	Phone    string `json:"phone"`
}

// LoginSMS performs the mini program's SMS login. The app additionally sends
// wx.getUserProfile's encryptedData/iv and a wx.login code; evwatch cannot
// produce those in a standalone process, so it sends the same minimal body as
// the phone-code form (phone, captcha, loginChannel) and lets the server
// ignore the WeChat-only extras if they are not required.
func (c *Client) LoginSMS(ctx context.Context, mobile, captcha string) (LoginResult, error) {
	mobile = strings.TrimSpace(mobile)
	captcha = strings.TrimSpace(captcha)
	if mobile == "" || captcha == "" {
		return LoginResult{}, errors.New("闪充智行: 手机号和验证码不能为空")
	}
	body, err := json.Marshal(map[string]any{
		"phone":        mobile,
		"captcha":      captcha,
		"loginChannel": 1,
	})
	if err != nil {
		return LoginResult{}, err
	}
	data, err := c.do(ctx, http.MethodPost, "/api/front/login/mobile", nil, body, "application/json", false)
	if err != nil {
		return LoginResult{}, err
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" || trimmed == "{}" {
		return LoginResult{}, errors.New("闪充智行: 登录响应没有 data")
	}
	var out LoginResult
	if err := json.Unmarshal(data, &out); err != nil {
		return LoginResult{}, fmt.Errorf("闪充智行: 解析登录响应: %w", err)
	}
	if strings.TrimSpace(out.Token) == "" {
		return LoginResult{}, errors.New("闪充智行: 登录响应缺少 token")
	}
	return out, nil
}

// Package-level SMS helpers (no session token needed) for core.ReloginSczx and
// callers that just need the default production endpoint.
func SendCode(ctx context.Context, mobile string) error {
	return (&Client{BaseURL: BaseURL}).SendCode(ctx, mobile)
}

func LoginSMS(ctx context.Context, mobile, captcha string) (LoginResult, error) {
	return (&Client{BaseURL: BaseURL}).LoginSMS(ctx, mobile, captcha)
}

// BindList returns the account's bound batteries (page 1, limit 100, which is
// enough for the mini program's own battery picker).
func (c *Client) BindList(ctx context.Context) ([]Battery, error) {
	q := url.Values{}
	q.Set("page", "1")
	q.Set("limit", "100")
	data, err := c.get(ctx, bindListPath, q)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return nil, nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var list []Battery
		if err := json.Unmarshal(data, &list); err != nil {
			return nil, fmt.Errorf("闪充智行: 解析电池列表: %w", err)
		}
		return list, nil
	}
	var page struct {
		List []Battery `json:"list"`
	}
	if err := json.Unmarshal(data, &page); err != nil {
		return nil, fmt.Errorf("闪充智行: 解析电池列表: %w", err)
	}
	return page.List, nil
}

// Snapshot fetches GET /api/front/battery/bms/bms/sn?sn=<sn>.
func (c *Client) Snapshot(ctx context.Context, sn string) (Snapshot, error) {
	sn = strings.TrimSpace(sn)
	if sn == "" {
		return Snapshot{}, errors.New("闪充智行: sn 不能为空")
	}
	q := url.Values{}
	q.Set("sn", sn)
	data, err := c.get(ctx, bmsSNPath, q)
	if err != nil {
		return Snapshot{}, err
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" || trimmed == "{}" {
		return Snapshot{}, ErrNoBatteryData
	}
	var b Battery
	if err := json.Unmarshal(data, &b); err != nil {
		return Snapshot{}, fmt.Errorf("闪充智行: 解析电池快照: %w", err)
	}
	if b.BatteryData == nil {
		return Snapshot{}, ErrNoBatteryData
	}
	if b.SN == "" {
		b.SN = sn
	}
	return b.ToSnapshot(), nil
}

// GPS is the optional battery location endpoint. It is not needed for BMS
// telemetry; included for completeness.
func (c *Client) GPS(ctx context.Context, sn string) (GPSPoint, error) {
	q := url.Values{}
	q.Set("sn", strings.TrimSpace(sn))
	data, err := c.get(ctx, gpsPath, q)
	if err != nil {
		return GPSPoint{}, err
	}
	var p GPSPoint
	if err := json.Unmarshal(data, &p); err != nil {
		return GPSPoint{}, fmt.Errorf("闪充智行: 解析 GPS: %w", err)
	}
	return p, nil
}
