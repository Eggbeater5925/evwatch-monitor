package smscode

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestNtfyPullerDedupesAndPushesCodes(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/json") {
			http.NotFound(w, r)
			return
		}
		n := calls.Add(1)
		if n == 1 {
			fmt.Fprintln(w, `{"id":"m1","time":200,"event":"message","topic":"t","message":"验证码 123321"}`)
			fmt.Fprintln(w, `{"id":"open1","time":200,"event":"open","topic":"t"}`)
			fmt.Fprintln(w, `{"id":"m2","time":201,"event":"message","topic":"t","message":"闲聊消息没有数字码"}`)
		} else {
			// 第二次服务器因同秒时间戳又返回了 m1，外加新码 m3 → 只有 m3 应该进 Broker
			fmt.Fprintln(w, `{"id":"m1","time":200,"event":"message","topic":"t","message":"验证码 123321"}`)
			fmt.Fprintln(w, `{"id":"m3","time":201,"event":"message","topic":"t","message":"您的动态码 778899"}`)
		}
	}))
	defer srv.Close()

	b := NewBroker()
	p := NewNtfyPuller(b, NtfyOptions{Server: srv.URL, Topic: "mytopic"})
	p.Lookback = 60 // since = now - 60 小于上面测试 time 201？注意 now 是真实时间戳很大，since 会大于 200，mock 忽略 since 即可
	n1, err := p.PollOnce(context.Background())
	if err != nil || n1 != 1 {
		t.Fatalf("first poll pushed=%d err=%v (want 1, nil)", n1, err)
	}
	n2, err := p.PollOnce(context.Background())
	if err != nil || n2 != 1 {
		t.Fatalf("second poll pushed=%d err=%v (want 1, nil)", n2, err)
	}
	latest, _ := b.Latest()
	if latest.Code != "778899" || latest.Seq != 2 {
		t.Fatalf("broker should have 2 items with latest 778899: %+v", latest)
	}
}

func TestNtfyStreamingRunReceivesLiveAndHandles429(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		if n == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"code":42901,"error":"limit reached"}`))
			return
		}
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		if fl != nil {
			fl.Flush()
		}
		// 保持流打开写两条消息
		fmt.Fprintln(w, `{"id":"s1","time":5000000000,"event":"message","topic":"t","message":"验证码 432156"}`)
		if fl != nil {
			fl.Flush()
		}
		fmt.Fprintln(w, `{"id":"s2","time":5000000001,"event":"message","topic":"t","message":"另一码 880011"}`)
		if fl != nil {
			fl.Flush()
		}
		time.Sleep(300 * time.Millisecond) // 流先不结束，证明客户端不用等流关闭就能收到
	}))
	defer srv.Close()

	b := NewBroker()
	p := NewNtfyPuller(b, NtfyOptions{Server: srv.URL, Topic: "streamtest"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var statuses []string
	var mu sync.Mutex
	go p.Run(ctx, func(msg string) {
		mu.Lock()
		statuses = append(statuses, msg)
		mu.Unlock()
	})

	// 等待两条消息进 Broker（应在 429 等 1 秒 + 流内实时推送 < 2.5s 内完成）
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if latest, ok := b.Latest(); ok && latest.Code == "880011" {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	latest, ok := b.Latest()
	if !ok || latest.Code != "880011" {
		t.Fatalf("stream did not deliver live code before stream end: %+v", latest)
	}
	mu.Lock()
	joined := strings.Join(statuses, "\n")
	mu.Unlock()
	if !strings.Contains(joined, "限流") || !strings.Contains(joined, "长连接") {
		t.Fatalf("status should mention rate-limit backoff then streaming: %s", joined)
	}
}

func TestOnDemandNtfySourceStopsImmediatelyAfterCode(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := hits.Add(1)
		// 第 2 次拉取时才返回新验证码，第 1 次空
		if h >= 2 {
			fmt.Fprintln(w, `{"id":"x1","time":9999999999,"event":"message","topic":"t","message":"您的验证码 908172"}`)
			return
		}
	}))
	defer srv.Close()

	b := NewBroker()
	src := NewOnDemandNtfySource(b, NtfyOptions{Server: srv.URL, Topic: "ondemand-test"})
	// 为了测试把 PollWindow 间隔固定为 5s 太慢：直接验证 Wait 超时后无残留轮询 + 手动推码立即返回并停止
	go func() {
		time.Sleep(150 * time.Millisecond)
		b.Push("验证码 908172")
	}()
	it, err := src.Wait(context.Background(), 0, 3*time.Second)
	if err != nil || it.Code != "908172" {
		t.Fatalf("Wait got %+v err=%v", it, err)
	}
	// 等一小段让 PollWindow 的 defer cancel 生效，此后计数不再增长
	time.Sleep(300 * time.Millisecond)
	h1 := hits.Load()
	time.Sleep(1200 * time.Millisecond)
	h2 := hits.Load()
	if h2 != h1 {
		t.Fatalf("background polling continued after Wait returned: hits %d -> %d", h1, h2)
	}

	// 不点任何 Wait 时，静置 1 秒请求数完全不变（平时零后台访问）
	time.Sleep(1000 * time.Millisecond)
	if h3 := hits.Load(); h3 != h2 {
		t.Fatalf("polled while idle without any Wait: %d -> %d", h2, h3)
	}
}
