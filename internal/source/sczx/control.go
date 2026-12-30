package sczx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

const (
	buzzerPath        = "/api/front/battery/bms/buzzer/control"
	distributionPath  = "/api/front/battery/bms/distribution"
	lowBatteryPath    = "/api/front/battery/getUserLowBatteryConfig"
	setLowBatteryPath = "/api/front/battery/setUserLowBatteryConfig"
)

func (c *Client) postJSON(ctx context.Context, path string, payload any) error {
	b, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = c.do(ctx, http.MethodPost, path, nil, b, "application/json", true)
	return err
}

// BuzzerControl controls the battery finder buzzer. status: 0 stop / 1 ring.
func (c *Client) BuzzerControl(ctx context.Context, sn string, status int) error {
	sn = strings.TrimSpace(sn)
	if sn == "" {
		return errors.New("闪充智行: sn 不能为空")
	}
	return c.postJSON(ctx, buzzerPath, map[string]any{"sn": sn, "status": status})
}

// MOSAction is one control option exposed by the mini program's "内测功能".
type MOSAction struct {
	Detail int
	Label  string
}

// MOSActions returns the provider-specific control options copied from the
// mini program's subBattery/components/control mapping.
func MOSActions(providerID int) []MOSAction {
	switch providerID {
	case 2:
		return []MOSAction{{0, "关闭充放电功能"}, {5, "重新启动充放电功能"}}
	case 4:
		return []MOSAction{{20, "放电关闭"}, {21, "放电开启"}, {22, "充电关闭"}, {23, "充电开启"}}
	default:
		return nil
	}
}

// ProviderIDFromBMSType mirrors control component's `o` mapping.
func ProviderIDFromBMSType(bmsType int) (int, bool) {
	switch bmsType {
	case 1:
		return 2, true
	case 4:
		return 0, true
	case 3:
		return 4, true
	case 5:
		return 3, true
	case 6:
		return 1, true
	default:
		return 0, false
	}
}

// MOSControl sends POST /api/front/battery/bms/distribution (cmdType=2).
// This is the mini program's "内测功能" switch for charge/discharge MOS.
// For providerId==2 the server requires businessId = battery id.
func (c *Client) MOSControl(ctx context.Context, sn, bmsSn string, providerID, cmdDetail int, businessID int64) error {
	sn = strings.TrimSpace(sn)
	bmsSn = strings.TrimSpace(bmsSn)
	if sn == "" || bmsSn == "" {
		return errors.New("闪充智行: sn/bmsSn 不能为空")
	}
	payload := map[string]any{
		"sn": sn, "bmsSn": bmsSn, "providerId": providerID, "cmdType": 2, "cmdDetail": cmdDetail,
	}
	if providerID == 2 {
		if businessID == 0 {
			return errors.New("闪充智行: providerId=2 需要电池业务 ID（businessId）")
		}
		payload["businessId"] = businessID
	}
	return c.postJSON(ctx, distributionPath, payload)
}

// LowBatteryConfig is the WeChat low-battery reminder setting.
type LowBatteryConfig struct {
	ID               int64  `json:"id"`
	UserID           int64  `json:"userId"`
	SN               string `json:"sn"`
	Status           int    `json:"status"`
	NotDisturbStatus int    `json:"notDisturbStatus"`
	StartTime        string `json:"startTime"`
	EndTime          string `json:"endTime"`
	CreateTime       string `json:"createTime,omitempty"`
	UpdateTime       string `json:"updateTime,omitempty"`
}

// GetLowBatteryConfig reads GET /api/front/battery/getUserLowBatteryConfig?sn=.
func (c *Client) GetLowBatteryConfig(ctx context.Context, sn string) (LowBatteryConfig, error) {
	q := url.Values{}
	q.Set("sn", strings.TrimSpace(sn))
	data, err := c.get(ctx, lowBatteryPath, q)
	if err != nil {
		return LowBatteryConfig{}, err
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		return LowBatteryConfig{SN: strings.TrimSpace(sn)}, nil
	}
	var cfg LowBatteryConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return LowBatteryConfig{}, fmt.Errorf("闪充智行: 解析低电量提醒配置: %w", err)
	}
	return cfg, nil
}

// SetLowBatteryConfig sends POST /api/front/battery/setUserLowBatteryConfig.
// The server expects id/status/notDisturbStatus/startTime/endTime/sn.
func (c *Client) SetLowBatteryConfig(ctx context.Context, cfg LowBatteryConfig) error {
	if strings.TrimSpace(cfg.SN) == "" {
		return errors.New("闪充智行: sn 不能为空")
	}
	payload := map[string]any{
		"status": cfg.Status, "notDisturbStatus": cfg.NotDisturbStatus,
		"startTime": cfg.StartTime, "endTime": cfg.EndTime, "sn": cfg.SN,
	}
	if cfg.ID != 0 {
		payload["id"] = cfg.ID
	}
	return c.postJSON(ctx, setLowBatteryPath, payload)
}
