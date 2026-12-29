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
