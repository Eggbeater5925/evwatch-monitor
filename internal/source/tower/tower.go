// Package tower is the Go port of evwatch/tower.py — 中国铁塔充电桩.
// Plain JSON API, Bearer JWT (from config Sources["tower"]).
package tower

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"evwatch/internal/config"
)

const (
	BaseURL    = "https://charge-api.chinatowercom.cn:18443"
	AppID      = "wxf295d9e03b73e077"
	UA         = "Mozilla/5.0 (iPhone; CPU iPhone OS 26_6_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.79(0x18004f30) NetType/WIFI Language/zh_CN"
	OKCode     = 200
	KickedCode = 303
)

type Error struct {
	Code int
	Msg  string
}

func (e *Error) Error() string { return fmt.Sprintf("code=%d msg=%s", e.Code, e.Msg) }

type Credentials struct {
	Authorization string // no "Bearer " prefix
	DeviceID      string
	Host          string
}

func CredentialsFromConfig(c *config.Config) Credentials {
	m := c.Src("tower")
	s := func(k string) string { v, _ := m[k].(string); return v }
	auth := strings.TrimSpace(s("authorization"))
	if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		auth = strings.TrimSpace(auth[7:])
	}
	dev := s("device_id")
	if dev == "" {
		dev = "abc123"
	}
	host := s("host")
	if host == "" {
		host = BaseURL
	}
	return Credentials{Authorization: auth, DeviceID: dev, Host: host}
}

type Client struct {
	Cred Credentials
	HTTP *http.Client
}

func New(c *config.Config) *Client {
	return &Client{Cred: CredentialsFromConfig(c), HTTP: &http.Client{Timeout: 15 * time.Second}}
}

func (c *Client) Post(ctx context.Context, path string, payload any) (json.RawMessage, error) {
	if c.Cred.Authorization == "" {
		return nil, &Error{0, "tower: authorization 未配置"}
	}
	if payload == nil {
		payload = map[string]any{}
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Cred.Host+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/json;charset=UTF-8")
	req.Header.Set("deviceId", c.Cred.DeviceID)
	req.Header.Set("Authorization", "Bearer "+c.Cred.Authorization)
	req.Header.Set("platform", "wechat")
	req.Header.Set("User-Agent", UA)
	req.Header.Set("Referer", "https://servicewechat.com/"+AppID+"/84/page-frame.html")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	txt := strings.TrimSpace(string(raw))
	if txt == "" {
		return nil, nil
	}
	var obj struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(txt), &obj); err != nil {
		return nil, &Error{0, "返回不是 JSON: " + txt[:min(120, len(txt))]}
	}
	if obj.Code != OKCode {
		return nil, &Error{obj.Code, obj.Msg}
	}
	return obj.Data, nil
}

func (c *Client) Charging(ctx context.Context) (json.RawMessage, error) {
	return c.Post(ctx, "/charge/core/toc/charging/list", nil)
}

func EndChargePayload(plugID any, orderNum string, openDoor bool) map[string]any {
	// plugId in endCharge is a number in the captured mini program.
	var pid any = plugID
	if f, err := strconv.ParseFloat(fmt.Sprint(plugID), 64); err == nil {
		pid = f
	}
	od := 0
	if openDoor {
		od = 1
	}
	return map[string]any{"plugId": pid, "orderNum": orderNum, "openDoor": od}
}

func (c *Client) EndCharge(ctx context.Context, plugID any, orderNum string, openDoor bool) error {
	_, err := c.Post(ctx, "/charge/core/toc/charge/endCharge", EndChargePayload(plugID, orderNum, openDoor))
	return err
}

// StartPayload matches evwatch/tower.py start_payload.
func StartPayload(plugID any, full bool, hours int, payMoney any, paymentMethod, payType int, chargeType *int, siteType int) map[string]any {
	ct := 5
	if full {
		ct = 0
	}
	if chargeType != nil {
		ct = *chargeType
	}
	t := 0
	if !full {
		t = hours
	}
	typ := 1
	if siteType == 7 {
		typ = 2
	}
	return map[string]any{
		"plugId": fmt.Sprint(plugID), "time": t, "unit": "h", "sourceType": 1,
		"paymentMethod": paymentMethod, "payType": payType, "payMoney": payMoney,
		"chargeType": ct, "type": typ, "startType": 1,
	}
}

func (c *Client) StartCharge(ctx context.Context, payload map[string]any) (json.RawMessage, error) {
	return c.Post(ctx, "/charge/bridge/toc/charge/start", payload)
}

// Snapshot is the flattened charging/list or detail snapshot (snap_from_detail).
type Snapshot struct {
	OrderNum    string
	PlugNum     string
	PlugID      any
	Station     string
	ElapsedS    float64
	Power       float64
	Current     float64
	Voltage     float64
	Degree      float64
	Cost        float64
	Prepaid     float64
	ChargeType  int
	ReadCurrent bool
	HasDegree   bool
	Raw         map[string]any
}

// SnapshotFromData flattens charging/list's data; returns nil when no active charge.
func SnapshotFromData(data json.RawMessage) *Snapshot {
	if len(data) == 0 {
		return nil
	}
	var top map[string]any
	if json.Unmarshal(data, &top) != nil {
		return nil
	}
	res, _ := top["resData"].(map[string]any)
	if res == nil || len(res) == 0 {
		return nil
	}
	f := func(k string) float64 { v, _ := res[k].(float64); return v }
	s := func(k string) string { v, _ := res[k].(string); return v }
	sn := &Snapshot{OrderNum: s("orderNum"), PlugNum: s("plugNum"), PlugID: res["plugId"], Station: s("stationName"),
		Power: f("power"), Current: f("current"), Voltage: f("voltage"), Degree: f("chargingDegree"),
		Cost: f("costMoney"), Prepaid: f("paymentMoney"), ChargeType: int(f("chargeType")),
		ReadCurrent: top["isReadCurrent"] == true, HasDegree: top["isDisplayDegree"] == true, Raw: res}
	if t, ok := res["chargingTimeTotal"].(float64); ok {
		sn.ElapsedS = t * 60
	}
	return sn
}

func (s *Snapshot) Text() string {
	if s == nil {
		return "当前没有进行中的充电"
	}
	return fmt.Sprintf("充电中: %s  插口 %s  桩 %.2fkW  已充 %.0f分钟  已扣 ¥%.2f", s.Station, s.PlugNum, s.Power/1000, s.ElapsedS/60, s.Cost)
}
