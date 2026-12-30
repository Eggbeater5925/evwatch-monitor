package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/proclock"
)

// TgAutoStopConfig 台铃充满自动停桩配置（存于 Sources["tailg"]，默认关闭，用户显式开启才执行）。
type TgAutoStopConfig struct {
	Enabled    bool
	MinMinutes float64 // 订单至少充电多少分钟才允许自动停，默认 10
	Confirm    int     // 连续几次判「已充满」确认才发停单请求，默认 2（最小 2）
}

func TgAutoStopFromConfig(c *config.Config) TgAutoStopConfig {
	m := map[string]any{}
	if c != nil && c.Src("tailg") != nil {
		m = c.Src("tailg")
	}
	minMin := tgMapNum(m, "auto_stop_min_minutes", 10)
	if minMin < 1 || minMin > 120 {
		minMin = 10
	}
	confirm := int(tgMapNum(m, "auto_stop_confirm", 2))
	if confirm < 2 {
		confirm = 2
	}
	if confirm > 10 {
		confirm = 10
	}
	return TgAutoStopConfig{
		Enabled:    tgMapBoolDef(m, "auto_stop_enabled", false),
		MinMinutes: minMin,
		Confirm:    confirm,
	}
}

// TailgOrderInfo 一笔在充桩侧订单（只在内存中传给判停执行器）。
type TailgOrderInfo struct {
	Platform      string // tower / pile / huiming
	PlatformLabel string
	Account       config.Account
	AccountID     string
	AccountName   string
	OrderID       string
	Key           string // "platform:accountID:orderID"
	ElapsedMin    float64
	Ref           any // 平台私有订单句柄（ChargerAdapter 自己解释）
	Bill          *OrderBill
}

// TailgAutoStopState 持久化的判停进度（<configDir>/tailg_autostop.json），GUI 与后台守护共享，
// 由跨进程文件锁保护，保证同一订单不会被重复停、判满确认计数也不会互相覆盖。
type TailgAutoStopState struct {
	OrderKey       string  `json:"order_key"`
	OrderFirstSeen int64   `json:"order_first_seen"`
	SeenCharging   bool    `json:"seen_charging"`
	Streak         int     `json:"streak"`
	LastCountAt    int64   `json:"last_count_at"`
	LastState      string  `json:"last_state"`
	LastVolt       float64 `json:"last_volt"`
	LastCheckedAt  int64   `json:"last_checked_at"`

	StoppedOrder string `json:"stopped_order"`
	StoppedAt    int64  `json:"stopped_at"`
	FailCount    int    `json:"fail_count"`

	LastAction   string `json:"last_action"`
	LastActionAt int64  `json:"last_action_at"`
}

// LoadTailgAutoStopState 只读读取当前判停进度快照（供界面展示）。
func LoadTailgAutoStopState(configDir string) TailgAutoStopState {
	var st TailgAutoStopState
	b, err := os.ReadFile(filepath.Join(configDir, "tailg_autostop.json"))
	if err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func saveTailgAutoStopState(configDir string, st TailgAutoStopState) {
	b, err := json.Marshal(st)
	if err != nil {
		return
	}
	p := filepath.Join(configDir, "tailg_autostop.json")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	tmp := p + ".tmp"
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, p)
	}
}

// EvaluateAutoStop 纯函数：根据上一状态、配置、当前活跃订单（nil 表示无在充订单）和最新「满电信号」，
// 计算新状态以及本轮是否应执行停单。无外部副作用，便于精确单测所有安全护栏。
// 它不认识电池品牌/充电桩平台：信号由电池侧产出，订单/停单由 ChargerAdapter 提供。
func EvaluateAutoStop(st TailgAutoStopState, sc TgAutoStopConfig, order *TailgOrderInfo, sig BatteryFullSignal, now time.Time) (next TailgAutoStopState, stop bool, reason string) {
	next = st
	next.LastState, next.LastVolt, next.LastCheckedAt = sig.State, sig.Volt, now.Unix()

	if !sc.Enabled || order == nil {
		next.OrderKey, next.Streak, next.FailCount, next.SeenCharging = "", 0, 0, false
		next.OrderFirstSeen = 0
		return next, false, ""
	}
	if next.OrderKey != order.Key {
		next.OrderKey = order.Key
		next.OrderFirstSeen = now.Unix()
		next.Streak = 0
		next.LastCountAt = 0
		next.FailCount = 0
		next.SeenCharging = false
	}
	// 该订单已自动停过一次（24 小时内即使平台状态延迟未刷新也不再重复发停单）
	if next.StoppedOrder != "" && next.StoppedOrder == order.Key {
		next.Streak = 0
		return next, false, "该订单已执行过自动停，跳过重复停单"
	}
	if sig.SeenCharging {
		next.SeenCharging = true
	}

	elapsedMin := (now.Sub(time.Unix(next.OrderFirstSeen, 0))).Minutes()
	if order.ElapsedMin > elapsedMin {
		elapsedMin = order.ElapsedMin
	}
	if !sig.Confirmed {
		next.Streak = 0
		next.LastCountAt = 0
		return next, false, ""
	}
	if elapsedMin < sc.MinMinutes {
		next.Streak = 0
		return next, false, fmt.Sprintf("已判满但订单充电 %.1f 分钟不足护栏 %.0f 分钟，暂不停", elapsedMin, sc.MinMinutes)
	}
	if next.FailCount >= 3 {
		return next, false, "该订单停单已重试失败 3 次，不再重试（请手动结束订单）"
	}

	if next.LastCountAt > 0 && now.Unix()-next.LastCountAt < 30 {
		return next, false, "距离上次确认不足 30 秒，本轮不计新次数"
	}
	next.Streak++
	next.LastCountAt = now.Unix()
	if next.Streak < sc.Confirm {
		return next, false, fmt.Sprintf("判满确认 %d/%d 次", next.Streak, sc.Confirm)
	}
	return next, true, fmt.Sprintf("%s，电压 %.2f V，连续确认 %d 次", sig.Reason, sig.Volt, next.Streak)
}

// EvaluateTailgAutoStop 兼容旧调用：把台铃电压策略的 Reading 转成通用 BatteryFullSignal。
func EvaluateTailgAutoStop(st TailgAutoStopState, sc TgAutoStopConfig, order *TailgOrderInfo, r Reading, now time.Time) (next TailgAutoStopState, stop bool, reason string) {
	return EvaluateAutoStop(st, sc, order, r.FullSignal(), now)
}

func (o TailgOrderInfo) key() string {
	return o.Platform + ":" + o.AccountID + ":" + o.OrderID
}

// tailgBoundAccounts 只取当前台铃电池显式绑定的充电平台账号，绝不停其它账号的订单。
func tailgBoundAccounts(c *config.Config) ([]config.Account, string) {
	ids := map[string]bool{}
	battName := "台铃电池"
	foundBattery := false
	for _, b := range c.Batteries {
		if b.Source == "tailg" {
			foundBattery = true
			battName = b.Name
			for _, id := range b.AccountIDs {
				ids[id] = true
			}
			break
		}
	}
	if !foundBattery {
		return nil, "未配置台铃来源电池"
	}
	if len(ids) == 0 {
		return nil, "台铃电池「" + battName + "」尚未绑定充电平台账号（在「数据源」绑定后才执行自动停）"
	}
	cp := *c
	cp.EnsureAccounts()
	var out []config.Account
	for _, acc := range cp.Accounts {
		if ids[acc.ID] && config.HasAccountCredential(acc.Platform, acc.Data) {
			out = append(out, acc)
		}
	}
	if len(out) == 0 {
		return nil, "台铃电池「" + battName + "」绑定的账号未配置登录凭证"
	}
	return out, ""
}

func queryTailgActiveOrders(ctx context.Context, cfg *config.Config) ([]TailgOrderInfo, error) {
	accs, skipReason := tailgBoundAccounts(cfg)
	if skipReason != "" {
		return nil, fmt.Errorf("%s", skipReason)
	}
	app := New(cfg)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var out []TailgOrderInfo
	var firstErr error
	for _, acc := range accs {
		accCopy := acc
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			adapter, ok := ChargerAdapterFor(accCopy.Platform)
			if !ok {
				mu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("不支持的平台 %s", accCopy.Platform)
				}
				mu.Unlock()
				return
			}
			found, err := adapter.ActiveOrder(cctx, app, &accCopy)
			if found != nil {
				found.Platform = accCopy.Platform
				found.Account = accCopy
				found.AccountID = accCopy.ID
				found.AccountName = accCopy.Name
				found.PlatformLabel = adapter.Label()
				found.Key = found.key()
			}
			mu.Lock()
			if err != nil && firstErr == nil {
				firstErr = err
			}
			if found != nil {
				out = append(out, *found)
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

func executeTailgOrderStop(ctx context.Context, cfg *config.Config, o TailgOrderInfo) error {
	adapter, ok := ChargerAdapterFor(o.Platform)
	if !ok {
		return fmt.Errorf("不支持的平台 %s", o.Platform)
	}
	app := New(cfg)
	sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return adapter.StopOrder(sctx, app, &o.Account, &o)
}

func queryTailgOrderBillAfterStop(ctx context.Context, cfg *config.Config, o TailgOrderInfo) *OrderBill {
	adapter, ok := ChargerAdapterFor(o.Platform)
	if !ok {
		return o.Bill
	}
	return WaitAndQuerySettledBill(ctx, adapter, New(cfg), &o.Account, o.OrderID, o.Bill, 2*time.Second)
}

var tailgAutoStopRunMu sync.Mutex

// RunTailgAutoStop 查在充订单并在跨进程锁内推进共享判停状态；只有真正发起停单调用或发生停单失败时才返回 kind 非空。
// kind: ""=无需通知, "acted"=停单成功, "fail"=停单失败将重试, "giveup"=连续失败 3 次放弃（提醒用户手动停）。
func RunTailgAutoStop(ctx context.Context, cfg *config.Config, configDir string, r Reading) (kind string, msg string) {
	sc := TgAutoStopFromConfig(cfg)
	if !sc.Enabled || r.Volt <= 0 {
		return "", ""
	}
	tailgAutoStopRunMu.Lock()
	defer tailgAutoStopRunMu.Unlock()

	// 先读一次上次状态：若本轮活跃订单还没确认到停单阈值且无变化，仍需查订单确认是否还在充。
	orders, err := queryTailgActiveOrders(ctx, cfg)
	if err != nil {
		// 查询失败不重置计数，也不推送骚扰消息，下一轮再试
		return "", ""
	}
	var order *TailgOrderInfo
	if len(orders) > 0 {
		order = &orders[0]
	}

	lockRel, lockErr := proclock.Lock(filepath.Join(configDir, "tailg_autostop.json.lock"), 4*time.Second)
	if lockErr != nil {
		return "", ""
	}
	defer lockRel()

	now := time.Now()
	st := LoadTailgAutoStopState(configDir)
	next, shouldStop, _ := EvaluateTailgAutoStop(st, sc, order, r, now)

	// 可选「整点计费守卫」：台铃无 BMS SOC，仅在电压策略已到「已到顶 / 已充满」阶段时接入，避免快充阶段误停。
	if !shouldStop && order != nil && (r.State == StateAtPeak || r.State == StateFull) {
		elapsedMin := order.ElapsedMin
		if elapsedMin <= 0 && next.OrderFirstSeen > 0 {
			elapsedMin = now.Sub(time.Unix(next.OrderFirstSeen, 0)).Minutes()
		}
		pollSec := float64(cfg.Watch.IntervalActiveSec)
		if pollSec <= 0 {
			pollSec = float64(cfg.Watch.IntervalSec)
		}
		if pollSec <= 0 {
			pollSec = 60
		}
		if hgStop, hgReason := EvaluateHourGuard(HourGuardFromConfig(cfg), elapsedMin*60, pollSec, 0, false); hgStop {
			shouldStop = true
			next.LastAction = hgReason
		}
	}

	if !shouldStop || order == nil {
		saveTailgAutoStopState(configDir, next)
		return "", ""
	}

	elapsedTxt := ""
	if order.ElapsedMin > 0 {
		elapsedTxt = fmt.Sprintf("%.0f", order.ElapsedMin)
	} else {
		elapsedTxt = fmt.Sprintf("%.0f", now.Sub(time.Unix(next.OrderFirstSeen, 0)).Minutes())
	}

	stopErr := executeTailgOrderStop(ctx, cfg, *order)
	if stopErr == nil {
		next.StoppedOrder = order.Key
		next.StoppedAt = now.Unix()
		next.FailCount = 0
		next.Streak = 0
		next.OrderKey = ""
		next.LastAction = fmt.Sprintf("已自动结束 %s·%s 订单 %s", order.PlatformLabel, order.AccountName, order.OrderID)
		next.LastActionAt = now.Unix()
		saveTailgAutoStopState(configDir, next)
		msg = fmt.Sprintf("【台铃充满已自动停桩】\n电池：%s\n充电平台：%s · %s\n台铃电压：%.2f V\n判据：%s\n结果：已自动结束订单 %s（结束时已充约 %s 分钟），请留意充电桩断电/开门提示",
			battAliasForAutoStop(cfg), order.PlatformLabel, order.AccountName, r.Volt, reasonShort(r.Reason), order.OrderID, elapsedTxt)
		if billLine := FormatOrderBillLine(queryTailgOrderBillAfterStop(ctx, cfg, *order)); billLine != "" {
			msg += "\n" + billLine
		}
		return "acted", msg
	}

	next.FailCount++
	next.Streak = sc.Confirm // 下一轮保持确认态重试（直到达到 3 次上限）
	if next.FailCount >= 3 {
		next.LastAction = fmt.Sprintf("订单 %s 自动停重试 3 次失败，需手动结束", order.OrderID)
		next.LastActionAt = now.Unix()
		saveTailgAutoStopState(configDir, next)
		return "giveup", fmt.Sprintf("【台铃自动停桩失败】\n已尝试结束订单 %s（%s·%s）连续 3 次失败，请立即手动结束充电！\n当前电压：%.2f V\n最后错误：%s",
			order.OrderID, order.PlatformLabel, order.AccountName, r.Volt, stopErr.Error())
	}
	next.LastAction = fmt.Sprintf("订单 %s 第 %d 次自动停失败，等待重试", order.OrderID, next.FailCount)
	next.LastActionAt = now.Unix()
	saveTailgAutoStopState(configDir, next)
	return "fail", fmt.Sprintf("【台铃自动停桩失败提醒】\n结束订单 %s（%s）时出错（第 %d/3 次，稍后将重试），也可立即手动结束。\n台铃电压：%.2f V\n错误：%s",
		order.OrderID, order.PlatformLabel, next.FailCount, r.Volt, stopErr.Error())
}

func reasonShort(s string) string {
	r := []rune(s)
	if len(r) > 40 {
		return string(r[:40])
	}
	return s
}

func battAliasForAutoStop(c *config.Config) string {
	for _, b := range c.Batteries {
		if b.Source == "tailg" && b.Name != "" {
			return b.Name
		}
	}
	return "台铃电池"
}
