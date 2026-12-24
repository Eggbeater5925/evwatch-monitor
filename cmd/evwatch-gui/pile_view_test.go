package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
)

func TestPileMultiAccountQueryByBatteryBinding(t *testing.T) {
	c := sampleSourcesConfig()
	c.EnsureAccounts()
	// 加第二个铁塔小号；电池 b-1 先只绑主号 acc-tower-1
	acc2 := c.UpsertAccount("tower", "小号", "13900000002", map[string]any{"authorization": "tok-sub"}, true)
	acc2ID := acc2.ID
	acc1ID := "acc-tower-1"
	seedTempSourcesConfig(t, c)

	// 电池 b-1 勾两个铁塔账号
	c2 := loadSourcesConfig()
	c2.Batteries[0].AccountIDs = []string{acc1ID, acc2ID}
	if err := c2.Save(effectiveConfigPath()); err != nil {
		t.Fatal(err)
	}

	targets := targetAccountsForQuery(c2, "b-1")
	if len(targets) != 2 {
		t.Fatalf("targetAccountsForQuery by battery got %d, want 2", len(targets))
	}
	all := targetAccountsForQuery(c2, "")
	if len(all) != 2 {
		t.Fatalf("all accounts got %d", len(all))
	}
	if got := targetAccountsForQuery(c2, "b-nonexistent"); len(got) != 0 {
		t.Fatalf("unknown battery should return 0 targets, got %d", len(got))
	}

	// 假网络查询：只有小号 acc2 正在充电（证明查询走的是各账号自己的凭证）
	oldFetcher := accountChargeFetcher
	accountChargeFetcher = func(ctx context.Context, cfg *config.Config, acc config.Account) (string, bool, bool) {
		tok := cfg.Str("tower", "authorization")
		if tok != stringFromMap(acc.Data, "authorization") {
			return "token 与账号不匹配!", false, false
		}
		if tok == "tok-sub" {
			return "铁塔 · 小号：正在充电 订单 #777", true, false
		}
		return "铁塔 · 主账号：未在充电", false, false
	}
	t.Cleanup(func() { accountChargeFetcher = oldFetcher })

	// 纯并发查询函数验证
	res := runAccountChargeQueries(context.Background(), c2, targets)
	if len(res) != 2 || res[0].Active || !res[1].Active {
		t.Fatalf("unexpected query results: %+v", res)
	}
	if res[0].AccID != acc1ID || res[1].AccID != acc2ID {
		t.Fatalf("result order mismatch: %+v", res)
	}

	// GUI 全流程：筛选 b-1 → 点击按钮 → 异步结果写回界面
	a := newApp()
	tt := ui.NewTester(a.view, 980, 720)
	if err := tt.Click("充电桩"); err != nil {
		t.Fatal(err)
	}
	a.pileBattFilter.Set("b-1")
	if err := tt.Click("刷新充电状态"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if strings.Contains(a.pileMultiNote.Peek(), "已查 2 个账号") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(a.pileMultiNote.Peek(), "已查 2 个账号，其中 1 个正在充电") {
		t.Fatalf("note = %q", a.pileMultiNote.Peek())
	}
	if !tt.HasText("订单 #777") {
		t.Fatalf("active account result not rendered: %q", tt.Texts())
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked signal reads on pile page: %v", u)
	}
}

func stringFromMap(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}
