package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
	"evwatch/internal/source/sczx"
	"evwatch/internal/source/tailg"
	"evwatch/internal/source/xiaoha"
)

// 数据源页（多账号版）概念模型：
//   - 电池（BMS 来源 = 小哈 xiaoha / 台铃 tailg）：决定从哪读这块电池的电量。
//   - 平台账号（Account）：一个充电平台（铁塔 tower / 麦希充 pile / 荟铭 huiming）
//     可以挂任意多个账号（各自独立手机号/token/authorization）。Primary 主用账号同步到
//     Sources[platform]，供不带 --account 的 CLI 默认使用。
//   - 绑定关系（Battery.AccountIDs）：一块电池可以勾选多个具体平台账号（可跨平台，也可
//     同平台多个账号）。充电桩页按这些绑定账号逐个查单，命中正在充电的那个账号订单。

// configPathOverride 仅供测试覆盖到临时目录；默认空串 → 每次调用时动态求 config.DefaultPath()。
// 不能在包初始化时固化路径：Android native 早期 HOME 尚未设置，会把路径错算到不可写目录。
var configPathOverride string

func effectiveConfigPath() string {
	if configPathOverride != "" {
		return configPathOverride
	}
	return config.DefaultPath()
}

var (
	bmsSources    = []string{"xiaoha", "tailg", "sczx"}
	platformOrder = []string{"tower", "pile", "huiming", "chargeland", "lfcharge"}
)

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func bmsSourceLabel(v string) string {
	switch v {
	case "xiaoha":
		return "小哈智电（BMS 电量/电流）"
	case "tailg":
		return "台铃 TAILG（整车电压）"
	case "sczx":
		return "闪充智行（BMS 电量/电流/状态）"
	default:
		return v
	}
}

func platformName(src string) string {
	switch src {
	case "xiaoha":
		return "小哈智电"
	case "sczx":
		return "闪充智行"
	case "tailg":
		return "台铃"
	case "tower":
		return "中国铁塔"
	case "pile":
		return "麦希充"
	case "huiming":
		return "荟铭"
	case "chargeland":
		return "充电啦"
	case "lfcharge":
		return "雷风"
	default:
		return src
	}
}

func platformShortName(src string) string {
	switch src {
	case "xiaoha":
		return "小哈"
	case "sczx":
		return "闪充"
	case "tailg":
		return "台铃"
	case "tower":
		return "铁塔"
	case "pile":
		return "麦希充"
	case "huiming":
		return "荟铭"
	case "chargeland":
		return "充电啦"
	case "lfcharge":
		return "雷风"
	default:
		return src
	}
}

type batteryDraft struct {
	id          string
	name        *ui.Signal[string]
	source      *ui.Signal[string]
	sourceAccID *ui.Signal[string]
	batteryNo   *ui.Signal[string]
	fetchedNos    []string
	fetchedLabels map[string]string
	fetchedVer    *ui.Signal[int]
	fetchingNos *ui.Signal[bool]
	accs        map[string]*ui.Signal[bool] // account.ID -> 是否绑定这块电池
	status      *ui.Signal[string]
}

func newBatteryDraft(b config.Battery, c *config.Config) *batteryDraft {
	src := b.Source
	if src == "" {
		src = "xiaoha"
	}
	name := strings.TrimSpace(b.Name)
	if name == "" {
		name = "未命名电池"
	}
	d := &batteryDraft{
		id:          b.ID,
		name:        ui.NewSignal(name),
		source:      ui.NewSignal(src),
		sourceAccID: ui.NewSignal(strings.TrimSpace(b.SourceAccountID)),
		batteryNo:   ui.NewSignal(b.BatteryNo),
		fetchedVer:  ui.NewSignal(0),
		fetchingNos: ui.NewSignal(false),
		accs:        map[string]*ui.Signal[bool]{},
		status:      ui.NewSignal(""),
	}
	for _, acc := range c.Accounts {
		d.accs[acc.ID] = ui.NewSignal(containsStr(b.AccountIDs, acc.ID))
	}
	return d
}

func containsStr(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func loadSourcesConfig() *config.Config {
	c, err := config.Load(effectiveConfigPath())
	if err != nil || c == nil {
		c = config.Default()
	}
	c.NormalizeBatteryAccounts() // 内部会 EnsureAccounts 并从旧 Platforms 迁移 AccountIDs
	return c
}

// orderedAccounts 按平台顺序（铁塔→麦希充→荟铭）返回账号指针列表。
func orderedAccounts(c *config.Config) []config.Account {
	var out []config.Account
	for _, p := range platformOrder {
		out = append(out, accountsOfPlatform(c, p)...)
	}
	// 兜底：未列在 platformOrder 里的充电平台账号也带上（跳过电池来源平台）
	for _, a := range c.Accounts {
		if !containsPlatform(platformOrder, a.Platform) && !containsPlatform(batteryPlatformOrder, a.Platform) {
			out = append(out, a)
		}
	}
	return out
}

func containsPlatform(list []string, want string) bool { return containsStr(list, want) }

func accountsOfPlatform(c *config.Config, p string) []config.Account {
	var out []config.Account
	for _, a := range c.Accounts {
		if a.Platform == p {
			out = append(out, a)
		}
	}
	return out
}

func loadBatteryList(c *config.Config) []config.Battery {
	c.NormalizeBatteryAccounts()
	if len(c.Batteries) > 0 {
		out := append([]config.Battery(nil), c.Batteries...)
		for i := range out {
			out[i].AccountIDs = append([]string(nil), out[i].AccountIDs...)
			if strings.TrimSpace(out[i].Source) == "" {
				out[i].Source = "xiaoha"
			}
		}
		return out
	}
	b := config.Battery{ID: "b-1", Name: "小哈锂电 6445", Source: "xiaoha", BatteryNo: c.Str("xiaoha", "battery_no")}
	if acc := c.PrimaryAccount("tower"); acc != nil {
		b.AccountIDs = []string{acc.ID}
		b.Platforms = []string{"tower"}
	}
	return []config.Battery{b}
}

// rebuildBatteryDrafts 同步电池草稿：已有草稿对象保留（保住输入框内容与未保存勾选）。
func (a *app) rebuildBatteryDrafts(c *config.Config) {
	c.NormalizeBatteryAccounts()
	list := loadBatteryList(c)
	drafts := map[string]*batteryDraft{}
	ids := make([]string, 0, len(list))
	used := map[string]bool{}
	for i, b := range list {
		if b.ID == "" || used[b.ID] {
			b.ID = fmt.Sprintf("b-%d", i+1)
			for used[b.ID] {
				b.ID += "x"
			}
		}
		used[b.ID] = true
		var d *batteryDraft
		if a.srcDrafts != nil {
			d = a.srcDrafts[b.ID]
		}
		if d == nil {
			d = newBatteryDraft(b, c)
		} else {
			// 补齐新账号开关，清掉已删除账号开关
			valid := map[string]bool{}
			for _, acc := range c.Accounts {
				valid[acc.ID] = true
				if _, ok := d.accs[acc.ID]; !ok {
					d.accs[acc.ID] = ui.NewSignal(containsStr(b.AccountIDs, acc.ID))
				}
			}
			for k := range d.accs {
				if !valid[k] {
					delete(d.accs, k)
				}
			}
		}
		d.id = b.ID
		drafts[b.ID] = d
		ids = append(ids, b.ID)
	}
	a.srcDrafts = drafts
	a.srcIDs.Set(ids)
	cur := a.srcSelected.Peek()
	if !containsStr(ids, cur) {
		if len(ids) > 0 {
			a.srcSelected.Set(ids[0])
		} else {
			a.srcSelected.Set("")
		}
	}
}

func (a *app) syncAccountDrafts(c *config.Config) {
	if a.srcAccDrafts == nil {
		a.srcAccDrafts = map[string]*ui.Signal[string]{}
	}
	ordered := orderedAccounts(c)
	ids := make([]string, 0, len(c.Accounts))
	valid := map[string]bool{}
	for _, acc := range ordered {
		ids = append(ids, acc.ID)
		valid[acc.ID] = true
		if _, ok := a.srcAccDrafts[acc.ID]; !ok {
			a.srcAccDrafts[acc.ID] = ui.NewSignal(acc.Name)
		}
	}
	for _, acc := range c.Accounts {
		if valid[acc.ID] {
			continue
		}
		ids = append(ids, acc.ID)
		valid[acc.ID] = true
		if _, ok := a.srcAccDrafts[acc.ID]; !ok {
			a.srcAccDrafts[acc.ID] = ui.NewSignal(acc.Name)
		}
	}
	for k := range a.srcAccDrafts {
		if !valid[k] {
			delete(a.srcAccDrafts, k)
		}
	}
	a.srcAccIDs.Set(ids)
}

func (a *app) sourcesView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(720)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("数据源 · 电池绑定").Style(cardTitle)
				ui.Spacer()
				ui.Button("管理/登录账号").OnClick(func() { a.selectTab(tabIndex("登录中心")) })
			})
			ui.Text("选择电池并配置来源与充电账号。").Style(muted)
			ui.Show(func() bool { return a.srcMsg.Get() != "" }, func() {
				ui.Text(a.srcMsg).Style(s.TextColor(s.Palette.Success))
			})

			// 1. 电池列表：一行一个紧凑按钮，选中即蓝底
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("我的电池").Style(s.FontWeight(s.Bold))
				ui.Text(func() string {
					if len(a.srcIDs.Get()) == 0 {
						return "还没有电池，点下方「＋ 添加电池」新建一块。"
					}
					return ""
				}).Style(small)
				ui.For(a.srcIDs, func(id string) string { return id }, func(id string) {
					d := a.srcDrafts[id]
					if d == nil {
						return
					}
					bid := id
					ui.Dynamic(func() {
						if a.srcSelected.Get() == bid {
							ui.PrimaryButton(batteryListLabel(d)).Style(s.Width(s.Fill)).OnClick(func() { a.srcSelected.Set(bid) })
						} else {
							ui.Button(batteryListLabel(d)).Style(s.Width(s.Fill)).OnClick(func() { a.srcSelected.Set(bid) })
						}
					})
				})
				ui.Row().Style(s.Gap(10)).Children(func() {
					ui.Button("＋ 添加电池").OnClick(a.addSourceBattery)
				})
			})

			// 2. 编辑器：只编辑当前选中的一块电池，扁平分区不套盒子
			ui.Dynamic(func() {
				id := a.srcSelected.Get()
				d := a.srcDrafts[id]
				if d == nil {
					return
				}
				bid := id
				ui.Column().Style(cardStyle).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text("编辑电池").Style(cardTitle)
						ui.Spacer()
						ui.Button("删除此电池").OnClick(func() { a.deleteSourceBattery(bid) })
					})
					ui.TextInput(d.name).Label("电池别名").Placeholder("如：小哈锂电 6445").Style(s.Width(s.Fill), s.MaxWidth(380))
					ui.Text("BMS 来源（从哪读电量）").Style(fieldLabel)
					ui.SelectNamed(d.source, bmsSources, bmsSourceLabel).Style(s.Width(s.Fill), s.MaxWidth(380))
					ui.Dynamic(func() {
						_ = a.srcVersion.Get()
						src := d.source.Get()
						c := loadSourcesConfig()
						srcAccs := accountsOfPlatform(c, src)
						opts := []string{""}
						labels := map[string]string{"": "默认（该平台主用账号）"}
						for _, acc := range srcAccs {
							opts = append(opts, acc.ID)
							lab := strings.TrimSpace(acc.Name)
							if lab == "" {
								lab = platformShortName(src) + "账号"
							}
							if acc.Primary {
								lab += "（主用）"
							}
							labels[acc.ID] = lab
						}
						ui.Text("来源账号（在「登录中心」管理登录/token）").Style(fieldLabel)
						ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
							ui.SelectNamed(d.sourceAccID, opts, func(v string) string {
								if l, ok := labels[v]; ok {
									return l
								}
								return v
							}).Style(s.Grow(1), s.MinWidth(180), s.MaxWidth(300))
							ui.Button("去登录中心").OnClick(func() {
								loginCenter.prepareAddNew(src, "")
								a.selectTab(tabIndex("登录中心"))
								loginCenter.scroll.ScrollTo(0, 0)
							})
						})
					})
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text(func() string {
							switch d.source.Get() {
							case "tailg":
								return "台铃车辆（拉取后下拉选择；读数时自动切车并恢复）"
							case "sczx":
								return "电池编号 / SN（可拉取下拉选择或手填）"
							}
							return "电池编号 / SN（可拉取下拉选择或留空自动读）"
						}).Style(fieldLabel)
						ui.Button(func() string {
							if d.fetchingNos.Get() {
								return "拉取中..."
							}
							if d.source.Get() == "tailg" {
								return "拉取车辆列表"
							}
							return "拉取电池列表"
						}).Style(s.Height(24), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
							a.fetchBatteryNosForDraft(d)
						})
					})
					ui.Show(func() bool {
						_ = d.fetchedVer.Get()
						return len(d.fetchedNos) > 0
					}, func() {
						ui.Dynamic(func() {
							_ = d.fetchedVer.Get()
							list := d.fetchedNos
							opts := make([]string, 0, len(list)+1)
							opts = append(opts, "")
							opts = append(opts, list...)
							ui.SelectNamed(d.batteryNo, opts, func(v string) string {
								if v == "" {
									return "留空（自动识别）"
								}
								if lab, ok := d.fetchedLabels[v]; ok && !a.privacyOn.Get() {
									return lab
								}
								if a.privacyOn.Get() {
									return maskShortSN(v)
								}
								return v
							}).Style(s.Width(s.Fill), s.MaxWidth(380))
						})
					})
					ui.TextInput(d.batteryNo).Password(func() bool { return a.privacyOn.Get() }).Label("电池编号SN").Placeholder("可留空或从上方下拉选择").Style(s.Width(s.Fill), s.MaxWidth(380))

					ui.Divider()
					ui.Show(func() bool { return d.source.Get() == "tailg" }, a.tailgStrategyPanel)
					ui.Divider()
					ui.Text("绑定充电账号（可多选）").Style(s.FontWeight(s.Bold))
					for _, p := range platformOrder {
						p := p
						ui.Column().Style(s.Gap(6)).Children(func() {
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text(platformName(p)).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
								ui.Spacer()
								ui.Button("添加" + platformShortName(p) + "账号").OnClick(func() {
									loginCenter.prepareAddNew(p, bid)
									a.selectTab(tabIndex("登录中心"))
									loginCenter.scroll.ScrollTo(0, 0)
								})
							})
							ui.Dynamic(func() {
								_ = a.srcVersion.Get()
								c := loadSourcesConfig()
								accs := accountsOfPlatform(c, p)
								if len(accs) == 0 {
									ui.Text("暂无" + platformName(p) + "账号，点上方「添加" + platformShortName(p) + "账号」去登录").Style(small)
									return
								}
								for _, acc := range accs {
									sig := d.accs[acc.ID]
									if sig == nil {
										continue
									}
									ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
										ui.Switch(sig, accountSwitchLabel(acc))
										if acc.Primary {
											ui.Badge("主用")
										}
									})
								}
							})
						})
					}
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.PrimaryButton("保存这块电池").OnClick(func() { a.saveSourceBattery(bid) })
						ui.Text(d.status).Style(small)
					})
				})
			})
		})
	})
}

func batteryListLabel(d *batteryDraft) string {
	return d.name.Get()
}

// 账号开关只显示别名，不在按钮标签上带手机号（截图友好）
func accountSwitchLabel(acc config.Account) string {
	return strings.TrimSpace(acc.Name)
}

func maskShortSN(v string) string {
	v = strings.TrimSpace(v)
	if len(v) <= 6 {
		return "••••••"
	}
	return v[:2] + "••••" + v[len(v)-4:]
}

func (a *app) fetchBatteryNosForDraft(d *batteryDraft) {
	if d == nil || d.fetchingNos.Peek() {
		return
	}
	src := d.source.Peek()
	accID := strings.TrimSpace(d.sourceAccID.Peek())
	c := loadSourcesConfig()
	// 从选中账号（或主用账号）组装临时 config
	tmp := *c
	tmp.Sources = map[string]map[string]any{}
	for k, v := range c.Sources {
		cp := map[string]any{}
		for kk, vv := range v {
			cp[kk] = vv
		}
		tmp.Sources[k] = cp
	}
	var picked *config.Account
	if accID != "" {
		for i := range c.Accounts {
			if c.Accounts[i].ID == accID {
				picked = &c.Accounts[i]
				break
			}
		}
	}
	if picked == nil {
		picked = c.PrimaryAccount(src)
	}
	if picked != nil {
		dst := tmp.Src(src)
		for k, v := range picked.Data {
			dst[k] = v
		}
	}
	d.fetchingNos.Set(true)
	d.status.Set("正在拉取电池列表...")
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		var nos []string
		labels := map[string]string{}
		var err error
		switch src {
		case "xiaoha":
			nos, err = xiaoha.CredentialsFromConfig(&tmp).List(ctx)
		case "sczx":
			list, e := sczx.New(&tmp).BindList(ctx)
			err = e
			for _, b := range list {
				if strings.TrimSpace(b.SN) != "" {
					nos = append(nos, strings.TrimSpace(b.SN))
				}
			}
		case "tailg":
			cars, e := tailg.ListCars(ctx, tailg.CredentialsFromConfig(&tmp))
			err = e
			for _, car := range cars {
				tag := ""
				if car.IsUsing {
					tag = " · 使用中"
				}
				idStr := fmt.Sprintf("%d", car.CarID)
				nos = append(nos, idStr)
				labels[idStr] = fmt.Sprintf("%s%s (ID %d)", car.DisplayName(), tag, car.CarID)
			}
		default:
			err = fmt.Errorf("当前来源暂不支持拉取列表")
		}
		updateUI := func() {
			d.fetchingNos.Set(false)
			if err != nil {
				d.status.Set("拉取失败：" + err.Error())
				return
			}
			d.fetchedLabels = labels
			d.fetchedNos = nos
			d.fetchedVer.Set(d.fetchedVer.Peek() + 1)
			if len(nos) == 0 {
				d.status.Set("该账号下未查到绑定电池")
				return
			}
			if strings.TrimSpace(d.batteryNo.Peek()) == "" {
				d.batteryNo.Set(nos[0])
			}
			d.status.Set(fmt.Sprintf("已拉取 %d 块电池，可在上方下拉框选择", len(nos)))
		}
		if a.win != nil {
			a.win.Update(updateUI)
		} else {
			updateUI()
		}
	}()
}

func accountMetaLine(acc config.Account, privacy bool) string {
	cred := "凭证缺失，需重新登录"
	if config.HasAccountCredential(acc.Platform, acc.Data) {
		cred = "已登录（凭证已配置）"
	}
	m := acc.Mobile
	if privacy {
		m = maskPhoneShort(m)
	} else if m == "" {
		m = "未记录手机号"
	}
	if containsPlatform(batteryPlatformOrder, acc.Platform) {
		usedBy := sourceBatteryNamesForAccount(acc)
		if usedBy != "" {
			return "手机 " + m + " · " + cred + " · 用于：" + usedBy
		}
		return "手机 " + m + " · " + cred
	}
	usedBy := boundBatteryNamesForAccount(acc.ID)
	return "手机 " + m + " · " + cred + " · 绑定的电池：" + usedBy
}

func sourceBatteryNamesForAccount(acc config.Account) string {
	c := loadSourcesConfig()
	var names []string
	for _, b := range c.Batteries {
		if b.Source != acc.Platform {
			continue
		}
		if b.SourceAccountID == acc.ID || (strings.TrimSpace(b.SourceAccountID) == "" && acc.Primary) {
			names = append(names, b.Name)
		}
	}
	return strings.Join(names, "、")
}

func boundBatteryNamesForAccount(accID string) string {
	c := loadSourcesConfig()
	var names []string
	for _, b := range c.Batteries {
		if containsStr(b.AccountIDs, accID) {
			names = append(names, b.Name)
		}
	}
	if len(names) == 0 {
		return "暂无"
	}
	return strings.Join(names, "、")
}

func (a *app) saveSourceBattery(id string) {
	d := a.srcDrafts[id]
	if d == nil {
		return
	}
	name := strings.TrimSpace(d.name.Peek())
	if name == "" {
		d.status.Set("电池名称不能为空")
		return
	}
	c := loadSourcesConfig()
	var ids []string
	platSet := map[string]bool{}
	for _, acc := range orderedAccounts(c) {
		if sig := d.accs[acc.ID]; sig != nil && sig.Peek() {
			ids = append(ids, acc.ID)
			platSet[acc.Platform] = true
		}
	}
	var plats []string
	for _, p := range platformOrder {
		if platSet[p] {
			plats = append(plats, p)
		}
	}
	batNo := strings.TrimSpace(d.batteryNo.Peek())
	src := d.source.Peek()
	srcAccID := strings.TrimSpace(d.sourceAccID.Peek())
	found := false
	for i := range c.Batteries {
		if c.Batteries[i].ID == id {
			c.Batteries[i].Name = name
			c.Batteries[i].Source = src
			c.Batteries[i].SourceAccountID = srcAccID
			c.Batteries[i].BatteryNo = batNo
			c.Batteries[i].AccountIDs = ids
			c.Batteries[i].Platforms = plats
			found = true
			break
		}
	}
	if !found {
		c.Batteries = append(c.Batteries, config.Battery{
			ID: id, Name: name, Source: src, SourceAccountID: srcAccID, BatteryNo: batNo,
			AccountIDs: ids, Platforms: plats,
		})
	}
	if err := c.Save(effectiveConfigPath()); err != nil {
		d.status.Set("保存失败: " + err.Error())
		return
	}
	d.status.Set(fmt.Sprintf("已保存 · 绑定 %d 个账号 · %s", len(ids), time.Now().Format("15:04:05")))
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
}

func draftToBattery(d *batteryDraft, c *config.Config) config.Battery {
	name := strings.TrimSpace(d.name.Peek())
	if name == "" {
		name = "未命名电池"
	}
	var ids []string
	platSet := map[string]bool{}
	for _, acc := range orderedAccounts(c) {
		if sig := d.accs[acc.ID]; sig != nil && sig.Peek() {
			ids = append(ids, acc.ID)
			platSet[acc.Platform] = true
		}
	}
	var plats []string
	for _, p := range platformOrder {
		if platSet[p] {
			plats = append(plats, p)
		}
	}
	return config.Battery{
		ID: d.id, Name: name, Source: d.source.Peek(),
		SourceAccountID: strings.TrimSpace(d.sourceAccID.Peek()),
		BatteryNo:       strings.TrimSpace(d.batteryNo.Peek()),
		AccountIDs:      ids, Platforms: plats,
	}
}

func (a *app) addSourceBattery() {
	c := loadSourcesConfig()
	if len(c.Batteries) == 0 {
		for _, bid := range a.srcIDs.Peek() {
			if d := a.srcDrafts[bid]; d != nil {
				c.Batteries = append(c.Batteries, draftToBattery(d, c))
			}
		}
	}
	used := map[string]bool{}
	for _, b := range c.Batteries {
		used[b.ID] = true
	}
	n := len(c.Batteries) + 1
	id := fmt.Sprintf("b-%d", n)
	for used[id] {
		n++
		id = fmt.Sprintf("b-%d", n)
	}
	b := config.Battery{
		ID:        id,
		Name:      fmt.Sprintf("电池 %d", len(c.Batteries)+1),
		Source:    "xiaoha",
		BatteryNo: c.Str("xiaoha", "battery_no"),
	}
	if acc := c.PrimaryAccount("tower"); acc != nil {
		b.AccountIDs = []string{acc.ID}
		b.Platforms = []string{"tower"}
	}
	c.Batteries = append(c.Batteries, b)
	if err := c.Save(effectiveConfigPath()); err != nil {
		return
	}
	a.rebuildBatteryDrafts(c)
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
}

func (a *app) deleteSourceBattery(id string) {
	c := loadSourcesConfig()
	out := make([]config.Battery, 0, len(c.Batteries))
	for _, b := range c.Batteries {
		if b.ID != id {
			out = append(out, b)
		}
	}
	c.Batteries = out
	_ = c.Save(effectiveConfigPath())
	delete(a.srcDrafts, id)
	ids := make([]string, 0, len(a.srcIDs.Peek()))
	for _, k := range a.srcIDs.Peek() {
		if k != id {
			ids = append(ids, k)
		}
	}
	a.srcIDs.Set(ids)
	if a.srcSelected.Peek() == id {
		if len(ids) > 0 {
			a.srcSelected.Set(ids[0])
		} else {
			a.srcSelected.Set("")
		}
	}
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
}

func (a *app) setPrimarySourceAccount(accID string) {
	c := loadSourcesConfig()
	if c.SetPrimaryAccount(accID) {
		if err := c.Save(effectiveConfigPath()); err == nil {
			acc := c.FindAccount(accID)
			a.srcMsg.Set("已将「" + acc.Name + "」设为该平台主用账号（Sources 与 CLI 默认已切换）")
		}
	}
	a.syncAccountDrafts(c)
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
}

func (a *app) renameSourceAccount(accID string) {
	sig := a.srcAccDrafts[accID]
	if sig == nil {
		return
	}
	c := loadSourcesConfig()
	if c.RenameAccount(accID, sig.Peek()) {
		if err := c.Save(effectiveConfigPath()); err == nil {
			a.srcMsg.Set("账号备注名已保存")
		}
	}
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
}

func (a *app) deleteSourceAccount(accID string) {
	c := loadSourcesConfig()
	if c.RemoveAccount(accID) {
		if err := c.Save(effectiveConfigPath()); err == nil {
			a.srcMsg.Set("账号已删除，并已解除各电池对它的绑定")
		}
	}
	for _, d := range a.srcDrafts {
		delete(d.accs, accID)
	}
	a.syncAccountDrafts(c)
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
}
