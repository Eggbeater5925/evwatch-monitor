// Package notify is the Go port of evwatch/notify.py: DingTalk (keyword +
// HmacSHA256 sign), WeCom robot, from the unified config.NotifyConfig.
package notify

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"evwatch/internal/config"
)

const Keyword = "电池"

// EnsureKeyword makes DingTalk accept text (requires the word "电池").
func EnsureKeyword(text string) string {
	if strings.Contains(text, Keyword) {
		return text
	}
	return "【" + Keyword + "】" + text
}

func SignedURL(webhook, secret string, ts int64) string {
	s := fmt.Sprintf("%d\n%s", ts, secret)
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte(s))
	sign := url.QueryEscape(base64.StdEncoding.EncodeToString(m.Sum(nil)))
	sep := "?"
	if strings.Contains(webhook, "?") {
		sep = "&"
	}
	return fmt.Sprintf("%s%stimestamp=%d&sign=%s", webhook, sep, ts, sign)
}

func postJSON(client *http.Client, url string, body any) error {
	b, _ := json.Marshal(body)
	resp, err := client.Post(url, "application/json; charset=utf-8", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var r map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if e, ok := r["errcode"].(float64); ok && e != 0 {
		return fmt.Errorf("errcode=%v errmsg=%v", e, r["errmsg"])
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d: %v", resp.StatusCode, r)
	}
	return nil
}

func DingTalk(text, webhook, secret string) error {
	if webhook == "" {
		return fmt.Errorf("notify: 未配置钉钉 webhook")
	}
	u := webhook
	if secret != "" {
		u = SignedURL(webhook, secret, time.Now().UnixMilli())
	}
	return postJSON(&http.Client{Timeout: 10 * time.Second}, u, map[string]any{"msgtype": "text", "text": map[string]string{"content": EnsureKeyword(text)}})
}

func WeCom(text, webhook string) error {
	if webhook == "" {
		return fmt.Errorf("notify: 未配置企业微信 webhook")
	}
	return postJSON(&http.Client{Timeout: 10 * time.Second}, webhook, map[string]any{"msgtype": "text", "text": map[string]string{"content": text}})
}

// Push sends to all configured channels; ok reports at least one succeeded.
func Push(c config.NotifyConfig, text string) (ok bool) {
	if c.DingTalkWebhook != "" {
		if DingTalk(text, c.DingTalkWebhook, c.DingTalkSecret) == nil {
			ok = true
		}
	}
	if c.WeComWebhook != "" {
		if WeCom(text, c.WeComWebhook) == nil {
			ok = true
		}
	}
	if c.BarkURL != "" {
		if Bark(text, c.BarkURL) == nil {
			ok = true
		}
	}
	return ok
}

// Bark sends a push to an iOS device through a Bark server URL (e.g. https://api.day.app/<key>).
func Bark(text, barkURL string) error {
	if strings.TrimSpace(barkURL) == "" {
		return fmt.Errorf("notify: 未配置 Bark 地址")
	}
	// Bark JSON API：POST 到设备 URL（保留 URL 自带参数），响应 {"code":200,"message":...}
	title, body := SplitTitleBody(text)
	payload := map[string]any{
		"title": title,
		"body":  body,
	}
	b, _ := json.Marshal(payload)
	u := strings.TrimRight(strings.TrimSpace(barkURL), "/")
	// 若用户只填了 https://api.day.app 没填 Key，报错提示
	if u == "https://api.day.app" || u == "http://api.day.app" {
		return fmt.Errorf("Bark 地址需包含设备 Key（如 https://api.day.app/xxxx）")
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Post(u, "application/json; charset=utf-8", bytes.NewReader(b))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var r map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Bark HTTP %d: %v", resp.StatusCode, r["message"])
	}
	if c, ok := r["code"].(float64); ok && int(c) != 200 {
		return fmt.Errorf("Bark code=%v msg=%v", r["code"], r["message"])
	}
	return nil
}

type ChannelResult struct {
	Channel    string // 钉钉 / 企业微信 / Bark
	Configured bool
	Err        error
}

// PushResults 并发推送到所有已配置通道（没配置的不发），并逐通道返回投递结果供合并日志展示。
func PushResults(c config.NotifyConfig, text string) []ChannelResult {
	out := make([]ChannelResult, 3)
	out[0] = ChannelResult{Channel: "钉钉", Configured: strings.TrimSpace(c.DingTalkWebhook) != ""}
	out[1] = ChannelResult{Channel: "企业微信", Configured: strings.TrimSpace(c.WeComWebhook) != ""}
	out[2] = ChannelResult{Channel: "Bark", Configured: strings.TrimSpace(c.BarkURL) != ""}
	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		if out[0].Configured {
			out[0].Err = DingTalk(text, c.DingTalkWebhook, c.DingTalkSecret)
		}
	}()
	go func() {
		defer wg.Done()
		if out[1].Configured {
			out[1].Err = WeCom(text, c.WeComWebhook)
		}
	}()
	go func() {
		defer wg.Done()
		if out[2].Configured {
			out[2].Err = Bark(text, c.BarkURL)
		}
	}()
	wg.Wait()
	return out
}

// SplitTitleBody 把多行通知拆成标题与正文：Bark 和本机系统通知用短标题 + 清晰正文。
func SplitTitleBody(text string) (title, body string) {
	text = strings.TrimSpace(text)
	parts := strings.SplitN(text, "\n", 2)
	first := strings.TrimSpace(parts[0])
	rest := ""
	if len(parts) == 2 {
		rest = strings.TrimSpace(parts[1])
	}
	if strings.HasPrefix(first, "【") {
		if idx := strings.Index(first, "】"); idx > 0 {
			tag := first[len("【"):idx]
			subject := strings.TrimSpace(first[idx+len("】"):])
			if subject != "" {
				title = tag + " · " + subject
			} else {
				title = tag
			}
			if rest != "" {
				return title, rest
			}
		}
	}
	if rest != "" {
		return first, rest
	}
	if title != "" {
		return title, first
	}
	return "evwatch 电巡", text
}
