package notify

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"evwatch/internal/config"
)

func TestEnsureKeyword(t *testing.T) {
	if EnsureKeyword("电量 15%") != "【电池】电量 15%" {
		t.Fatal(EnsureKeyword("电量 15%"))
	}
	if EnsureKeyword("电池电量 15%") != "电池电量 15%" {
		t.Fatal("already keyword should not double")
	}
}

func TestSignedURL(t *testing.T) {
	u := SignedURL("https://x/y", "sec", 1700000000000)
	if !contains(u, "timestamp=1700000000000") || !contains(u, "&sign=") {
		t.Fatal(u)
	}
}
func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestBarkAndPushChannels(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if strings.Contains(r.URL.Path, "badkey") {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"code":400,"message":"bad key"}`))
			return
		}
		_, _ = w.Write([]byte(`{"errcode":0,"code":200}`))
	}))
	defer srv.Close()

	if err := Bark("测试", srv.URL+"/goodkey"); err != nil {
		t.Fatalf("Bark good failed: %v", err)
	}
	if err := Bark("测试", srv.URL+"/badkey"); err == nil {
		t.Fatal("Bark bad key should return error")
	}
	ok := Push(config.NotifyConfig{DingTalkWebhook: srv.URL + "/dt", WeComWebhook: srv.URL + "/wc", BarkURL: srv.URL + "/bark"}, "电池测试")
	if !ok || len(paths) < 5 {
		t.Fatalf("Push did not hit all channels: ok=%v paths=%v", ok, paths)
	}
}
