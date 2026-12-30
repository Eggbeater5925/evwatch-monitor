package core

import (
	"context"
	"strings"
	"testing"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/source/tower"
)

func TestFormatOrderBillLineAndNotice(t *testing.T) {
	b := OrderBill{
		Platform:      "pile",
		PlatformLabel: "麦希充",
		AccountID:     "main",
		AccountName:   "主号",
		OrderID:       "P-9988",
		Station:       "A区3号桩",
		Active:        false,
		ElapsedMin:    107,
		Degree:        1.85,
		HasDegree:     true,
		Cost:          2.40,
		HasCost:       true,
		Prepaid:       5.00,
		EndText:       "充满自停",
	}

	line := FormatOrderBillLine(&b)
	for _, want := range []string{"账单：A区3号桩", "充入 1.85 度", "¥2.40（担保 ¥5.00）", "用时 1 小时 47 分钟", "充满自停"} {
		if !strings.Contains(line, want) {
			t.Fatalf("FormatOrderBillLine missing %q in %q", want, line)
		}
	}

	notice := FormatOrderBillNotice("小哈锂电 6445", b)
	for _, want := range []string{
		"【充电账单】小哈锂电 6445",
		"平台：麦希充 · 主号（A区3号桩）",
		"订单：P-9988",
		"状态：已结束（充满自停）",
		"电量：1.85 度  ·  用时：1 小时 47 分钟",
		"费用：¥2.40（担保额度 ¥5.00）",
	} {
		if !strings.Contains(notice, want) {
			t.Fatalf("FormatOrderBillNotice missing %q in:\n%s", want, notice)
		}
	}
}

type fakeBillAdapter struct {
	platform string
	label    string
	active   *TailgOrderInfo
	bill     *OrderBill
	stopped  bool
}

func (f *fakeBillAdapter) Platform() string { return f.platform }
func (f *fakeBillAdapter) Label() string    { return f.label }
func (f *fakeBillAdapter) ActiveOrder(ctx context.Context, app *App, acc *config.Account) (*TailgOrderInfo, error) {
	return f.active, nil
}
func (f *fakeBillAdapter) StopOrder(ctx context.Context, app *App, acc *config.Account, o *TailgOrderInfo) error {
	f.stopped = true
	return nil
}
func (f *fakeBillAdapter) QueryBill(ctx context.Context, app *App, acc *config.Account, orderID string) (*OrderBill, error) {
	return f.bill, nil
}

func TestWaitAndQuerySettledBillFallbackAndMerge(t *testing.T) {
	fallback := &OrderBill{
		Platform:      "tower",
		PlatformLabel: "中国铁塔",
		OrderID:       "T-1",
		Station:       "东门车棚 插口 2",
		ElapsedMin:    65,
		Degree:        1.20,
		HasDegree:     true,
		Cost:          1.80,
		HasCost:       true,
	}
	// 1. 平台停单后立即清掉在充列表（QueryBill 返回 nil）→ 回退到停前快照
	nilAd := &fakeBillAdapter{platform: "tower", label: "中国铁塔", bill: nil}
	got := WaitAndQuerySettledBill(context.Background(), nilAd, nil, &config.Account{ID: "a1"}, "T-1", fallback, 0)
	if got == nil || got.Station != "东门车棚 插口 2" || got.Cost != 1.80 {
		t.Fatalf("expected fallback bill, got %+v", got)
	}

	// 2. 平台返回已结算账单但缺少站点名 → 合并保留站点名，采用最新实扣与结束原因
	settledAd := &fakeBillAdapter{
		platform: "pile",
		label:    "麦希充",
		bill: &OrderBill{
			OrderID:     "T-1",
			Active:      false,
			Cost:        2.10,
			HasCost:     true,
			EndText:     "远程停止",
			EndedAtUnix: time.Now().Unix(),
		},
	}
	got2 := WaitAndQuerySettledBill(context.Background(), settledAd, nil, &config.Account{ID: "a1"}, "T-1", fallback, 0)
	if got2 == nil || got2.Station != "东门车棚 插口 2" || got2.Cost != 2.10 || got2.EndText != "远程停止" {
		t.Fatalf("expected merged settled bill, got %+v", got2)
	}
}

func TestXiaohaAutoStopIncludesBillInMessage(t *testing.T) {
	oldAd, hadOld := chargerAdapters["tower"]
	fa := &fakeBillAdapter{
		platform: "tower",
		label:    "中国铁塔",
		active: &TailgOrderInfo{
			OrderID:    "ORD-BILL-1",
			ElapsedMin: 80,
			Bill: &OrderBill{
				Platform:      "tower",
				PlatformLabel: "中国铁塔",
				OrderID:       "ORD-BILL-1",
				Station:       "测试站点 插口 1",
				Active:        true,
				ElapsedMin:    80,
				Degree:        1.55,
				HasDegree:     true,
				Cost:          2.35,
				HasCost:       true,
			},
		},
		bill: nil, // 模拟停单后在充接口立即返回空，验证回退到停前快照
	}
	registerChargerAdapter(fa)
	defer func() {
		if hadOld {
			registerChargerAdapter(oldAd)
		} else {
			delete(chargerAdapters, "tower")
		}
	}()

	c := config.Default()
	acc := c.UpsertAccount("tower", "主号", "13800000001", map[string]any{"authorization": "tok"}, true)
	c.Batteries = []config.Battery{
		{ID: "b-xh", Name: "小哈", Source: "xiaoha", AccountIDs: []string{acc.ID}},
	}
	eng := NewXiaohaAutoStopEngine()
	// 1) 充电中（seenCharging=true）
	_ = eng.Step(context.Background(), c, &tower.BattSample{SOC: 90, HasSOC: true, Status: "1", Current: 8, HasCurrent: true})
	// 2) 满电停充第 1 次确认
	_ = eng.Step(context.Background(), c, &tower.BattSample{SOC: 100, HasSOC: true, Status: "0", Current: 0, HasCurrent: true})
	// 3) 满电停充第 2 次确认 → 自动停桩
	evs := eng.Step(context.Background(), c, &tower.BattSample{SOC: 100, HasSOC: true, Status: "0", Current: 0, HasCurrent: true})
	if len(evs) != 1 || !evs[0].OK {
		t.Fatalf("expected 1 OK event, got %+v", evs)
	}
	if !strings.Contains(evs[0].Message, "账单：测试站点 插口 1") || !strings.Contains(evs[0].Message, "¥2.35") {
		t.Fatalf("expected bill in auto-stop message, got:\n%s", evs[0].Message)
	}
}

func TestFetchRecentOrderBillsFiltersStaleOrders(t *testing.T) {
	oldPile, hadPile := chargerAdapters["pile"]
	oldHuiming, hadHuiming := chargerAdapters["huiming"]
	defer func() {
		if hadPile {
			registerChargerAdapter(oldPile)
		} else {
			delete(chargerAdapters, "pile")
		}
		if hadHuiming {
			registerChargerAdapter(oldHuiming)
		} else {
			delete(chargerAdapters, "huiming")
		}
	}()

	now := time.Now().Unix()
	registerChargerAdapter(&fakeBillAdapter{
		platform: "pile",
		label:    "麦希充",
		bill: &OrderBill{
			OrderID:     "RECENT-1",
			Active:      false,
			Cost:        1.50,
			HasCost:     true,
			EndedAtUnix: now - 300, // 5 分钟前结束 → 应保留
		},
	})
	registerChargerAdapter(&fakeBillAdapter{
		platform: "huiming",
		label:    "荟铭充电",
		bill: &OrderBill{
			OrderID:     "STALE-1",
			Active:      false,
			Cost:        3.00,
			HasCost:     true,
			EndedAtUnix: now - 3600, // 1 小时前结束 → 应过滤
		},
	})

	c := &config.Config{
		Accounts: []config.Account{
			{Platform: "pile", ID: "p1", Name: "麦希充主号", Data: map[string]any{"token": "t1"}},
			{Platform: "huiming", ID: "h1", Name: "荟铭主号", Data: map[string]any{"token": "t2"}},
		},
	}
	got := FetchRecentOrderBills(context.Background(), c, 20*time.Minute)
	if len(got) != 1 || got[0].OrderID != "RECENT-1" {
		t.Fatalf("expected only RECENT-1, got %+v", got)
	}
}
