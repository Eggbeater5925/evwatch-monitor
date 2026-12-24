package core

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/smscode"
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
