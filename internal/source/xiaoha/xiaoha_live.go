package xiaoha

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Port of evwatch/hb_crypto.py: the four values the 小哈智电 (HelloBike) mini
// program uses. All verified by selftest KAT — see xiaoha_live_test.go.
const (
	hbHost      = "https://switchpowerapi.hellobike.com"
	hbAppID     = "wx9d7f582059211357"
	hbUA        = "Mozilla/5.0 (iPhone; CPU iPhone OS 26_6_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 MicroMessenger/8.0.79(0x18004f30) NetType/WIFI Language/zh_CN"
	hbSignSecrt = "386a09ea946d46f1b4ca3b4e3df8de45"
)

var hbBaseURL = hbHost

type hbSession struct {
	Token      string `json:"token"`
	Ticket     string `json:"ticket"`
	CityCode   string `json:"city_code"`
	Env        string `json:"env"`
	SystemCode string `json:"system_code"`
	Version    string `json:"version"`
	AppVersion string `json:"app_version"`
	ChaosEnv   string `json:"chaos_env"`
}

func loadHBSession(root string) (hbSession, error) {
	b, err := os.ReadFile(filepath.Join(root, "config", "session.json"))
	if err != nil {
		return hbSession{}, fmt.Errorf("读 config/session.json 失败: %w", err)
	}
	var s hbSession
	if err := json.Unmarshal(b, &s); err != nil {
		return s, err
	}
	if s.Env == "" {
		s.Env = "pro"
	}
	if s.SystemCode == "" {
		s.SystemCode = "LB64"
	}
	if s.Version == "" {
		s.Version = "2.1.1"
	}
	if s.AppVersion == "" {
		s.AppVersion = "8.0.79"
	}
	if s.CityCode == "" {
		s.CityCode = "0755"
	}
	if s.ChaosEnv == "" {
		s.ChaosEnv = "pro-1.1.3-beta.1"
	}
	return s, nil
}

func hbKeyIV(env string) ([]byte, []byte) {
	if env == "pro" {
		return []byte("0199bec97dfa5e0d"), []byte("0199bec97dfa5e0d")
	}
	return []byte("1234567890123456"), []byte("1234567890123456")
}

func hbEncrypt(plain, env string) (string, error) {
	key, iv := hbKeyIV(env)
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	pad := 16 - len(plain)%16
	buf := append([]byte(plain), bytes.Repeat([]byte{byte(pad)}, pad)...)
	out := make([]byte, len(buf))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, buf)
	return base64.StdEncoding.EncodeToString(out), nil
}

func hbDecrypt(ct, env string) (string, error) {
	key, iv := hbKeyIV(env)
	raw, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(ct), ""))
	if err != nil {
		return "", err
	}
	if len(raw) == 0 || len(raw)%16 != 0 {
		return "", fmt.Errorf("密文长度不是 16 的倍数: %d", len(raw))
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	out := make([]byte, len(raw))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, raw)
	if len(out) == 0 {
		return "", fmt.Errorf("空明文")
	}
	n := int(out[len(out)-1])
	if n < 1 || n > 16 || n > len(out) {
		return "", fmt.Errorf("PKCS7 padding 不对")
	}
	return string(out[:len(out)-n]), nil
}

func hbSign(plain, ts, nonce string) string {
	m := hmac.New(sha1.New, []byte(hbSignSecrt))
	m.Write([]byte(plain + ts + nonce))
	return hex.EncodeToString(m.Sum(nil))
}

func hbNonce() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(900000))
	return strconv.FormatInt(n.Int64()+100000, 10)
}

func hbBasePayload(s hbSession, action string) map[string]any {
	return map[string]any{
		"systemCode": s.SystemCode, "version": s.Version, "appVersion": s.AppVersion,
		"action": action, "cityCode": s.CityCode,
	}
}

// hbPost encrypts + signs one action and returns its `data` as raw JSON.
func hbPost(ctx context.Context, s hbSession, action string, payload map[string]any) (json.RawMessage, error) {
	plain, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	ct, err := hbEncrypt(string(plain), s.Env)
	if err != nil {
		return nil, err
	}
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	nonce := hbNonce()
	sig := hbSign(string(plain), ts, nonce)

	req, err := newJSONRequest(ctx, hbBaseURL+"/api?"+action, []byte(ct))
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("chaos", "true")
	req.Header.Set("x-chaos-env", s.ChaosEnv)
	req.Header.Set("systemCode", s.SystemCode)
	req.Header.Set("timestamp", ts)
	req.Header.Set("nonce", nonce)
	req.Header.Set("signature", sig)
	req.Header.Set("User-Agent", hbUA)
	req.Header.Set("Referer", "https://servicewechat.com/"+hbAppID+"/12/page-frame.html")

	body, err := doHTTP(req)
	if err != nil {
		return nil, err
	}
	txt := strings.TrimSpace(string(body))
	if !strings.HasPrefix(txt, "{") {
		dec, err := hbDecrypt(txt, s.Env)
		if err != nil {
			return nil, fmt.Errorf("解密响应失败: %w", err)
		}
		txt = dec
	}
	var obj struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal([]byte(txt), &obj); err != nil {
		return nil, err
	}
	if obj.Code != 0 {
		return nil, fmt.Errorf("code=%d msg=%s", obj.Code, obj.Msg)
	}
	return obj.Data, nil
}

// flexNumber turns a JSON string ("65.81") or number (65.81) into float64.
type flexNumber float64

func (f *flexNumber) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "null" || s == "" {
		return nil
	}
	if strings.HasPrefix(s, "\"") {
		var v string
		if err := json.Unmarshal(b, &v); err != nil {
			return err
		}
		v = strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(v), "/V"), "A")
		if v == "" {
			return nil
		}
		x, err := strconv.ParseFloat(v, 64)
		if err != nil {
			return nil
		}
		*f = flexNumber(x)
		return nil
	}
	x, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil
	}
	*f = flexNumber(x)
	return nil
}

type xiaohaLive struct {
	Volt         float64
	Current      float64
	SOC          float64
	ChargeStat   int
	Remain       string
	Endurance    string
	Report       string
	Cells        []float64
	EnvTemp      float64
	MosTemp      float64
	SOH          float64
	RatedVolt    float64
	AH           float64
	Cycles       string
	TotalMileage string
}

// fetchXiaohaVoltage gets the live 小哈 battery snapshot: battery.status for
// voltage/current, battery.detail for SOC/chargeStatus/remainCapacity.
func fetchXiaohaLive(ctx context.Context, s hbSession, batteryNo string) (xiaohaLive, error) {
	p := hbBasePayload(s, "swp.li.user.battery.status")
	p["batteryNo"] = batteryNo
	p["token"], p["ticket"] = s.Token, s.Ticket
	p["chaosChangeBattery"] = true
	data, err := hbPost(ctx, s, "swp.li.user.battery.status", p)
	if err != nil {
		return xiaohaLive{}, err
	}
	var st struct {
		Voltage        flexNumber `json:"voltage"`
		Current        flexNumber `json:"current"`
		CellVoltages   []float64  `json:"cellVoltageList"`
		EnvTemperature flexNumber `json:"envTemperature"`
		MosTemperature flexNumber `json:"mosTemperature"`
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return xiaohaLive{}, err
	}

	pd := hbBasePayload(s, "swp.li.user.battery.detail")
	pd["batteryNo"] = batteryNo
	pd["token"], pd["ticket"] = s.Token, s.Ticket
	pd["chaosChangeBattery"] = true
	dd, err := hbPost(ctx, s, "swp.li.user.battery.detail", pd)
	if err != nil {
		return xiaohaLive{}, err
	}
	var dt struct {
		BatteryLife          flexNumber `json:"batteryLife"`
		ChargeStatus         flexNumber `json:"chargeStatus"`
		RemainCapacity       string     `json:"remainCapacity"`
		Endurance            string     `json:"endurance"`
		SOH                  flexNumber `json:"soh"`
		Volt                 flexNumber `json:"volt"`
		Ah                   flexNumber `json:"ah"`
		ChargeCount          string     `json:"chargeCount"`
		TotalMileages        string     `json:"totalMileages"`
		BatteryLifeTimestamp int64      `json:"batteryLifeTimestamp"`
	}
	_ = json.Unmarshal(dd, &dt)

	out := xiaohaLive{
		Volt: float64(st.Voltage), Current: float64(st.Current),
		SOC: float64(dt.BatteryLife), ChargeStat: int(dt.ChargeStatus),
		Remain: dt.RemainCapacity, Endurance: dt.Endurance,
		Cells: st.CellVoltages, EnvTemp: float64(st.EnvTemperature), MosTemp: float64(st.MosTemperature),
		SOH: float64(dt.SOH), RatedVolt: float64(dt.Volt), AH: float64(dt.Ah), Cycles: dt.ChargeCount,
		TotalMileage: dt.TotalMileages,
	}
	if dt.BatteryLifeTimestamp > 0 {
		out.Report = time.UnixMilli(dt.BatteryLifeTimestamp).Format("01-02 15:04:05")
	}
	return out, nil
}

// fetchXiaohaBatteryList lists the account's batteries (auto pick when no
// battery number is configured — the Android out-of-the-box path).
func fetchXiaohaBatteryList(ctx context.Context, s hbSession) ([]string, error) {
	action := "swp.li.user.battery.list"
	p := hbBasePayload(s, action)
	p["token"], p["ticket"], p["chaosChangeBattery"] = s.Token, s.Ticket, true
	data, err := hbPost(ctx, s, action, p)
	if err != nil {
		return nil, err
	}
	var arr []struct {
		BatteryNo string `json:"batteryNo"`
	}
	if err := json.Unmarshal(data, &arr); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(arr))
	for _, a := range arr {
		if a.BatteryNo != "" {
			out = append(out, a.BatteryNo)
		}
	}
	return out, nil
}
