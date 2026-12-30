package core

import (
	"context"
	"testing"

	"evwatch/internal/config"
	"evwatch/internal/source/tower"
)

type fakeAutoStopAdapter struct {
	active  bool
	orderID string
	elapsed float64
	stopped int
}

func (f *fakeAutoStopAdapter) Platform() string { return "fake_autostop" }
func (f *fakeAutoStopAdapter) Label() string    { return "模拟桩" }
func (f *fakeAutoStopAdapter) ActiveOrder(ctx context.Context, app *App, acc *config.Account) (*TailgOrderInfo, error) {
	if !f.active {
		return nil, nil
	}
	return &TailgOrderInfo{OrderID: f.orderID, ElapsedMin: f.elapsed}, nil
}
func (f *fakeAutoStopAdapter) StopOrder(ctx context.Context, app *App, acc *config.Account, o *TailgOrderInfo) error {
	f.stopped++
	f.active = false
	return nil
}

func TestXiaohaAutoStopEngineStopsOrderOnFull(t *testing.T) {
	fa := &fakeAutoStopAdapter{active: true, orderID: "ORD-X-1", elapsed: 10}
	registerChargerAdapter(fa)
	defer delete(chargerAdapters, "fake_autostop")

	c := config.Default()
	acc := c.UpsertAccount("fake_autostop", "测试桩", "13800000001", map[string]any{"token": "tok"}, true)
	c.Batteries = []config.Battery{
		{ID: "b-xh", Name: "小哈", Source: "xiaoha", AccountIDs: []string{acc.ID}},
	}

	eng := NewXiaohaAutoStopEngine()
	// 1) 充电中（seenCharging=true）
	ev := eng.Step(context.Background(), c, &tower.BattSample{SOC: 90, HasSOC: true, Status: "1", Current: 10, HasCurrent: true})
	if len(ev) != 0 || fa.stopped != 0 {
		t.Fatalf("should not stop while charging: %+v", ev)
	}
	// 2) 充满停充第 1 次确认（Confirm=2，还差 1 次）
	ev = eng.Step(context.Background(), c, &tower.BattSample{SOC: 100, HasSOC: true, Status: "0", Current: 0, HasCurrent: true})
	if len(ev) != 0 || fa.stopped != 0 {
		t.Fatalf("should wait for confirm=2: %+v", ev)
	}
	// 3) 充满停充第 2 次确认 -> 自动停桩
	ev = eng.Step(context.Background(), c, &tower.BattSample{SOC: 100, HasSOC: true, Status: "0", Current: 0, HasCurrent: true})
	if len(ev) != 1 || !ev[0].OK || ev[0].OrderID != "ORD-X-1" || fa.stopped != 1 {
		t.Fatalf("expected auto-stop event, got ev=%+v stopped=%d", ev, fa.stopped)
	}
	if eng.HasTracked() {
		t.Fatal("tracker should be cleared after stop")
	}
}

func TestAutoStopTargetsIncludeSczxBattery(t *testing.T) {
	c := config.Default()
	acc := c.UpsertAccount("tower", "铁塔", "13800000001", map[string]any{"authorization": "tok"}, true)
	c.Batteries = []config.Battery{{ID: "b-sc", Name: "闪充智行电池", Source: "sczx", BatteryNo: "SN", AccountIDs: []string{acc.ID}}}
	targets := XiaohaAutoStopTargets(c)
	if len(targets) != 1 || targets[0].ID != acc.ID {
		t.Fatalf("sczx battery should use its bound account, got %+v", targets)
	}
}

func TestAutoStopTargetsForBatteryNeverBorrowAnotherBatteryAccount(t *testing.T) {
	c := config.Default()
	acc := c.UpsertAccount("tower", "铁塔主号", "13800000001", map[string]any{"authorization": "tok"}, true)
	c.Batteries = []config.Battery{
		{ID: "b-xh", Name: "小哈", Source: "xiaoha", BatteryNo: "XH", AccountIDs: []string{acc.ID}},
		{ID: "b-sc", Name: "闪充", Source: "sczx", BatteryNo: "SC"},
	}
	if got := AutoStopTargetsForBattery(c, "sczx", "SC"); len(got) != 0 {
		t.Fatalf("unbound sczx battery must not borrow xiaoha tower account, got %+v", got)
	}
	if got := AutoStopTargetsForBattery(c, "xiaoha", "XH"); len(got) != 1 || got[0].ID != acc.ID {
		t.Fatalf("bound xiaoha battery should keep its account, got %+v", got)
	}
	// StepForBattery on unbound sczx is a no-op.
	eng := NewXiaohaAutoStopEngine()
	if ev := eng.StepForBattery(context.Background(), c, "sczx", "SC", &tower.BattSample{SOC: 100, HasSOC: true, Status: "0"}); len(ev) != 0 {
		t.Fatalf("unbound sczx should produce no events: %+v", ev)
	}
}
