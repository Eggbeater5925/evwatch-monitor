package xiaoha

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// 小哈智电 extra actions ported from DaiMuMuy/xiaoha-evwatch (HbApi.kt):
//   swp.li.user.battery.getMaxChgCurrent / setMaxChgCurrent  充电限流
//   swp.li.user.battery.track                                GPS 轨迹

type chargeLimit struct {
	Loaded     bool
	Current    int
	MinCurrent int
	MaxCurrent int
}

func (c chargeLimit) Text() string {
	if !c.Loaded {
		return "未读取"
	}
	return fmt.Sprintf("%d A（允许 %d~%d A）", c.Current, c.MinCurrent, c.MaxCurrent)
}

func gpsTime(v any) string {
	switch n := v.(type) {
	case float64:
		if n > 1e12 {
			return time.UnixMilli(int64(n)).Format("2006-01-02 15:04:05")
		}
		return fmt.Sprint(n)
	case string:
		return n
	default:
		return fmt.Sprint(v)
	}
}

func fetchChargeLimit(ctx context.Context, s hbSession, batteryNo string) (chargeLimit, error) {
	action := "swp.li.user.battery.getMaxChgCurrent"
	p := hbBasePayload(s, action)
	p["batteryNo"], p["token"], p["ticket"], p["chaosChangeBattery"] = batteryNo, s.Token, s.Ticket, true
	data, err := hbPost(ctx, s, action, p)
	if err != nil {
		return chargeLimit{}, err
	}
	var d struct {
		Current    flexNumber `json:"current"`
		MinCurrent flexNumber `json:"minCurrent"`
		MaxCurrent flexNumber `json:"maxCurrent"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		return chargeLimit{}, err
	}
	c := chargeLimit{Loaded: true, Current: int(d.Current), MinCurrent: int(d.MinCurrent), MaxCurrent: int(d.MaxCurrent)}
	if c.MinCurrent == 0 {
		c.MinCurrent = 1
	}
	if c.MaxCurrent == 0 {
		c.MaxCurrent = 20
	}
	return c, nil
}

func setChargeLimit(ctx context.Context, s hbSession, batteryNo string, amps int) error {
	action := "swp.li.user.battery.setMaxChgCurrent"
	p := hbBasePayload(s, action)
	p["batteryNo"], p["token"], p["ticket"], p["chaosChangeBattery"] = batteryNo, s.Token, s.Ticket, true
	p["current"] = amps // 必须是整数（参考实现注：字符串会 401）
	if _, err := hbPost(ctx, s, action, p); err != nil {
		return err
	}
	return nil
}

type gpsPoint struct {
	Loaded  bool
	Address string
	Lat     float64
	Lng     float64
	Time    string
}

func fetchGpsPoint(ctx context.Context, s hbSession, batteryNo string) (gpsPoint, error) {
	action := "swp.li.user.battery.track"
	p := hbBasePayload(s, action)
	p["deviceId"] = batteryNo // 抓包实测：这里叫 deviceId，不是 batteryNo
	p["scene"] = 0
	p["correctionType"] = "0"
	p["lastMinute"] = 120
	p["supportBell"] = false
	p["token"], p["ticket"], p["chaosChangeBattery"] = s.Token, s.Ticket, true
	data, err := hbPost(ctx, s, action, p)
	if err != nil {
		return gpsPoint{}, err
	}

	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return gpsPoint{}, err
	}
	if loc, ok := m["location"].(map[string]any); ok {
		out := gpsPoint{Loaded: true}
		if v, ok := loc["address"].(string); ok {
			out.Address = v
		}
		if v, ok := loc["lng"].(float64); ok {
			out.Lng = v
		}
		if v, ok := loc["lat"].(float64); ok {
			out.Lat = v
		}
		if v, ok := loc["locateTime"]; ok && v != nil {
			out.Time = fmt.Sprint(v)
		}
		if out.Address != "" || out.Lat != 0 || out.Lng != 0 {
			return out, nil
		}
	}
	if s, ok := m["location"].(string); ok && s != "" {
		return gpsPoint{Loaded: true, Address: s}, nil
	}
	if tracks, ok := m["tracks"].([]any); ok && len(tracks) > 0 {
		if t, ok := tracks[len(tracks)-1].(map[string]any); ok {
			out := gpsPoint{Loaded: true}
			if v, ok := t["lng"].(float64); ok {
				out.Lng = v
			}
			if v, ok := t["lat"].(float64); ok {
				out.Lat = v
			}
			if v, ok := t["locateTime"]; ok && v != nil {
				out.Time = gpsTime(v)
			}
			return out, nil
		}
	}
	return gpsPoint{}, nil
}
