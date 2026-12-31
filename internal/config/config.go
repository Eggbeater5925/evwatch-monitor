// Package config is the single source of truth for both evwatch CLI and GUI.
//
// One JSON file under os.UserConfigDir()/evwatch/config.json replaces the old
// Python-era scatter of config/session.json, tailg.json, tower_session.json,
// pile.json, huiming.json. ImportLegacy reads those files once.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Vehicle struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Plate     string `json:"plate,omitempty"`
	BatteryID string `json:"battery_id,omitempty"`
	ChargerID string `json:"charger_id,omitempty"`
}

type Battery struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Source          string `json:"source"`                      // BMS 来源：xiaoha / tailg / sczx
	SourceAccountID string `json:"source_account_id,omitempty"` // 指向 Config.Accounts 中对应电池来源账号 ID（留空用该平台主用账号）
	BatteryNo       string `json:"battery_no,omitempty"`
	// AccountIDs 是这块电池常用的充电平台账号 ID（指向 Config.Accounts，可多选）。
	// 例如同一块电池既可能在铁塔主号下充，也可能在铁塔小号或麦希充账号下充。
	AccountIDs []string `json:"account_ids,omitempty"`
	// Platforms 是由 AccountIDs 派生出的平台渠道列表（tower/pile/huiming），保留作概览与兼容。
	Platforms []string `json:"platforms,omitempty"`
	VehicleID string   `json:"vehicle_id,omitempty"`
}

type Charger struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Source    string `json:"source"`
	PlugNum   string `json:"plug_num,omitempty"`
	VehicleID string `json:"vehicle_id,omitempty"`
}

type WatchConfig struct {
	AutoPoll          *bool `json:"auto_poll,omitempty"`           // 自动轮询总开关，nil 默认开启；false 时 GUI 不定时请求接口
	IntervalSec       int   `json:"interval_sec"`                  // 静默轮询间隔（秒）
	IntervalActiveSec int   `json:"interval_active_sec,omitempty"` // 活跃轮询间隔（秒），0=自动 max(30, interval/3)
	LowPercent        int   `json:"low_percent"`
	Milestones        []int `json:"milestones"`
	// 充电状态防抖（a735db6）：连续 N 次同结果且持续 Hold 秒才认翻转。缺省 2 / 180；FlipConfirm=1 关闭。
	FlipConfirm int `json:"flip_confirm,omitempty"`
	FlipHold    int `json:"flip_hold,omitempty"`
	// 骑行记录（贡献提交 497a539）：默认开启；RideEnabled=false 可关掉。
	RideEnabled *bool   `json:"ride_enabled,omitempty"`
	RideCurrent float64 `json:"ride_current,omitempty"` // 放电电流阈值 A，默认 2.0
	RideSilence int     `json:"ride_silence,omitempty"` // 静默秒数，默认 600
	// iOS 后台保活（自签模式使用低功耗定位或混音静音音频维持后台轮询）
	IOSKeepAlive     bool   `json:"ios_keepalive,omitempty"`
	IOSKeepAliveMode string `json:"ios_keepalive_mode,omitempty"` // "location" | "audio"
	// 整点计费守卫（默认关闭）：针对按小时整档跳价的充电桩，在当前计费小时末尾及时断电，避免为最后少量电量多花一整个小时服务费。
	HourGuardEnabled  bool `json:"hour_guard_enabled,omitempty"`
	HourGuardMinSOC   int  `json:"hour_guard_min_soc,omitempty"`   // 默认 90（BMS 数据源 SOC ≥ 此值才触发）
	HourGuardPreMin   int  `json:"hour_guard_pre_min,omitempty"`   // 默认 3（距整点剩 N 分钟内断开）
	HourGuardGraceMin int  `json:"hour_guard_grace_min,omitempty"` // 默认 2（过整点宽限分钟数，按轮询节奏用满后再断）
	// 边际性价比停充（默认关闭）：高电量阶段每 1% 耗时超过阈值时提前断开。
	MarginalStopEnabled  bool    `json:"marginal_stop_enabled,omitempty"`
	MarginalStopMinSOC   int     `json:"marginal_stop_min_soc,omitempty"`    // 默认 90（SOC ≥ 此值才开始计算）
	MarginalMaxMinPerPct float64 `json:"marginal_max_min_per_pct,omitempty"` // 默认 3.0（每 1% 超过 N 分钟即停）
}

// AutoPollEnabled reports whether GUI automatic background polling is enabled (default true).
func (w WatchConfig) AutoPollEnabled() bool {
	return w.AutoPoll == nil || *w.AutoPoll
}

// NotifyRules 控制各类告警是否推送与阈值参数；开关用 *bool 以区分「未设置（默认开）」与「用户关闭」。
type NotifyRules struct {
	Start        *bool  `json:"start,omitempty"`         // 开始充电提醒，默认开
	End          *bool  `json:"end,omitempty"`           // 充电结束/断电提醒，默认开
	Milestones   *bool  `json:"milestones,omitempty"`    // 充电里程碑/满充提醒，默认开
	Low          *bool  `json:"low,omitempty"`           // 低电量提醒，默认开
	LowPercent   int    `json:"low_percent,omitempty"`   // 低电量阈值 %（0 表示用 watch.low_percent 或默认 20）
	MilestoneCSV string `json:"milestone_csv,omitempty"` // 自定义里程碑，如 "80,90,100"
}

type NotifyConfig struct {
	DingTalkWebhook string      `json:"dingtalk_webhook,omitempty"`
	DingTalkSecret  string      `json:"dingtalk_secret,omitempty"`
	WeComWebhook    string      `json:"wecom_webhook,omitempty"`
	BarkURL         string      `json:"bark_url,omitempty"` // 如 https://api.day.app/<设备Key>
	LocalEnabled    bool        `json:"local_enabled"`      // 本机推送（系统通知）作为推送渠道之一
	Rules           NotifyRules `json:"rules,omitempty"`
}

func BoolPtr(b bool) *bool { return &b }

// CodeRelayConfig 跨端验证码中继：手机快捷指令/转发 App 收到短信后直接 HTTP POST
// 到 evwatch 所在设备，不再依赖 iCloud 云盘目录同步。
type CodeRelayConfig struct {
	Enabled     bool   `json:"enabled"`      // 收码 HTTP 服务开关（默认开）
	Addr        string `json:"addr"`         // 监听地址，默认 0.0.0.0:18765
	Token       string `json:"token"`        // 局域网/隧道直连 HTTP 的 Bearer 鉴权密钥
	AutoRelogin bool   `json:"auto_relogin"` // 铁塔 303 掉线时自动发码重登（默认开，受 smsgate 限流保护）
	// Ntfy 公网信箱：手机在外网（4G/5G）POST 到公网 ntfy 主题，电脑主动出站 HTTPS 拉取，跨网跨 NAT。
	NtfyEnabled bool   `json:"ntfy_enabled"`         // 默认 true
	NtfyServer  string `json:"ntfy_server"`          // 默认 https://ntfy.sh（可填自建 ntfy 地址）
	NtfyTopic   string `json:"ntfy_topic"`           // 随机生成的私密主题名
	NtfyToken   string `json:"ntfy_token,omitempty"` // 可选：自建 ntfy 开了鉴权时填
}

// FeeTier 描述某个充电桩的一个功率服务费档位（元/小时）。
type FeeTier struct {
	MinW       float64 `json:"min_w"`
	MaxW       float64 `json:"max_w"`
	FeePerHour float64 `json:"fee_per_hour"`
}

// FeeProfile 描述某个充电桩/站点的电价与功率阶梯表，支持配置多个站点。
type FeeProfile struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	ElecPerKWh  float64   `json:"elec_per_kwh"`           // 电费单价（元/度）
	BillingUnit string    `json:"billing_unit,omitempty"` // "minute"=按分钟（默认） / "half_hour"=按半小时向上取整 / "hour"=按小时向上取整
	Tiers       []FeeTier `json:"tiers"`
}

type Config struct {
	Version     int                       `json:"version"`
	Sources     map[string]map[string]any `json:"sources"`                // xiaoha / tailg / sczx / tower / pile / huiming（充电平台存主用账号凭证）
	Accounts    []Account                 `json:"accounts,omitempty"`     // 多账号（电池来源与充电平台均可有多个账号）
	Vehicles    []Vehicle                 `json:"vehicles,omitempty"`
	Batteries   []Battery                 `json:"batteries,omitempty"`
	Chargers    []Charger                 `json:"chargers,omitempty"`
	FeeProfiles []FeeProfile              `json:"fee_profiles,omitempty"` // 多站点充电桩功率阶梯价格表
	Watch       WatchConfig               `json:"watch"`
	Notify      NotifyConfig              `json:"notify"`
	CodeRelay   CodeRelayConfig           `json:"code_relay"`
	Autostart   bool                      `json:"autostart"`
	UpdatedAt   string                    `json:"updated_at,omitempty"`
}

func DefaultPath() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		d = os.TempDir()
	}
	return filepath.Join(d, "evwatch", "config.json")
}

func Default() *Config {
	return &Config{
		Version: 1,
		Sources: map[string]map[string]any{},
		Watch:   WatchConfig{IntervalSec: 60, LowPercent: 20, Milestones: []int{80, 90, 100}},
		Notify:  NotifyConfig{LocalEnabled: true},
		CodeRelay: CodeRelayConfig{
			Enabled: true, AutoRelogin: true, Addr: "0.0.0.0:18765",
			NtfyEnabled: true, NtfyServer: "https://ntfy.sh",
		},
	}
}

func Load(path string) (*Config, error) {
	if path == "" {
		path = DefaultPath()
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return nil, err
	}
	c := Default()
	if err := json.Unmarshal(b, c); err != nil {
		return nil, fmt.Errorf("config %s: %w", path, err)
	}
	if c.Sources == nil {
		c.Sources = map[string]map[string]any{}
	}
	if c.Watch.IntervalSec == 0 {
		c.Watch.IntervalSec = 60
	}
	if c.Watch.LowPercent == 0 {
		c.Watch.LowPercent = 20
	}
	if len(c.Watch.Milestones) == 0 {
		c.Watch.Milestones = []int{80, 90, 100}
	}
	if c.CodeRelay.Addr == "" {
		c.CodeRelay.Addr = "0.0.0.0:18765"
	}
	if c.CodeRelay.NtfyServer == "" {
		c.CodeRelay.NtfyServer = "https://ntfy.sh"
	}
	return c, nil
}

func (c *Config) Save(path string) error {
	if path == "" {
		path = DefaultPath()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	c.UpdatedAt = time.Now().Format("2006-01-02 15:04:05")
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

func (c *Config) Src(name string) map[string]any {
	if c.Sources == nil {
		return nil
	}
	if c.Sources[name] == nil {
		c.Sources[name] = map[string]any{}
	}
	return c.Sources[name]
}

func (c *Config) Str(name, key string) string {
	v, _ := c.Src(name)[key].(string)
	return strings.TrimSpace(v)
}

func readJSONMap(path string) map[string]any {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

func cleanTail(m map[string]any) map[string]any {
	for k := range m {
		if strings.HasPrefix(k, "_") || strings.Contains(k, "说明") {
			delete(m, k)
		}
	}
	return m
}

// ImportLegacy 从旧版配置文件（root/config 下的 JSON）一次性导入构建统一 Config。
func ImportLegacy(root string) (*Config, error) {
	dir := filepath.Join(root, "config")
	c := Default()
	if m := readJSONMap(filepath.Join(dir, "session.json")); m != nil {
		c.Sources["xiaoha"] = cleanTail(m)
		if w, _ := m["dingtalk_webhook"].(string); w != "" {
			c.Notify.DingTalkWebhook = w
		}
		if s, _ := m["dingtalk_secret"].(string); s != "" {
			c.Notify.DingTalkSecret = s
		}
		if w, _ := m["wecom_webhook"].(string); w != "" {
			c.Notify.WeComWebhook = w
		}
	}
	if m := readJSONMap(filepath.Join(dir, "tailg.json")); m != nil {
		c.Sources["tailg"] = cleanTail(m)
	}
	if m := readJSONMap(filepath.Join(dir, "tower_session.json")); m != nil {
		c.Sources["tower"] = cleanTail(m)
	}
	if m := readJSONMap(filepath.Join(dir, "pile.json")); m != nil {
		c.Sources["pile"] = cleanTail(m)
	}
	if m := readJSONMap(filepath.Join(dir, "huiming.json")); m != nil {
		c.Sources["huiming"] = cleanTail(m)
	}

	// one inferred fleet, same as the GUI's previous default
	xb, _ := c.Src("xiaoha")["mobile"].(string)
	_ = xb
	c.Vehicles = []Vehicle{{ID: "v-1", Name: "台铃 苍穹", BatteryID: "b-1", ChargerID: "c-1"}}
	c.Batteries = []Battery{{ID: "b-1", Name: "小哈锂电 6445", Source: "xiaoha", BatteryNo: strOf(c.Src("xiaoha"), "battery_no")}}
	c.Chargers = []Charger{{ID: "c-1", Name: "铁塔充电桩", Source: "tower"}}
	if len(c.Sources) == 0 {
		return c, fmt.Errorf("没找到 %s 下旧配置文件", dir)
	}
	return c, nil
}

func strOf(m map[string]any, k string) string { s, _ := m[k].(string); return s }
