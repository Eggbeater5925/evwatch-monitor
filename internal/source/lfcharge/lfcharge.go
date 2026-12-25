// Package lfcharge is a Go port of evwatch/lfcharge.py — 雷风充电（第四家充电平台，贡献提交 78dbee1）。
// 统一 POST /cfs/service.json，serviceId 区分接口；不用 token，只认 data 里的 userId。
package lfcharge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"evwatch/internal/config"
)

const (
	BaseURL = "https://user.lfcharge.com"
	Path    = "/cfs/service.json"
	AppID   = "wxdb54f13546a7d91a"
	MPVer   = "414"
	UA      = "Mozilla/5.0 (iPhone; CPU iPhone OS 27_0_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.81(0x18005132) NetType/WIFI Language/zh_CN"
)

type Error struct {
	Code any
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("resultCode=%v message=%s", e.Code, e.Msg) }

type Credentials struct {
	UserID string
	OpenID string
}

func CredentialsFromConfig(c *config.Config) Credentials {
	m := c.Src("lfcharge")
	uid, _ := m["user_id"].(string)
	if uid == "" {
		uid = fmt.Sprint(m["user_id"])
	}
	oid, _ := m["open_id"].(string)
	return Credentials{UserID: strings.TrimSpace(uid), OpenID: strings.TrimSpace(oid)}
}

type Client struct {
	Cred    Credentials
	HTTP    *http.Client
	BaseURL string
	Path    string
}

func New(c *config.Config) *Client {
	return &Client{Cred: CredentialsFromConfig(c), HTTP: &http.Client{Timeout: 15 * time.Second}, BaseURL: BaseURL, Path: Path}
}

func (c *Client) url() string {
	b := c.BaseURL
	if b == "" {
		b = BaseURL
	}
	p := c.Path
	if p == "" {
		p = Path
	}
	return b + p
}

func unwrap(v any) any {
	for i := 0; i < 3; i++ {
		s, ok := v.(string)
		if !ok {
			break
		}
		t := strings.TrimSpace(s)
		if !strings.HasPrefix(t, "{") && !strings.HasPrefix(t, "[") {
			break
		}
		var x any
		if json.Unmarshal([]byte(t), &x) != nil {
			break
		}
		v = x
	}
	return v
}

func (c *Client) call(ctx context.Context, serviceID string, data map[string]any) (any, error) {
	if c.Cred.UserID == "" {
		return nil, &Error{-1, "lfcharge: user_id 未配置"}
	}
	inner, _ := json.Marshal(data)
	payload := map[string]any{
		"serviceId":     serviceID,
		"requestSource": "0",
		"data":          string(inner),
		"signature":     "",
		"token":         "",
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url(), bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UA)
	req.Header.Set("Referer", "https://servicewechat.com/"+AppID+"/"+MPVer+"/page-frame.html")
	req.Header.Set("content-type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var obj map[string]any
	if json.Unmarshal(raw, &obj) != nil {
		return nil, &Error{-1, "响应不是 JSON： " + string(raw[:min(120, len(raw))])}
	}
	code, _ := obj["resultCode"].(float64)
	if code != 1 && code != 1000 {
		msg, _ := obj["message"].(string)
		if msg == "" {
			msg, _ = obj["errorDesc"].(string)
		}
		return nil, &Error{obj["resultCode"], msg}
	}
	return unwrap(obj["data"]), nil
}

func (c *Client) OrderIng(ctx context.Context) (map[string]any, error) {
	d, e := c.call(ctx, "userOrderIngCheck", map[string]any{"userId": c.Cred.UserID})
	if e != nil {
		return nil, e
	}
	if arr, ok := d.([]any); ok {
		if len(arr) > 0 {
			if m, ok := arr[0].(map[string]any); ok {
				return m, nil
			}
		}
		return nil, nil
	}
	m, _ := d.(map[string]any)
	return m, nil
}

func (c *Client) OrderStatus(ctx context.Context, orderNo string) (map[string]any, error) {
	d, e := c.call(ctx, "queryTbOrderChargeByOrderNoStatus", map[string]any{"orderNo": orderNo})
	if e != nil {
		return nil, e
	}
	m, _ := d.(map[string]any)
	return m, nil
}

func (c *Client) LastOrder(ctx context.Context) (map[string]any, error) {
	d, e := c.call(ctx, "queryLastOrder", map[string]any{"userId": c.Cred.UserID})
	if e != nil {
		return nil, e
	}
	m, _ := d.(map[string]any)
	return m, nil
}

// StopCharge 远程结束充电（taskNo 是订单号 orderSerialNumber）。
func (c *Client) StopCharge(ctx context.Context, gatewayMac, deviceNo, deviceNumber, plugNumber, plugSwitch, taskNo string) (any, error) {
	return c.call(ctx, "StopReChargeService", map[string]any{
		"gatewayMac": gatewayMac, "deviceNumber": deviceNumber, "deviceNo": deviceNo,
		"plugNumber": plugNumber, "plugSwitch": plugSwitch, "taskNo": taskNo,
	})
}

func fnum(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		var f float64
		_, _ = fmt.Sscan(strings.TrimSpace(x), &f)
		return f
	}
	return 0
}
func sstr(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// lastNum plugPower/plugVoltage/plugCurrent 是 JSON 字符串数组，最后一项当前值。
func lastNum(v any) float64 {
	v = unwrap(v)
	if arr, ok := v.([]any); ok && len(arr) > 0 {
		return fnum(arr[len(arr)-1])
	}
	return fnum(v)
}

// OrderActive orderStatus=2 已结束，其余（1）算进行中。
func OrderActive(o map[string]any) bool {
	if o == nil {
		return false
	}
	return sstr(o["orderStatus"]) != "2"
}

func OrderNo(o map[string]any) string {
	for _, k := range []string{"orderSerialNumber", "orderNo", "taskNo", "orderId"} {
		if sstr(o[k]) != "" {
			return sstr(o[k])
		}
	}
	return ""
}

type Snapshot struct {
	TS         int64
	Idle       bool
	Active     bool
	OrderID    string
	OrderNo    string
	Station    string
	OrderState string
	Power      float64
	Voltage    float64
	Current    float64
	Quantity   float64 // 度
	ChargeCost float64
	ServiceFee float64
	Actual     float64
	PayMoney   float64
	Minutes    int
	StopText   string
	GatewayMac string
	DeviceNo   string
	DeviceNum  string

	StartTime int64 // 毫秒
	EndTime   int64 // 毫秒
	EndCode   string
	EndSource string
	PlugState string
}

func (s *Snapshot) Text() string {
	if s == nil || s.Idle {
		return "当前没有进行中的充电"
	}
	t := "已结束"
	if s.Active {
		t = "充电中"
	}
	return fmt.Sprintf("lfcharge %s 订单 %s %.0fW %.3f度 ¥%.2f", t, s.OrderNo, s.Power, s.Quantity, s.Actual)
}

func (c *Client) currentOrder(ctx context.Context) map[string]any {
	if o, e := c.OrderIng(ctx); e == nil && o != nil && len(o) > 0 {
		return o
	}
	if last, e := c.LastOrder(ctx); e == nil && last != nil && OrderActive(last) {
		return last
	}
	return nil
}

// Snapshot 拉一份当前状态（在充时用实时接口覆盖字段）。
func (c *Client) Snapshot(ctx context.Context) (*Snapshot, error) {
	s := &Snapshot{TS: time.Now().Unix()}
	o := c.currentOrder(ctx)
	if o == nil {
		s.Idle = true
		return s, nil
	}
	s.Active = OrderActive(o)
	ono := OrderNo(o)
	s.OrderNo = ono
	s.OrderID = sstr(o["orderId"])
	src := map[string]any{}
	for k, v := range o {
		src[k] = v
	}
	if s.Active && ono != "" {
		if rt, e := c.OrderStatus(ctx, ono); e == nil && rt != nil {
			for k, v := range rt {
				if v != nil && sstr(v) != "" {
					src[k] = v
				}
			}
		}
	}
	s.Station = sstr(src["siteName"])
	s.OrderState = sstr(src["orderStatus"])
	if p := lastNum(src["plugPower"]); p != 0 {
		s.Power = p
	} else if v := fnum(src["chargingPower"]); v != 0 {
		s.Power = v / 10
	}
	s.Voltage = lastNum(src["plugVoltage"]) / 10
	s.Current = lastNum(src["plugCurrent"]) / 1000
	s.Quantity = fnum(src["kwh"]) / 1000
	s.ChargeCost = fnum(src["chargeCost"]) / 100
	s.ServiceFee = fnum(src["serviceFee"]) / 100
	s.Actual = fnum(src["actualMoney"]) / 100
	s.PayMoney = fnum(src["payMoney"]) / 100
	s.Minutes = int(fnum(src["theChargingTime"]))
	s.StartTime = int64(fnum(src["startTime"]))
	s.EndTime = int64(fnum(src["endTime"]))
	s.EndCode = sstr(src["endCode"])
	s.EndSource = sstr(src["endSource"])
	s.PlugState = sstr(src["plugState"])
	s.GatewayMac = sstr(src["gatewayMac"])
	s.DeviceNo = sstr(src["deviceNo"])
	s.DeviceNum = sstr(src["deviceNumber"])
	return s, nil
}

// SiteInfo 站点信息 + 计费规则（QuerySateService）。
func (c *Client) SiteInfo(ctx context.Context, deviceQrNo string) (map[string]any, error) {
	d, e := c.call(ctx, "QuerySateService", map[string]any{"deviceQrNo": deviceQrNo})
	if e != nil {
		return nil, e
	}
	m, _ := d.(map[string]any)
	return m, nil
}

// Orders 我的充电订单（分页，最新在前）。
func (c *Client) Orders(ctx context.Context) ([]map[string]any, error) {
	d, e := c.call(ctx, "QueryOrderChargeService", map[string]any{"userId": c.Cred.UserID, "pageNo": 0, "pageSize": 10})
	if e != nil {
		return nil, e
	}
	arr, _ := d.([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, x := range arr {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, nil
}
