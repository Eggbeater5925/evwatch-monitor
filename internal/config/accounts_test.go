package config

import "testing"

func TestEnsureAccountsMigratesAndAbsorbsCLIToken(t *testing.T) {
	c := Default()
	c.Src("tower")["authorization"] = "tok-A"
	c.Src("tower")["mobile"] = "13800000001"
	c.EnsureAccounts()
	if len(c.Accounts) != 1 {
		t.Fatalf("want 1 migrated account, got %d", len(c.Accounts))
	}
	acc := c.Accounts[0]
	if acc.ID != "acc-tower-1" || acc.Mobile != "13800000001" || !acc.Primary || acc.Data["authorization"] != "tok-A" {
		t.Fatalf("migrated account wrong: %+v", acc)
	}
	// CLI 在外部刷新了 token → EnsureAccounts 吸收进主用账号
	c.Src("tower")["authorization"] = "tok-A2"
	c.EnsureAccounts()
	if got := c.PrimaryAccount("tower").Data["authorization"]; got != "tok-A2" {
		t.Fatalf("external token not absorbed: %v", got)
	}
}

func TestMultiAccountUpsertPrimaryAndRemove(t *testing.T) {
	c := Default()
	c.Src("tower")["authorization"] = "tok-A"
	c.Src("tower")["mobile"] = "13800000001"
	c.EnsureAccounts()

	// 新增第二个铁塔账号（asNew=true，不同手机号）
	accB := c.UpsertAccount("tower", "跑单小号", "13900000002", map[string]any{"authorization": "tok-B"}, true)
	if len(c.Accounts) != 2 {
		t.Fatalf("want 2 accounts, got %d", len(c.Accounts))
	}
	accB = c.FindAccount(accB.ID)
	accA := c.FindAccount("acc-tower-1")
	if accB.ID == accA.ID || !accB.Primary || accA.Primary {
		t.Fatalf("primary flags wrong: A=%+v B=%+v", accA, accB)
	}
	if c.Str("tower", "authorization") != "tok-B" || c.Str("tower", "mobile") != "13900000002" {
		t.Fatalf("Sources[tower] not synced to primary B: %+v", c.Src("tower"))
	}

	// 给小号 B 重新登录（asNew=true 同手机号）不重复建号
	c.UpsertAccount("tower", "", "13900000002", map[string]any{"authorization": "tok-B2"}, true)
	if len(c.Accounts) != 2 {
		t.Fatalf("re-login same phone duplicated account: %d", len(c.Accounts))
	}
	// 普通登录（asNew=false）带同手机号也更新同一行
	c.UpsertAccount("tower", "", "13800000001", map[string]any{"authorization": "tok-A3"}, false)
	if len(c.Accounts) != 2 {
		t.Fatalf("asNew=false same phone duplicated: %d", len(c.Accounts))
	}
	accA = c.FindAccount(accA.ID)
	if accA.Data["authorization"] != "tok-A3" || !accA.Primary {
		t.Fatalf("A not updated/promoted: %+v", accA)
	}
	accB = c.FindAccount(accB.ID)
	if accB.Data["authorization"] != "tok-B2" || accB.Primary {
		t.Fatalf("B clobbered: %+v", accB)
	}

	// 电池绑定 B + 麦希充？先绑 B，删 B 后自动解绑并把主用切回 A
	c.Batteries = []Battery{{ID: "b-1", Name: "小哈", Platforms: []string{"tower"}}}
	c.NormalizeBatteryAccounts()
	// b-1 Platforms=[tower] 映射到当前主用 A
	if len(c.Batteries[0].AccountIDs) != 1 || c.Batteries[0].AccountIDs[0] != accA.ID {
		t.Fatalf("Platforms legacy mapped wrong: %+v", c.Batteries[0])
	}
	// 手工改绑 B
	c.Batteries[0].AccountIDs = []string{accB.ID}
	c.NormalizeBatteryAccounts()
	if len(c.Batteries[0].Platforms) != 1 || c.Batteries[0].Platforms[0] != "tower" {
		t.Fatalf("Platforms derive wrong: %v", c.Batteries[0].Platforms)
	}
	// 把 B 设为 Primary 再删除 B：应回退到 A 作为 Sources[tower] 凭证
	c.SetPrimaryAccount(accB.ID)
	if !c.RemoveAccount(accB.ID) {
		t.Fatal("remove B failed")
	}
	if c.Str("tower", "authorization") != "tok-A3" {
		t.Fatalf("Sources[tower] after deleting primary B = %q", c.Str("tower", "authorization"))
	}
	if len(c.Batteries[0].AccountIDs) != 0 || len(c.Batteries[0].Platforms) != 0 {
		t.Fatalf("battery still references deleted account B: %+v", c.Batteries[0])
	}
	// 再删掉最后一个账号 A → Sources.tower.authorization 清空
	c.RemoveAccount(accA.ID)
	if c.Str("tower", "authorization") != "" {
		t.Fatalf("Sources[tower] credential should be cleared when last account deleted: %q", c.Str("tower", "authorization"))
	}
}

func TestLfchargeCredentialUsesUserID(t *testing.T) {
	// 雷风没有 token，凭证是 user_id（抓包 token 字段全空）
	if AccountCredentialKey("lfcharge") != "user_id" {
		t.Fatalf("lfcharge credential key = %q, want user_id", AccountCredentialKey("lfcharge"))
	}
	if !HasAccountCredential("lfcharge", map[string]any{"user_id": "1000001"}) {
		t.Fatal("HasAccountCredential(lfcharge) should accept user_id")
	}
	if HasAccountCredential("lfcharge", map[string]any{"token": "x"}) {
		t.Fatal("HasAccountCredential(lfcharge) must not accept token only")
	}
	c := Default()
	c.Src("lfcharge")["user_id"] = "1000001"
	c.EnsureAccounts()
	acc := c.PrimaryAccount("lfcharge")
	if acc == nil || acc.ID != "acc-lfcharge-1" || !HasAccountCredential("lfcharge", acc.Data) {
		t.Fatalf("lfcharge account migrate failed: %+v", acc)
	}
}
