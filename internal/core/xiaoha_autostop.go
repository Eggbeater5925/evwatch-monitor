package core

import (
	"context"
	"fmt"
	"sync"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/source/tower"
)

// XiaohaAutoStopEvent 记录一次小哈充满自动停桩的执行结果（成功或失败）。
type XiaohaAutoStopEvent struct {
	OK       bool
	Platform string
	Label    string
	AccName  string
	OrderID  string
	Reason   string
	Err      error
	Message  string
}

// XiaohaAutoStopEngine 在后台服务与全端 GUI 间共享同一套小哈自动停桩状态机，
// 按账号维护 StopDecider，并通过 ChargerAdapter 统一覆盖全部已接入充电桩平台。
type XiaohaAutoStopEngine struct {
	mu       sync.Mutex
	deciders map[string]*tower.StopDecider
}

func NewXiaohaAutoStopEngine() *XiaohaAutoStopEngine {
	return &XiaohaAutoStopEngine{deciders: map[string]*tower.StopDecider{}}
}

// XiaohaAutoStopTargets 返回小哈电池绑定的充电平台账号；若未显式绑定，
// 回退为全部已配置凭证的充电平台账号。
func XiaohaAutoStopTargets(c *config.Config) []config.Account {
	if c == nil {
		return nil
	}
	var bound []config.Account
	seen := map[string]bool{}
	for _, b := range c.Batteries {
		if b.Source != "xiaoha" {
			continue
		}
		for _, id := range b.AccountIDs {
			acc := c.FindAccount(id)
			if acc != nil && !seen[acc.ID] && config.HasAccountCredential(acc.Platform, acc.Data) {
				seen[acc.ID] = true
				bound = append(bound, *acc)
			}
		}
	}
	if len(bound) > 0 {
		return bound
	}
	var all []config.Account
	for _, acc := range c.Accounts {
		if config.HasAccountCredential(acc.Platform, acc.Data) {
			all = append(all, acc)
		}
	}
	return all
}

// HasTracked 返回当前是否有正在跟踪订单的 StopDecider。
func (e *XiaohaAutoStopEngine) HasTracked() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.deciders) > 0
}

// ShouldCheck 判断本轮是否有必要查询充电桩订单（避免未充电空转打接口）。
func (e *XiaohaAutoStopEngine) ShouldCheck(charging bool, soc float64) bool {
	return charging || soc >= 98 || e.HasTracked()
}

// Step 用一帧小哈 BMS 样本推进所有目标账号的自动停桩检查。
// excludePlatforms 可选跳过已由调用方单独处理的平台（例如 daemon 中已单独处理的 tower）。
func (e *XiaohaAutoStopEngine) Step(ctx context.Context, c *config.Config, batt *tower.BattSample, excludePlatforms ...string) []XiaohaAutoStopEvent {
	if c == nil || batt == nil {
		return nil
	}
	skip := map[string]bool{}
	for _, p := range excludePlatforms {
		skip[p] = true
	}
	targets := XiaohaAutoStopTargets(c)
	var events []XiaohaAutoStopEvent

	for _, acc := range targets {
		if skip[acc.Platform] {
			continue
		}
		adapter, ok := ChargerAdapterFor(acc.Platform)
		if !ok {
			continue
		}
		appCore := New(AccountConfig(c, &acc))
		qctx, qcancel := context.WithTimeout(ctx, 20*time.Second)
		order, err := adapter.ActiveOrder(qctx, appCore, &acc)
		qcancel()
		if err != nil {
			continue
		}
		if order == nil || order.OrderID == "" {
			e.mu.Lock()
			delete(e.deciders, acc.ID)
			e.mu.Unlock()
			continue
		}

		e.mu.Lock()
		dec, ok := e.deciders[acc.ID]
		if !ok {
			dec = tower.NewStopDecider()
			e.deciders[acc.ID] = dec
		}
		e.mu.Unlock()

		verdict := dec.Feed(tower.PileSample{
			OrderNum: order.OrderID,
			ElapsedS: order.ElapsedMin * 60,
		}, batt)
		if verdict == nil {
			continue
		}

		sctx, scancel := context.WithTimeout(ctx, 20*time.Second)
		stopErr := adapter.StopOrder(sctx, appCore, &acc, order)
		scancel()
		if stopErr != nil {
			events = append(events, XiaohaAutoStopEvent{
				OK:       false,
				Platform: acc.Platform,
				Label:    adapter.Label(),
				AccName:  acc.Name,
				OrderID:  order.OrderID,
				Reason:   verdict.Reason,
				Err:      stopErr,
				Message:  fmt.Sprintf("【电池自动停桩失败】%s · %s 订单 %s：%v", adapter.Label(), acc.Name, order.OrderID, stopErr),
			})
			continue
		}

		e.mu.Lock()
		delete(e.deciders, acc.ID)
		e.mu.Unlock()

		bill := WaitAndQuerySettledBill(ctx, adapter, appCore, &acc, order.OrderID, order.Bill, 2*time.Second)
		msg := fmt.Sprintf("【电池充满已自动停桩】\n%s\n平台：%s · %s\n订单：%s", verdict.Reason, adapter.Label(), acc.Name, order.OrderID)
		if billLine := FormatOrderBillLine(bill); billLine != "" {
			msg += "\n" + billLine
		}
		events = append(events, XiaohaAutoStopEvent{
			OK:       true,
			Platform: acc.Platform,
			Label:    adapter.Label(),
			AccName:  acc.Name,
			OrderID:  order.OrderID,
			Reason:   verdict.Reason,
			Message:  msg,
		})
	}
	return events
}
