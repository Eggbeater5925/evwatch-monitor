package tower

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Port of evwatch/tower_login.py (SMS login): send-code + login.
const towerPublicKeyB64 = "MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQC47r5DjWOpTqOG4/P4uL2VreukntYtSPOt0AU2FxtpqeTDwLX0QknY6ekDOEE/LpZp8t6bYk73zsKjVycM4abrqNfGMkYkyXGa15CUHzibuVnsY3g0wj3tHpG/U1CG7LM2/Yba34rKmLQniGp4umHxW5aCPQSu1di1/mlf/Pj23wIDAQAB"
const towerAppIDPlain = "applet_manage:123456"
const DefaultDeviceID = "abc123"
const DefaultLng, DefaultLat = 116.3975, 39.9087

func rsaEncrypt(text string) (string, error) {
	der, err := base64.StdEncoding.DecodeString(towerPublicKeyB64)
	if err != nil {
		return "", err
	}
	pub, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		return "", err
	}
	key, ok := pub.(*rsa.PublicKey)
	if !ok {
		return "", fmt.Errorf("tower login: not RSA public key")
	}
	out, err := rsa.EncryptPKCS1v15(rand.Reader, key, []byte(text))
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(out), nil
}

func md5hex(s string) string { h := md5.Sum([]byte(s)); return fmt.Sprintf("%x", h) }

func CodeSign(cellphone string, ts int64) string { return md5hex(md5hex(cellphone) + fmt.Sprint(ts)) }

func SendCodePayload(cellphone string, ts int64) map[string]any {
	if ts == 0 {
		ts = time.Now().UnixMilli()
	}
	return map[string]any{"cellphone": cellphone, "vailType": 1, "timestamp": ts, "sign": CodeSign(cellphone, ts)}
}

func LoginPayload(cellphone, code, openID string, lng, lat float64) (map[string]any, error) {
	cp, err := rsaEncrypt(cellphone)
	if err != nil {
		return nil, err
	}
	app, err := rsaEncrypt(towerAppIDPlain)
	if err != nil {
		return nil, err
	}
	return map[string]any{"cellphone": cp, "code": code, "loginType": 1, "type": 1,
		"miniProgramOpenId": openID, "invitationCode": "", "appId": app,
		"coordinateY": lng, "coordinateX": lat}, nil
}

func loginPost(ctx context.Context, path string, payload any, deviceID, token string) (map[string]any, error) {
	if deviceID == "" {
		deviceID = DefaultDeviceID
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, BaseURL+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/json;charset=UTF-8")
	req.Header.Set("deviceId", deviceID)
	req.Header.Set("platform", "wechat")
	req.Header.Set("User-Agent", UA)
	req.Header.Set("Referer", "https://servicewechat.com/"+AppID+"/84/page-frame.html")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var obj struct {
		Code int            `json:"code"`
		Msg  string         `json:"msg"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, &Error{0, "返回不是 JSON: " + string(raw[:min(120, len(raw))])}
	}
	if obj.Code != 200 {
		return nil, &Error{obj.Code, obj.Msg}
	}
	if obj.Data == nil {
		return map[string]any{}, nil
	}
	return obj.Data, nil
}

func SendCode(ctx context.Context, cellphone, deviceID string) (map[string]any, error) {
	return loginPost(ctx, "/auth/mobile/user/getValidateCode", SendCodePayload(cellphone, 0), deviceID, "")
}

func LoginSMS(ctx context.Context, cellphone, code, openID, deviceID string, lng, lat float64) (map[string]any, error) {
	p, err := LoginPayload(cellphone, code, openID, lng, lat)
	if err != nil {
		return nil, err
	}
	return loginPost(ctx, "/auth/mobile/user/login", p, deviceID, "")
}

// ParseJWTPayload decodes the (unverified) payload of a Bearer JWT.
func ParseJWTPayload(token string) map[string]any {
	parts := strings.Split(token, ".")
	if len(parts) < 2 {
		return nil
	}
	seg := parts[1] + strings.Repeat("=", (4-len(parts[1])%4)%4)
	b, err := base64.URLEncoding.DecodeString(seg)
	if err != nil {
		return nil
	}
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	return m
}

// TokenInfo is the whoami line for tower login.
func TokenInfo(token string) string {
	m := ParseJWTPayload(token)
	if m == nil {
		return "JWT 解不开（不是标准 JWT？）"
	}
	exp, _ := m["exp"].(float64)
	if exp == 0 {
		return fmt.Sprintf("JWT payload=%v", m)
	}
	left := time.Until(time.Unix(int64(exp), 0))
	if left < 0 {
		return fmt.Sprintf("JWT 已过期（exp %s）", time.Unix(int64(exp), 0).Format("2006-01-02"))
	}
	return fmt.Sprintf("JWT 有效，剩约 %.1f 天（exp %s）", left.Hours()/24, time.Unix(int64(exp), 0).Format("2006-01-02 15:04"))
}

var jwtRe = regexp.MustCompile(`eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+`)
var deviceRe = regexp.MustCompile(`(?i)deviceId:\s*([^\s"']+)`)

// ParseToken extracts a JWT from arbitrary text (pure token / Bearer / cURL dump).
func ParseToken(text string) string {
	if m := jwtRe.FindString(text); m != "" {
		return m
	}
	joined := strings.Join(strings.Fields(text), "")
	if m := jwtRe.FindString(joined); m != "" {
		return m
	}
	return ""
}

func ParseTokenFile(text string) (token, deviceID string) {
	token = ParseToken(text)
	if m := deviceRe.FindStringSubmatch(text); m != nil {
		deviceID = m[1]
	}
	return
}

func DefaultTokenInbox() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Library", "Mobile Documents", "com~apple~CloudDocs", "evwatch", "tower_token.txt")
}

func ReadTokenInbox(path string) (token, deviceID string, mtime int64) {
	if path == "" {
		path = DefaultTokenInbox()
	}
	st, err := os.Stat(path)
	if err != nil {
		return "", "", 0
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", 0
	}
	t, d := ParseTokenFile(string(b))
	return t, d, st.ModTime().Unix()
}

// FindCaptureToken scans <root>/request_*charge-api* files for an Authorization Bearer JWT.
func FindCaptureToken(root string) (token, deviceID, path string) {
	ents, err := os.ReadDir(root)
	if err != nil {
		return "", "", ""
	}
	type cand struct {
		mt int64
		p  string
	}
	var cs []cand
	for _, e := range ents {
		n := e.Name()
		if strings.Contains(n, "request_") && strings.Contains(n, "charge-api") {
			if info, err := e.Info(); err == nil {
				cs = append(cs, cand{info.ModTime().Unix(), filepath.Join(root, n)})
			}
		}
	}
	for i := 0; i < len(cs); i++ {
		for j := i + 1; j < len(cs); j++ {
			if cs[j].mt > cs[i].mt {
				cs[i], cs[j] = cs[j], cs[i]
			}
		}
	}
	for _, c := range cs {
		b, err := os.ReadFile(c.p)
		if err != nil {
			continue
		}
		m := regexp.MustCompile(`(?i)Authorization:\s*Bearer\s+(\S+)`).FindSubmatch(b)
		if m == nil {
			continue
		}
		tok := string(m[1])
		dev := DefaultDeviceID
		if dm := regexp.MustCompile(`(?i)deviceId:\s*(\S+)`).FindSubmatch(b); dm != nil {
			dev = string(dm[1])
		}
		return tok, dev, c.p
	}
	return "", "", ""
}
