package xiaoha

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHBCryptoKAT(t *testing.T) {
	ct, err := hbEncrypt(`{"a":1}`, "pro")
	if err != nil {
		t.Fatal(err)
	}
	if ct != "gmfbQGxM28F8S4asUlyctQ==" {
		t.Fatalf("encrypt KAT %q", ct)
	}
	pt, err := hbDecrypt(ct, "pro")
	if err != nil || pt != `{"a":1}` {
		t.Fatalf("decrypt %q %v", pt, err)
	}
	if got := hbSign(`{"a":1}`, "1700000000000", "123456"); got != "d71984e2e89302738b794ef821b8bf32e69f7c8c" {
		t.Fatalf("sign KAT %q", got)
	}
}

func TestFlexNumber(t *testing.T) {
	var v struct {
		A flexNumber `json:"a"`
		B flexNumber `json:"b"`
	}
	if err := json.Unmarshal([]byte(`{"a":"65.81","b":54}`), &v); err != nil {
		t.Fatal(err)
	}
	if float64(v.A) != 65.81 || float64(v.B) != 54 {
		t.Fatalf("flexNumber %v %v", v.A, v.B)
	}
}

func TestHBPostSignedAndDecryptsResponse(t *testing.T) {
	old := hbBaseURL
	defer func() { hbBaseURL = old }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		pt, err := hbDecrypt(string(body), "pro")
		if err != nil {
			t.Errorf("decrypt request: %v", err)
			return
		}
		ts, nonce, sig := r.Header.Get("timestamp"), r.Header.Get("nonce"), r.Header.Get("signature")
		if hbSign(pt, ts, nonce) != sig {
			t.Errorf("bad signature for %q", pt)
		}
		if !strings.Contains(r.URL.RawQuery, "swp.li.user.battery.status") {
			t.Errorf("action query %q", r.URL.RawQuery)
		}
		// encrypt the response too, as the real API does
		out, _ := hbEncrypt(`{"code":0,"msg":"ok","data":{"voltage":"65.81"}}`, "pro")
		w.Write([]byte(out))
	}))
	defer srv.Close()
	hbBaseURL = srv.URL

	s := hbSession{Env: "pro", SystemCode: "LB64", Version: "2.1.1", AppVersion: "8.0.79", CityCode: "0755", ChaosEnv: "pro-1.1.3-beta.1"}
	data, err := hbPost(context.Background(), s, "swp.li.user.battery.status", map[string]any{"x": 1})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "65.81") {
		t.Fatalf("data %s", data)
	}
}
