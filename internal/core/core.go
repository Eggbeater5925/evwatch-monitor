// Package core is the shared application layer for both the CLI and the GUI.
// It owns unified config access and source clients; no ui imports allowed.
package core

import (
	"context"
	"fmt"
	"strings"

	"evwatch/internal/config"
	"evwatch/internal/source/chargeland"
	"evwatch/internal/source/huiming"
	"evwatch/internal/source/lfcharge"
	"evwatch/internal/source/pile"
	"evwatch/internal/source/sczx"
	"evwatch/internal/source/tailg"
	"evwatch/internal/source/tower"
	"evwatch/internal/source/xiaoha"
)

type App struct {
	Cfg *config.Config
}

func New(cfg *config.Config) *App { return &App{Cfg: cfg} }

// XiaohaCredentials returns the credentials from the unified config.
func (a *App) XiaohaCredentials() xiaoha.Credentials {
	return xiaoha.CredentialsFromConfig(a.Cfg)
}

func (a *App) XiaohaConfigured() bool {
	c := a.XiaohaCredentials()
	return c.Token != "" && c.Ticket != ""
}

// XiaohaBatteryNo returns config source battery_no when set, else the first
// battery of the account's battery list (auto-discover, as in Android).
func (a *App) XiaohaBatteryNo(ctx context.Context) (string, error) {
	if no := a.Cfg.Str("xiaoha", "battery_no"); no != "" {
		return no, nil
	}
	c := a.XiaohaCredentials()
	if c.Token == "" || c.Ticket == "" {
		return "", fmt.Errorf("xiaoha: token/ticket 未配置")
	}
	bs, err := c.List(ctx)
	if err != nil {
		return "", err
	}
	if len(bs) == 0 {
		return "", fmt.Errorf("xiaoha: 没有绑定电池")
	}
	// remember in memory for this config instance
	a.Cfg.Src("xiaoha")["battery_no"] = bs[0]
	return bs[0], nil
}

func (a *App) XiaohaSnapshot(ctx context.Context) (xiaoha.Snapshot, string, error) {
	no, err := a.XiaohaBatteryNo(ctx)
	if err != nil {
		return xiaoha.Snapshot{}, "", err
	}
	sn, err := a.XiaohaCredentials().Snapshot(ctx, no)
	if err != nil {
		return xiaoha.Snapshot{}, no, err
	}
	return sn, no, nil
}

// SczxCredentials returns the 闪充智行 token config.
func (a *App) SczxCredentials() sczx.Credentials { return sczx.CredentialsFromConfig(a.Cfg) }

// SczxConfigured reports whether a 闪充智行 token is configured.
func (a *App) SczxConfigured() bool { return a.SczxCredentials().Token != "" }

func (a *App) SczxClient() *sczx.Client { return sczx.New(a.Cfg) }

// SczxBatteryNo resolves the battery SN for the 闪充智行 source:
//  1. Sources["sczx"].battery_sn (CLI fallback);
//  2. the first Battery with Source=="sczx" and a non-empty BatteryNo;
//  3. otherwise GET bind/list and accept it only if exactly one bound battery
//     (outer status==1). Multiple candidates are an error, never guess.
func (a *App) SczxBatteryNo(ctx context.Context) (string, error) {
	cred := a.SczxCredentials()
	if cred.BatterySN != "" {
		return cred.BatterySN, nil
	}
	if a.Cfg != nil {
		for _, b := range a.Cfg.Batteries {
			if b.Source == "sczx" && strings.TrimSpace(b.BatteryNo) != "" {
				return strings.TrimSpace(b.BatteryNo), nil
			}
		}
	}
	if cred.Token == "" {
		return "", fmt.Errorf("sczx: token 未配置")
	}
	list, err := a.SczxClient().BindList(ctx)
	if err != nil {
		return "", err
	}
	var bound []sczx.Battery
	for _, b := range list {
		if b.Status == 1 && strings.TrimSpace(b.SN) != "" {
			bound = append(bound, b)
		}
	}
	if len(bound) == 1 {
		return bound[0].SN, nil
	}
	if len(bound) == 0 {
		return "", fmt.Errorf("sczx: 没有已绑定电池")
	}
	var names []string
	for _, b := range bound {
		names = append(names, maskSN(b.SN))
	}
	return "", fmt.Errorf("sczx: 有多块已绑定电池（%s），请在电池配置中填写 BatteryNo/SN", strings.Join(names, "、"))
}

func maskSN(s string) string {
	if len(s) <= 8 {
		return s
	}
	return s[:4] + "…" + s[len(s)-4:]
}

// SczxSnapshot fetches the 闪充智行 snapshot using the resolved battery SN.
func (a *App) SczxSnapshot(ctx context.Context) (sczx.Snapshot, string, error) {
	sn, err := a.SczxBatteryNo(ctx)
	if err != nil {
		return sczx.Snapshot{}, "", err
	}
	snapshot, err := a.SczxClient().Snapshot(ctx, sn)
	if err != nil {
		return sczx.Snapshot{}, sn, err
	}
	return snapshot, sn, nil
}

// SczxSnapshotFor fetches one explicitly named battery (GUI has one Battery
// per row; a blank sn falls back to SczxSnapshot's resolution).
func (a *App) SczxSnapshotFor(ctx context.Context, sn string) (sczx.Snapshot, error) {
	sn = strings.TrimSpace(sn)
	if sn == "" {
		s, _, err := a.SczxSnapshot(ctx)
		return s, err
	}
	return a.SczxClient().Snapshot(ctx, sn)
}

func (a *App) TailgCredentials() tailg.Credentials { return tailg.CredentialsFromConfig(a.Cfg) }
func (a *App) TailgConfigured() bool               { return a.TailgCredentials().Authorization != "" }
func (a *App) TailgVoltage(ctx context.Context) (float64, error) {
	return tailg.FetchVoltage(ctx, a.TailgCredentials())
}

func (a *App) TowerConfigured() bool      { return tower.CredentialsFromConfig(a.Cfg).Authorization != "" }
func (a *App) TowerClient() *tower.Client { return tower.New(a.Cfg) }

func (a *App) PileConfigured() bool           { return pile.CredentialsFromConfig(a.Cfg).Token != "" }
func (a *App) PileClient() *pile.Client       { return pile.New(a.Cfg) }
func (a *App) HuimingConfigured() bool        { return huiming.CredentialsFromConfig(a.Cfg).Token != "" }
func (a *App) HuimingClient() *huiming.Client { return huiming.New(a.Cfg) }

func (a *App) ChargelandConfigured() bool {
	return chargeland.CredentialsFromConfig(a.Cfg).Token != ""
}
func (a *App) ChargelandClient() *chargeland.Client { return chargeland.New(a.Cfg) }
func (a *App) LfchargeConfigured() bool {
	return lfcharge.CredentialsFromConfig(a.Cfg).UserID != ""
}
func (a *App) LfchargeClient() *lfcharge.Client { return lfcharge.New(a.Cfg) }

// AccountConfig returns a shallow-derived *config.Config whose Sources[platform]
// points at the given account's credentials, leaving all other config intact.
// Never mutates c.
func AccountConfig(c *config.Config, acc *config.Account) *config.Config {
	if c == nil || acc == nil {
		return c
	}
	cp := *c
	cp.Sources = map[string]map[string]any{}
	for k, v := range c.Sources {
		cp.Sources[k] = config.CopyMap(v)
	}
	m := config.CopyMap(acc.Data)
	if acc.Mobile != "" {
		m["mobile"] = acc.Mobile
	}
	cp.Sources[acc.Platform] = m
	return &cp
}

// WithAccount returns a derived config using a specific platform account matched
// by Account.ID, Account.Mobile or Account.Name (platform 可选，限定匹配平台)。
func WithAccount(c *config.Config, platform, key string) (*config.Config, error) {
	cp := *c
	cp.Accounts = append([]config.Account(nil), c.Accounts...)
	cp.EnsureAccounts()
	for i := range cp.Accounts {
		acc := &cp.Accounts[i]
		if platform != "" && acc.Platform != platform {
			continue
		}
		if acc.ID == key || (acc.Mobile != "" && acc.Mobile == key) || (acc.Name != "" && acc.Name == key) {
			return AccountConfig(&cp, acc), nil
		}
	}
	return nil, fmt.Errorf("找不到平台账号 %q（可用备注名 / 手机号 / ID）", key)
}

func (a *App) TowerClientForAccount(acc *config.Account) *tower.Client {
	return tower.New(AccountConfig(a.Cfg, acc))
}
func (a *App) PileClientForAccount(acc *config.Account) *pile.Client {
	return pile.New(AccountConfig(a.Cfg, acc))
}
func (a *App) ChargelandClientForAccount(acc *config.Account) *chargeland.Client {
	return chargeland.New(AccountConfig(a.Cfg, acc))
}
func (a *App) LfchargeClientForAccount(acc *config.Account) *lfcharge.Client {
	return lfcharge.New(AccountConfig(a.Cfg, acc))
}
func (a *App) HuimingClientForAccount(acc *config.Account) *huiming.Client {
	return huiming.New(AccountConfig(a.Cfg, acc))
}
