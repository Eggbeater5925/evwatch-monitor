// Package chargeland is a Go port of evwatch/chargeland.py — 充电啦充电桩（第三家充电平台，贡献提交 d615505）。
// 明文 JSON，无加密无签名；token 在请求头 wxtoken（JWT，约 10 天）。
package chargeland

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
	BaseURL    = "https://wx.chargeland.cn"
	AppID      = "wx67a648540f799426"
	MPVersion  = "110"
	OEMCode    = "xiaolan"
	UA         = "Mozilla/5.0 (iPhone; CPU iPhone OS 27_0_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.81(0x18005132) NetType/WIFI Language/zh_CN"
	PoolAbort  = "远程APP停止"
	StopCode11 = 11 // 充电过流
)

type Error struct {
	Code any
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("code=%v errmsg=%s", e.Code, e.Msg) }

type Credentials struct{ Token string }

func CredentialsFromConfig(c *config.Config) Credentials {
	v, _ := c.Src("chargeland")["token"].(string)
	return Credentials{Token: strings.TrimSpace(v)}
}

type Client struct {
	Cred    Credentials
	HTTP    *http.Client
	BaseURL string // 可覆盖（测试用）
}

func New(c *config.Config) *Client {
	return &Client{Cred: CredentialsFromConfig(c), HTTP: &http.Client{Timeout: 15 * time.Second}, BaseURL: BaseURL}
}

func (c *Client) base() string {
	if c.BaseURL != "" {
		return c.BaseURL
	}
	return BaseURL
}

func (c *Client) do(ctx context.Context, path string, fields map[string]any, jsonBody bool, okCodes ...float64) (map[string]any, error) {
	if c.Cred.Token == "" {
		return nil, &Error{-1, "chargeland: token 未配置"}
	}
	var body []byte
	ctype := "application/x-www-form-urlencoded"
	if jsonBody {
		b, _ := json.Marshal(fields)
		body = b
		ctype = "application/json"
	} else {
		parts := make([]string, 0, len(fields))
		for k, v := range fields {
			if v == nil {
				continue
			}
			parts = append(parts, k+"="+urlQueryEscape(fmt.Sprint(v)))
		}
		body = []byte(strings.Join(parts, "&"))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", UA)
	req.Header.Set("Referer", "https://servicewechat.com/"+AppID+"/"+MPVersion+"/page-frame.html")
	req.Header.Set("content-type", ctype)
	req.Header.Set("Lang", "zh")
	req.Header.Set("CLIENT-PLATFORM", "MP-WEIXIN")
	req.Header.Set("CLIENT-VERSION", "3.0")
	req.Header.Set("oemCode", OEMCode)
	req.Header.Set("wxtoken", c.Cred.Token)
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
	code, _ := obj["code"].(float64)
	ok := len(okCodes) == 0 && code == 0
	for _, k := range okCodes {
		if code == k {
			ok = true
		}
	}
	if !ok {
		msg, _ := obj["errmsg"].(string)
		if msg == "" {
			msg, _ = obj["msg"].(string)
		}
		return nil, &Error{obj["code"], msg}
	}
	return obj, nil
}

func urlQueryEscape(s string) string {
	r := strings.NewReplacer(" ", "%20", "+", "%2B", "&", "%26", "=", "%3D", "#", "%23", "%", "%25", "?", "%3F", "/", "%2F", ":", "%3A")
	return r.Replace(s)
}

func (c *Client) get(ctx context.Context, path string, fields map[string]any) (map[string]any, error) {
	return c.do(ctx, path, fields, false)
}

func (c *Client) ChargingOrder(ctx context.Context) ([]map[string]any, error) {
	o, e := c.do(ctx, "/wx/center/wxChargingOrder", map[string]any{"devType": 1}, false)
	if e != nil {
		return nil, e
	}
	d := o["data"]
	if arr, ok := d.([]any); ok {
		out := []map[string]any{}
		for _, x := range arr {
			if m, ok := x.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out, nil
	}
	if m, ok := d.(map[string]any); ok {
		if recs, ok := m["records"].([]any); ok {
			out := []map[string]any{}
			for _, x := range recs {
				if mm, ok := x.(map[string]any); ok {
					out = append(out, mm)
				}
			}
			return out, nil
		}
	}
	return nil, nil
}

func (c *Client) MyOrders(ctx context.Context, orderType, page, size int) ([]map[string]any, error) {
	o, e := c.do(ctx, "/wx/center/wxMyOrder", map[string]any{"total": 0, "size": size, "page": page, "searchCount": true, "pages": 2, "orderType": orderType}, true)
	if e != nil {
		return nil, e
	}
	d, _ := o["data"].(map[string]any)
	if d == nil {
		return nil, nil
	}
	inner, _ := d["data"].(map[string]any)
	recs, _ := inner["records"].([]any)
	out := []map[string]any{}
	for _, x := range recs {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out, nil
}

func (c *Client) RealData(ctx context.Context, orderNo, chargeCode string, gun int) (map[string]any, error) {
	o, e := c.do(ctx, "/wx/wxchargestation/getRealData", map[string]any{"orderNo": orderNo, "gun": gun, "chargeCode": chargeCode}, false)
	if e != nil {
		return nil, e
	}
	d, _ := o["data"].(map[string]any)
	return d, nil
}

func (c *Client) StopCharge(ctx context.Context, orderNo, chargeCode string, gun, chargePile int) (map[string]any, error) {
	o, e := c.do(ctx, "/wx/wxchargestation/stopcharge", map[string]any{"gun": gun, "chargeCode": chargeCode, "chargePile": chargePile, "orderNo": orderNo}, false)
	if e != nil {
		return nil, e
	}
	d, _ := o["data"].(map[string]any)
	return d, nil
}

func num(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}
func str(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// OrderActive 还在充/未结算：payStatus != "1"（接口用字符串或数字都行）。
func OrderActive(o map[string]any) bool {
	if o == nil {
		return false
	}
	if v, ok := o["payStatus"]; ok && v != nil {
		return str(v) != "1"
	}
	return str(o["chargeStatus"]) != "1"
}

// Snapshot 一次快照：在充带实时数据；结束后只有订单字段。
type Snapshot struct {
	TS          int64
	Idle        bool
	Active      bool
	OrderID     string
	OrderNo     string
	ChargeCode  string
	Station     string
	Gun         int
	StartTime   string
	EndTime     string
	Power       float64
	Voltage     float64
	Current     float64
	Quantity    float64
	Cost        float64
	TotalAmount float64
	ChargePower float64
	ChargeLong  float64
	StopReason  string
	StopText    string
	Temperature float64
	ChargeTime  float64

	ChargeStatus  any
	PayStatus     any
	ServiceAmount float64
}

func (s *Snapshot) Text() string {
	if s == nil || s.Idle {
		return "当前没有进行中的充电"
	}
	t := "已结束"
	if s.Active {
		t = "充电中"
	}
	return fmt.Sprintf("chargeland %s 订单 %s %.0fW %.2f度 ¥%.2f", t, s.OrderNo, s.Power, s.Quantity, s.TotalAmount)
}

func (c *Client) currentOrder(ctx context.Context) map[string]any {
	if rows, e := c.ChargingOrder(ctx); e == nil {
		for _, r := range rows {
			if str(r["orderNo"]) != "" {
				return r
			}
		}
	}
	if rows, e := c.MyOrders(ctx, 1, 1, 5); e == nil {
		for _, r := range rows {
			if OrderActive(r) {
				return r
			}
		}
	}
	return nil
}

// Snapshot 拉一份当前状态。
func (c *Client) Snapshot(ctx context.Context) (*Snapshot, error) {
	s := &Snapshot{TS: time.Now().Unix()}
	o := c.currentOrder(ctx)
	if o == nil {
		s.Idle = true
		return s, nil
	}
	s.Idle = false
	s.Active = OrderActive(o)
	s.OrderID = str(o["id"])
	s.OrderNo = str(o["orderNo"])
	s.ChargeCode = str(o["chargepileNo"])
	s.Station = str(o["electricName"])
	s.Gun = 1
	if v := num(o["chargeGum"]); v > 0 {
		s.Gun = int(v)
	}
	s.StartTime = str(o["startTime"])
	s.EndTime = str(o["endTime"])
	s.ChargePower = num(o["chargePower"])
	s.Quantity = num(o["chargeQuantity"])
	s.ChargeLong = num(o["chargeLongtime"])
	s.Cost = num(o["chargeAmount"])
	s.ServiceAmount = num(o["serviceAmount"])
	s.TotalAmount = num(o["totalAmount"])
	s.ChargeStatus = o["chargeStatus"]
	s.PayStatus = o["payStatus"]
	s.StopReason = str(o["stopReason"])
	s.StopText = str(o["stopReasonstr"])
	s.Power = s.ChargePower
	if s.Active {
		if rd, e := c.RealData(ctx, s.OrderNo, s.ChargeCode, s.Gun); e == nil && rd != nil {
			if v := num(rd["chargePower"]); v > 0 {
				s.Power = v
			}
			s.Voltage = num(rd["outPutVoltage"])
			s.Current = num(rd["current"])
			if v := num(rd["chargeQuantity"]); v > 0 {
				s.Quantity = v
			}
			s.Cost = num(rd["chargeCost"])
			s.Temperature = num(rd["temperature"])
			s.ChargeTime = num(rd["chargeTime"])
		}
	}
	return s, nil
}

// PileInfo 桩信息 + 费率模板（getChargepileInfo）。
func (c *Client) PileInfo(ctx context.Context, chargeCode string) (map[string]any, error) {
	o, e := c.do(ctx, "/wx/wxchargestation/getChargepileInfo", map[string]any{"code": chargeCode}, false)
	if e != nil {
		return nil, e
	}
	d, _ := o["data"].(map[string]any)
	if d == nil {
		return map[string]any{}, nil
	}
	if inner, ok := d["data"].(map[string]any); ok {
		return inner, nil
	}
	return d, nil
}
