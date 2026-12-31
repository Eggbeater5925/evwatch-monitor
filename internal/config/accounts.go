package config

import (
	"fmt"
	"strings"
)

// ChargePlatforms 支持多账号的充电平台渠道（对应 CLI/GUI 的充电桩平台）。
var ChargePlatforms = []string{"tower", "pile", "huiming", "chargeland", "lfcharge"}

// BatteryPlatforms 支持多账号的电池数据来源渠道。
var BatteryPlatforms = []string{"xiaoha", "sczx", "tailg"}

// Account 是一个充电平台下的一个登录账号（手机号 + 该平台完整凭证）。
// 同一平台可以有多个 Account；Primary=true 的那个账号会同步到 Sources[platform]，
// 因此不带账号参数的 CLI 与旧逻辑默认使用主用账号，行为保持兼容。
type Account struct {
	ID       string         `json:"id"`
	Platform string         `json:"platform"` // tower / pile / huiming
	Name     string         `json:"name"`     // 用户备注名，如「主号」「跑外卖小号」
	Mobile   string         `json:"mobile,omitempty"`
	Primary  bool           `json:"primary,omitempty"`
	Data     map[string]any `json:"data"`
}

func CopyMap(m map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	return out
}

func AccountCredentialKey(platform string) string {
	switch platform {
	case "tower", "tailg":
		return "authorization"
	case "lfcharge":
		// 雷风不需要 token：接口只认 data 里的 userId（抓包 137 个请求 token 字段全是空字符串）。
		// 之前统一按 token 判断会让 GUI 把雷风账号误报「凭证缺失」并跳过查询。
		return "user_id"
	}
	return "token"
}

func HasAccountCredential(platform string, data map[string]any) bool {
	if data == nil {
		return false
	}
	s, _ := data[AccountCredentialKey(platform)].(string)
	return strings.TrimSpace(s) != ""
}

func (c *Config) platformAccountIdx(platform string) []int {
	var idx []int
	for i := range c.Accounts {
		if c.Accounts[i].Platform == platform {
			idx = append(idx, i)
		}
	}
	return idx
}

func (c *Config) PrimaryAccount(platform string) *Account {
	for i := range c.Accounts {
		if c.Accounts[i].Platform == platform && c.Accounts[i].Primary {
			return &c.Accounts[i]
		}
	}
	idx := c.platformAccountIdx(platform)
	if len(idx) > 0 {
		return &c.Accounts[idx[0]]
	}
	return nil
}

func (c *Config) FindAccount(id string) *Account {
	for i := range c.Accounts {
		if c.Accounts[i].ID == id {
			return &c.Accounts[i]
		}
	}
	return nil
}

func (c *Config) newAccountID(platform string) string {
	for n := 1; ; n++ {
		id := fmt.Sprintf("acc-%s-%d", platform, n)
		if c.FindAccount(id) == nil {
			return id
		}
	}
}

func defaultAccountName(platform string) string {
	m := map[string]string{
		"xiaoha": "小哈账号", "sczx": "闪充智行账号", "tailg": "台铃账号",
		"tower": "铁塔账号", "pile": "麦希充账号", "huiming": "荟铭账号", "chargeland": "充电啦账号", "lfcharge": "雷风账号",
	}
	if s := m[platform]; s != "" {
		return s
	}
	return platform + "账号"
}

// EnsureAccounts normalizes c.Accounts:
//  1. 把旧版只存在 Sources[platform] 里的凭证迁移为该平台第一个主用账号（确定性 ID 便于引用）
//  2. 保证每个平台至多一个 Primary
//  3. 若 CLI 在外部刷新了 Sources[platform] 的 token（与主用账号不同），吸收进主用账号，避免丢 token
func (c *Config) EnsureAccounts() {
	if c.Sources == nil {
		c.Sources = map[string]map[string]any{}
	}
	allPlatforms := make([]string, 0, len(ChargePlatforms)+len(BatteryPlatforms))
	allPlatforms = append(allPlatforms, ChargePlatforms...)
	allPlatforms = append(allPlatforms, BatteryPlatforms...)
	for _, p := range allPlatforms {
		idx := c.platformAccountIdx(p)
		if len(idx) == 0 {
			if !HasAccountCredential(p, c.Src(p)) {
				continue
			}
			id := "acc-" + p + "-1"
			if c.FindAccount(id) != nil {
				id = c.newAccountID(p)
			}
			c.Accounts = append(c.Accounts, Account{
				ID:       id,
				Platform: p,
				Name:     defaultAccountName(p),
				Mobile:   c.Str(p, "mobile"),
				Primary:  true,
				Data:     CopyMap(c.Src(p)),
			})
			idx = c.platformAccountIdx(p)
		}
		// 只保留第一个 Primary
		primSeen := false
		for _, i := range idx {
			if c.Accounts[i].Primary {
				if primSeen {
					c.Accounts[i].Primary = false
				} else {
					primSeen = true
				}
			}
		}
		if !primSeen {
			c.Accounts[idx[0]].Primary = true
		}
		prim := c.PrimaryAccount(p)
		ck := AccountCredentialKey(p)
		srcTok, _ := c.Src(p)[ck].(string)
		accTok, _ := prim.Data[ck].(string)
		if strings.TrimSpace(srcTok) != "" && srcTok != accTok {
			merged := CopyMap(prim.Data)
			for k, v := range c.Src(p) {
				merged[k] = v
			}
			prim.Data = merged
			if prim.Mobile == "" {
				if m, ok := merged["mobile"].(string); ok {
					prim.Mobile = m
				}
			}
		} else if strings.TrimSpace(srcTok) == "" && strings.TrimSpace(accTok) != "" {
			c.Sources[p] = CopyMap(prim.Data)
		}
	}
}

// UpsertAccount 在登录成功或粘贴 token 后调用。
// asNew=false：更新该平台主用账号（没有则新建），不制造重复账号；
// asNew=true：新增一个独立账号（若同平台同手机号已存在则更新该账号而非重复建），并设为该平台主用账号。
// 被更新/新建的账号会同步写入 Sources[platform] 以便旧 CLI 立即生效（asNew=false 且未动 Primary 时也写，因为登录的就是当前在用的号）。
func (c *Config) UpsertAccount(platform, name, mobile string, data map[string]any, asNew bool) *Account {
	c.EnsureAccounts()
	mobile = strings.TrimSpace(mobile)
	ck := AccountCredentialKey(platform)

	var target *Account
	if asNew {
		for i := range c.Accounts {
			acc := &c.Accounts[i]
			if acc.Platform != platform {
				continue
			}
			if mobile != "" && acc.Mobile == mobile {
				target = acc
				break
			}
			// token/authorization 完全相同视为同一账号
			if tok, _ := data[ck].(string); tok != "" {
				if old, _ := acc.Data[ck].(string); old == tok {
					target = acc
					break
				}
			}
		}
	} else {
		target = c.PrimaryAccount(platform)
		// 同手机号已存在的非主用账号，登录它时直接更新那一行，不重复建
		if mobile != "" {
			for i := range c.Accounts {
				acc := &c.Accounts[i]
				if acc.Platform == platform && acc.Mobile == mobile {
					target = acc
					break
				}
			}
		}
	}

	if target == nil {
		defName := strings.TrimSpace(name)
		if defName == "" {
			// 默认别名带序号：第 1 个「铁塔账号」，第 2 个「铁塔账号2」……避免别名重复分不清
			base := defaultAccountName(platform)
			n := len(c.platformAccountIdx(platform)) + 1
			defName = base
			if n > 1 {
				defName = fmt.Sprintf("%s%d", base, n)
			}
		}
		c.Accounts = append(c.Accounts, Account{
			ID:       c.newAccountID(platform),
			Platform: platform,
			Name:     defName,
			Mobile:   mobile,
			Primary:  true,
			Data:     CopyMap(data),
		})
		target = &c.Accounts[len(c.Accounts)-1]
	} else {
		merged := CopyMap(target.Data)
		for k, v := range data {
			merged[k] = v
		}
		target.Data = merged
		if mobile != "" {
			target.Mobile = mobile
		}
		if strings.TrimSpace(name) != "" {
			target.Name = strings.TrimSpace(name)
		}
	}
	if target.Name == "" {
		target.Name = defaultAccountName(platform)
	}
	if mobile != "" {
		target.Data["mobile"] = mobile
	}
	// 新登录的号设为该平台主用账号，CLI 默认直接可用
	id := target.ID
	c.SetPrimaryAccount(id)
	return c.FindAccount(id)
}

// SetPrimaryAccount 把指定账号设为该平台主用账号，并把它的凭证同步到 Sources[platform]。
func (c *Config) SetPrimaryAccount(accID string) bool {
	acc := c.FindAccount(accID)
	if acc == nil || acc.Platform == "" {
		return false
	}
	p := acc.Platform
	for i := range c.Accounts {
		if c.Accounts[i].Platform == p {
			c.Accounts[i].Primary = c.Accounts[i].ID == accID
		}
	}
	if c.Sources == nil {
		c.Sources = map[string]map[string]any{}
	}
	m := CopyMap(acc.Data)
	if acc.Mobile != "" {
		m["mobile"] = acc.Mobile
	}
	c.Sources[p] = m
	return true
}

// RenameAccount 修改账号备注名。
func (c *Config) RenameAccount(accID, name string) bool {
	acc := c.FindAccount(accID)
	if acc == nil || strings.TrimSpace(name) == "" {
		return false
	}
	acc.Name = strings.TrimSpace(name)
	return true
}

// RemoveAccount 删除一个平台账号：从所有电池 AccountIDs 中解绑，清理 Primary 与 Sources。
func (c *Config) RemoveAccount(accID string) bool {
	acc := c.FindAccount(accID)
	if acc == nil {
		return false
	}
	p := acc.Platform
	wasPrimary := acc.Primary || c.PrimaryAccount(p) == acc
	out := c.Accounts[:0]
	for _, a := range c.Accounts {
		if a.ID != accID {
			out = append(out, a)
		}
	}
	c.Accounts = out
	if wasPrimary {
		if next := c.PrimaryAccount(p); next != nil {
			c.SetPrimaryAccount(next.ID)
		} else if c.Sources[p] != nil {
			delete(c.Sources[p], AccountCredentialKey(p))
		}
	}
	c.NormalizeBatteryAccounts()
	return true
}

// NormalizeBatteryAccounts 统一 Battery.AccountIDs 与 Battery.Platforms：
//   - AccountIDs 为空但 Platforms 有值（上一版配置）→ 映射到对应平台的主用账号 ID
//   - 有 AccountIDs → 过滤掉已不存在的账号，并由其平台重算 Platforms
func (c *Config) NormalizeBatteryAccounts() {
	c.EnsureAccounts()
	for i := range c.Batteries {
		b := &c.Batteries[i]
		if len(b.AccountIDs) == 0 && len(b.Platforms) > 0 {
			for _, p := range ChargePlatforms {
				for _, old := range b.Platforms {
					if old == p {
						if acc := c.PrimaryAccount(p); acc != nil {
							if !containsString(b.AccountIDs, acc.ID) {
								b.AccountIDs = append(b.AccountIDs, acc.ID)
							}
						}
					}
				}
			}
		}
		var cleanIDs []string
		hasP := map[string]bool{}
		for _, id := range b.AccountIDs {
			acc := c.FindAccount(id)
			if acc == nil || containsString(cleanIDs, id) {
				continue
			}
			cleanIDs = append(cleanIDs, id)
			hasP[acc.Platform] = true
		}
		b.AccountIDs = cleanIDs
		var plats []string
		for _, p := range ChargePlatforms {
			if hasP[p] {
				plats = append(plats, p)
			}
		}
		b.Platforms = plats
	}
}

func containsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}
