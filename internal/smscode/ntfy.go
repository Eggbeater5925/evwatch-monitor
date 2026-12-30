package smscode

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ntfy 公网消息信箱拉取器：电脑/服务器主动向 ntfy 服务器发 HTTPS 请求拉取新消息（出站连接，穿 NAT 无需公网 IP）。
// 手机端（iPhone 快捷指令 / Android 转发 App）在任意网络（4G/5G/其它 Wi-Fi）POST 到 ntfy 主题即可把验证码送来。

type NtfyOptions struct {
	Server string // 默认 https://ntfy.sh（可填自建 ntfy 地址）
	Topic  string // 主题名（随机长字符串本身即访问凭证）
	Token  string // 可选：自建 ntfy 开了鉴权时填 Bearer token
}

func (o NtfyOptions) normalized() NtfyOptions {
	o.Server = strings.TrimRight(strings.TrimSpace(o.Server), "/")
	if o.Server == "" {
		o.Server = "https://ntfy.sh"
	}
	o.Topic = strings.Trim(strings.TrimSpace(o.Topic), "/")
	return o
}

// NtfyPushURL 返回手机快捷指令要 POST 的完整 URL（正文直接放短信文本即可）。
func NtfyPushURL(o NtfyOptions) string {
	o = o.normalized()
	return o.Server + "/" + url.PathEscape(o.Topic)
}

type ntfyEvent struct {
	ID      string `json:"id"`
	Time    int64  `json:"time"`
	Event   string `json:"event"`
	Message string `json:"message"`
}

// NtfyPuller 定时短轮询（poll=1 立即返回积压消息并关闭流，不用长连接挂着）+ 消息 ID 去重。
type NtfyPuller struct {
	Broker *Broker
	Opts   NtfyOptions

	HTTP     *http.Client
	Interval time.Duration
	Lookback int64 // 首次启动往回拉多少秒内的消息（默认 120s）

	streamC  *http.Client
	mu       sync.Mutex
	since    int64
	started  bool
	seen     map[string]bool
	seenList []string
}

func NewNtfyPuller(b *Broker, opts NtfyOptions) *NtfyPuller {
	if b == nil {
		b = NewBroker()
	}
	return &NtfyPuller{
		Broker: b, Opts: opts.normalized(),
		HTTP: &http.Client{Timeout: 15 * time.Second}, Interval: 4 * time.Second, Lookback: 120,
		seen: map[string]bool{},
	}
}

func (p *NtfyPuller) markSeen(id string) bool {
	if id == "" {
		return true // 无 id 的消息按未见过处理（服务端总会给 id）
	}
	if p.seen[id] {
		return false
	}
	p.seen[id] = true
	p.seenList = append(p.seenList, id)
	if len(p.seenList) > 500 {
		drop := p.seenList[0]
		p.seenList = p.seenList[1:]
		delete(p.seen, drop)
	}
	return true
}

// pushLines 解析 NDJSON 行并去重后把验证码消息 Push 进 Broker（供流式与短轮询共用）。
func (p *NtfyPuller) pushLines(lines []string) int {
	pushed := 0
	p.mu.Lock()
	since := p.since
	p.mu.Unlock()
	maxTime := since
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var ev ntfyEvent
		if json.Unmarshal([]byte(line), &ev) != nil || ev.Event != "message" || strings.TrimSpace(ev.Message) == "" {
			continue
		}
		p.mu.Lock()
		fresh := p.markSeen(ev.ID)
		if ev.Time > maxTime {
			maxTime = ev.Time
		}
		p.mu.Unlock()
		if !fresh {
			continue
		}
		if _, err := p.Broker.Push(ev.Message); err == nil {
			pushed++
		}
	}
	p.mu.Lock()
	if maxTime > p.since {
		p.since = maxTime
	}
	p.mu.Unlock()
	return pushed
}

// PollOnce 拉一次公网信箱（手动/测试用；常驻后台用 Run 的长连接流式模式）。
func (p *NtfyPuller) PollOnce(ctx context.Context) (int, error) {
	p.mu.Lock()
	if !p.started {
		look := p.Lookback
		if look <= 0 {
			look = 120
		}
		p.since = time.Now().Unix() - look
		p.started = true
	}
	since := p.since
	p.mu.Unlock()

	u := p.Opts.normalized().Server + "/" + url.PathEscape(p.Opts.normalized().Topic) + "/json?poll=1&since=" + fmt.Sprint(since)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	if p.Opts.Token != "" {
		req.Header.Set("Authorization", "Bearer "+p.Opts.Token)
	}
	resp, err := p.HTTP.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return 0, fmt.Errorf("ntfy 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return 0, err
	}
	return p.pushLines(strings.Split(string(body), "\n")), nil
}

// streamHTTP 流式专用 client：不能用 Client.Timeout（会把长连接流中途掐断），
// 只给连接建立/首字节设超时，单根流最长存活由外层每次 75s 的 context 控制。
func (p *NtfyPuller) streamHTTP() *http.Client {
	if p.streamC != nil {
		return p.streamC
	}
	tr := &http.Transport{
		ResponseHeaderTimeout: 15 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}
	p.streamC = &http.Client{Transport: tr}
	return p.streamC
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Run 长连接流式接收：HTTP 200 后一条流挂住，ntfy 有新消息立即推下来（零轮询、不会触发 429 配额）。
// 每 75 秒主动结束当前流并重连一次（ntfy 标准用法，同时避免代理层空闲断连）；
// 遇 429 限流时优先按 Retry-After 头等待，否则指数退避（15s→30s→60s→120s），绝不每几秒猛刷。
func (p *NtfyPuller) Run(ctx context.Context, onStatus func(string)) {
	p.mu.Lock()
	if !p.started {
		look := p.Lookback
		if look <= 0 {
			look = 120
		}
		p.since = time.Now().Unix() - look
		p.started = true
	}
	p.mu.Unlock()

	backoff := 15 * time.Second
	for ctx.Err() == nil {
		p.mu.Lock()
		since := p.since
		p.mu.Unlock()
		u := p.Opts.normalized().Server + "/" + url.PathEscape(p.Opts.normalized().Topic) + "/json?since=" + fmt.Sprint(since)
		connCtx, cancel := context.WithTimeout(ctx, 75*time.Second)
		req, err := http.NewRequestWithContext(connCtx, http.MethodGet, u, nil)
		if err != nil {
			cancel()
			return
		}
		if p.Opts.Token != "" {
			req.Header.Set("Authorization", "Bearer "+p.Opts.Token)
		}
		resp, err := p.streamHTTP().Do(req)
		if err != nil {
			cancel()
			if ctx.Err() != nil {
				return
			}
			if onStatus != nil {
				onStatus(fmt.Sprintf("公网信箱连接中…（网络暂不可达，%d 秒后重试）", int(backoff.Seconds())))
			}
			if !sleepCtx(ctx, backoff) {
				return
			}
			backoff = minDuration(backoff*2, 120*time.Second)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			ra := strings.TrimSpace(resp.Header.Get("Retry-After"))
			resp.Body.Close()
			cancel()
			wait := backoff
			if secs, e := strconv.Atoi(ra); e == nil && secs > 0 {
				wait = time.Duration(secs) * time.Second
			}
			if wait > 10*time.Minute {
				wait = 10 * time.Minute
			}
			if onStatus != nil {
				onStatus(fmt.Sprintf("公网信箱繁忙/限流（HTTP %d），已自动降速：%d 秒后重连", resp.StatusCode, int(wait.Seconds())))
			}
			if !sleepCtx(ctx, wait) {
				return
			}
			backoff = minDuration(backoff*2, 120*time.Second)
			continue
		}
		backoff = 15 * time.Second
		if onStatus != nil {
			onStatus("公网信箱：实时长连接已连接（来短信即推，不空轮询）")
		}
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
		nTotal := 0
		for scanner.Scan() {
			line := scanner.Text()
			if n := p.pushLines([]string{line}); n > 0 {
				nTotal += n
				if onStatus != nil {
					onStatus(fmt.Sprintf("公网信箱已收到新验证码（本次会话累计 %d 条）", nTotal))
				}
			}
		}
		resp.Body.Close()
		cancel()
		if ctx.Err() != nil {
			return
		}
		// 75 秒到期或流被对端关闭：简短间隔后重连续上 since
		if !sleepCtx(ctx, 2*time.Second) {
			return
		}
	}
}

func minDuration(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}

// PollWindow 在指定时间窗口内按需拉取公网信箱（平时不跑，窗口结束/取消立即停止）。
// 每 interval 秒拉一次；遇 HTTP 429 限流退避 15 秒再试，避免把公共信箱刷出限流。
func (p *NtfyPuller) PollWindow(ctx context.Context, timeout, interval time.Duration, onStatus func(string)) {
	if interval <= 0 {
		interval = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	p.mu.Lock()
	if !p.started {
		p.since = time.Now().Unix() - 30 // 只看最近 30 秒的消息即可覆盖本次发码
		p.started = true
	}
	p.mu.Unlock()
	for {
		n, err := p.PollOnce(ctx)
		if ctx.Err() != nil {
			return
		}
		wait := interval
		if err != nil {
			if strings.Contains(err.Error(), "429") {
				wait = 15 * time.Second
			}
			if onStatus != nil {
				onStatus(fmt.Sprintf("公网信箱暂时不可用，%d 秒后重试", int(wait.Seconds())))
			}
		} else if n > 0 && onStatus != nil {
			onStatus("公网信箱拉取到新验证码")
		}
		if !sleepCtx(ctx, wait) {
			return
		}
	}
}

// OnDemandNtfySource 按需验证码来源：只有 ReloginTower 调用 Wait 等码时才开始拉 ntfy，
// 一旦拿到码（Broker.Wait 返回）或超时，立即 cancel 停止拉取，平时零后台网络请求。
// 同时兼容局域网直连 /sms 推到同一个 Broker 的码。
type OnDemandNtfySource struct {
	Broker *Broker
	Puller *NtfyPuller
}

func NewOnDemandNtfySource(b *Broker, opts NtfyOptions) *OnDemandNtfySource {
	if b == nil {
		b = NewBroker()
	}
	return &OnDemandNtfySource{Broker: b, Puller: NewNtfyPuller(b, opts)}
}

func (s *OnDemandNtfySource) CurrentSeq(ctx context.Context) (uint64, error) {
	// 发码前先拉一次公网信箱，把发码前已存在的积压/其它服务验证码标记为已读并推进 since/seq，
	// 避免发码后 Wait 把旧消息当成新码。
	pctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	_, _ = s.Puller.PollOnce(pctx)
	cancel()
	return s.Broker.CurrentSeq(), nil
}

func (s *OnDemandNtfySource) Wait(ctx context.Context, afterSeq uint64, timeout time.Duration) (Item, error) {
	return s.WaitMatching(ctx, afterSeq, timeout, nil)
}

func (s *OnDemandNtfySource) WaitMatching(ctx context.Context, afterSeq uint64, timeout time.Duration, match func(Item) bool) (Item, error) {
	wctx, cancel := context.WithCancel(ctx)
	defer cancel() // 拿到码或返回时立刻停掉拉取循环
	go s.Puller.PollWindow(wctx, timeout, 5*time.Second, nil)
	return s.Broker.WaitMatching(ctx, afterSeq, timeout, match)
}
