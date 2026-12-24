package xiaoha

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Go port of evwatch/login.py: Xiaoha SMS login (plain JSON, no signature).
const xiaohaLoginAPI = "https://api.hellobike.com/api"
const xiaohaLB64 = "LB64"

func makeSSID() string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, 15)
	for i := range b {
		b[i] = chars[rand.Intn(len(chars))]
	}
	return string(b) + "_" + time.Now().Format("2006-01-02")
}

func SendCodePayload(mobile, ssid string) map[string]any {
	return map[string]any{"action": "user.account.sendCodeV2", "systemCode": xiaohaLB64, "env": "pro", "mobile": mobile, "ssid": ssid}
}
func LoginPayload(mobile, code, ssid string) map[string]any {
	return map[string]any{"action": "user.account.weixinMobileLogin", "platform": 1, "env": "pro", "systemCode": xiaohaLB64, "channel": 57, "mobile": mobile, "code": code, "ssid": ssid}
}

func loginPost(ctx context.Context, action string, payload map[string]any) (map[string]any, error) {
	b, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, xiaohaLoginAPI+"?"+action, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("User-Agent", hbUA)
	req.Header.Set("Referer", "https://servicewechat.com/"+hbAppID+"/12/page-frame.html")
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
		return nil, err
	}
	if obj.Code != 0 {
		return nil, fmt.Errorf("code=%d msg=%s", obj.Code, obj.Msg)
	}
	if obj.Data == nil {
		return map[string]any{}, nil
	}
	return obj.Data, nil
}

func SendCode(ctx context.Context, mobile, ssid string) (map[string]any, error) {
	if ssid == "" {
		ssid = makeSSID()
	}
	return loginPost(ctx, "user.account.sendCodeV2", SendCodePayload(mobile, ssid))
}
func LoginSMS(ctx context.Context, mobile, code, ssid string) (map[string]any, error) {
	if ssid == "" {
		ssid = makeSSID()
	}
	return loginPost(ctx, "user.account.weixinMobileLogin", LoginPayload(mobile, code, ssid))
}

func MakeSSID() string { return makeSSID() }

var codeRe = regexp.MustCompile(`(?i)(?:验证码|校验码|动态码|确认码|code)[^0-9]{0,12}([0-9]{4,6})`)
var digitRe = regexp.MustCompile(`(^|[^0-9-])([0-9]{4,6})($|[^0-9-])`)

// ExtractCode finds a SMS code in a message (port of login._extract_code).
func ExtractCode(text string) string {
	if m := codeRe.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	ms := digitRe.FindAllStringSubmatch(text, -1)
	for i := len(ms) - 1; i >= 0; i-- {
		c := ms[i][2]
		if len(c) == 4 && (strings.HasPrefix(c, "19") || strings.HasPrefix(c, "20")) {
			continue
		}
		return c
	}
	return ""
}

func toIntCode(s string) int { n, _ := strconv.Atoi(s); return n }
