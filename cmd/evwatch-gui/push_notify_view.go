package main

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/charginglive"
	"evwatch/internal/config"
	"evwatch/internal/core"
	"evwatch/internal/notify"
)

// 推送通知页 = 通知规则中心 + 推送渠道配置 + 最近推送记录：
// 用户在这一页就能看到「什么情况下会推、推给谁、最近推了什么、投没投递成功」，并可直接发一条模拟通知看真实样式。

func (a *app) initPushRuleDrafts() {
	c := loadSourcesConfig()
	r := core.ResolveAlertRules(c)
	csvParts := make([]string, 0, len(r.MilestoneSet))
	for _, m := range r.MilestoneSet {
		csvParts = append(csvParts, strconv.Itoa(m))
	}
	a.pnLowPct = ui.NewSignal(strconv.Itoa(r.LowPercent))
	a.pnMilestones = ui.NewSignal(strings.Join(csvParts, ", "))
	a.pnRuleStart = ui.NewSignal(r.Start)
	a.pnRuleEnd = ui.NewSignal(r.End)
	a.pnRuleMile = ui.NewSignal(r.Milestones)
	a.pnRuleLow = ui.NewSignal(r.Low)
	a.pnRuleRide = ui.NewSignal(core.RideConfigFromConfig(c).Enabled)
	tg := c.Src("tailg")
	a.pnTgStart = ui.NewSignal(tgBoolDefault(tg, "notify_start", true))
	a.pnTgFull = ui.NewSignal(tgBoolDefault(tg, "notify_full", true))
	a.pnAllNote = ui.NewSignal("")
}

func tgBoolDefault(m map[string]any, key string, def bool) bool {
	if m == nil {
		return def
	}
	if v, ok := m[key].(bool); ok {
		return v
	}
	return def
}

func (a *app) pushNotifyView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(780)).Children(func() {
			ui.Text("推送通知 · 配置中心").Style(cardTitle)
			ui.Text("一处配齐：推送规则、渠道地址、效果预览与最近推送记录。充电开始/结束、里程碑、低电量和台铃判充提醒会推给所有已启用渠道。").Style(muted)

			a.pushOverviewCard()
			a.pushRulesCard()

			// 钉钉
			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("钉钉群自定义机器人").Style(s.FontWeight(s.Bold))
					ui.Dynamic(func() {
						_ = a.srcVersion.Get()
						txt := "未配置"
						if strings.TrimSpace(a.pnDingHook.Get()) != "" {
							if strings.TrimSpace(a.pnDingSecret.Get()) != "" {
								txt = "已配置 · 加签模式"
							} else {
								txt = "已配置 · 关键词模式"
							}
						}
						col := s.Palette.TextMuted
						if strings.HasPrefix(txt, "已配置") {
							col = s.Palette.Success
						}
						ui.Text(txt).Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(col)))
					})
					ui.Spacer()
					ui.PrimaryButton("保存钉钉").OnClick(a.saveDingInputs)
				})
				ui.Text("Webhook 地址").Style(fieldLabel)
				ui.TextInput(a.pnDingHook).Password(func() bool { return a.privacyOn.Get() }).Label("Webhook 地址").Placeholder("粘贴钉钉机器人 Webhook（脱敏时圆点显示）").Style(s.Width(s.Fill), s.MaxWidth(480))
				ui.Text("加签密钥 SEC（可选）").Style(fieldLabel)
				ui.TextInput(a.pnDingSecret).Password(func() bool { return a.privacyOn.Get() }).Label("加签密钥 SEC（可选）").Placeholder("SEC 开头密钥；用关键词模式可留空").Style(s.Width(s.Fill), s.MaxWidth(480))
				ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Button("发送钉钉测试").OnClick(func() { a.testPushChannel("ding") })
					ui.Show(func() bool { return a.pnDingNote.Get() != "" }, func() {
						ui.Text(func() string { return a.pnDingNote.Get() }).Style(small)
					})
				})
				ui.Text("安全设置二选一：填 SEC 加签密钥，或在钉钉机器人后台把自定义关键词设为「电池」（消息会自动带「电池」关键词）。").Style(small)
			})

			// 企业微信
			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("企业微信群机器人").Style(s.FontWeight(s.Bold))
					ui.Dynamic(func() {
						_ = a.srcVersion.Get()
						txt := "未配置"
						if strings.TrimSpace(a.pnWeComHook.Get()) != "" {
							txt = "已配置"
						}
						col := s.Palette.TextMuted
						if txt == "已配置" {
							col = s.Palette.Success
						}
						ui.Text(txt).Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(col)))
					})
					ui.Spacer()
					ui.PrimaryButton("保存企微").OnClick(a.saveWeComInputs)
				})
				ui.Text("Webhook 地址").Style(fieldLabel)
				ui.TextInput(a.pnWeComHook).Password(func() bool { return a.privacyOn.Get() }).Label("Webhook 地址").Placeholder("粘贴企业微信机器人 Webhook 地址").Style(s.Width(s.Fill), s.MaxWidth(480))
				ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Button("发送企业微信测试").OnClick(func() { a.testPushChannel("wecom") })
					ui.Show(func() bool { return a.pnWeComNote.Get() != "" }, func() {
						ui.Text(func() string { return a.pnWeComNote.Get() }).Style(small)
					})
				})
			})

			// Bark
			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("Bark（推送到 iPhone / iPad / Mac）").Style(s.FontWeight(s.Bold))
					ui.Dynamic(func() {
						_ = a.srcVersion.Get()
						txt := "未配置"
						if strings.TrimSpace(a.pnBarkURL.Get()) != "" {
							txt = "已配置"
						}
						col := s.Palette.TextMuted
						if txt == "已配置" {
							col = s.Palette.Success
						}
						ui.Text(txt).Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(col)))
					})
					ui.Spacer()
					ui.PrimaryButton("保存 Bark").OnClick(a.saveBarkInputs)
				})
				ui.Text("Bark 推送地址（含设备 Key）").Style(fieldLabel)
				ui.TextInput(a.pnBarkURL).Password(func() bool { return a.privacyOn.Get() }).Label("Bark 推送地址（含设备 Key）").Placeholder("https://api.day.app/你的Key").Style(s.Width(s.Fill), s.MaxWidth(480))
				ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
					ui.Button("发送 Bark 测试").OnClick(func() { a.testPushChannel("bark") })
					ui.Show(func() bool { return a.pnBarkNote.Get() != "" }, func() {
						ui.Text(func() string { return a.pnBarkNote.Get() }).Style(small)
					})
				})
				ui.Text("打开 iPhone 上的 Bark App 复制首页示例 URL 粘贴即可；通知标题会自动显示「电池已充满 / 低电量」等类别，正文分行展示电压电流与预计充满时间。").Style(small)
			})

			a.recentPushCard()
		})
	})
}

// pushOverviewCard 渠道启用一览 + 一键测全部 + 一键模拟真实提醒（直观看到推送样式）。
func (a *app) pushOverviewCard() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Text("推送渠道与效果预览").Style(s.FontWeight(s.Bold))
		ui.Dynamic(func() {
			_ = a.srcVersion.Get()
			type chip struct {
				name string
				on   bool
			}
			chips := []chip{
				{"钉钉", strings.TrimSpace(a.pnDingHook.Get()) != ""},
				{"企微", strings.TrimSpace(a.pnWeComHook.Get()) != ""},
				{"Bark", strings.TrimSpace(a.pnBarkURL.Get()) != ""},
				{"本机", a.notifyOn.Get()},
			}
			ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
				for _, c := range chips {
					bg, fg := s.Palette.Surface, s.Palette.TextMuted
					label := c.name + " 未启用"
					if c.on {
						bg, fg = s.Palette.Success.Alpha(0.14), s.Palette.Success
						label = c.name + " 已启用"
					}
					b, fgv := bg, fg
					ui.Box().Style(s.Radius(8), s.Padding(4, 10), s.Background(b)).Children(func() {
						ui.Text(label).Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(fgv)))
					})
				}
			})
		})
		ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
			ui.Button("一键测试全部已填渠道").OnClick(a.testAllPushChannels)
			ui.Button("发送模拟充满提醒").OnClick(func() { a.sendSimulatedPush(true) })
			ui.Button("发送模拟低电提醒").OnClick(func() { a.sendSimulatedPush(false) })
		})
		ui.Show(func() bool { return a.pnAllNote.Get() != "" }, func() {
			ui.Text(func() string { return a.pnAllNote.Get() }).Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Accent)))
		})
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Switch(a.notifyOn, "本机推送（发本机系统通知，也是推送渠道之一）").OnChange(func() {
				a.autoSaveLocalNotify(a.notifyOn.Peek())
			})
			ui.Button("测试本机通知").OnClick(func() {
				if !mygoNotifSupported() {
					a.pnAllNote.Set("当前平台不支持本机通知")
					return
				}
				if err := newLocalNotification("evwatch 电巡 · 本机通知测试", "系统通知权限与横幅展示正常 ✓"); err != nil {
					a.pnAllNote.Set("本机通知发送失败: " + err.Error())
				} else {
					a.pnAllNote.Set("已发送测试本机通知（若首次使用请在系统弹窗中点击允许）")
				}
			})
			if runtime.GOOS == "android" {
				ui.Button("去开启实时活动权限").OnClick(func() {
					uc := ui.Current()
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						if err := charginglive.OpenSettings(ctx); err != nil {
							uc.Post(func() { a.pnAllNote.Set("打开系统设置失败: " + err.Error()) })
						} else {
							uc.Post(func() {
								a.pnAllNote.Set("请在系统页面开启「允许实时活动 / Live Updates」，返回后可点「测试充电实时进度」")
							})
						}
					}()
				})
				ui.Button("检查权限状态").OnClick(func() {
					uc := ui.Current()
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						st, err := charginglive.GetStatus(ctx)
						if err != nil {
							uc.Post(func() { a.pnAllNote.Set("查询权限状态失败: " + err.Error()) })
							return
						}
						switch {
						case st.SDK >= 36 && st.CanPromote:
							uc.Post(func() {
								a.pnAllNote.Set(fmt.Sprintf("实时活动 / Live Updates 已授权 ✓（API %d · 充电时自动显示胶囊）", st.SDK))
							})
						case st.SDK >= 36:
							uc.Post(func() {
								a.pnAllNote.Set(fmt.Sprintf("实时活动 / Live Updates 未授权（API %d · 请点「去开启实时活动权限」手动打开）", st.SDK))
							})
						default:
							uc.Post(func() {
								a.pnAllNote.Set(fmt.Sprintf("当前系统 API %d，充电时将以常规常驻进度条通知展示", st.SDK))
							})
						}
					}()
				})
				ui.Button("测试充电实时进度").OnClick(func() {
					uc := ui.Current()
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						st, err := charginglive.Update(ctx, "小哈智电 · 充电中 78%", "71.40V · 3.1A · 221W · 约32分钟充满", "78%", 78)
						if err != nil {
							uc.Post(func() { a.pnAllNote.Set("充电进度通知失败: " + err.Error()) })
						} else if st.CanPromote {
							uc.Post(func() {
								a.pnAllNote.Set(fmt.Sprintf("已发送原生 Live Update ✓（API %d · 实时胶囊已启用）", st.SDK))
							})
						} else {
							uc.Post(func() {
								a.pnAllNote.Set(fmt.Sprintf("已发送常驻充电进度通知（API %d · 若未显示胶囊请点「去开启实时活动权限」）", st.SDK))
							})
						}
					}()
				})
				ui.Button("清除进度通知").OnClick(func() {
					uc := ui.Current()
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						_ = charginglive.Clear(ctx)
						uc.Post(func() { a.pnAllNote.Set("已清除充电进度通知") })
					}()
				})
			} else if runtime.GOOS == "ios" {
				ui.Button("去开启通知权限").OnClick(func() {
					uc := ui.Current()
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						if err := charginglive.OpenSettings(ctx); err != nil {
							uc.Post(func() { a.pnAllNote.Set("打开系统通知设置失败: " + err.Error()) })
						} else {
							uc.Post(func() {
								a.pnAllNote.Set("请在系统页面开启「允许通知」与「锁屏/横幅」，返回后可点「检查权限状态」")
							})
						}
					}()
				})
				ui.Button("检查权限状态").OnClick(func() {
					uc := ui.Current()
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						st, err := charginglive.GetStatus(ctx)
						if err != nil {
							uc.Post(func() { a.pnAllNote.Set("查询通知权限失败: " + err.Error()) })
							return
						}
						if !st.Granted {
							st2, err2 := charginglive.RequestPermission(ctx)
							if err2 == nil && st2.Granted {
								st = st2
							}
						}
						switch {
						case st.Granted && st.CanPromote:
							uc.Post(func() { a.pnAllNote.Set(fmt.Sprintf("iOS 通知与锁屏展示已授权 ✓（iOS %d · 活动 %d 个）", st.SDK, st.LiveCount)) })
						case st.Granted:
							uc.Post(func() {
								a.pnAllNote.Set(fmt.Sprintf("iOS 通知已授权（iOS %d · 活动 %d 个 · 建议在通知设置中开启「锁定屏幕」）", st.SDK, st.LiveCount))
							})
						default:
							uc.Post(func() {
								a.pnAllNote.Set(fmt.Sprintf("iOS 通知未授权（iOS %d · 活动 %d 个 · 请点「去开启通知权限」手动打开）", st.SDK, st.LiveCount))
							})
						}
					}()
				})
				ui.Button("测试充电实时进度").OnClick(func() {
					uc := ui.Current()
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						st, err := charginglive.Update(ctx, "小哈智电 · 充电中 78%", "71.40V · 3.1A · 221W · 约32分钟充满", "78%", 78)
						if err != nil {
							uc.Post(func() { a.pnAllNote.Set("充电进度通知失败: " + err.Error()) })
						} else if st.LastError != "" {
							uc.Post(func() { a.pnAllNote.Set("充电进度通知失败: " + st.LastError) })
						} else if st.CanPromote {
							uc.Post(func() { a.pnAllNote.Set("已更新锁屏/通知中心充电进度卡片 ✓") })
						} else {
							uc.Post(func() {
								a.pnAllNote.Set("已发送充电进度通知（建议在通知设置开启「锁定屏幕」）")
							})
						}
					}()
				})
				ui.Button("清除进度通知").OnClick(func() {
					uc := ui.Current()
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						_ = charginglive.Clear(ctx)
						uc.Post(func() { a.pnAllNote.Set("已清除充电进度通知") })
					}()
				})
			}
		})
		ui.Text("开关即点即生效；输入框改完点对应卡片右上角的「保存」按钮生效。「发送模拟提醒」会走真实推送流程发给已保存渠道，结果见下方「最近推送记录」。").Style(small)
	})
}

// pushRulesCard 集中展示并配置以前散落在各处的规则开关与阈值。
func (a *app) pushRulesCard() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text("提醒规则与阈值").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.PrimaryButton("保存规则参数").OnClick(a.saveRuleInputs)
		})
		ui.Row().Style(s.Gap(12), s.Wrap(true)).Children(func() {
			ui.Column().Style(s.Gap(4), s.Grow(1), s.Shrink(1)).Children(func() {
				ui.Text("低电量提醒阈值（%）").Style(fieldLabel)
				ui.TextInput(a.pnLowPct).Label("低电量提醒阈值").Placeholder("默认 20").Style(s.Width(s.Fill))
			})
			ui.Column().Style(s.Gap(4), s.Grow(1), s.Shrink(1)).Children(func() {
				ui.Text("里程碑（%，逗号分隔）").Style(fieldLabel)
				ui.TextInput(a.pnMilestones).Label("充电里程碑列表").Placeholder("如 80, 90, 100").Style(s.Width(s.Fill))
			})
		})
		ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text("阈值与里程碑改完点右上角「保存规则参数」；下面开关即点即生效。").Style(small)
			ui.Spacer()
			ui.Show(func() bool { return a.pnSaveNote.Get() != "" }, func() {
				ui.Text(func() string { return a.pnSaveNote.Get() }).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.Success)))
			})
		})
		ui.Text("里程碑一次跨多档只推最高档（防连发）；低电提醒触发后需回升超过阈值 5% 才复位。").Style(small)
		ui.Switch(a.pnRuleStart, "开始充电时推送（含预计还需多久/几点充满）").OnChange(func() {
			a.autoSaveRuleSwitch("start", a.pnRuleStart.Peek())
		})
		ui.Switch(a.pnRuleEnd, "充电结束/停止或断电时推送（含起始电量与本次用时）").OnChange(func() {
			a.autoSaveRuleSwitch("end", a.pnRuleEnd.Peek())
		})
		ui.Switch(a.pnRuleMile, "达到充电里程碑与满充 100% 时推送").OnChange(func() {
			a.autoSaveRuleSwitch("milestones", a.pnRuleMile.Peek())
		})
		ui.Switch(a.pnRuleLow, "非充电时低于阈值推送低电量提醒").OnChange(func() {
			a.autoSaveRuleSwitch("low", a.pnRuleLow.Peek())
		})
		ui.Switch(a.pnRuleRide, "骑行记录推送（车启动/关闭：推本次行驶时长与电量消耗）").OnChange(func() {
			a.autoSaveRuleSwitch("ride", a.pnRuleRide.Peek())
		})
		ui.Divider()
		ui.Text("台铃电压充电策略推送（开关即点即生效，与台铃页同步）").Style(fieldLabel)
		ui.Switch(a.pnTgStart, "台铃进入「充电中」时推送").OnChange(func() {
			a.autoSaveTailgSwitch(true, a.pnTgStart.Peek(), "推送页")
		})
		ui.Switch(a.pnTgFull, "台铃进入「已充满」时推送").OnChange(func() {
			a.autoSaveTailgSwitch(false, a.pnTgFull.Peek(), "推送页")
		})
	})
}

// recentPushLogs 取最近 max 次推送（时间倒序），供 ui.For 使用。
func (a *app) recentPushLogs(max int) []LogItem {
	all := a.logs.Get()
	var items []LogItem
	for i := len(all) - 1; i >= 0 && len(items) < max; i-- {
		if all[i].Tag == "推送" {
			items = append(items, all[i])
		}
	}
	return items
}

func pushChannelChipStyle(ch string) (s.Color, s.Color) {
	bg, fg := s.Palette.SurfaceHover, s.Palette.TextMuted
	if strings.Contains(ch, "✓") {
		return s.Palette.Success.Alpha(0.12), s.Palette.Success
	}
	if strings.Contains(ch, "✗") {
		return s.Palette.Danger.Alpha(0.12), s.Palette.Danger
	}
	return bg, fg
}

func (a *app) recentPushCard() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Icon(svgFor("bell")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent))
			ui.Text("最近推送记录").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Text(func() string {
				n := 0
				for _, it := range a.logs.Get() {
					if it.Tag == "推送" {
						n++
					}
				}
				return fmt.Sprintf("共记录 %d 次（显示最近 8 次）", n)
			}).Style(small)
		})
		ui.Show(func() bool { return len(a.recentPushLogs(8)) == 0 }, func() {
			ui.Text("还没有推送记录。可点上方「发送模拟充满提醒」立即体验推送样式与投递结果。").Style(small)
		})
		ui.For(func() []LogItem { return a.recentPushLogs(8) }, func(it LogItem) int { return it.Seq }, func(it LogItem) {
			title, body := splitPushTitleBody(it.Msg)
			okColor := s.Palette.Success
			statusTxt := "投递成功"
			if !it.PushOK {
				okColor = s.Palette.Warning
				statusTxt = "部分/全部失败"
			}
			metaTxt := it.Time + " · " + statusTxt
			channels := append([]string(nil), it.Channels...)
			ui.Box().Style(s.Radius(10), s.Padding(10, 12), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Column().Style(s.Gap(5)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text(title).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold)))
						ui.Spacer()
						ui.Text(metaTxt).Style(s.Of(s.FontSize(11), s.TextColor(okColor)))
					})
					ui.Show(body != "", func() {
						ui.Text(body).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
					})
					ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
						for _, ch := range channels {
							c := ch
							bg, fg := pushChannelChipStyle(c)
							ui.Box().Style(s.Radius(6), s.Padding(2, 7), s.Background(bg)).Children(func() {
								ui.Text(c).Style(s.Of(s.FontSize(11), s.TextColor(fg)))
							})
						}
					})
				})
			})
		})
	})
}

func splitPushTitleBody(msg string) (string, string) {
	parts := strings.SplitN(msg, "\n", 2)
	title := strings.TrimSpace(parts[0])
	body := ""
	if len(parts) == 2 {
		body = strings.TrimSpace(parts[1])
	}
	return title, body
}

// ── 输入框按功能右侧「保存」：只写当前卡片的输入字段，不动其它卡草稿与已生效开关 ──

func (a *app) saveRuleInputs() {
	low, miles, canonicalCSV, errTxt := parsePushRuleInputs(a.pnLowPct.Peek(), a.pnMilestones.Peek())
	if errTxt != "" {
		a.pnSaveNote.Set(errTxt)
		return
	}
	c := loadSourcesConfig()
	c.Notify.Rules.LowPercent = low
	c.Notify.Rules.MilestoneCSV = canonicalCSV
	c.Watch.LowPercent = low
	c.Watch.Milestones = miles
	if err := c.Save(effectiveConfigPath()); err != nil {
		a.pnSaveNote.Set("保存失败: " + err.Error())
		return
	}
	csvParts := make([]string, 0, len(miles))
	for _, m := range miles {
		csvParts = append(csvParts, strconv.Itoa(m))
	}
	a.pnMilestones.Set(strings.Join(csvParts, ", "))
	a.pnSaveNote.Set("参数已保存生效 " + time.Now().Format("15:04:05"))
}

func parsePushRuleInputs(rawLow, rawMiles string) (int, []int, string, string) {
	low, err := strconv.Atoi(strings.TrimSpace(rawLow))
	if err != nil || low < 1 || low > 95 {
		return 0, nil, "", "保存失败：低电量提醒阈值需为 1~95 的整数"
	}
	rm := strings.TrimSpace(rawMiles)
	miles := core.ParseMilestoneCSV(rm)
	if len(miles) == 0 {
		if rm == "" {
			miles = []int{80, 90, 100}
		} else {
			return 0, nil, "", "保存失败：里程碑格式不对，请填写如 80, 90, 100（1~100 的数字）"
		}
	}
	parts := make([]string, 0, len(miles))
	for _, m := range miles {
		parts = append(parts, strconv.Itoa(m))
	}
	return low, miles, strings.Join(parts, ","), ""
}

func (a *app) saveDingInputs() {
	c := loadSourcesConfig()
	c.Notify.DingTalkWebhook = strings.TrimSpace(a.pnDingHook.Peek())
	c.Notify.DingTalkSecret = strings.TrimSpace(a.pnDingSecret.Peek())
	if err := c.Save(effectiveConfigPath()); err != nil {
		a.pnDingNote.Set("保存失败: " + err.Error())
		return
	}
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
	a.pnDingNote.Set("钉钉配置已保存 " + time.Now().Format("15:04:05"))
}

func (a *app) saveWeComInputs() {
	c := loadSourcesConfig()
	c.Notify.WeComWebhook = strings.TrimSpace(a.pnWeComHook.Peek())
	if err := c.Save(effectiveConfigPath()); err != nil {
		a.pnWeComNote.Set("保存失败: " + err.Error())
		return
	}
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
	a.pnWeComNote.Set("企业微信配置已保存 " + time.Now().Format("15:04:05"))
}

func (a *app) saveBarkInputs() {
	c := loadSourcesConfig()
	c.Notify.BarkURL = strings.TrimSpace(a.pnBarkURL.Peek())
	if err := c.Save(effectiveConfigPath()); err != nil {
		a.pnBarkNote.Set("保存失败: " + err.Error())
		return
	}
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
	a.pnBarkNote.Set("Bark 配置已保存 " + time.Now().Format("15:04:05"))
}

// ── 开关即点即生效：只改对应单个键立即落盘，绝不把输入框草稿带进去 ──

func (a *app) persistConfigNow(mutate func(c *config.Config), doneMsg *ui.Signal[string], okPrefix string) bool {
	c := loadSourcesConfig()
	mutate(c)
	if err := c.Save(effectiveConfigPath()); err != nil {
		if doneMsg != nil {
			doneMsg.Set("自动保存失败: " + err.Error())
		}
		return false
	}
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
	if doneMsg != nil {
		doneMsg.Set(okPrefix + " " + time.Now().Format("15:04:05"))
	}
	return true
}

func (a *app) autoSaveLocalNotify(v bool) {
	a.persistConfigNow(func(c *config.Config) { c.Notify.LocalEnabled = v }, a.pnAllNote, "本机推送开关已自动生效 ·")
}

func (a *app) autoSaveRuleSwitch(which string, v bool) {
	a.persistConfigNow(func(c *config.Config) {
		switch which {
		case "start":
			c.Notify.Rules.Start = config.BoolPtr(v)
		case "end":
			c.Notify.Rules.End = config.BoolPtr(v)
		case "milestones":
			c.Notify.Rules.Milestones = config.BoolPtr(v)
		case "low":
			c.Notify.Rules.Low = config.BoolPtr(v)
		case "ride":
			c.Watch.RideEnabled = config.BoolPtr(v)
		}
	}, a.pnSaveNote, "开关已自动生效")
}

// autoSaveTailgSwitch 台铃开关在推送页或台铃策略页任一处切换，两边草稿与配置文件同步一致。
func (a *app) autoSaveTailgSwitch(start bool, v bool, from string) {
	key := "notify_full"
	if start {
		key = "notify_start"
	}
	msg := a.tgSaveNote
	if from == "推送页" {
		msg = a.pnSaveNote
	}
	a.persistConfigNow(func(c *config.Config) {
		c.Src("tailg")[key] = v
	}, msg, "开关已自动生效")
	if start {
		if a.pnTgStart != nil {
			a.pnTgStart.Set(v)
		}
		if a.tgStrat != nil {
			a.tgStrat.NotifyStart.Set(v)
		}
	} else {
		if a.pnTgFull != nil {
			a.pnTgFull.Set(v)
		}
		if a.tgStrat != nil {
			a.tgStrat.NotifyFull.Set(v)
		}
	}
}

func (a *app) savePushChannels() {
	low, err := strconv.Atoi(strings.TrimSpace(a.pnLowPct.Peek()))
	if err != nil || low < 1 || low > 95 {
		a.pnSaveNote.Set("保存失败：低电量提醒阈值需为 1~95 的整数")
		return
	}
	rawMiles := strings.TrimSpace(a.pnMilestones.Peek())
	miles := core.ParseMilestoneCSV(rawMiles)
	if len(miles) == 0 {
		if rawMiles == "" {
			miles = []int{80, 90, 100}
		} else {
			a.pnSaveNote.Set("保存失败：里程碑格式不对，请填写如 80, 90, 100（1~100 的数字）")
			return
		}
	}
	csvParts := make([]string, 0, len(miles))
	for _, m := range miles {
		csvParts = append(csvParts, strconv.Itoa(m))
	}
	canonicalCSV := strings.Join(csvParts, ",")

	c := loadSourcesConfig()
	c.Notify.DingTalkWebhook = strings.TrimSpace(a.pnDingHook.Peek())
	c.Notify.DingTalkSecret = strings.TrimSpace(a.pnDingSecret.Peek())
	c.Notify.WeComWebhook = strings.TrimSpace(a.pnWeComHook.Peek())
	c.Notify.BarkURL = strings.TrimSpace(a.pnBarkURL.Peek())
	c.Notify.LocalEnabled = a.notifyOn.Peek()
	c.Notify.Rules = config.NotifyRules{
		Start:        config.BoolPtr(a.pnRuleStart.Peek()),
		End:          config.BoolPtr(a.pnRuleEnd.Peek()),
		Milestones:   config.BoolPtr(a.pnRuleMile.Peek()),
		Low:          config.BoolPtr(a.pnRuleLow.Peek()),
		LowPercent:   low,
		MilestoneCSV: canonicalCSV,
	}
	// 同步旧 Watch 字段，保证 CLI/设置页读到的阈值一致
	c.Watch.LowPercent = low
	c.Watch.Milestones = miles
	c.Src("tailg")["notify_start"] = a.pnTgStart.Peek()
	c.Src("tailg")["notify_full"] = a.pnTgFull.Peek()

	if err := c.Save(effectiveConfigPath()); err != nil {
		a.pnSaveNote.Set("保存失败: " + err.Error())
		return
	}
	// 规范化输入框显示，并同步台铃策略草稿信号，避免切到台铃页看到旧值
	a.pnMilestones.Set(strings.Join(csvParts, ", "))
	if a.tgStrat != nil {
		a.tgStrat.NotifyStart.Set(a.pnTgStart.Peek())
		a.tgStrat.NotifyFull.Set(a.pnTgFull.Peek())
	}
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
	a.pnSaveNote.Set("已保存并生效（规则与推送渠道已同步给界面和后台守护）")
}

func (a *app) sendSimulatedPush(full bool) {
	low := 20
	if a.pnLowPct != nil {
		if v, err := strconv.Atoi(strings.TrimSpace(a.pnLowPct.Peek())); err == nil && v >= 1 && v <= 95 {
			low = v
		}
	}
	sn := a.snap.Peek()
	name := a.batteryAliasFor(sn.XBatteryNo)
	if name == "" {
		name = "小哈锂电 6445"
	}
	volt := sn.XVolt
	if volt <= 0 {
		volt = 65.86
	}
	var msg string
	if full {
		msg = core.FormatMilestoneNotice(core.AlertSample{
			Name: name, Volt: volt, SOC: 100, Current: 4.1, ChargeStat: 1, Charging: true,
			Remain: "45.0Ah", Endurance: "96km", CapacityAh: 45,
		}, 100, 68)
	} else {
		soc := float64(low - 5)
		if soc < 3 {
			soc = float64(low)
		}
		msg = core.FormatLowNotice(core.AlertSample{
			Name: name, Volt: 58.42, SOC: soc, Current: 0, ChargeStat: 0, Charging: false,
			Remain: fmt.Sprintf("%.1fAh", 45*soc/100), Endurance: "12km",
		}, low)
	}
	a.pnAllNote.Set("已触发模拟提醒推送，正在投递到已配置渠道，结果见下方「最近推送记录」…")
	a.pushAlert(msg)
}

// testAllPushChannels 并发测试当前草稿里所有已填的远程渠道和已开启的本机渠道，并写合并日志。
func (a *app) testAllPushChannels() {
	dingHook, dingSec := strings.TrimSpace(a.pnDingHook.Peek()), strings.TrimSpace(a.pnDingSecret.Peek())
	wecomHook, barkURL := strings.TrimSpace(a.pnWeComHook.Peek()), strings.TrimSpace(a.pnBarkURL.Peek())
	localOn := a.notifyOn.Peek()

	type target struct {
		kind, name string
		note       *ui.Signal[string]
	}
	tgs := []target{}
	if dingHook != "" {
		tgs = append(tgs, target{"ding", "钉钉", a.pnDingNote})
	}
	if wecomHook != "" {
		tgs = append(tgs, target{"wecom", "企业微信", a.pnWeComNote})
	}
	if barkURL != "" {
		tgs = append(tgs, target{"bark", "Bark", a.pnBarkNote})
	}
	if len(tgs) == 0 && !localOn {
		a.pnAllNote.Set("还没有可测渠道：请先填一个远程地址或开启本机推送")
		return
	}
	uctx := ui.Current()
	a.pnAllNote.Set("正在一键测试所有已填渠道…")
	for _, t := range tgs {
		t.note.Set("正在测试…")
	}
	msg := "【电池推送测试】一键通道测试\n渠道配置读取正常，这条消息用于确认各端排版与接收是否正常。"
	go func() {
		res := make([]string, 0, len(tgs)+1)
		okAll := true
		var mu sync.Mutex
		var wg sync.WaitGroup
		for _, t := range tgs {
			tt := t
			wg.Add(1)
			go func() {
				defer wg.Done()
				var err error
				switch tt.kind {
				case "ding":
					err = notify.DingTalk(msg, dingHook, dingSec)
				case "wecom":
					err = notify.WeCom(msg, wecomHook)
				default:
					err = notify.Bark(msg, barkURL)
				}
				seg := tt.name + " ✓"
				noteTxt := "测试成功 ✓"
				if err != nil {
					seg = tt.name + " ✗(" + shortChannelErr(err) + ")"
					noteTxt = "测试失败: " + redactSensitiveText(err.Error())
				}
				mu.Lock()
				if err != nil {
					okAll = false
				}
				res = append(res, seg)
				mu.Unlock()
				uctx.Post(func() { tt.note.Set(noteTxt) })
			}()
		}
		wg.Wait()
		if localOn {
			title, body := notify.SplitTitleBody(msg)
			if mygoNotifSupported() {
				if err := newLocalNotification(title, body); err == nil {
					res = append(res, "本机 ✓")
				} else {
					res = append(res, "本机 ✗("+shortChannelErr(err)+")")
					okAll = false
				}
			}
		}
		summary := "一键测试完成：" + strings.Join(res, " · ")
		uctx.Post(func() {
			a.pnAllNote.Set(summary)
			a.logPush("推送通道一键测试", res, okAll)
		})
	}()
}

func (a *app) testPushChannel(kind string) {
	dingHook := strings.TrimSpace(a.pnDingHook.Peek())
	dingSec := strings.TrimSpace(a.pnDingSecret.Peek())
	wecomHook := strings.TrimSpace(a.pnWeComHook.Peek())
	barkURL := strings.TrimSpace(a.pnBarkURL.Peek())

	uctx := ui.Current()
	note := a.pnBarkNote
	switch kind {
	case "ding":
		if dingHook == "" {
			a.pnDingNote.Set("请先填 Webhook 地址再测试")
			return
		}
		note = a.pnDingNote
	case "wecom":
		if wecomHook == "" {
			a.pnWeComNote.Set("请先填 Webhook 地址再测试")
			return
		}
		note = a.pnWeComNote
	default:
		if barkURL == "" {
			a.pnBarkNote.Set("请先填 Bark 地址再测试")
			return
		}
	}
	note.Set("正在发送测试…")
	msg := "【电池推送测试】通道配置正常\n电压示例：65.86 V · 电量示例：53%\n这是一条测试消息，用于确认推送通道能正常收到。"
	go func() {
		var err error
		switch kind {
		case "ding":
			err = notify.DingTalk(msg, dingHook, dingSec)
		case "wecom":
			err = notify.WeCom(msg, wecomHook)
		default:
			err = notify.Bark(msg, barkURL)
		}
		out := "测试成功 ✓"
		if err != nil {
			out = "测试失败: " + redactSensitiveText(err.Error())
		}
		uctx.Post(func() {
			note.Set(out)
			chName := map[string]string{"ding": "钉钉", "wecom": "企业微信", "bark": "Bark"}[kind]
			seg := chName + " ✓"
			if err != nil {
				seg = chName + " ✗(" + shortChannelErr(err) + ")"
			}
			a.logPush("推送通道测试（"+chName+"）", []string{seg}, err == nil)
		})
	}()
}
