package main

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
	"evwatch/internal/core"
	"evwatch/internal/source/pile"
	"evwatch/internal/source/tower"
)

type accountChargeResult struct {
	AccID       string
	Text        string
	Active      bool
	AuthExpired bool // 铁塔 303 token 被踢/过期
}

// accountChargeFetcher 默认走真实客户端查询；测试可替换成假实现验证多账号汇总逻辑。
var accountChargeFetcher = queryOneAccountCharge // 返回 文本 / 是否在充电 / 是否 303 过期

// pileView is the charging-pile console. It never reads CSV: live state comes
// from internal/core clients (tower/pile/huiming, 支持同平台多账号分别查询).
func (a *app) pileView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(720)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("充电桩订单").Style(cardTitle)
				ui.Spacer()
				ui.Text("只读查询，不动充电状态").Style(small)
			})
			ui.Text("一个平台有多个号也没关系：一起查，正在充电的那个号会排在最前。").Style(muted)

			ui.Column().Style(cardStyle).Children(func() {
				ui.SelectNamed(a.pileBattFilter, a.pileFilterOptions, a.pileFilterLabel).Label("查询范围").Style(s.Width(s.Fill), s.MaxWidth(380))
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.PrimaryButton("刷新充电状态").OnClick(a.queryBoundAccountsCharge)
					ui.Text(a.pileMultiNote).Style(small)
				})
				ui.Divider()
				ui.Dynamic(func() {
					c := loadSourcesConfig()
					_ = a.srcVersion.Get()
					targets := targetAccountsForQuery(c, a.pileBattFilter.Get())
					byID := map[string]accountChargeResult{}
					for _, r := range a.pileMultiResults.Get() {
						byID[r.AccID] = r
					}
					if len(targets) == 0 {
						ui.Text("范围内还没有平台账号 → 去「登录中心」登录，或在「数据源」勾选账号。").Style(muted)
						return
					}
					// 充电中的排前
					sort.SliceStable(targets, func(i, j int) bool {
						return byID[targets[i].ID].Active && !byID[targets[j].ID].Active
					})
					for i, acc := range targets {
						if i > 0 {
							ui.Divider()
						}
						res, has := byID[acc.ID]
						ui.Column().Style(s.Gap(3)).Children(func() {
							ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text(platformName(acc.Platform) + " · " + acc.Name).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
								if acc.Primary {
									ui.Badge("主用")
								}
								ui.Spacer()
								if has && res.Active {
									ui.Text("● 充电中").Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.Success)))
								}
							})
							ui.Text(pileRowStatusLine(has, res, acc)).Style(s.Of(s.FontSize(13)))
						})
					}
				})
			})
			ui.Text("指定账号 CLI：evwatch tower status --account 手机号或别名（pile/huiming 同理）。").Style(small)
		})
	})
}

func mobileOrDash(m string) string {
	if m == "" {
		return "未填"
	}
	return m
}

// pileFilterOptions 供 SelectNamed 使用（""=全部账号，其余为电池 ID）。
func (a *app) pileFilterOptions() []string {
	c := loadSourcesConfig()
	out := []string{""}
	for _, b := range c.Batteries {
		out = append(out, b.ID)
	}
	return out
}

func (a *app) pileFilterLabel(v string) string {
	if v == "" {
		return "全部已保存平台账号"
	}
	c := loadSourcesConfig()
	for _, b := range c.Batteries {
		if b.ID == v {
			return "只看电池「" + b.Name + "」绑定的账号"
		}
	}
	return "全部已保存平台账号"
}

// targetAccountsForQuery 返回本次要查的账号列表（纯函数，便于测试）。
func targetAccountsForQuery(c *config.Config, filterBatteryID string) []config.Account {
	c.EnsureAccounts()
	all := orderedAccounts(c)
	if filterBatteryID == "" {
		return all
	}
	want := map[string]bool{}
	for _, b := range c.Batteries {
		if b.ID == filterBatteryID {
			for _, id := range b.AccountIDs {
				want[id] = true
			}
		}
	}
	var out []config.Account
	for _, acc := range all {
		if want[acc.ID] {
			out = append(out, acc)
		}
	}
	return out
}

func queryOneAccountCharge(ctx context.Context, c *config.Config, acc config.Account) (string, bool, bool) {
	prefix := platformName(acc.Platform) + " · " + acc.Name
	if !config.HasAccountCredential(acc.Platform, acc.Data) {
		return prefix + "：未配置凭证（去登录中心登录）", false, false
	}
	app := core.New(core.AccountConfig(c, &acc))
	switch acc.Platform {
	case "tower":
		data, err := app.TowerClient().Charging(ctx)
		if err != nil {
			if te, ok := err.(*tower.Error); ok && te.Code == tower.KickedCode {
				return prefix + "：登录已过期（303），正在尝试自动续签…", false, true
			}
			return prefix + "：查询失败 " + err.Error(), false, false
		}
		sn := tower.SnapshotFromData(data)
		if sn == nil {
			return prefix + "：未在充电", false, false
		}
		return prefix + "：正在充电 " + sn.Text(), true, false
	case "pile":
		sn, err := app.PileClient().Snapshot(ctx)
		if err != nil {
			if pe, ok := err.(*pile.Error); ok && pe.TokenState != nil {
				return prefix + "：登录已过期，正在尝试自动续签…", false, true
			}
			return prefix + "：查询失败 " + err.Error(), false, false
		}
		if sn.Active {
			return prefix + "：正在充电 " + sn.Text(), true, false
		}
		return prefix + "：当前无充电中订单（" + sn.Text() + "）", false, false
	case "huiming":
		sn, err := app.HuimingClient().Snapshot(ctx)
		if err != nil {
			return prefix + "：查询失败 " + err.Error(), false, false
		}
		if sn.Active {
			return prefix + "：正在充电 " + sn.Text(), true, false
		}
		return prefix + "：当前无充电中订单（" + sn.Text() + "）", false, false
	case "chargeland":
		sn, err := app.ChargelandClient().Snapshot(ctx)
		if err != nil {
			return prefix + "：查询失败 " + err.Error(), false, false
		}
		if sn.Active {
			return prefix + "：正在充电 " + sn.Text(), true, false
		}
		return prefix + "：当前无充电中订单（" + sn.Text() + "）", false, false
	case "lfcharge":
		sn, err := app.LfchargeClient().Snapshot(ctx)
		if err != nil {
			return prefix + "：查询失败 " + err.Error(), false, false
		}
		if sn.Active {
			return prefix + "：正在充电 " + sn.Text(), true, false
		}
		return prefix + "：当前无充电中订单（" + sn.Text() + "）", false, false
	}
	return prefix + "：未知平台", false, false
}

// runAccountChargeQueries 并发查询多个账号并按传入顺序汇总结果。
func runAccountChargeQueries(ctx context.Context, c *config.Config, targets []config.Account) []accountChargeResult {
	results := make([]accountChargeResult, len(targets))
	var wg sync.WaitGroup
	for i, acc := range targets {
		wg.Add(1)
		go func(i int, acc config.Account) {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			txt, active, expired := accountChargeFetcher(cctx, c, acc)
			results[i] = accountChargeResult{AccID: acc.ID, Text: txt, Active: active, AuthExpired: expired}
		}(i, acc)
	}
	wg.Wait()
	return results
}

func (a *app) queryBoundAccountsCharge() {
	filter := a.pileBattFilter.Peek()
	c := loadSourcesConfig()
	targets := targetAccountsForQuery(c, filter)
	if len(targets) == 0 {
		a.pileMultiResults.Set([]accountChargeResult(nil))
		a.pileMultiNote.Set("该范围内还没有绑定平台账号（去「数据源」页给电池勾账号）")
		return
	}
	if a.pileQueryBusy.Peek() {
		return
	}
	uctx := ui.Current()
	a.pileQueryBusy.Set(true)
	a.pileMultiNote.Set(fmt.Sprintf("正在查询 %d 个账号…", len(targets)))
	go func() {
		res := runAccountChargeQueries(context.Background(), c, targets)
		activeN := 0
		for _, r := range res {
			if r.Active {
				activeN++
			}
		}
		uctx.Post(func() {
			a.pileQueryBusy.Set(false)
			a.pileMultiResults.Set(res)
			a.pileMultiNote.Set(fmt.Sprintf("已查 %d 个账号，其中 %d 个正在充电", len(res), activeN))
			a.maybeAutoReloginExpired(c, res, nil)
		})
	}()
}

func pileRowStatusLine(has bool, res accountChargeResult, acc config.Account) string {
	if !has {
		if !config.HasAccountCredential(acc.Platform, acc.Data) {
			return "未登录凭证（去「登录中心」登录后查询）"
		}
		return "尚未查询，点上方「刷新充电状态」"
	}
	if !res.Active {
		// 去掉结果开头的“平台 · 别名：”重复前缀，只显示状态本身
		t := strings.TrimPrefix(res.Text, "⚡ ")
		t = strings.TrimPrefix(t, "⚡")
		pref := platformName(acc.Platform) + " · " + acc.Name + "："
		if strings.HasPrefix(t, pref) {
			return strings.TrimPrefix(t, pref)
		}
		return t
	}
	t := strings.TrimPrefix(strings.TrimPrefix(res.Text, "⚡ "), "⚡")
	pref := platformName(acc.Platform) + " · " + acc.Name + "："
	return strings.TrimPrefix(t, pref)
}
