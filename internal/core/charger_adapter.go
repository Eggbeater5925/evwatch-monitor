package core

import (
	"context"
	"fmt"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/source/chargeland"
	"evwatch/internal/source/lfcharge"
	"evwatch/internal/source/tower"
)

// ChargerAdapter 是充电桩平台的统一「在充订单 / 停单」能力接口。
//
// 自动停桩的核心逻辑（护栏、确认计数、防重复）只依赖这个接口，不认识任何平台：
//   - 新增一家充电桩 = 写一个 adapter 并 registerChargerAdapter，不改 auto-stop 核心；
//   - 新增一种电池   = 产出 BatteryFullSignal，不改充电桩 adapter。
//
// 平台特有的停单参数（铁塔 plugId、充电啦 chargeCode+gun、雷风 gatewayMac…）一律塞在自己
// adapter 的 Ref 里，核心不会看见。
type ChargerAdapter interface {
	Platform() string
	Label() string
	// ActiveOrder 取该账号当前在充订单；没有则返回 (nil, nil)。
	ActiveOrder(ctx context.Context, app *App, acc *config.Account) (*TailgOrderInfo, error)
	// StopOrder 结束该订单。
	StopOrder(ctx context.Context, app *App, acc *config.Account, o *TailgOrderInfo) error
}

var chargerAdapters = map[string]ChargerAdapter{}

func registerChargerAdapter(a ChargerAdapter) { chargerAdapters[a.Platform()] = a }

// ChargerAdapterFor 按平台名取 adapter（测试可注入 fake）。
func ChargerAdapterFor(platform string) (ChargerAdapter, bool) {
	a, ok := chargerAdapters[platform]
	return a, ok
}

func init() {
	registerChargerAdapter(towerChargerAdapter{})
	registerChargerAdapter(pileChargerAdapter{})
	registerChargerAdapter(huimingChargerAdapter{})
	registerChargerAdapter(chargelandChargerAdapter{})
	registerChargerAdapter(lfchargeChargerAdapter{})
}

// ---------- 中国铁塔 ----------

type towerChargerAdapter struct{}

type towerOrderRef struct{ PlugID any }

func (towerChargerAdapter) Platform() string { return "tower" }
func (towerChargerAdapter) Label() string    { return "中国铁塔" }
func (towerChargerAdapter) ActiveOrder(ctx context.Context, app *App, acc *config.Account) (*TailgOrderInfo, error) {
	bill, err := (towerChargerAdapter{}).QueryBill(ctx, app, acc, "")
	if err != nil || bill == nil {
		return nil, err
	}
	data, e := app.TowerClientForAccount(acc).Charging(ctx)
	if e != nil {
		return nil, e
	}
	sn := tower.SnapshotFromData(data)
	if sn == nil || sn.OrderNum == "" {
		return nil, nil
	}
	return &TailgOrderInfo{OrderID: sn.OrderNum, Ref: towerOrderRef{PlugID: sn.PlugID}, ElapsedMin: sn.ElapsedS / 60, Bill: bill}, nil
}
func (towerChargerAdapter) QueryBill(ctx context.Context, app *App, acc *config.Account, _ string) (*OrderBill, error) {
	data, e := app.TowerClientForAccount(acc).Charging(ctx)
	if e != nil {
		return nil, e
	}
	sn := tower.SnapshotFromData(data)
	if sn == nil || sn.OrderNum == "" {
		return nil, nil
	}
	station := sn.Station
	if sn.PlugNum != "" {
		if station != "" {
			station += " 插口 " + sn.PlugNum
		} else {
			station = "插口 " + sn.PlugNum
		}
	}
	return &OrderBill{
		Platform:      "tower",
		PlatformLabel: "中国铁塔",
		AccountID:     acc.ID,
		AccountName:   acc.Name,
		OrderID:       sn.OrderNum,
		Station:       station,
		Active:        true,
		ElapsedMin:    sn.ElapsedS / 60,
		Degree:        sn.Degree,
		HasDegree:     sn.HasDegree,
		Cost:          sn.Cost,
		HasCost:       true,
		Prepaid:       sn.Prepaid,
	}, nil
}
func (towerChargerAdapter) StopOrder(ctx context.Context, app *App, acc *config.Account, o *TailgOrderInfo) error {
	ref, _ := o.Ref.(towerOrderRef)
	return app.TowerClientForAccount(acc).EndCharge(ctx, ref.PlugID, o.OrderID, true)
}

// ---------- 麦希充 ----------

type pileChargerAdapter struct{}

func (pileChargerAdapter) Platform() string { return "pile" }
func (pileChargerAdapter) Label() string    { return "麦希充" }
func (pileChargerAdapter) ActiveOrder(ctx context.Context, app *App, acc *config.Account) (*TailgOrderInfo, error) {
	bill, err := (pileChargerAdapter{}).QueryBill(ctx, app, acc, "")
	if err != nil || bill == nil || !bill.Active {
		return nil, err
	}
	return &TailgOrderInfo{OrderID: bill.OrderID, ElapsedMin: bill.ElapsedMin, Bill: bill}, nil
}
func (pileChargerAdapter) QueryBill(ctx context.Context, app *App, acc *config.Account, _ string) (*OrderBill, error) {
	sn, e := app.PileClientForAccount(acc).Snapshot(ctx)
	if e != nil || sn == nil || sn.Idle || sn.OrderID == "" {
		return nil, e
	}
	mins := sn.RealTime
	if mins <= 0 && !sn.Active {
		mins = sn.UsedTime
	}
	cost := sn.RealPrice
	hasCost := !sn.Active || sn.RealPrice > 0
	return &OrderBill{
		Platform:      "pile",
		PlatformLabel: "麦希充",
		AccountID:     acc.ID,
		AccountName:   acc.Name,
		OrderID:       sn.OrderID,
		Station:       sn.Region,
		Active:        sn.Active,
		ElapsedMin:    mins,
		Degree:        sn.UsedElectric,
		HasDegree:     sn.UsedElectric > 0 || !sn.Active,
		Cost:          cost,
		HasCost:       hasCost,
		Prepaid:       sn.TotalPrice,
		EndText:       sn.EndText,
		EndedAtUnix:   sn.EndTime,
	}, nil
}
func (pileChargerAdapter) StopOrder(ctx context.Context, app *App, acc *config.Account, o *TailgOrderInfo) error {
	_, err := app.PileClientForAccount(acc).StopOrder(ctx, o.OrderID)
	return err
}

// ---------- 荟铭 ----------

type huimingChargerAdapter struct{}

func (huimingChargerAdapter) Platform() string { return "huiming" }
func (huimingChargerAdapter) Label() string    { return "荟铭充电" }
func (huimingChargerAdapter) ActiveOrder(ctx context.Context, app *App, acc *config.Account) (*TailgOrderInfo, error) {
	bill, err := (huimingChargerAdapter{}).QueryBill(ctx, app, acc, "")
	if err != nil || bill == nil || !bill.Active {
		return nil, err
	}
	return &TailgOrderInfo{OrderID: bill.OrderID, ElapsedMin: bill.ElapsedMin, Bill: bill}, nil
}
func (huimingChargerAdapter) QueryBill(ctx context.Context, app *App, acc *config.Account, _ string) (*OrderBill, error) {
	sn, e := app.HuimingClientForAccount(acc).Snapshot(ctx)
	if e != nil || sn == nil || sn.Idle || sn.OrderID == "" {
		return nil, e
	}
	var em float64
	if !sn.Active && sn.StartTime > 0 && sn.FinishTime > sn.StartTime {
		em = float64(sn.FinishTime-sn.StartTime) / 60
	} else if sn.StartTime > 0 {
		em = time.Since(time.Unix(sn.StartTime, 0)).Minutes()
	}
	if em < 0 {
		em = 0
	}
	if em == 0 && sn.UsedTime > 0 {
		em = float64(sn.UsedTime) / 60
	}
	cost := sn.RealMoney
	if cost <= 0 {
		cost = sn.Money
	}
	endText := ""
	if !sn.Active {
		endText = "已结束"
	}
	return &OrderBill{
		Platform:      "huiming",
		PlatformLabel: "荟铭充电",
		AccountID:     acc.ID,
		AccountName:   acc.Name,
		OrderID:       sn.OrderID,
		Station:       sn.Title,
		Active:        sn.Active,
		ElapsedMin:    em,
		Degree:        sn.Energy,
		HasDegree:     sn.Energy > 0 || !sn.Active,
		Cost:          cost,
		HasCost:       true,
		EndText:       endText,
		EndedAtUnix:   sn.FinishTime,
	}, nil
}
func (huimingChargerAdapter) StopOrder(ctx context.Context, app *App, acc *config.Account, o *TailgOrderInfo) error {
	_, err := app.HuimingClientForAccount(acc).CloseCharge(ctx, o.OrderID)
	return err
}

// ---------- 充电啦 ----------

type chargelandChargerAdapter struct{}

type chargelandOrderRef struct {
	ChargeCode string
	Gun        int
}

func (chargelandChargerAdapter) Platform() string { return "chargeland" }
func (chargelandChargerAdapter) Label() string    { return "充电啦" }
func (chargelandChargerAdapter) ActiveOrder(ctx context.Context, app *App, acc *config.Account) (*TailgOrderInfo, error) {
	sn, e := app.ChargelandClientForAccount(acc).Snapshot(ctx)
	if e != nil || sn == nil || !sn.Active || sn.OrderNo == "" {
		return nil, e
	}
	bill := chargelandBillFromSnapshot(acc, sn)
	return &TailgOrderInfo{OrderID: sn.OrderNo, Ref: chargelandOrderRef{ChargeCode: sn.ChargeCode, Gun: sn.Gun}, ElapsedMin: bill.ElapsedMin, Bill: bill}, nil
}
func (chargelandChargerAdapter) QueryBill(ctx context.Context, app *App, acc *config.Account, _ string) (*OrderBill, error) {
	sn, e := app.ChargelandClientForAccount(acc).Snapshot(ctx)
	if e != nil || sn == nil || sn.Idle || sn.OrderNo == "" {
		return nil, e
	}
	return chargelandBillFromSnapshot(acc, sn), nil
}
func chargelandBillFromSnapshot(acc *config.Account, sn *chargeland.Snapshot) *OrderBill {
	em := float64(chargeland.ElapsedMinutes(sn, time.Now().Unix()))
	if em <= 0 && sn.ChargeLong > 0 {
		em = sn.ChargeLong
	}
	if em < 0 {
		em = 0
	}
	cost := sn.TotalAmount
	if cost <= 0 {
		cost = sn.Cost
	}
	station := sn.Station
	if sn.Gun > 0 {
		if station != "" {
			station += fmt.Sprintf(" %d号枪", sn.Gun)
		} else {
			station = fmt.Sprintf("%d号枪", sn.Gun)
		}
	}
	return &OrderBill{
		Platform:      "chargeland",
		PlatformLabel: "充电啦",
		AccountID:     acc.ID,
		AccountName:   acc.Name,
		OrderID:       sn.OrderNo,
		Station:       station,
		Active:        sn.Active,
		ElapsedMin:    em,
		Degree:        sn.Quantity,
		HasDegree:     sn.Quantity > 0 || !sn.Active,
		Cost:          cost,
		HasCost:       true,
		EndText:       sn.StopText,
		EndedAtUnix:   parseFlexibleTimeUnix(sn.EndTime),
	}
}
func (chargelandChargerAdapter) StopOrder(ctx context.Context, app *App, acc *config.Account, o *TailgOrderInfo) error {
	ref, _ := o.Ref.(chargelandOrderRef)
	_, err := app.ChargelandClientForAccount(acc).StopCharge(ctx, o.OrderID, ref.ChargeCode, ref.Gun, 1)
	return err
}

// ---------- 雷风 ----------

type lfchargeChargerAdapter struct{}

type lfchargeOrderRef struct {
	GatewayMac, DeviceNo, DeviceNumber string
}

func (lfchargeChargerAdapter) Platform() string { return "lfcharge" }
func (lfchargeChargerAdapter) Label() string    { return "雷风" }
func (lfchargeChargerAdapter) ActiveOrder(ctx context.Context, app *App, acc *config.Account) (*TailgOrderInfo, error) {
	sn, e := app.LfchargeClientForAccount(acc).Snapshot(ctx)
	if e != nil || sn == nil || !sn.Active || sn.OrderNo == "" {
		return nil, e
	}
	bill := lfchargeBillFromSnapshot(acc, sn)
	return &TailgOrderInfo{OrderID: sn.OrderNo, Ref: lfchargeOrderRef{GatewayMac: sn.GatewayMac, DeviceNo: sn.DeviceNo, DeviceNumber: sn.DeviceNum}, ElapsedMin: bill.ElapsedMin, Bill: bill}, nil
}
func (lfchargeChargerAdapter) QueryBill(ctx context.Context, app *App, acc *config.Account, _ string) (*OrderBill, error) {
	sn, e := app.LfchargeClientForAccount(acc).Snapshot(ctx)
	if e != nil || sn == nil || sn.Idle || sn.OrderNo == "" {
		return nil, e
	}
	return lfchargeBillFromSnapshot(acc, sn), nil
}
func lfchargeBillFromSnapshot(acc *config.Account, sn *lfcharge.Snapshot) *OrderBill {
	em := float64(lfcharge.ElapsedMinutes(sn, time.Now().Unix()))
	if em <= 0 && sn.Minutes > 0 {
		em = float64(sn.Minutes)
	}
	if em < 0 {
		em = 0
	}
	cost := sn.Actual
	if cost <= 0 {
		cost = sn.PayMoney
	}
	return &OrderBill{
		Platform:      "lfcharge",
		PlatformLabel: "雷风",
		AccountID:     acc.ID,
		AccountName:   acc.Name,
		OrderID:       sn.OrderNo,
		Station:       sn.Station,
		Active:        sn.Active,
		ElapsedMin:    em,
		Degree:        sn.Quantity,
		HasDegree:     sn.Quantity > 0 || !sn.Active,
		Cost:          cost,
		HasCost:       true,
		Prepaid:       sn.PayMoney,
		EndText:       sn.StopText,
		EndedAtUnix:   sn.EndTime / 1000,
	}
}
func (lfchargeChargerAdapter) StopOrder(ctx context.Context, app *App, acc *config.Account, o *TailgOrderInfo) error {
	ref, _ := o.Ref.(lfchargeOrderRef)
	_, err := app.LfchargeClientForAccount(acc).StopCharge(ctx, ref.GatewayMac, ref.DeviceNo, ref.DeviceNumber, "", "", o.OrderID)
	return err
}

// ---------- 统一满电信号 ----------

// BatteryFullSignal 电池侧「已充满」的统一输入（任何电池品牌/策略都产这个）。
type BatteryFullSignal struct {
	State        string  // 状态机原值（展示/记录用）
	Confirmed    bool    // 电池策略确认已充满（已做防抖/确认）
	SeenCharging bool    // 本轮是否处在充电中（含峰值）——用于 SeenCharging 护栏
	Reason       string  // 判满原因，仅展示
	Volt         float64 // 仅展示用，可 0
}

// FullSignal 把台铃电压策略的 Reading 转成通用信号。
func (r Reading) FullSignal() BatteryFullSignal {
	return BatteryFullSignal{
		State:        r.State,
		Confirmed:    r.State == StateFull,
		SeenCharging: r.State == StateCharging || r.State == StateAtPeak,
		Reason:       r.Reason,
		Volt:         r.Volt,
	}
}

var _ = fmt.Sprintf
