package xiaoha

import "testing"

func TestXiaohaLoginPayload(t *testing.T) {
	p := SendCodePayload("13800138000", "abc_2025-01-01")
	if p["action"] != "user.account.sendCodeV2" || p["systemCode"] != "LB64" {
		t.Fatal(p)
	}
	if LoginPayload("138", "1234", "x")["action"] != "user.account.weixinMobileLogin" {
		t.Fatal("login payload")
	}
	if len(makeSSID()) < 18 {
		t.Fatal("ssid")
	}
}

func TestExtractCode(t *testing.T) {
	if c := ExtractCode("【哈啰】验证码 1234 五分钟内有效"); c != "1234" {
		t.Fatalf("%q", c)
	}
	if c := ExtractCode("您的校验码是482913，请勿泄露"); c != "482913" {
		t.Fatalf("%q", c)
	}
	if c := ExtractCode("2025-01-01 12:30 普通短信 9876"); c != "9876" {
		t.Fatalf("%q", c)
	}
}
