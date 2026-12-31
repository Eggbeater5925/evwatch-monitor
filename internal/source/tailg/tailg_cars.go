package tailg

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const tailgUserCarPageURL = "https://www.tailgdd.com/v1/api/app/userCarPage"
const tailgChangeUsingCarURL = "https://www.tailgdd.com/v1/api/app/centralControl/changeUsingCar"

var tailgCarMu sync.Mutex

// Car 表示台铃账号下绑定的一辆车（来自 POST /v1/api/app/userCarPage）。
type Car struct {
	CarID    int64  `json:"carId"`
	CarName  string `json:"carName"`
	NickName string `json:"carNickName"`
	IsUsing  bool   `json:"isUsing"`
	Online   bool   `json:"online"`
}

// DisplayName 返回友好的车辆显示名。
func (c Car) DisplayName() string {
	n := strings.TrimSpace(c.NickName)
	if n == "" {
		n = strings.TrimSpace(c.CarName)
	}
	if n == "" {
		return fmt.Sprintf("台铃车辆 %d", c.CarID)
	}
	return n
}

// ListCars 拉取当前台铃账号下的车辆列表（不修改服务器上的「使用中」状态）。
func ListCars(ctx context.Context, c Credentials) ([]Car, error) {
	if strings.TrimSpace(c.Authorization) == "" {
		return nil, fmt.Errorf("tailg: authorization 未配置")
	}
	return listCarsAt(ctx, tailgUserCarPageURL, c.Authorization)
}

func listCarsAt(ctx context.Context, endpoint, auth string) ([]Car, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(`{"pageNum":1,"pageSize":50}`))
	if err != nil {
		return nil, err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "*/*")
	req.Header.Set("language", "zh_CN")
	req.Header.Set("user-agent", tailgUA)
	req.Header.Set("authorization", tokenHeader(auth))

	cl := &http.Client{Timeout: 15 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		io.Copy(io.Discard, resp.Body)
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var obj struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
		Data struct {
			PageData []Car `json:"pageData"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &obj); err != nil {
		return nil, err
	}
	if obj.Code != 0 {
		return nil, fmt.Errorf("code=%d msg=%s", obj.Code, obj.Msg)
	}
	return obj.Data.PageData, nil
}

// SwitchUsingCar 切换服务端当前「使用中」车辆（POST /v1/api/app/centralControl/changeUsingCar）。
func SwitchUsingCar(ctx context.Context, auth string, carID int64) error {
	if strings.TrimSpace(auth) == "" {
		return fmt.Errorf("tailg: authorization 未配置")
	}
	if carID <= 0 {
		return fmt.Errorf("tailg: 无效的 carId: %d", carID)
	}
	payload := fmt.Sprintf(`{"carId":%d}`, carID)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tailgChangeUsingCarURL, strings.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("content-type", "application/json")
	req.Header.Set("accept", "*/*")
	req.Header.Set("language", "zh_CN")
	req.Header.Set("user-agent", tailgUA)
	req.Header.Set("authorization", tokenHeader(auth))

	cl := &http.Client{Timeout: 15 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		io.Copy(io.Discard, resp.Body)
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	var obj struct {
		Code int    `json:"code"`
		Msg  string `json:"msg"`
	}
	if err := json.Unmarshal(body, &obj); err != nil {
		return err
	}
	if obj.Code != 0 {
		return fmt.Errorf("code=%d msg=%s", obj.Code, obj.Msg)
	}
	return nil
}

// FetchVoltageForCar 按指定 carID 读取台铃电压。
// 由于台铃 carStatus / batteryInfo 会忽略 carId、固定返回服务端「使用中」车辆，
// 当目标车不是当前「使用中」车辆时，会在互斥锁内临时切车读取，结束后自动切回原车辆。
func FetchVoltageForCar(ctx context.Context, c Credentials, carID int64) (float64, error) {
	if carID <= 0 {
		return FetchVoltage(ctx, c)
	}
	tailgCarMu.Lock()
	defer tailgCarMu.Unlock()

	cars, err := ListCars(ctx, c)
	if err != nil {
		return 0, err
	}
	var origCarID int64
	for _, car := range cars {
		if car.IsUsing {
			origCarID = car.CarID
			break
		}
	}
	if origCarID != carID {
		if err := SwitchUsingCar(ctx, c.Authorization, carID); err != nil {
			return 0, fmt.Errorf("切换台铃车辆 %d 失败: %w", carID, err)
		}
		if origCarID > 0 {
			defer func() {
				rCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
				defer cancel()
				_ = SwitchUsingCar(rCtx, c.Authorization, origCarID)
			}()
		}
	}
	return FetchVoltage(ctx, c)
}
