package smscode

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// CodeSource 统一本地 Broker 与远端收码服务的取码接口（续签逻辑不依赖本机是否起服务）。
type CodeSource interface {
	CurrentSeq(ctx context.Context) (uint64, error)
	Wait(ctx context.Context, afterSeq uint64, timeout time.Duration) (Item, error)
}

// CodeMatcher 是可选接口：支持按短信内容/服务关键词过滤验证码。
type CodeMatcher interface {
	WaitMatching(ctx context.Context, afterSeq uint64, timeout time.Duration, match func(Item) bool) (Item, error)
}

// LocalSource 适配本地 Broker 为 CodeSource。
type LocalSource struct{ Broker *Broker }

func (l LocalSource) CurrentSeq(ctx context.Context) (uint64, error) {
	return l.Broker.CurrentSeq(), nil
}
func (l LocalSource) Wait(ctx context.Context, after uint64, timeout time.Duration) (Item, error) {
	return l.Broker.Wait(ctx, after, timeout)
}
func (l LocalSource) WaitMatching(ctx context.Context, after uint64, timeout time.Duration, match func(Item) bool) (Item, error) {
	return l.Broker.WaitMatching(ctx, after, timeout, match)
}

// RemoteSource 通过另一进程/另一台机器上运行中的收码 HTTP 服务取码（共享同一个码源，端口不冲突）。
type RemoteSource struct {
	BaseURL string // 如 http://192.168.1.5:18765
	Token   string
	Client  *http.Client
}

func (r RemoteSource) client() *http.Client {
	if r.Client != nil {
		return r.Client
	}
	return &http.Client{Timeout: 5 * time.Minute}
}

func (r RemoteSource) do(ctx context.Context, method, path string) ([]byte, error) {
	u := strings.TrimRight(r.BaseURL, "/") + path
	req, err := http.NewRequestWithContext(ctx, method, u, nil)
	if err != nil {
		return nil, err
	}
	if r.Token != "" {
		req.Header.Set("Authorization", "Bearer "+r.Token)
	}
	resp, err := r.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized {
		return nil, fmt.Errorf("收码服务鉴权失败（token 不一致）")
	}
	return b, nil
}

func (r RemoteSource) CurrentSeq(ctx context.Context) (uint64, error) {
	b, err := r.do(ctx, http.MethodGet, "/sms/latest")
	if err != nil {
		return 0, err
	}
	var out struct {
		OK  bool   `json:"ok"`
		Seq uint64 `json:"seq"`
	}
	if err := json.Unmarshal(b, &out); err != nil || !out.OK {
		return 0, fmt.Errorf("读取收码服务序号失败: %s", strings.TrimSpace(string(b)))
	}
	return out.Seq, nil
}

func (r RemoteSource) Wait(ctx context.Context, after uint64, timeout time.Duration) (Item, error) {
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	sec := int(timeout / time.Second)
	if sec < 1 {
		sec = 1
	}
	b, err := r.do(ctx, http.MethodGet, "/sms/wait?after="+url.QueryEscape(strconv.FormatUint(after, 10))+"&timeout="+strconv.Itoa(sec))
	if err != nil {
		return Item{}, err
	}
	var out struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
		Item  Item   `json:"item"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return Item{}, fmt.Errorf("收码服务响应解析失败: %w", err)
	}
	if !out.OK {
		return Item{}, fmt.Errorf("%s", out.Error)
	}
	return out.Item, nil
}
