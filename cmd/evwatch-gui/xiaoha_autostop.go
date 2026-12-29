package main

import (
	"context"
	"fmt"
	"math"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/core"
	"evwatch/internal/source/tower"
)

func xiaohaAutoStopTargets(c *config.Config) []config.Account {
	if c == nil {
		return nil
	}
	var bound []config.Account
	seen := map[string]bool{}
	for _, b := range c.Batteries {
		if b.Source != "xiaoha" {
			continue
		}
		for _, acc := range targetAccountsForQuery(c, b.ID) {
			if !seen[acc.ID] && config.HasAccountCredential(acc.Platform, acc.Data) {
				seen[acc.ID] = true
				bound = append(bound, acc)
			}
		}
	}
	if len(bound) > 0 {
		return bound
	}
	return targetAccountsForQuery(c, "")
}

// runXiaohaAutoStop 在 GUI 端（桌面/iOS/Android）与后台服务保持一致：
// 当小哈 BMS 处于充电中或刚充满（SOC >= 98% / 已跟踪订单）时，检查绑定的充电桩订单，
// 命中 StopDecider 判据后自动结束桩侧订单并记录日志与推送告警。
func (a *app) runXiaohaAutoStop(sn snapshot) {
	if !sn.OK {
		return
	}
	a.xAutoStopMu.Lock()
	if a.xAutoStopRun {
		a.xAutoStopMu.Unlock()
		return
	}
	if a.xDeciders == nil {
		a.xDeciders = map[string]*tower.StopDecider{}
	}
	hasTracked := len(a.xDeciders) > 0
	if sn.XChargeStat != 1 && !hasTracked && sn.XSOC < 98 {
		a.xAutoStopMu.Unlock()
		return
	}
	a.xAutoStopRun = true
	a.xAutoStopMu.Unlock()

	go func() {
		defer func() {
			a.xAutoStopMu.Lock()
			a.xAutoStopRun = false
			a.xAutoStopMu.Unlock()
		}()

		c := loadSourcesConfig()
		targets := xiaohaAutoStopTargets(c)
		if len(targets) == 0 {
			return
		}

		status := "0"
		if sn.XChargeStat == 1 {
			status = "1"
		}
		batt := &tower.BattSample{
			SOC:        int(math.Round(sn.XSOC)),
			HasSOC:     sn.XSOC > 0,
			Status:     status,
			Current:    sn.XCurrent,
			HasCurrent: true,
		}

		for _, acc := range targets {
			adapter, ok := core.ChargerAdapterFor(acc.Platform)
			if !ok {
				continue
			}
			appCore := core.New(core.AccountConfig(c, &acc))
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			order, err := adapter.ActiveOrder(ctx, appCore, &acc)
			cancel()
			if err != nil {
				continue
			}
			if order == nil || order.OrderID == "" {
				a.xAutoStopMu.Lock()
				delete(a.xDeciders, acc.ID)
				a.xAutoStopMu.Unlock()
				continue
			}

			a.xAutoStopMu.Lock()
			dec, ok := a.xDeciders[acc.ID]
			if !ok {
				dec = tower.NewStopDecider()
				a.xDeciders[acc.ID] = dec
			}
			a.xAutoStopMu.Unlock()

			verdict := dec.Feed(tower.PileSample{
				OrderNum: order.OrderID,
				ElapsedS: order.ElapsedMin * 60,
			}, batt)
			if verdict == nil {
				continue
			}

			sctx, scancel := context.WithTimeout(context.Background(), 20*time.Second)
			stopErr := adapter.StopOrder(sctx, appCore, &acc, order)
			scancel()
			if stopErr != nil {
				msg := fmt.Sprintf("【电池自动停桩失败】%s · %s 订单 %s：%v", adapter.Label(), acc.Name, order.OrderID, stopErr)
				a.logf("错误", msg)
				a.pushAlert(msg)
				continue
			}

			a.xAutoStopMu.Lock()
			delete(a.xDeciders, acc.ID)
			a.xAutoStopMu.Unlock()

			msg := fmt.Sprintf("【电池充满已自动停桩】\n%s\n平台：%s · %s\n订单：%s", verdict.Reason, adapter.Label(), acc.Name, order.OrderID)
			a.logf("提醒", fmt.Sprintf("已自动结束桩侧订单 %s（%s · %s）：%s", order.OrderID, adapter.Label(), acc.Name, verdict.Reason))
			a.pushAlert(msg)
			a.queryDashPileOrders()
		}
	}()
}
