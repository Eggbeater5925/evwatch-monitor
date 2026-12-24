package tower

import "testing"

func TestTowerLoginRSAPayload(t *testing.T) {
	p, err := LoginPayload("13800138000", "1234", "oid", 116.4, 39.9)
	if err != nil {
		t.Fatal(err)
	}
	if len(p["cellphone"].(string)) != 172 || len(p["appId"].(string)) != 172 {
		t.Fatalf("rsa b64 len %d %d", len(p["cellphone"].(string)), len(p["appId"].(string)))
	}
	if CodeSign("13800138000", 1700000000000) == "" {
		t.Fatal("sign")
	}
	if SendCodePayload("13800138000", 1700000000000)["sign"] != CodeSign("13800138000", 1700000000000) {
		t.Fatal("payload sign")
	}
}
