package tailg

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var tailgLoginURL = "https://www.tailgdd.com/v1/api/app/login"

// tailgLoginInfo is what the 台铃登录 page shows about the stored login state.
type tailgLoginInfo struct {
	Configured bool
	Mobile     string
	ObtainedAt string
	UID        string
	AuthLen    int
}

func loadTailgLoginInfo(root string) tailgLoginInfo {
	b, err := os.ReadFile(filepath.Join(root, "config", "tailg.json"))
	if err != nil {
		return tailgLoginInfo{}
	}
	var c struct {
		Authorization string `json:"authorization"`
		Mobile        string `json:"mobile"`
		ObtainedAt    string `json:"obtained_at"`
		UID           string `json:"uid"`
	}
	_ = json.Unmarshal(b, &c)
	if strings.TrimSpace(c.Authorization) == "" {
		return tailgLoginInfo{}
	}
	if c.Mobile == "" {
		// fall back to the shared mobile in session.json
		if sb, err := os.ReadFile(filepath.Join(root, "config", "session.json")); err == nil {
			var s struct {
				Mobile string `json:"mobile"`
			}
			_ = json.Unmarshal(sb, &s)
			c.Mobile = s.Mobile
		}
	}
	return tailgLoginInfo{Configured: true, Mobile: c.Mobile, ObtainedAt: c.ObtainedAt, UID: c.UID, AuthLen: len(c.Authorization)}
}

func maskPhone(p string) string {
	r := []rune(strings.TrimSpace(p))
	if len(r) < 7 {
		return strings.Repeat("*", len(r))
	}
	return string(r[:3]) + "****" + string(r[len(r)-4:])
}

// tailgLoginRequest calls app/login with a 6-digit SMS code. On success the
// response header Authorization is the new token; data.uid is the user id.
func tailgLoginRequest(ctx context.Context, endpoint, phone, code, macCode string) (token, uid string, err error) {
	body, _ := json.Marshal(map[string]any{
		"smsCode": code, "phone": phone, "autoCompleteUserDetail": true, "macCode": macCode,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(string(body)))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "*/*")
	req.Header.Set("language", "zh_CN")
	req.Header.Set("user-agent", tailgUA)

	cl := &http.Client{Timeout: 15 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var obj struct {
		Code int             `json:"code"`
		Msg  string          `json:"msg"`
		Data json.RawMessage `json:"data"`
	}
	_ = json.Unmarshal(raw, &obj)
	if obj.Code != 0 {
		return "", "", fmt.Errorf("code=%d %s", obj.Code, obj.Msg)
	}
	token = strings.TrimSpace(resp.Header.Get("Authorization"))
	if strings.HasPrefix(strings.ToLower(token), "bearer ") {
		token = strings.TrimSpace(token[7:])
	}
	if token == "" {
		return "", "", fmt.Errorf("登录成功但响应头没有 Authorization")
	}
	var d struct {
		UID json.Number `json:"uid"`
	}
	_ = json.Unmarshal(obj.Data, &d)
	if d.UID != "" {
		uid = d.UID.String()
	}
	return token, uid, nil
}

// tailgLoginWithCode logs in and writes the fresh authorization back to
// config/tailg.json (keeping chemistry/cells etc.).
func tailgLoginWithCode(ctx context.Context, root, code string) (string, error) {
	b, err := os.ReadFile(filepath.Join(root, "config", "tailg.json"))
	if err != nil {
		return "", fmt.Errorf("读 config/tailg.json 失败: %w", err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(b, &cfg); err != nil {
		return "", err
	}
	phone, _ := cfg["mobile"].(string)
	if phone == "" {
		return "", fmt.Errorf("config/tailg.json 没有 mobile")
	}
	mac, _ := cfg["mac_code"].(string)

	token, uid, err := tailgLoginRequest(ctx, tailgLoginURL, phone, code, mac)
	if err != nil {
		return "", err
	}
	cfg["authorization"] = token
	cfg["obtained_at"] = time.Now().Format("2006-01-02 15:04:05")
	if uid != "" {
		cfg["uid"] = uid
	}
	out, _ := json.MarshalIndent(cfg, "", " ")
	out = append(out, '\n')
	if err := os.WriteFile(filepath.Join(root, "config", "tailg.json"), out, 0o644); err != nil {
		return "", err
	}
	return uid, nil
}
