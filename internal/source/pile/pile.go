// Package pile is a Go port of evwatch/pile.py — 麦希充充电桩 (form POST, token in body).
package pile

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"evwatch/internal/config"
)

const (
	BaseURL = "https://chargeplatformapp.beidiancloud.cn/app/business"
	AppID   = "wx79ae23876b6643f6"
	MPVer   = "347"
	UA      = "Mozilla/5.0 (iPhone; CPU iPhone OS 26_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.79(0x18004f30) NetType/WIFI Language/zh_CN"
)

type Error struct {
	Code       int
	Msg        string
	TokenState any
}

func (e *Error) Error() string { return fmt.Sprintf("code=%d msg=%s", e.Code, e.Msg) }

type Credentials struct{ Token string }

func CredentialsFromConfig(c *config.Config) Credentials {
	v, _ := c.Src("pile")["token"].(string)
	return Credentials{Token: strings.TrimSpace(v)}
}

type Client struct {
	Cred Credentials
	HTTP *http.Client
}

func New(c *config.Config) *Client {
	return &Client{Cred: CredentialsFromConfig(c), HTTP: &http.Client{Timeout: 15 * time.Second}}
}

func (c *Client) do(ctx context.Context, method, path string, form url.Values) (map[string]any, error) {
	if c.Cred.Token == "" {
		return nil, &Error{-1, "pile: token 未配置", nil}
	}
	u := BaseURL + "/" + path
	var req *http.Request
	var err error
	if method == "GET" {
		u += "?" + form.Encode()
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	} else {
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(form.Encode()))
		req.Header.Set("content-type", "application/x-www-form-urlencoded")
	}
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UA)
	req.Header.Set("Referer", "https://servicewechat.com/"+AppID+"/"+MPVer+"/page-frame.html")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, &Error{-1, "响应不是 JSON: " + string(raw[:min(120, len(raw))]), nil}
	}
	if codeNum(obj["code"]) != 0 {
		return nil, &Error{int(codeNum(obj["code"])), fmt.Sprint(obj["msg"]), obj["tokenState"]}
	}
	if ts, ok := obj["tokenState"]; ok && ts != nil && codeNum(ts) != 200 {
		return nil, &Error{int(codeNum(obj["code"])), fmt.Sprintf("token 已失效（tokenState=%v）", ts), ts}
	}
	if data, ok := obj["data"].(map[string]any); ok {
		for k, v := range data {
			obj[k] = v
		}
	}
	return obj, nil
}

func codeNum(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return -1
}

func (c *Client) Post(ctx context.Context, path string, fields map[string]any) (map[string]any, error) {
	q := url.Values{}
	for k, v := range fields {
		q.Set(k, fmt.Sprint(v))
	}
	return c.do(ctx, "POST", path, q)
}

func (c *Client) Orders(ctx context.Context) ([]map[string]any, error) {
	d, err := c.Post(ctx, "getPersonalInfo", map[string]any{"token": c.Cred.Token, "pageSize": 10, "pageNum": 1})
	if err != nil {
		return nil, err
	}
	arr, _ := d["rows"].([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, r := range arr {
		if m, ok := r.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, nil
}
func (c *Client) PushOrder(ctx context.Context, orderID string) (map[string]any, error) {
	return c.Post(ctx, "getPushOrder", map[string]any{"token": c.Cred.Token, "orderId": orderID})
}
func (c *Client) UsedTime(ctx context.Context) (float64, bool, error) {
	d, e := c.Post(ctx, "getUsedTime", map[string]any{"token": c.Cred.Token})
	if e != nil {
		return 0, false, e
	}
	f, ok := d["usedTime"].(float64)
	return f, ok, nil
}
func (c *Client) OrderDetail(ctx context.Context, orderID string) (map[string]any, error) {
	return c.Post(ctx, "orderDetail", map[string]any{"orderId": orderID})
}
func (c *Client) StopOrder(ctx context.Context, orderID string) (map[string]any, error) {
	return c.Post(ctx, "stopOrder", map[string]any{"token": c.Cred.Token, "orderId": orderID})
}
func (c *Client) ServiceFeeInfo(ctx context.Context, orderID string) (map[string]any, error) {
	return c.Post(ctx, "getServiceFeeInfo", map[string]any{"token": c.Cred.Token, "orderId": orderID})
}

// Active reports whether any order is active (via getUsingOrderList, the cheapest).
func (c *Client) ActiveOrders(ctx context.Context) ([]map[string]any, error) {
	d, err := c.Post(ctx, "getUsingOrderList", map[string]any{"token": c.Cred.Token})
	if err != nil {
		return nil, err
	}
	arr, _ := d["orderList"].([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, r := range arr {
		if m, ok := r.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

// LoginByPhone is pile.login(): GET checkPhoneNumber?phoneNumber= returns a fresh token.
func (c *Client) LoginByPhone(ctx context.Context, phone string) (map[string]any, error) {
	if phone == "" {
		return nil, &Error{-1, "pile login: phone 为空", nil}
	}
	cc := *c
	cc.Cred.Token = "placeholder" // do() requires non-empty; GET path doesn't use token
	q := url.Values{}
	q.Set("phoneNumber", phone)
	return cc.do(ctx, "GET", "checkPhoneNumber", q)
}
