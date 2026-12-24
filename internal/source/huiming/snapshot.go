package huiming

import (
	"context"
	"fmt"
	"strconv"
	"time"
)

type Snapshot struct {
	TS         int64   `json:"ts"`
	Idle       bool    `json:"idle"`
	Active     bool    `json:"active"`
	OrderID    string  `json:"orderId"`
	Status     int     `json:"status"`
	Power      float64 `json:"power"`
	Energy     float64 `json:"energy"`
	Money      float64 `json:"money"`
	RealMoney  float64 `json:"realMoney"`
	UsedTime   int64   `json:"usedTime"`
	StartTime  int64   `json:"startTime"`
	FinishTime int64   `json:"finishTime"`
	Title      string  `json:"title"`
	Address    string  `json:"address"`
	Socket     any     `json:"socket"`
}

func toF(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case string:
		f, _ := strconv.ParseFloat(x, 64)
		return f
	}
	return 0
}
func toI64(v any) int64 { return int64(toF(v)) }
func toStr(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

// Snapshot is a Go port of huiming.snapshot (light variant; fields match).
func (c *Client) Snapshot(ctx context.Context) (*Snapshot, error) {
	h, err := c.HasUsing(ctx)
	if err != nil {
		return nil, err
	}
	s := &Snapshot{TS: time.Now().Unix()}
	active := toF(h["has"]) != 0
	info, _ := h["info"].(map[string]any)
	var oid string
	if active && info != nil {
		oid = toStr(info["order_id"])
	}
	if !active {
		rows, e := c.Orders(ctx)
		if e == nil && len(rows) > 0 {
			oid = toStr(rows[0]["id"])
		}
		if oid == "" {
			s.Idle = true
			return s, nil
		}
	}
	d, err := c.Details(ctx, oid)
	if err != nil {
		return nil, err
	}
	s.Idle = false
	s.OrderID = oid
	s.Active = active
	s.Status = int(toF(d["status"]))
	s.Power = toF(d["charging_w"])
	s.Energy = toF(d["electrics"])
	s.Money = toF(d["orders_money"])
	s.RealMoney = toF(d["realprice"])
	s.UsedTime = toI64(d["use_times"])
	s.StartTime = toI64(d["start_time"])
	s.FinishTime = toI64(d["finish_time"])
	s.Title = toStr(d["title"])
	s.Address = toStr(d["address"])
	s.Socket = d["socket_number"]
	return s, nil
}

func (s *Snapshot) Text() string {
	if s == nil || s.Idle {
		return "当前没有进行中的充电"
	}
	t := "已结束"
	if s.Active {
		t = "充电中"
	}
	return fmt.Sprintf("huiming %s 订单 %s %.0fW %.2f度 ¥%.2f", t, s.OrderID, s.Power, s.Energy, s.RealMoney)
}
