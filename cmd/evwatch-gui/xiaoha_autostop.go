package main

import (
	"context"
	"fmt"
	"math"

	"evwatch/internal/config"
	"evwatch/internal/core"
	"evwatch/internal/source/tower"
)

func xiaohaAutoStopTargets(c *config.Config) []config.Account {
	return core.XiaohaAutoStopTargets(c)
}

// runXiaohaAutoStop 在 GUI 端（桌面/iOS/Android）与后台服务共享 core.XiaohaAutoStopEngine：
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
	if a.xAutoStop == nil {
		a.xAutoStop = core.NewXiaohaAutoStopEngine()
	}
	eng := a.xAutoStop
	if !eng.ShouldCheck(sn.XChargeStat == 1, sn.XSOC) {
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

		source := sn.XSource
		if source == "" {
			source = "xiaoha"
		}
		for _, ev := range eng.StepForBattery(context.Background(), c, source, sn.XBatteryNo, batt) {
			if ev.OK {
				a.markOrderBillPushed(ev.Platform + ":" + ev.OrderID)
				a.logf("提醒", fmt.Sprintf("已自动结束桩侧订单 %s（%s · %s）：%s", ev.OrderID, ev.Label, ev.AccName, ev.Reason))
				a.pushAlert(ev.Message)
				a.queryDashPileOrders()
			} else {
				a.logf("错误", ev.Message)
				a.pushAlert(ev.Message)
			}
		}
	}()
}
