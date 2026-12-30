package sczx

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"evwatch/internal/config"
)

const sampleSN = "BT000000000000000000000001"

// sampleBatteryJSON is the sanitized [283] capture shape (status=2, idle
// current 0.0, chargeTime null, 16 LFP cells). Only identity strings differ.
const sampleBatteryJSON = `{
  "id": 100001,
  "sn": "BT000000000000000000000001",
  "bmsSn": "BMS00000000000000000001",
  "hwid": "BT000000000000000000000001",
  "categoryId": 1,
  "categoryName": "4850",
  "bmsType": 1,
  "cellType": 1,
  "status": 1,
  "bmsStatus": 0,
  "isBluetooth": 0,
  "replaceStatus": 0,
  "shareRole": 0,
  "shareCount": 0,
  "productionDate": "2026-07-23",
  "batteryData": {
    "vcellMaxVolDiff": 3,
    "currenta": 0.0,
    "soc": 70,
    "tcell": [19, 19, 19],
    "qout": 1740,
    "cycles": 4,
    "preFetSta": 0,
    "soh": 100.0,
    "forceCtlState": 0,
    "tenv": 0.0,
    "mint": 19.0,
    "batAlarm": ["0"],
    "providerId": 2,
    "balSta": 0,
    "qin": 1900,
    "temperature": 19.0,
    "bmsId": "BT000000000000000000000001",
    "uploadtime": "2026-12-30 12:55:40",
    "minv": 3.325,
    "maxv": 3.328,
    "cfetState": 1,
    "rssi": 31,
    "dfetState": 1,
    "maxt": 19.0,
    "batFaultStr": "无",
    "batteryMileage": 90,
    "batFault": ["0"],
    "chargeTime": null,
    "heatFetSta": 0,
    "tmos": 24,
    "socLk": 0,
    "vcell": [3.327, 3.327, 3.327, 3.328, 3.327, 3.326, 3.326, 3.326, 3.326, 3.325, 3.325, 3.325, 3.325, 3.326, 3.326, 3.325],
    "totalv": 53.2,
    "batAlarmStr": "无",
    "status": 2,
    "curQ": 35055
  }
}`

func envelopeJSON(data string) string {
	return fmt.Sprintf(`{"code":200,"message":"操作成功","msg":"操作成功","success":true,"data":%s}`, data)
}

func newTestClient(t *testing.T, handler http.HandlerFunc) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &Client{Token: "test-token", HTTP: srv.Client(), BaseURL: srv.URL}, srv
}

func TestSnapshotParsesCaptureShape(t *testing.T) {
	var seenPath, seenSN, seenAuth, seenApp, seenChannel, seenContentType string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenSN = r.URL.Query().Get("sn")
		seenAuth = r.Header.Get("Authori-Zation")
		seenApp = r.Header.Get("APP")
		seenChannel = r.Header.Get("channel")
		seenContentType = r.Header.Get("content-type")
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		w.Header().Set("content-type", "application/json")
		_, _ = io.WriteString(w, envelopeJSON(sampleBatteryJSON))
	})

	s, err := c.Snapshot(context.Background(), sampleSN)
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if seenPath != "/api/front/battery/bms/bms/sn" || seenSN != sampleSN {
		t.Fatalf("path/sn = %q %q", seenPath, seenSN)
	}
	if seenAuth != "TOKEN_USER:test-token" {
		t.Fatalf("Authori-zation = %q", seenAuth)
	}
	if seenApp != "scw" || seenChannel != "mini_wx" || seenContentType != "application/json" {
		t.Fatalf("headers app=%q channel=%q content-type=%q", seenApp, seenChannel, seenContentType)
	}

	if s.SN != sampleSN || s.BatteryID != 100001 || s.BMSSN != "BMS00000000000000000001" {
		t.Fatalf("identity = %+v", s)
	}
	if s.Status != 2 || s.StatusText != "放电中" || s.Charging || !s.Online {
		t.Fatalf("status fields = %+v", s)
	}
	if s.SOC != 70 || s.Voltage != 53.2 || s.Current != 0 || s.PowerW != 0 {
		t.Fatalf("core values = %+v", s)
	}
	if s.RemainingAh != 35.055 || s.Remain != "35.06Ah" {
		t.Fatalf("capacity = %v %q", s.RemainingAh, s.Remain)
	}
	if s.RangeKm != 90 || s.SOH != 100 || s.Cycles != 4 {
		t.Fatalf("health/range = %v %v %v", s.RangeKm, s.SOH, s.Cycles)
	}
	if len(s.Cells) != 16 || s.Cells[0] != 3.327 || s.Cells[15] != 3.325 {
		t.Fatalf("cells = %v", s.Cells)
	}
	if s.CellMinV != 3.325 || s.CellMaxV != 3.328 || s.CellDiffV != 0.003 {
		t.Fatalf("cell min/max/diff = %v %v %v", s.CellMinV, s.CellMaxV, s.CellDiffV)
	}
	if s.TempC != 19 || s.EnvTempC != 0 || s.MosTempC != 24 || s.CellMinT != 19 || s.CellMaxT != 19 {
		t.Fatalf("temps = %+v", s)
	}
	if len(s.CellTemps) != 3 || s.CellTemps[0] != 19 {
		t.Fatalf("cell temps = %v", s.CellTemps)
	}
	if s.UploadTimeRaw != "2026-12-30 12:55:40" {
		t.Fatalf("uploadtime raw = %q", s.UploadTimeRaw)
	}
	wantTS := time.Date(2026, 12, 30, 12, 55, 40, 0, time.FixedZone("CST", 8*3600))
	if !s.UploadedAt.Equal(wantTS) {
		t.Fatalf("UploadedAt = %v, want %v", s.UploadedAt, wantTS)
	}
	if s.ChargeTime != "" {
		t.Fatalf("chargeTime = %q", s.ChargeTime)
	}
	if !s.HasCellType || s.CellType != 1 || s.CategoryName != "4850" || s.BMSType != 1 {
		t.Fatalf("metadata = %+v", s)
	}
	if s.CFetState != 1 || s.DFetState != 1 || s.PreFetSta != 0 || s.ForceCtlState != 0 ||
		s.BalSta != 0 || s.SocLk != 0 || s.RSSI != 31 || s.ProviderID != 2 {
		t.Fatalf("diagnostics = %+v", s)
	}
	if s.AlarmText != "无" || s.FaultText != "无" || len(s.Alarms) != 1 || s.Alarms[0] != "0" {
		t.Fatalf("alarm diagnostics = %+v", s)
	}
	// The raw outer status=1 is binding state and must never leak into Charging.
	if s.Charging {
		t.Fatal("status=2 must not be charging even when outer status=1 and MOS bits are on")
	}
}

func TestStatusTableAndCharging(t *testing.T) {
	cases := []struct {
		status   int
		text     string
		charging bool
		online   bool
	}{
		{0, "空闲中", false, true},
		{1, "充电中", true, true},
		{2, "放电中", false, true},
		{-1, "离线中", false, false},
		{3, "未知", false, true},
		{99, "未知", false, true},
	}
	for _, tc := range cases {
		b := Battery{SN: sampleSN, BatteryData: &BatteryData{Status: tc.status, SOC: 50}}
		s := b.ToSnapshot()
		if s.StatusText != tc.text || s.Charging != tc.charging || s.Online != tc.online {
			t.Errorf("status %d => text=%q charging=%v online=%v", tc.status, s.StatusText, s.Charging, s.Online)
		}
	}
	// Even if current/MOS say charging, only status==1 counts.
	b := Battery{BatteryData: &BatteryData{Status: 2, CurrentA: 3.5, CFetState: 1}}
	if b.ToSnapshot().Charging {
		t.Fatal("current/MOS alone must not set Charging")
	}
	// Synthetic charging fixture keeps positive current and chargeTime text.
	b = Battery{BatteryData: &BatteryData{Status: 1, CurrentA: 3.5, TotalV: 53.2, ChargeTime: []byte(`"45分钟"`)}}
	s := b.ToSnapshot()
	if !s.Charging || s.ChargeTime != "45分钟" || math.Abs(s.PowerW-53.2*3.5) > 1e-9 {
		t.Fatalf("synthetic charging = %+v", s)
	}
}

func TestFormatRemainAh(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		in   *float64
		want string
	}{
		{nil, ""},
		{f(0), "0.00Ah"},
		{f(35055), "35.06Ah"},
		{f(35054), "35.05Ah"},
		{f(1900), "1.90Ah"},
	}
	for _, tc := range cases {
		if got := FormatRemainAh(tc.in); got != tc.want {
			t.Errorf("FormatRemainAh(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestSnapshotRobustness(t *testing.T) {
	// missing curQ distinct from zero curQ
	b := Battery{BatteryData: &BatteryData{Status: 0}}
	s := b.ToSnapshot()
	if s.Remain != "" || s.RemainingAh != 0 {
		t.Fatalf("missing curQ => %q %v", s.Remain, s.RemainingAh)
	}
	zero := 0.0
	b = Battery{BatteryData: &BatteryData{Status: 0, CurQ: &zero}}
	if s := b.ToSnapshot(); s.Remain != "0.00Ah" || s.RemainingAh != 0 {
		t.Fatalf("zero curQ => %q %v", s.Remain, s.RemainingAh)
	}
	// SOC clamp
	if got := (&Battery{BatteryData: &BatteryData{SOC: -1}}).ToSnapshot().SOC; got != 0 {
		t.Errorf("soc -1 => %v", got)
	}
	if got := (&Battery{BatteryData: &BatteryData{SOC: 101}}).ToSnapshot().SOC; got != 100 {
		t.Errorf("soc 101 => %v", got)
	}
	// numeric chargeTime is stringified
	b = Battery{BatteryData: &BatteryData{ChargeTime: json.RawMessage(`45`)}}
	if got := b.ToSnapshot().ChargeTime; got != "45" {
		t.Errorf("numeric chargeTime => %q", got)
	}
	// invalid uploadtime -> zero UploadedAt (never now())
	b = Battery{BatteryData: &BatteryData{UploadTime: "bad-time"}}
	if !b.ToSnapshot().UploadedAt.IsZero() {
		t.Errorf("invalid uploadtime => %v", b.ToSnapshot().UploadedAt)
	}
}

func TestBusinessAndHTTPErrors(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		check  func(error) bool
	}{
		{"http401", 401, `{}`, func(e error) bool { return errors.Is(e, ErrTokenInvalid) }},
		{"business401", 200, `{"code":401,"message":"no auth","data":null}`, func(e error) bool { return errors.Is(e, ErrTokenInvalid) }},
		{"business500", 200, `{"code":500,"message":"服务异常","data":null}`, func(e error) bool {
			var ae *APIError
			return errors.As(e, &ae) && ae.Code == 500 && ae.Message == "服务异常"
		}},
		{"notjson", 200, `<html>bad gateway</html>`, func(e error) bool { return e != nil }},
		{"http500", 500, `oops`, func(e error) bool { return e != nil }},
		{"data_null", 200, `{"code":200,"success":true,"data":null}`, func(e error) bool { return errors.Is(e, ErrNoBatteryData) }},
		{"batteryData_null", 200, envelopeJSON(`{"sn":"x","batteryData":null}`), func(e error) bool { return errors.Is(e, ErrNoBatteryData) }},
		{"empty_object_data", 200, `{"code":200,"success":true,"data":{}}`, func(e error) bool { return errors.Is(e, ErrNoBatteryData) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			_, err := c.Snapshot(context.Background(), sampleSN)
			if err == nil || !tc.check(err) {
				t.Fatalf("err = %v (check failed)", err)
			}
		})
	}
}

func TestGzipResponse(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		_, _ = io.WriteString(zw, envelopeJSON(sampleBatteryJSON))
		_ = zw.Close()
		w.Header().Set("content-encoding", "gzip")
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write(buf.Bytes())
	})
	if _, err := c.Snapshot(context.Background(), sampleSN); err != nil {
		t.Fatalf("gzip snapshot: %v", err)
	}
}

func TestBindListObjectAndArray(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
		want int
	}{
		{"object", `{"page":1,"limit":100,"total":1,"list":[` + sampleBatteryJSON + `]}`, 1},
		{"array", `[` + sampleBatteryJSON + `]`, 1},
		{"null", `null`, 0},
		{"empty", `{"list":[]}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/front/battery/user/bind/list" {
					t.Errorf("path = %s", r.URL.Path)
				}
				if r.URL.Query().Get("page") != "1" || r.URL.Query().Get("limit") != "100" {
					t.Errorf("query = %s", r.URL.RawQuery)
				}
				_, _ = io.WriteString(w, envelopeJSON(tc.data))
			})
			list, err := c.BindList(context.Background())
			if err != nil {
				t.Fatalf("BindList: %v", err)
			}
			if len(list) != tc.want {
				t.Fatalf("len = %d, want %d", len(list), tc.want)
			}
		})
	}
}

func TestCredentialsFromConfig(t *testing.T) {
	c := &config.Config{Sources: map[string]map[string]any{
		"sczx": {"token": "  abc  ", "battery_sn": " BT1 "},
	}}
	got := CredentialsFromConfig(c)
	if got.Token != "abc" || got.BatterySN != "BT1" {
		t.Fatalf("credentials = %+v", got)
	}
	if (CredentialsFromConfig(nil)) != (Credentials{}) {
		t.Fatal("nil config should give zero credentials")
	}
	cl := New(c)
	if cl.Token != "abc" || cl.BaseURL != BaseURL || cl.HTTP == nil {
		t.Fatalf("New client = %+v", cl)
	}
}

func TestSnapshotWithoutTokenDoesNotCallServer(t *testing.T) {
	called := false
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) { called = true })
	c.Token = ""
	if _, err := c.Snapshot(context.Background(), sampleSN); err == nil {
		t.Fatal("expected missing-token error")
	}
	if called {
		t.Fatal("server should not be called without token")
	}
}

func TestSnapshotContextCancellation(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Snapshot(ctx, sampleSN); err == nil {
		t.Fatal("expected canceled error")
	}
}

func TestGPSRequest(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/front/battery/bms/bms/gps" || r.URL.Query().Get("sn") != sampleSN {
			t.Errorf("gps path/query = %s %s", r.URL.Path, r.URL.RawQuery)
		}
		_, _ = io.WriteString(w, envelopeJSON(`{"lat":39.9087,"lng":116.3975,"providerId":2,"bmsId":"`+sampleSN+`","odo":227,"ts":"2026-12-30 12:55:18"}`))
	})
	p, err := c.GPS(context.Background(), sampleSN)
	if err != nil {
		t.Fatal(err)
	}
	if p.Lat != 39.9087 || p.Lng != 116.3975 || p.Odo != 227 || p.BMSID != sampleSN {
		t.Fatalf("gps = %+v", p)
	}
}

func TestSnapshotDoesNotExposeTokenInError(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		_, _ = io.WriteString(w, "boom")
	})
	c.Token = "super-secret-token"
	_, err := c.Snapshot(context.Background(), sampleSN)
	if err == nil || strings.Contains(err.Error(), "super-secret-token") {
		t.Fatalf("error should not leak token: %v", err)
	}
}

func TestSendCodeAndLoginSMS(t *testing.T) {
	var step string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		// login endpoints must not carry the (possibly stale) token
		if r.Header.Get("Authori-Zation") != "" {
			t.Errorf("%s should not send Authori-zation", r.URL.Path)
		}
		switch r.URL.Path {
		case "/api/front/sendCode":
			step = "send"
			if r.Method != http.MethodPost || r.Header.Get("content-type") != "application/x-www-form-urlencoded" {
				t.Errorf("sendCode method/content-type = %s %q", r.Method, r.Header.Get("content-type"))
			}
			body, _ := io.ReadAll(r.Body)
			if string(body) != "phone=13800138000" {
				t.Errorf("sendCode body = %q", body)
			}
			_, _ = io.WriteString(w, `{"code":200,"message":"发送成功","msg":"发送成功","data":null,"success":true}`)
		case "/api/front/login/mobile":
			step = "login"
			if r.Method != http.MethodPost || r.Header.Get("content-type") != "application/json" {
				t.Errorf("login method/content-type = %s %q", r.Method, r.Header.Get("content-type"))
			}
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["phone"] != "13800138000" || body["captcha"] != "123456" || body["loginChannel"] != float64(1) {
				t.Errorf("login body = %#v", body)
			}
			_, _ = io.WriteString(w, envelopeJSON(`{"token":"new-token","uid":100001,"nikeName":"测试用户","phone":"13800138000"}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	c.Token = "stale-token-must-not-be-sent"
	if err := c.SendCode(context.Background(), "13800138000"); err != nil {
		t.Fatalf("SendCode: %v", err)
	}
	if step != "send" {
		t.Fatalf("step after SendCode = %q", step)
	}
	res, err := c.LoginSMS(context.Background(), "13800138000", "123456")
	if err != nil {
		t.Fatalf("LoginSMS: %v", err)
	}
	if step != "login" || res.Token != "new-token" || res.UID != 100001 || res.Phone != "13800138000" {
		t.Fatalf("login result = %+v step=%q", res, step)
	}
	// missing fields are rejected client-side
	if err := c.SendCode(context.Background(), " "); err == nil {
		t.Fatal("expected empty-phone error")
	}
	if _, err := c.LoginSMS(context.Background(), "13800138000", ""); err == nil {
		t.Fatal("expected empty-captcha error")
	}
}

func TestLoginSMSErrorPassesMessage(t *testing.T) {
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"code":500,"message":"验证码已过期","msg":"验证码已过期","data":null,"success":false}`)
	})
	_, err := c.LoginSMS(context.Background(), "13800138000", "000000")
	var ae *APIError
	if !errors.As(err, &ae) || ae.Message != "验证码已过期" {
		t.Fatalf("err = %v", err)
	}
}

func TestBuzzerAndMOSControlRequestBodies(t *testing.T) {
	var paths []string
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Method != http.MethodPost {
			t.Errorf("%s method = %s", r.URL.Path, r.Method)
		}
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		switch r.URL.Path {
		case "/api/front/battery/bms/buzzer/control":
			if b["sn"] != sampleSN || b["status"] != float64(1) {
				t.Errorf("buzzer body = %#v", b)
			}
			_, _ = io.WriteString(w, `{"code":200,"success":true,"data":true}`)
		case "/api/front/battery/bms/distribution":
			if b["sn"] != sampleSN || b["providerId"] != float64(2) || b["cmdType"] != float64(2) || b["cmdDetail"] != float64(5) || b["businessId"] != float64(100001) {
				t.Errorf("distribution body = %#v", b)
			}
			_, _ = io.WriteString(w, `{"code":200,"success":true,"data":true}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	if err := c.BuzzerControl(context.Background(), sampleSN, 1); err != nil {
		t.Fatalf("BuzzerControl: %v", err)
	}
	if err := c.MOSControl(context.Background(), sampleSN, "BMS00000000000000000001", 2, 5, 100001); err != nil {
		t.Fatalf("MOSControl: %v", err)
	}
	if len(paths) != 2 {
		t.Fatalf("paths = %v", paths)
	}
	if err := c.MOSControl(context.Background(), sampleSN, "bms", 2, 0, 0); err == nil {
		t.Fatal("providerId=2 without businessId should be rejected locally")
	}
}

func TestMOSActionsAndProviderMap(t *testing.T) {
	if got := MOSActions(2); len(got) != 2 || got[0].Detail != 0 || got[0].Label != "关闭充放电功能" || got[1].Detail != 5 {
		t.Fatalf("actions(2) = %+v", got)
	}
	if got := MOSActions(4); len(got) != 4 || got[0].Detail != 20 || got[3].Detail != 23 {
		t.Fatalf("actions(4) = %+v", got)
	}
	if got := MOSActions(1); got != nil {
		t.Fatalf("actions(1) = %+v", got)
	}
	if p, ok := ProviderIDFromBMSType(1); !ok || p != 2 {
		t.Fatalf("provider map 1 => %d %v", p, ok)
	}
	if _, ok := ProviderIDFromBMSType(99); ok {
		t.Fatal("unknown bmsType should not map")
	}
}

func TestLowBatteryConfigGetAndSet(t *testing.T) {
	var gotSet map[string]any
	c, _ := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/front/battery/getUserLowBatteryConfig":
			if r.Method != http.MethodGet || r.URL.Query().Get("sn") != sampleSN {
				t.Errorf("get low battery request = %s %s", r.Method, r.URL.RawQuery)
			}
			_, _ = io.WriteString(w, envelopeJSON(`{"id":100001,"userId":100001,"sn":"`+sampleSN+`","status":1,"notDisturbStatus":0,"startTime":"23:00:00","endTime":"08:00:00"}`))
		case "/api/front/battery/setUserLowBatteryConfig":
			if r.Method != http.MethodPost {
				t.Errorf("set low battery method = %s", r.Method)
			}
			_ = json.NewDecoder(r.Body).Decode(&gotSet)
			_, _ = io.WriteString(w, `{"code":200,"message":"操作成功","data":null,"success":true}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})
	cfg, err := c.GetLowBatteryConfig(context.Background(), sampleSN)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ID != 100001 || cfg.Status != 1 || cfg.NotDisturbStatus != 0 || cfg.StartTime != "23:00:00" || cfg.EndTime != "08:00:00" {
		t.Fatalf("config = %+v", cfg)
	}
	cfg.NotDisturbStatus = 1
	cfg.Status = 1
	if err := c.SetLowBatteryConfig(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if gotSet["id"] != float64(100001) || gotSet["status"] != float64(1) || gotSet["notDisturbStatus"] != float64(1) ||
		gotSet["startTime"] != "23:00:00" || gotSet["endTime"] != "08:00:00" || gotSet["sn"] != sampleSN {
		t.Fatalf("set body = %#v", gotSet)
	}
}
