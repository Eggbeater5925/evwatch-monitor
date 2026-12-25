package core

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"evwatch/internal/config"
	"time"
)

func TestTgAutoStopDefaultsAndValidation(t *testing.T) {
	sc := TgAutoStopFromConfig(nil)
	if sc.Enabled {
		t.Fatal("auto stop must default to disabled")
	}
	if sc.MinMinutes != 10 || sc.Confirm != 2 {
		t.Fatalf("unexpected defaults: %+v", sc)
	}
}

func TestEvaluateTailgAutoStopGuards(t *testing.T) {
	sc := TgAutoStopConfig{Enabled: true, MinMinutes: 10, Confirm: 2}
	start := time.Unix(1700000000, 0)
	order := &TailgOrderInfo{Platform: "tower", OrderID: "ORD1", Key: "tower:acc:ORD1"}
	fullR := Reading{State: StateFull, Reason: "自峰值回落超过阈值", Volt: 72.5}

	// 1. 开关关闭时不触发
	st, stop, _ := EvaluateTailgAutoStop(TailgAutoStopState{}, TgAutoStopConfig{Enabled: false}, order, fullR, start)
	if stop {
		t.Fatal("disabled auto stop must not trigger")
	}

	// 2. 无在充订单时不触发
	st, stop, _ = EvaluateTailgAutoStop(TailgAutoStopState{}, sc, nil, fullR, start)
	if stop {
		t.Fatal("no active order must not trigger")
	}

	// 3. 订单未满 10 分钟护栏：即使判满也不停（用本地首见时间累计）
	st = TailgAutoStopState{OrderKey: order.Key, OrderFirstSeen: start.Add(-3 * time.Minute).Unix()}
	st, stop, _ = EvaluateTailgAutoStop(st, sc, order, fullR, start)
	if stop || st.Streak != 0 {
		t.Fatalf("min-minutes guard failed: stop=%v streak=%d", stop, st.Streak)
	}

	// 4. 满 10 分钟 + 连续 2 次判满才停；中途掉出已充满重置计数
	t1 := start.Add(12 * time.Minute)
	orderT1 := *order
	orderT1.ElapsedMin = 12
	st, stop, _ = EvaluateTailgAutoStop(TailgAutoStopState{}, sc, &orderT1, fullR, t1)
	if stop || st.Streak != 1 {
		t.Fatalf("first full sample should not stop yet: stop=%v streak=%d", stop, st.Streak)
	}
	// 中间一次变成未充电 → streak 归零
	st, _, _ = EvaluateTailgAutoStop(st, sc, &orderT1, Reading{State: StateIdle, Volt: 65}, t1.Add(60*time.Second))
	if st.Streak != 0 {
		t.Fatal("streak should reset when leaving StateFull")
	}
	st, stop, _ = EvaluateTailgAutoStop(st, sc, &orderT1, fullR, t1.Add(2*time.Minute))
	if stop {
		t.Fatal("restarted streak should not stop at 1")
	}
	st, stop, reason := EvaluateTailgAutoStop(st, sc, &orderT1, fullR, t1.Add(3*time.Minute))
	if !stop || reason == "" {
		t.Fatalf("expected stop on 2nd consecutive full: stop=%v reason=%s", stop, reason)
	}

	// 5. 模拟已成功停单标记 StoppedOrder：同一订单 24 小时内不再重复停
	st.StoppedOrder = orderT1.Key
	st.StoppedAt = t1.Unix()
	_, stop, _ = EvaluateTailgAutoStop(st, sc, &orderT1, fullR, t1.Add(4*time.Minute))
	if stop {
		t.Fatal("already-stopped order must never be stopped again")
	}
	// 换成新订单号则正常恢复判停流程
	otherOrder := &TailgOrderInfo{Platform: "tower", OrderID: "ORD2", Key: "tower:acc:ORD2", ElapsedMin: 20}
	st, _, _ = EvaluateTailgAutoStop(st, sc, otherOrder, fullR, t1.Add(5*time.Minute))
	if st.OrderKey != otherOrder.Key {
		t.Fatalf("new order key not tracked: %+v", st)
	}
}

func TestRunTailgAutoStopEndToEndWithMockTower(t *testing.T) {
	var mu sync.Mutex
	endCalls := 0
	failMode := false
	lastStopBody := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/charge/core/toc/charging/list":
			fmt.Fprint(w, `{"code":200,"msg":"ok","data":{"resData":{"orderNum":"ORD-TEST-1","plugId":123,"plugNum":"01","chargingTimeTotal":15,"current":5,"power":320}}}`)
		case "/charge/core/toc/charge/endCharge":
			endCalls++
			lastStopBody = string(b)
			if failMode {
				fmt.Fprint(w, `{"code":500,"msg":"模拟停单失败"}`)
			} else {
				fmt.Fprint(w, `{"code":200,"msg":"ok"}`)
			}
		default:
			fmt.Fprint(w, `{"code":200,"data":{}}`)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	c := config.Default()
	c.Src("tower")["authorization"] = "primary-token"
	c.Src("tailg")["authorization"] = "tg-token"
	c.Src("tailg")["auto_stop_enabled"] = true
	c.Src("tailg")["auto_stop_min_minutes"] = float64(10)
	c.Src("tailg")["auto_stop_confirm"] = float64(2)
	c.Accounts = []config.Account{
		{ID: "acc-tg", Name: "测试号", Platform: "tower", Data: map[string]any{"authorization": "fake-token", "host": srv.URL}},
	}
	c.Batteries = []config.Battery{
		{ID: "b-2", Name: "台铃电池2", Source: "tailg", AccountIDs: []string{"acc-tg"}},
	}

	r := Reading{State: StateFull, Volt: 72.5, Reason: "自峰值回落超过阈值"}

	// 第 1 次确认：不应停单
	kind, _ := RunTailgAutoStop(context.Background(), c, dir, r)
	if kind != "" {
		t.Fatalf("first confirmation must not stop yet, got %s", kind)
	}
	st := LoadTailgAutoStopState(dir)
	if st.Streak != 1 || st.OrderKey == "" {
		t.Fatalf("expected streak=1 tracking order, got %+v", st)
	}

	// 模拟 60 秒后的第二次确认（跨过 30 秒限速）
	st.LastCountAt = time.Now().Unix() - 60
	b, _ := json.Marshal(st)
	_ = os.WriteFile(filepath.Join(dir, "tailg_autostop.json"), b, 0o600)

	kind, msg := RunTailgAutoStop(context.Background(), c, dir, r)
	if kind != "acted" || !strings.Contains(msg, "【台铃充满已自动停桩】") || !strings.Contains(msg, "ORD-TEST-1") {
		t.Fatalf("expected acted notification, got kind=%q msg=%s", kind, msg)
	}
	mu.Lock()
	callsAfterStop := endCalls
	body := lastStopBody
	mu.Unlock()
	if callsAfterStop != 1 || !strings.Contains(body, `"orderNum":"ORD-TEST-1"`) {
		t.Fatalf("expected exactly 1 endCharge with ORD-TEST-1, got calls=%d body=%s", callsAfterStop, body)
	}

	// 第 3 次：同一订单已停过，绝不再重复调用 endCharge
	kind, _ = RunTailgAutoStop(context.Background(), c, dir, r)
	mu.Lock()
	callsAfterDup := endCalls
	mu.Unlock()
	if kind != "" || callsAfterDup != 1 {
		t.Fatalf("duplicate stop attempted! kind=%s calls=%d", kind, callsAfterDup)
	}

	// 失败路径：重置停止标记并开启服务端失败，返回 fail 且记录 FailCount=1
	st = LoadTailgAutoStopState(dir)
	st.StoppedOrder = ""
	st.Streak = 1
	st.LastCountAt = time.Now().Unix() - 60
	b, _ = json.Marshal(st)
	_ = os.WriteFile(filepath.Join(dir, "tailg_autostop.json"), b, 0o600)
	mu.Lock()
	failMode = true
	mu.Unlock()
	kind, failMsg := RunTailgAutoStop(context.Background(), c, dir, r)
	if kind != "fail" || !strings.Contains(failMsg, "失败") {
		t.Fatalf("expected fail kind on API error, got %s %s", kind, failMsg)
	}
	if got := LoadTailgAutoStopState(dir).FailCount; got != 1 {
		t.Fatalf("expected FailCount=1, got %d", got)
	}
}
