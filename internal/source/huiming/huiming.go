// Package huiming is a Go port of evwatch/huiming.py — 荟铭充电桩.
package huiming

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
	BaseURL  = "https://wx.szhuilaidian.com"
	AppID    = "wx9e8dc02a60df8d1f"
	MPVer    = "72"
	UA       = "Mozilla/5.0 (iPhone; CPU iPhone OS 26_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.79(0x18004f30) NetType/WIFI Language/zh_CN"
	Charging = 131
	Finished = 666
)

type Error struct {
	Code any
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("code=%v msg=%s", e.Code, e.Msg) }

type Credentials struct{ Token string }

func CredentialsFromConfig(c *config.Config) Credentials {
	v, _ := c.Src("huiming")["token"].(string)
	return Credentials{Token: strings.TrimSpace(v)}
}

type Client struct {
	Cred Credentials
	HTTP *http.Client
}

func New(c *config.Config) *Client {
	return &Client{Cred: CredentialsFromConfig(c), HTTP: &http.Client{Timeout: 10 * time.Second}}
}

func (c *Client) Post(ctx context.Context, path string, params map[string]any) (any, error) {
	if c.Cred.Token == "" {
		return nil, &Error{-1, "huiming: token 未配置"}
	}
	q := url.Values{}
	for k, v := range params {
		q.Set(k, fmt.Sprint(v))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, BaseURL+path, strings.NewReader(q.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("appid", AppID)
	req.Header.Set("content-type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", UA)
	req.Header.Set("Referer", "https://servicewechat.com/"+AppID+"/"+MPVer+"/page-frame.html")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return nil, &Error{-1, "响应不是 JSON: " + string(raw[:min(120, len(raw))])}
	}
	if code, ok := obj["code"].(float64); !ok || code != 1 {
		return nil, &Error{obj["code"], fmt.Sprint(obj["msg"])}
	}
	return obj["data"], nil
}

func (c *Client) Profile(ctx context.Context) (any, error) {
	return c.Post(ctx, "/vv/usercenter/api/user/profile", map[string]any{"token": c.Cred.Token})
}
func (c *Client) HasUsing(ctx context.Context) (map[string]any, error) {
	d, e := c.Post(ctx, "/vv/order/api/index/hasUsingOrder", map[string]any{"token": c.Cred.Token})
	if e != nil {
		return nil, e
	}
	m, _ := d.(map[string]any)
	return m, nil
}
func (c *Client) Details(ctx context.Context, orderID string) (map[string]any, error) {
	d, e := c.Post(ctx, "/vv/order/api/index/details", map[string]any{"order_id": orderID, "token": c.Cred.Token})
	if e != nil {
		return nil, e
	}
	m, _ := d.(map[string]any)
	return m, nil
}
func (c *Client) CloseCharge(ctx context.Context, orderID string) (map[string]any, error) {
	d, e := c.Post(ctx, "/vv/order/api/index/closeCharge", map[string]any{"order_id": orderID, "token": c.Cred.Token})
	if e != nil {
		return nil, e
	}
	m, _ := d.(map[string]any)
	return m, nil
}
func (c *Client) Orders(ctx context.Context) ([]map[string]any, error) {
	d, e := c.Post(ctx, "/vv/order/api/index/getOrderList", map[string]any{"page": 1, "pagesize": 10, "status": "", "token": c.Cred.Token})
	if e != nil {
		return nil, e
	}
	m, _ := d.(map[string]any)
	arr, _ := m["list"].([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, r := range arr {
		if x, ok := r.(map[string]any); ok {
			out = append(out, x)
		}
	}
	return out, nil
}
