package pile

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type Snapshot struct {
	TS           int64   `json:"ts"`
	OrderID      string  `json:"orderId"`
	Active       bool    `json:"active"`
	Idle         bool    `json:"idle"`
	Power        float64 `json:"power"`
	Region       string  `json:"region"`
	UsedTime     float64 `json:"usedTime"`
	RealTime     float64 `json:"realTime"`
	UsedElectric float64 `json:"usedElectric"`
	TotalPrice   float64 `json:"totalPrice"`
	RealPrice    float64 `json:"realPrice"`
	EndType      string  `json:"endType"`
	EndText      string  `json:"endText"`
	EndTime      int64   `json:"endTime,omitempty"`
}

var EndTypes = map[string]string{"00": "充电中", "06": "充满自停", "15": "充满自停", "30": "充满自停", "31": "充满自停", "40": "远程停止", "04": "金额用完", "05": "充电时长用完"}

func strval(v any) string {
	if v == nil {
		return ""
	}
	return fmt.Sprint(v)
}
func fval(v any) float64 {
	if f, ok := v.(float64); ok {
		return f
	}
	return 0
}

func parseEndTimeUnix(v any) int64 {
	switch x := v.(type) {
	case float64:
		if x > 1e12 {
			return int64(x) / 1000
		}
		if x > 0 {
			return int64(x)
		}
	case int64:
		if x > 1e12 {
			return x / 1000
		}
		return x
	}
	s := strings.TrimSpace(strval(v))
	if s == "" || s == "<nil>" {
		return 0
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 {
		if n > 1e12 {
			return n / 1000
		}
		return n
	}
	for _, layout := range []string{"2006-01-02 15:04:05", time.RFC3339, "2006/01/02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t.Unix()
		}
	}
	return 0
}

func isActive(row map[string]any) bool {
	et := strval(row["endType"])
	if et != "" {
		return et == "00"
	}
	if strval(row["endTime"]) != "" {
		return false
	}
	return strval(row["status"]) == "0"
}

func pickOrder(rows []map[string]any) map[string]any {
	for _, r := range rows {
		if isActive(r) {
			return r
		}
	}
	if len(rows) > 0 {
		return rows[0]
	}
	return nil
}

// Snapshot is a Go port of pile.snapshot() (basic: no priceHint).
func (c *Client) Snapshot(ctx context.Context) (*Snapshot, error) {
	rows, err := c.Orders(ctx)
	if err != nil {
		return nil, err
	}
	row := pickOrder(rows)
	if row == nil {
		return &Snapshot{TS: time.Now().Unix(), Idle: true}, nil
	}
	oid := strval(row["orderId"])
	s := &Snapshot{TS: time.Now().Unix(), OrderID: oid, Active: isActive(row), UsedTime: fval(row["usedTime"]), RealTime: fval(row["realTime"]), UsedElectric: fval(row["usedElectric"]), TotalPrice: fval(row["totalPrice"]), RealPrice: fval(row["realPrice"]), EndType: strval(row["endType"]), EndTime: parseEndTimeUnix(row["endTime"])}
	if s.Active {
		if p, e := c.PushOrder(ctx, oid); e == nil {
			s.Power = fval(p["power"])
			s.Region = strval(p["region"])
		}
		if t, ok, e := c.UsedTime(ctx); e == nil && ok {
			s.UsedTime = t
		}
	}
	if t, ok := EndTypes[s.EndType]; ok {
		s.EndText = t
	} else {
		s.EndText = s.EndType
	}
	return s, nil
}

func (s *Snapshot) Text() string {
	if s == nil || s.Idle {
		return "当前没有进行中的充电"
	}
	if s.Active {
		return fmt.Sprintf("pile 充电中 订单 %s %.0fW 已充 %.0f分 ¥%.2f", s.OrderID, s.Power, s.RealTime, s.RealPrice)
	}
	return fmt.Sprintf("pile 最近订单 %s %s ¥%.2f", s.OrderID, s.EndText, s.RealPrice)
}
