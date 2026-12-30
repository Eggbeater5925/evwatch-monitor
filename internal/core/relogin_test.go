package core

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/smscode"
	"evwatch/internal/source/sczx"
)

func TestReloginTowerUsesFreshCodeAndWritesMultiAccount(t *testing.T) {
	c := config.Default()
	c.Src("tower")["mobile"] = "13800000001"
	c.Src("tower")["device_id"] = "dev123"
	c.UpsertAccount("tower", "大号", "13800000001", map[string]any{"authorization": "old-A"}, false)
	b := c.UpsertAccount("tower", "小号B", "13900000002", map[string]any{"authorization": "old-B"}, true)
	bID := b.ID
	// 恢复大号为主用
	c.SetPrimaryAccount(c.Accounts[0].ID)
	savePath := filepath.Join(t.TempDir(), "config.json")
	_ = c.Save(savePath)
	gatePath := filepath.Join(t.TempDir(), "gate.json")

	broker := smscode.NewBroker()
	broker.Push("旧验证码 111111") // 发码前已有旧码，绝不能拿来登录

	oldSend, oldLogin := towerSendSMS, towerLoginWithSMS
	defer func() { towerSendSMS, towerLoginWithSMS = oldSend, oldLogin }()
	sentCalled := false
	towerSendSMS = func(ctx context.Context, phone, devID string) (map[string]any, error) {
		sentCalled = true
		if phone != "13900000002" {
			t.Errorf("sent SMS to wrong phone: %s", phone)
		}
		go func() {
			time.Sleep(60 * time.Millisecond)
			broker.Push("【中国铁塔】您的登录验证码是 778899，请勿泄露")
		}()
		return map[string]any{"ok": true}, nil
	}
	towerLoginWithSMS = func(ctx context.Context, phone, code, openID, devID string, lng, lat float64) (map[string]any, error) {
		if code != "778899" {
			t.Fatalf("used stale/wrong code %s (want fresh 778899)", code)
		}
		return map[string]any{"tokenMap": map[string]any{"access_token": "fresh-jwt-B"}}, nil
	}

	acc, err := ReloginTower(context.Background(), c, smscode.LocalSource{Broker: broker}, ReloginOpts{
		Mobile: "13900000002", GatePath: gatePath, SavePath: savePath, Timeout: 3 * time.Second,
	})
	if err != nil || !sentCalled {
		t.Fatalf("relogin failed: %v", err)
	}
	if acc.ID != bID || acc.Data["authorization"] != "fresh-jwt-B" {
		t.Fatalf("relogin wrote to wrong account: %+v", acc)
	}
	// 大号 A 的 token 不被覆盖；B 成为新主用并写入 Sources.tower
	loaded, _ := config.Load(savePath)
	if loaded.Str("tower", "authorization") != "fresh-jwt-B" {
		t.Fatalf("Sources[tower] should be new primary B token: %q", loaded.Str("tower", "authorization"))
	}
	for _, a := range loaded.Accounts {
		if a.Mobile == "13800000001" && a.Data["authorization"] != "old-A" {
			t.Fatalf("account A token got clobbered: %+v", a)
		}
	}

	// 紧接着第二次触发（不 Force）→ 应被 smsgate 10 分钟闸门拦住，不再发短信
	sentCalled = false
	_, err = ReloginTower(context.Background(), c, smscode.LocalSource{Broker: broker}, ReloginOpts{
		Mobile: "13900000002", GatePath: gatePath, SavePath: savePath, Timeout: time.Second,
	})
	if err == nil || sentCalled {
		t.Fatalf("smsgate throttle should block immediate second SMS: err=%v sent=%v", err, sentCalled)
	}
}

func TestReloginXiaohaUsesSameSSIDAndFiltersKeywords(t *testing.T) {
	c := config.Default()
	c.Src("xiaoha")["mobile"] = "13800000099"
	c.Src("xiaoha")["city_code"] = "0755"
	savePath := filepath.Join(t.TempDir(), "config.json")
	_ = c.Save(savePath)
	gatePath := filepath.Join(t.TempDir(), "gate.json")

	broker := smscode.NewBroker()
	broker.Push("【哈啰】旧验证码 000111")

	oldSend, oldLogin := xiaohaSendSMS, xiaohaLoginWithSMS
	defer func() { xiaohaSendSMS, xiaohaLoginWithSMS = oldSend, oldLogin }()
	var sentSSID string
	xiaohaSendSMS = func(ctx context.Context, phone, ssid string) (map[string]any, error) {
		sentSSID = ssid
		go func() {
			time.Sleep(20 * time.Millisecond)
			broker.Push("【中国铁塔】您的验证码是 123456") // 其它服务验证码应被跳过
			time.Sleep(20 * time.Millisecond)
			broker.Push("【哈啰】验证码 654321 五分钟内有效")
		}()
		return map[string]any{"ok": true}, nil
	}
	xiaohaLoginWithSMS = func(ctx context.Context, phone, code, ssid string) (map[string]any, error) {
		if ssid == "" || ssid != sentSSID {
			t.Fatalf("ssid mismatch: send=%q login=%q", sentSSID, ssid)
		}
		if code != "654321" {
			t.Fatalf("want 哈啰 code 654321, got %q", code)
		}
		return map[string]any{"token": "xh-tok-new", "ticket": "xh-tkt-new", "guid": "g1"}, nil
	}

	err := ReloginXiaoha(context.Background(), c, smscode.LocalSource{Broker: broker}, ReloginOpts{
		GatePath: gatePath, SavePath: savePath, Timeout: 3 * time.Second,
	})
	if err != nil {
		t.Fatalf("ReloginXiaoha: %v", err)
	}
	loaded, _ := config.Load(savePath)
	if loaded.Str("xiaoha", "token") != "xh-tok-new" || loaded.Str("xiaoha", "ticket") != "xh-tkt-new" || loaded.Str("xiaoha", "city_code") != "0755" {
		t.Fatalf("unexpected xiaoha config saved: %+v", loaded.Src("xiaoha"))
	}
}

func TestReloginSczxUsesFreshFlashChargeCode(t *testing.T) {
	c := config.Default()
	c.Src("sczx")["mobile"] = "13800138000"
	c.Src("sczx")["token"] = "old-token"
	c.Src("sczx")["battery_sn"] = "BT-KEEP-ME"
	savePath := filepath.Join(t.TempDir(), "config.json")
	_ = c.Save(savePath)
	gatePath := filepath.Join(t.TempDir(), "gate.json")

	broker := smscode.NewBroker()
	broker.Push("【闪充智行】旧验证码 000111")

	oldSend, oldLogin := sczxSendSMS, sczxLoginWithSMS
	defer func() { sczxSendSMS, sczxLoginWithSMS = oldSend, oldLogin }()
	sczxSendSMS = func(ctx context.Context, phone string) error {
		if phone != "13800138000" {
			t.Errorf("send phone = %q", phone)
		}
		go func() {
			time.Sleep(20 * time.Millisecond)
			broker.Push("【中国铁塔】您的验证码是 123456") // other services must be skipped
			time.Sleep(20 * time.Millisecond)
			broker.Push("【闪充智行】验证码 654321 五分钟内有效")
		}()
		return nil
	}
	sczxLoginWithSMS = func(ctx context.Context, phone, code string) (sczx.LoginResult, error) {
		if code != "654321" {
			t.Fatalf("want fresh sczx code 654321, got %q", code)
		}
		return sczx.LoginResult{Token: "sczx-tok-new", UID: 100001, Phone: phone}, nil
	}

	if err := ReloginSczx(context.Background(), c, smscode.LocalSource{Broker: broker}, ReloginOpts{
		GatePath: gatePath, SavePath: savePath, Timeout: 3 * time.Second,
	}); err != nil {
		t.Fatalf("ReloginSczx: %v", err)
	}
	loaded, err := config.Load(savePath)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Str("sczx", "token") != "sczx-tok-new" || loaded.Str("sczx", "mobile") != "13800138000" {
		t.Fatalf("unexpected sczx config saved: %+v", loaded.Src("sczx"))
	}
	if loaded.Str("sczx", "battery_sn") != "BT-KEEP-ME" || loaded.Str("sczx", "obtained_at") == "" {
		t.Fatalf("battery_sn/obtained_at not preserved: %+v", loaded.Src("sczx"))
	}
}
