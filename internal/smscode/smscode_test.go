package smscode

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBrokerWaitsOnlyForNewCodes(t *testing.T) {
	b := NewBroker()
	if _, err := b.Push("没有数字的短信"); err == nil {
		t.Fatal("expected error for SMS without code")
	}
	old, err := b.Push("【小哈智电】您的验证码是 123456，5分钟内有效。")
	if err != nil || old.Code != "123456" {
		t.Fatalf("push old failed: %v %+v", err, old)
	}
	// 已经有一条 123456，Wait(afterSeq=old.Seq) 不能返回它，必须等新码
	done := make(chan Item, 1)
	go func() {
		it, err := b.Wait(context.Background(), old.Seq, 2*time.Second)
		if err == nil {
			done <- it
		}
	}()
	select {
	case it := <-done:
		t.Fatalf("returned stale code without new push: %+v", it)
	case <-time.After(80 * time.Millisecond):
	}
	newIt, _ := b.Push(`{"code":"889900"}`) // 纯文本带数字提取
	if newIt.Code != "889900" {
		t.Fatalf("unexpected extracted code: %q", newIt.Code)
	}
	select {
	case got := <-done:
		if got.Code != "889900" || got.Seq != newIt.Seq {
			t.Fatalf("waiter got wrong item: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("waiter was not woken immediately by new push")
	}
}

func TestServerHTTPAndRemoteSource(t *testing.T) {
	b := NewBroker()
	srv := NewServer(b, "secret-token")
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// 无 token 拒绝
	resp, err := http.Post(ts.URL+"/sms", "text/plain", strings.NewReader("验证码 555123"))
	if err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized request should get 401: %v %v", err, resp)
	}
	resp.Body.Close()

	// 带正确 token 推 JSON
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/sms", strings.NewReader(`{"text":"铁塔登录验证码：246810"}`))
	req.Header.Set("Authorization", "Bearer secret-token")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("push failed: %v status %v", err, resp.StatusCode)
	}
	resp.Body.Close()

	// RemoteSource 跨进程读取同一 Broker
	remote := RemoteSource{BaseURL: ts.URL, Token: "secret-token"}
	seq, err := remote.CurrentSeq(context.Background())
	if err != nil || seq != 1 {
		t.Fatalf("remote CurrentSeq = %d, %v", seq, err)
	}
	// 远程 Wait 阻塞等下一次推送
	go func() {
		time.Sleep(60 * time.Millisecond)
		b.Push("新验证码 112233")
	}()
	got, err := remote.Wait(context.Background(), seq, 3*time.Second)
	if err != nil || got.Code != "112233" {
		t.Fatalf("remote Wait = %+v, %v", got, err)
	}

	// 健康检查无需鉴权
	hresp, err := http.Get(ts.URL + "/health")
	if err != nil || hresp.StatusCode != 200 {
		t.Fatalf("health failed: %v", err)
	}
	var hm map[string]any
	_ = json.NewDecoder(hresp.Body).Decode(&hm)
	hresp.Body.Close()
	if hm["ok"] != true {
		t.Fatalf("bad health json: %v", hm)
	}
}

func TestBrokerWaitMatchingSkipsOtherServices(t *testing.T) {
	b := NewBroker()
	after := b.CurrentSeq()
	go func() {
		time.Sleep(20 * time.Millisecond)
		b.Push("【支付宝】您的验证码是 654321，请勿泄露")
		time.Sleep(20 * time.Millisecond)
		b.Push("【中国铁塔】您的验证码是 889900，5分钟内有效")
	}()
	got, err := b.WaitMatching(context.Background(), after, 2*time.Second, func(it Item) bool {
		return MatchServiceKeywords(it.Text, it.Code, "铁塔", "中国铁塔")
	})
	if err != nil || got.Code != "889900" {
		t.Fatalf("want 889900 for 中国铁塔, got %+v err=%v", got, err)
	}
	if !MatchServiceKeywords("123456", "123456", "铁塔") {
		t.Fatal("bare digits should stay compatible when shortcut sends code only")
	}
}
