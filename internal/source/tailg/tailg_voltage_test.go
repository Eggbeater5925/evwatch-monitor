package tailg

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// FetchVoltage 必须先读 carStatus（新鲜），而不是先读会长期缓存的 batteryInfo。
func TestFetchTailgVoltagePrefersCarStatus(t *testing.T) {
	var gotBody, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody, gotAuth = string(b), r.Header.Get("authorization")
		_, _ = w.Write([]byte(`{"code":0,"msg":"操作成功","data":{"voltage":66.9,"electricQuantity":100}}`))
	}))
	defer srv.Close()

	v, err := fetchTailgVoltageWithURLs(context.Background(), "ab+/cd", srv.URL+"/carStatus", srv.URL+"/batteryInfo")
	if err != nil || v != 66.9 {
		t.Fatalf("want carStatus 66.9, got %v err=%v", v, err)
	}
	if gotBody != tailgCarStatusBody {
		t.Fatalf("carStatus body = %q, want %q", gotBody, tailgCarStatusBody)
	}
	if gotAuth != tokenHeader("ab+/cd") {
		t.Fatalf("authorization not tokenHeader: %q", gotAuth)
	}
}

func TestFetchTailgVoltageFallsBackToBatteryInfo(t *testing.T) {
	hits := map[string]int{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits[r.URL.Path]++
		if r.URL.Path == "/carStatus" {
			// 服务端对 carStatus 不返回 voltage（例如字段缺失）→ 回退 batteryInfo
			_, _ = w.Write([]byte(`{"code":0,"msg":"操作成功","data":{}}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"msg":"操作成功","data":{"voltage":67.3}}`))
	}))
	defer srv.Close()

	v, err := fetchTailgVoltageWithURLs(context.Background(), "tok", srv.URL+"/carStatus", srv.URL+"/batteryInfo")
	if err != nil || v != 67.3 {
		t.Fatalf("want fallback batteryInfo 67.3, got %v err=%v", v, err)
	}
	if hits["/carStatus"] != 1 || hits["/batteryInfo"] != 1 {
		t.Fatalf("hits=%v", hits)
	}
}

func TestFetchTailgVoltageBothNoTelemetry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":0,"msg":"操作成功","data":{}}`))
	}))
	defer srv.Close()

	_, err := fetchTailgVoltageWithURLs(context.Background(), "tok", srv.URL+"/carStatus", srv.URL+"/batteryInfo")
	if !errors.Is(err, ErrTailgNoTelemetry) {
		t.Fatalf("want ErrTailgNoTelemetry, got %v", err)
	}
}
