package core

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"evwatch/internal/config"
)

// OrderBill 描述一笔充电桩订单的结算/实时账单摘要（跨平台统一）。
type OrderBill struct {
	Platform      string
	PlatformLabel string
	AccountID     string
	AccountName   string
	OrderID       string
	Station       string
	Active        bool
	ElapsedMin    float64
	Degree        float64
	HasDegree     bool
	Cost          float64
	HasCost       bool
	Prepaid       float64
	EndText       string
	EndedAtUnix   int64
}

// BillProvider 是 ChargerAdapter 的可选扩展接口，用于查询在充或刚结束订单的账单详情。
type BillProvider interface {
	QueryBill(ctx context.Context, app *App, acc *config.Account, orderID string) (*OrderBill, error)
}

var chargerPlatformOrder = []string{"tower", "pile", "huiming", "chargeland", "lfcharge"}

// MergeOrderBill 用最新查到的账单补全缺失字段，或回退到停桩前快照。
func MergeOrderBill(settled, fallback *OrderBill) *OrderBill {
	if settled == nil {
		return fallback
	}
	if fallback == nil {
		return settled
	}
	out := *settled
	if out.Platform == "" {
		out.Platform = fallback.Platform
	}
	if out.PlatformLabel == "" {
		out.PlatformLabel = fallback.PlatformLabel
	}
	if out.AccountID == "" {
		out.AccountID = fallback.AccountID
	}
	if out.AccountName == "" {
		out.AccountName = fallback.AccountName
	}
	if out.OrderID == "" {
		out.OrderID = fallback.OrderID
	}
	if out.Station == "" {
		out.Station = fallback.Station
	}
	if out.ElapsedMin <= 0 {
		out.ElapsedMin = fallback.ElapsedMin
	}
	if !out.HasDegree && fallback.HasDegree {
		out.Degree, out.HasDegree = fallback.Degree, true
	}
	if (!out.HasCost || out.Cost <= 0) && fallback.HasCost && fallback.Cost > 0 {
		out.Cost, out.HasCost = fallback.Cost, true
	}
	if out.Prepaid <= 0 {
		out.Prepaid = fallback.Prepaid
	}
	if out.EndText == "" {
		out.EndText = fallback.EndText
	}
	if out.EndedAtUnix <= 0 {
		out.EndedAtUnix = fallback.EndedAtUnix
	}
	return &out
}

// QueryOrderBill 查询订单最新账单；若平台已清理在充列表或查询失败则回退到 fallback。
func QueryOrderBill(ctx context.Context, adapter ChargerAdapter, app *App, acc *config.Account, orderID string, fallback *OrderBill) *OrderBill {
	bp, ok := adapter.(BillProvider)
	if !ok || acc == nil {
		return fallback
	}
	qctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	bill, err := bp.QueryBill(qctx, app, acc, orderID)
	if err != nil || bill == nil {
		return fallback
	}
	if orderID != "" && bill.OrderID != "" && bill.OrderID != orderID {
		return fallback
	}
	return MergeOrderBill(bill, fallback)
}

// WaitAndQuerySettledBill 在停桩请求成功后短暂等待桩侧结算，再查账单并回退到停前快照。
func WaitAndQuerySettledBill(ctx context.Context, adapter ChargerAdapter, app *App, acc *config.Account, orderID string, fallback *OrderBill, wait time.Duration) *OrderBill {
	if wait > 0 {
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return fallback
		case <-t.C:
		}
	}
	return QueryOrderBill(ctx, adapter, app, acc, orderID, fallback)
}

// FetchRecentOrderBills 查询所有已启用充电平台账号中「仍在充」或「刚结束（maxAge 内）」的订单账单。
func FetchRecentOrderBills(ctx context.Context, c *config.Config, maxAge time.Duration) []OrderBill {
	if c == nil {
		return nil
	}
	now := time.Now()
	var out []OrderBill
	for _, p := range chargerPlatformOrder {
		adapter, ok := ChargerAdapterFor(p)
		if !ok {
			continue
		}
		bp, ok := adapter.(BillProvider)
		if !ok {
			continue
		}
		for _, acc := range c.Accounts {
			if acc.Platform != p || !config.HasAccountCredential(p, acc.Data) {
				continue
			}
			appCore := New(AccountConfig(c, &acc))
			qctx, cancel := context.WithTimeout(ctx, 12*time.Second)
			bill, err := bp.QueryBill(qctx, appCore, &acc, "")
			cancel()
			if err != nil || bill == nil || bill.OrderID == "" {
				continue
			}
			if !bill.Active {
				if bill.EndedAtUnix <= 0 || now.Sub(time.Unix(bill.EndedAtUnix, 0)) > maxAge {
					continue
				}
			}
			if bill.Platform == "" {
				bill.Platform = p
			}
			if bill.PlatformLabel == "" {
				bill.PlatformLabel = adapter.Label()
			}
			if bill.AccountID == "" {
				bill.AccountID = acc.ID
			}
			if bill.AccountName == "" {
				bill.AccountName = acc.Name
			}
			out = append(out, *bill)
		}
	}
	return out
}

// FormatOrderBillLine 返回适合附在停桩通知里的单行账单摘要；无有效内容时返回空串。
func FormatOrderBillLine(b *OrderBill) string {
	if b == nil {
		return ""
	}
	var bits []string
	if b.Station != "" {
		bits = append(bits, b.Station)
	}
	if b.HasDegree && b.Degree > 0 {
		bits = append(bits, fmt.Sprintf("充入 %.2f 度", b.Degree))
	}
	if b.HasCost && (b.Cost > 0 || !b.Active) {
		costTxt := fmt.Sprintf("¥%.2f", b.Cost)
		if b.Prepaid > 0 && math.Abs(b.Prepaid-b.Cost) >= 0.01 {
			costTxt += fmt.Sprintf("（担保 ¥%.2f）", b.Prepaid)
		}
		bits = append(bits, costTxt)
	} else if b.Prepaid > 0 {
		bits = append(bits, fmt.Sprintf("担保额度 ¥%.2f", b.Prepaid))
	}
	if mins := int(math.Round(b.ElapsedMin)); mins > 0 {
		bits = append(bits, "用时 "+durationCN(mins))
	}
	if b.EndText != "" && !b.Active {
		bits = append(bits, b.EndText)
	}
	if len(bits) == 0 {
		return ""
	}
	return "账单：" + strings.Join(bits, " · ")
}

// FormatOrderBillNotice 格式化独立的【充电账单】推送文案。
func FormatOrderBillNotice(batteryLabel string, b OrderBill) string {
	head := "【充电账单】"
	if batteryLabel != "" {
		head += batteryLabel
	} else if b.PlatformLabel != "" {
		head += b.PlatformLabel
	}

	plat := b.PlatformLabel
	if plat == "" {
		plat = b.Platform
	}
	if b.AccountName != "" {
		plat += " · " + b.AccountName
	}
	if b.Station != "" {
		plat += "（" + b.Station + "）"
	}

	status := "充电中（当前实时）"
	if !b.Active {
		if b.EndText != "" {
			status = "已结束（" + b.EndText + "）"
		} else {
			status = "已结束"
		}
	}

	lines := []string{
		head,
		"平台：" + plat,
		"订单：" + b.OrderID,
		"状态：" + status,
	}

	var metrics []string
	if b.HasDegree && (b.Degree > 0 || !b.Active) {
		metrics = append(metrics, fmt.Sprintf("电量：%.2f 度", b.Degree))
	}
	if mins := int(math.Round(b.ElapsedMin)); mins > 0 {
		metrics = append(metrics, "用时："+durationCN(mins))
	}
	if len(metrics) > 0 {
		lines = append(lines, strings.Join(metrics, "  ·  "))
	}

	if b.HasCost && (b.Cost > 0 || !b.Active) {
		feeLine := fmt.Sprintf("费用：¥%.2f", b.Cost)
		if b.Prepaid > 0 && math.Abs(b.Prepaid-b.Cost) >= 0.01 {
			feeLine += fmt.Sprintf("（担保额度 ¥%.2f）", b.Prepaid)
		}
		lines = append(lines, feeLine)
	} else if b.Prepaid > 0 {
		lines = append(lines, fmt.Sprintf("担保额度：¥%.2f（待结算）", b.Prepaid))
	}

	return strings.Join(lines, "\n")
}

func parseFlexibleTimeUnix(s string) int64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, "2006/01/02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.Unix()
		}
	}
	return 0
}
