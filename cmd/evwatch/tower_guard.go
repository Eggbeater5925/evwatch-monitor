package main

import "evwatch/internal/source/tower"

// towerGuard 是铁塔自动停桩的两个判停器（电池端 StopDecider + 价值判停 ValueStop）。
// 它们的确认计数/历史都在对象内部跨 tick 累积，所以同一个循环里必须复用同一实例。
type towerGuard struct {
	decider *tower.StopDecider
	value   *tower.ValueStop
}

func newTowerGuard() *towerGuard {
	return &towerGuard{decider: tower.NewStopDecider(), value: tower.NewValueStop()}
}

// feed 用一帧「铁塔在充快照 + 小哈电池样本」推进一次判停，返回 nil 表示继续。
func (g *towerGuard) feed(sn *tower.Snapshot, b *tower.BattSample) *tower.StopVerdict {
	if sn == nil {
		return nil
	}
	p := tower.PileSample{OrderNum: sn.OrderNum, Current: sn.Current, HasCurrent: sn.Current != 0, ElapsedS: sn.ElapsedS}
	v := g.decider.Feed(p, b)
	if v == nil && b != nil {
		v = g.value.Feed(tower.ValueSnap{OrderNum: sn.OrderNum, ElapsedS: sn.ElapsedS, Cost: sn.Cost}, b)
	}
	return v
}

func xiaohaBattSample(soc int, chargeStat int, current float64) *tower.BattSample {
	status := "0"
	if chargeStat == 1 {
		status = "1"
	} else if chargeStat == -1 {
		status = "-1"
	}
	return &tower.BattSample{SOC: soc, HasSOC: true, Status: status, Current: current, HasCurrent: true}
}

// daemonTowerGuard 跨 runDaemonTick 存活（StopDecider 的 confirm 计数要跨 tick 累计）。
var daemonTowerGuard = newTowerGuard()
