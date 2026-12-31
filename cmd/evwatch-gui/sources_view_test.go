package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
)

func sampleSourcesConfig() *config.Config {
	c := config.Default()
	c.Src("xiaoha")["token"] = "x-token"
	c.Src("xiaoha")["mobile"] = "13800138000"
	c.Src("tower")["authorization"] = "t-auth"
	c.Src("tower")["mobile"] = "13800000001"
	c.Batteries = []config.Battery{{
		ID: "b-1", Name: "小哈锂电 6445", Source: "xiaoha", BatteryNo: "8900000000",
		Platforms: []string{"tower"}, // 旧字段，测试迁移到主用账号
	}}
	return c
}

func seedTempSourcesConfig(t *testing.T, c *config.Config) string {
	t.Helper()
	c.NormalizeBatteryAccounts()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := c.Save(path); err != nil {
		t.Fatal(err)
	}
	old := configPathOverride
	configPathOverride = path
	t.Cleanup(func() {
		configPathOverride = old
		loginCenter.asNew.Set(false)
		loginCenter.targetNote.Set("")
		loginCenter.forBatteryID = ""
	})
	return path
}

func TestSourcesMultiAccountBindRenamePrimaryDelete(t *testing.T) {
	c := sampleSourcesConfig()
	c.EnsureAccounts()
	second := c.UpsertAccount("tower", "跑单小号", "13900000002", map[string]any{"authorization": "tok-B"}, true)
	// UpsertAccount(asNew=true) 会把 second 设为主用；测试先把主用切回老账号，验证电池默认绑老账号
	acc1ID := c.PrimaryAccount("tower").ID
	_ = acc1ID
	for _, a := range c.Accounts {
		if a.ID != second.ID {
			c.SetPrimaryAccount(a.ID)
			break
		}
	}
	path := seedTempSourcesConfig(t, c)

	a := newApp()
	tt := ui.NewTester(a.view, 980, 1700)
	if err := tt.Click("数据源"); err != nil {
		t.Fatal(err)
	}

	d := a.srcDrafts["b-1"]
	if d == nil {
		t.Fatal("missing battery draft b-1")
	}
	acc1ID = "acc-tower-1"
	if !d.accs[acc1ID].Peek() || d.accs[second.ID].Peek() {
		t.Fatalf("initial account bindings wrong: acc1=%v acc2=%v", d.accs[acc1ID].Peek(), d.accs[second.ID].Peek())
	}

	// 同一块电池同时勾上铁塔第二个小号（跨多账号）
	if err := tt.Click(accountSwitchLabel(*second)); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("保存这块电池"); err != nil {
		t.Fatal(err)
	}
	saved, _ := config.Load(path)
	if len(saved.Batteries[0].AccountIDs) != 2 {
		t.Fatalf("want 2 account IDs bound to battery, got %v", saved.Batteries[0].AccountIDs)
	}
	if strings.Join(saved.Batteries[0].Platforms, ",") != "tower" {
		t.Fatalf("Platforms should dedupe to tower: %v", saved.Batteries[0].Platforms)
	}

	// 改小号备注名 → 开关标签同步更新
	a.srcAccDrafts[second.ID].Set("小号B")
	a.renameSourceAccount(second.ID)
	tt.Frame()
	saved, _ = config.Load(path)
	if saved.FindAccount(second.ID).Name != "小号B" {
		t.Fatalf("rename not saved: %+v", saved.FindAccount(second.ID))
	}
	renamedLabel := accountSwitchLabel(*saved.FindAccount(second.ID))
	if err := tt.Click(renamedLabel); err != nil { // 能点到说明标签已刷新；这次点击取消勾选
		t.Fatalf("switch label did not refresh to %q: %v", renamedLabel, err)
	}
	a.saveSourceBattery("b-1")
	tt.Frame()
	saved, _ = config.Load(path)
	if len(saved.Batteries[0].AccountIDs) != 1 {
		t.Fatalf("unbinding second account failed: %v", saved.Batteries[0].AccountIDs)
	}
	// 再勾回来
	if err := tt.Click(renamedLabel); err != nil {
		t.Fatal(err)
	}
	a.saveSourceBattery("b-1")
	tt.Frame()

	// 删除第二个账号 → 电池自动解绑、Primary 回退老账号
	a.deleteSourceAccount(second.ID)
	tt.Frame()
	saved, _ = config.Load(path)
	if saved.FindAccount(second.ID) != nil {
		t.Fatal("account 2 still in config")
	}
	if len(saved.Batteries[0].AccountIDs) != 1 || saved.Batteries[0].AccountIDs[0] != acc1ID {
		t.Fatalf("battery should keep only acc1: %v", saved.Batteries[0].AccountIDs)
	}
	if saved.Str("tower", "authorization") != "t-auth" {
		t.Fatalf("Sources.tower should be primary A's token, got %q", saved.Str("tower", "authorization"))
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("signals read outside binding: %v", u)
	}
}

func TestSourcesAddAccountButtonJumpsToLoginAsNew(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	tt := ui.NewTester(a.view, 980, 1700)
	if err := tt.Click("数据源"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("添加铁塔账号"); err != nil {
		t.Fatal(err)
	}
	if a.tab.Peek() != tabIndex("登录中心") || !loginCenter.asNew.Peek() || loginCenter.forBatteryID != "b-1" {
		t.Fatalf("did not enter add-new-account flow: tab=%d asNew=%v batt=%q", a.tab.Peek(), loginCenter.asNew.Peek(), loginCenter.forBatteryID)
	}
	if !tt.HasText("作为新账号添加") || !tt.HasText("正在新增「中国铁塔」账号") {
		t.Fatalf("login center missing multi-account hint: %q", tt.Texts())
	}
}

func TestSourcesAddEditDeleteBattery(t *testing.T) {
	path := seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	tt := ui.NewTester(a.view, 980, 1700)
	if err := tt.Click("数据源"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("＋ 添加电池"); err != nil {
		t.Fatal(err)
	}
	ids := a.srcIDs.Peek()
	if len(ids) != 2 {
		t.Fatalf("want 2 batteries after add, got %v", ids)
	}
	secondID := ids[1]
	d2 := a.srcDrafts[secondID]
	d2.name.Set("备用台铃电池")
	d2.source.Set("tailg")
	a.saveSourceBattery(secondID)

	saved, _ := config.Load(path)
	if len(saved.Batteries) != 2 {
		t.Fatalf("saved batteries = %d", len(saved.Batteries))
	}
	if saved.Batteries[0].Name != "小哈锂电 6445" {
		t.Fatalf("first battery was touched by saving second: %+v", saved.Batteries[0])
	}
	if saved.Batteries[1].Name != "备用台铃电池" || saved.Batteries[1].Source != "tailg" {
		t.Fatalf("second battery not saved: %+v", saved.Batteries[1])
	}

	a.deleteSourceBattery(secondID)
	saved, _ = config.Load(path)
	if len(saved.Batteries) != 1 || saved.Batteries[0].ID != "b-1" {
		t.Fatalf("after delete second: %+v", saved.Batteries)
	}
	a.deleteSourceBattery("b-1")
	saved, _ = config.Load(path)
	if len(saved.Batteries) != 0 || len(a.srcIDs.Peek()) != 0 {
		t.Fatalf("after delete all: %+v", saved.Batteries)
	}
}

func TestBindAccountToBattery(t *testing.T) {
	c := sampleSourcesConfig()
	c.NormalizeBatteryAccounts()
	c.Batteries[0].AccountIDs = nil
	c.NormalizeBatteryAccounts()
	// b-1 原有 AccountIDs 来自迁移；清空后再测追加
	c.Batteries[0].AccountIDs = nil
	extra := c.UpsertAccount("pile", "麦希主号", "13911112222", map[string]any{"token": "ptok"}, false)
	// UpsertAccount 不影响 Battery.AccountIDs；显式绑定
	name := bindAccountToBattery(c, "b-1", extra.ID)
	if name != "小哈锂电 6445" {
		t.Fatalf("bindAccountToBattery name = %q", name)
	}
	if !containsStr(c.Batteries[0].AccountIDs, extra.ID) || !containsStr(c.Batteries[0].Platforms, "pile") {
		t.Fatalf("battery not bound to pile account: %+v", c.Batteries[0])
	}
	// 重复绑定不重复添加
	bindAccountToBattery(c, "b-1", extra.ID)
	cnt := 0
	for _, id := range c.Batteries[0].AccountIDs {
		if id == extra.ID {
			cnt++
		}
	}
	if cnt != 1 {
		t.Fatalf("duplicate binding: %v", c.Batteries[0].AccountIDs)
	}
}

func TestSourcesMobileLayout(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	tt := ui.NewTester(a.view, 360, 800)
	a.selectTab(tabIndex("数据源"))
	tt.Frame()
	for _, want := range []string{"数据源 · 电池绑定", "保存这块电池", "管理/登录账号"} {
		if !tt.HasText(want) {
			t.Errorf("mobile missing %q", want)
		}
	}

}

func TestLoginCenterRenameProgressiveDisclosure(t *testing.T) {
	seedTempSourcesConfig(t, sampleSourcesConfig())
	a := newApp()
	tt := ui.NewTester(a.view, 980, 1100)
	if err := tt.Click("登录中心"); err != nil {
		t.Fatal(err)
	}
	// 默认纯文本展示，没有常驻备注名输入框
	if tt.HasText("保存备注") {
		t.Fatalf("rename input should be hidden until 改名 clicked: %q", tt.Texts())
	}
	if err := tt.Click("改名"); err != nil {
		t.Fatal(err)
	}
	if !tt.HasText("保存备注") {
		t.Fatalf("rename editor did not appear after clicking 改名: %q", tt.Texts())
	}
	a.srcAccDrafts["acc-xiaoha-1"].Set("主力小哈")
	if err := tt.Click("保存备注"); err != nil {
		t.Fatal(err)
	}
	if tt.HasText("保存备注") {
		t.Error("rename editor should close after saving")
	}
	saved, _ := config.Load(effectiveConfigPath())
	if saved.FindAccount("acc-xiaoha-1").Name != "主力小哈" {
		t.Fatalf("name not saved: %+v", saved.FindAccount("acc-xiaoha-1"))
	}
	if !tt.HasText("主力小哈") {
		t.Errorf("updated alias not displayed on list: %q", tt.Texts())
	}
}
