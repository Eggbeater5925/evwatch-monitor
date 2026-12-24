package tailg

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTailgTokenHeaderNormalization(t *testing.T) {
	// 未编码含 + / = 的串必须 percent-encode
	got := tokenHeader("ab+/cd==")
	if got != "ab%2B%2Fcd%3D%3D" {
		t.Fatalf("unexpected encoded token: %q", got)
	}
	// 已 percent-encode 的串先 unquote 再 quote，结果幂等一致
	if again := tokenHeader(got); again != got {
		t.Fatalf("tokenHeader not idempotent: %q -> %q", got, again)
	}
}

func TestFetchTailgOfflineVsAuthError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode := r.Header.Get("X-Test-Mode")
		_ = mode
		q := r.Header.Get("authorization")
		if q == "bad" {
			_, _ = w.Write([]byte(`{"code":401,"msg":"token expired"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"操作成功","data":{"dumpEnergyPercent":0,"capacitance":48}}`))
	}))
	defer srv.Close()

	_, err := fetchTailgVoltage(context.Background(), srv.URL, "oktoken")
	if !errors.Is(err, ErrTailgNoTelemetry) {
		t.Fatalf("expected ErrTailgNoTelemetry, got %v", err)
	}
	if strings.Contains(err.Error(), "响应里没有 voltage") {
		t.Fatal("cryptic error message still present")
	}
	// 模拟鉴权失败分支（用 query 区分在测试 server 里不好改 header，直接再起一个）
	srvAuth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":401,"msg":"token expired"}`))
	}))
	defer srvAuth.Close()
	_, err2 := fetchTailgVoltage(context.Background(), srvAuth.URL, "anything")
	if err2 == nil || !strings.Contains(err2.Error(), "401") {
		t.Fatalf("expected code=401 auth error, got %v", err2)
	}
}
