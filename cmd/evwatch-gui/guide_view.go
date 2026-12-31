package main

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/autostart"
	"evwatch/internal/charginglive"
	"evwatch/internal/config"
	"evwatch/internal/ioskeepalive"
	"evwatch/internal/smsbridge"
)

// 新手引导：实时检测配置完成状态的四步互动清单 + 常见问题，可一键跳到对应页面操作。

type guideStepStatus struct {
	Done   bool
	Detail string
}

func stepBadge(st guideStepStatus) (string, s.Color) {
	if st.Done {
		return "已完成 ✓", s.Palette.Success
	}
	return "待设置", s.Palette.Warning
}

func configuredBMSSources(c *config.Config) []string {
	var out []string
	if c.Str("xiaoha", "token") != "" || c.Str("xiaoha", "ticket") != "" {
		out = append(out, "小哈")
	}
	if config.HasAccountCredential("sczx", c.Src("sczx")) || c.Str("sczx", "token") != "" {
		out = append(out, "闪充智行")
	}
	if config.HasAccountCredential("tailg", c.Src("tailg")) || c.Str("tailg", "token") != "" {
		out = append(out, "台铃")
	}
	return out
}

func (a *app) guideStepInfos() [4]guideStepStatus {
	_ = a.srcVersion.Get() // 跳转/保存后回来刷新状态
	c := loadSourcesConfig()
	c.NormalizeBatteryAccounts()

	// 1. 登录账号：任一电池来源（小哈 / 闪充智行 / 台铃）已登录即可；充电平台按需登录
	bmsNames := configuredBMSSources(c)
	bmsOK := len(bmsNames) > 0
	chargeLogins := 0
	for _, p := range []string{"tower", "pile", "huiming", "chargeland", "lfcharge"} {
		if config.HasAccountCredential(p, c.Src(p)) {
			chargeLogins++
		}
	}
	bmsText := "未配置"
	if bmsOK {
		bmsText = strings.Join(bmsNames, "、")
	}
	s1 := guideStepStatus{
		Done:   bmsOK && chargeLogins > 0,
		Detail: fmt.Sprintf("已登录电池来源：%s · 已登录充电平台：%d 个（铁塔/麦希充/荟铭/充电啦/雷风）", bmsText, chargeLogins),
	}
	if !bmsOK {
		s1.Detail = "尚未登录任何电池来源（小哈 / 闪充智行 / 台铃 任选其一即可）；充电平台已登录 " + fmt.Sprint(chargeLogins) + " 个"
	}

	// 2. 电池绑定充电账号
	battN := len(c.Batteries)
	boundN := 0
	for _, b := range c.Batteries {
		if len(b.AccountIDs) > 0 {
			boundN++
		}
	}
	s2 := guideStepStatus{
		Done:   battN > 0 && boundN > 0,
		Detail: fmt.Sprintf("已配置 %d 块电池，其中 %d 块绑定了充电账号", battN, boundN),
	}

	// 3. 验证码自动续签通道
	var s3 guideStepStatus
	if runtime.GOOS == "android" {
		// 安卓看本地直读条件：是否已启动（启动时已知权限状态放 smsStatus；这里读配置文件中的自动续签开关作参考）
		ready := a.smsReady.Get()
		s3 = guideStepStatus{
			Done:   ready,
			Detail: "安卓直接在本机读短信（" + map[bool]string{true: "已检测到权限就绪", false: "尚未检测到权限，点下方按钮去开启"}[ready] + "）",
		}
	} else {
		s3 = guideStepStatus{
			Done:   c.CodeRelay.NtfyTopic != "" || c.CodeRelay.NtfyServer != "",
			Detail: "用 iPhone 快捷指令 POST 到公网地址，电脑只在等码时拉取（平时零连接）",
		}
	}

	// 4. 推送通道
	nc := c.Notify
	chN := 0
	var names []string
	if nc.LocalEnabled {
		chN++
		names = append(names, "本机")
	}
	if strings.TrimSpace(nc.DingTalkWebhook) != "" {
		chN++
		names = append(names, "钉钉")
	}
	if strings.TrimSpace(nc.WeComWebhook) != "" {
		chN++
		names = append(names, "企微")
	}
	if strings.TrimSpace(nc.BarkURL) != "" {
		chN++
		names = append(names, "Bark")
	}
	s4 := guideStepStatus{
		Done:   chN > 0,
		Detail: fmt.Sprintf("已启用 %d 个推送通道（%s）", chN, strings.Join(names, "、")),
	}
	if s4.Detail == "已启用 0 个推送通道（）" {
		s4.Detail = "还没启用任何推送通道（建议至少开本机推送）"
	}
	return [4]guideStepStatus{s1, s2, s3, s4}
}

var guidePermPolling atomic.Bool

func (a *app) openGuide() {
	if a.tab != nil && !a.guideOpen.Peek() && a.isCurrentTabDirty() {
		if a.drawerOpen != nil {
			a.drawerOpen.Set(false)
		}
		a.pendingTab = -1
		a.pendingGuide = true
		a.unsavedWarn.Set(fmt.Sprintf("当前「%s」有未保存的更改，请先「保存并应用」或「放弃」后再返回引导。", tabLabels[a.tab.Peek()]))
		return
	}
	a.openGuideForce()
}

func (a *app) openGuideForce() {
	a.pendingGuide = false
	a.pendingTab = -1
	a.unsavedWarn.Set("")
	a.guideReturnBanner.Set(false)
	a.guideOpen.Set(true)
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
	a.refreshGuidePermissions()
	if (runtime.GOOS == "ios" || runtime.GOOS == "android") && guidePermPolling.CompareAndSwap(false, true) {
		go func() {
			defer guidePermPolling.Store(false)
			tk := time.NewTicker(1500 * time.Millisecond)
			defer tk.Stop()
			for range tk.C {
				if !a.guideOpen.Peek() {
					return
				}
				a.refreshGuidePermissions()
			}
		}()
	}
}

func (a *app) jumpFromGuide(target string) {
	a.guideReturnBanner.Set(true)
	a.guideOpen.Set(false)
	a.selectTab(tabIndex(target))
}

func (a *app) guideReturnBar() {
	ui.Show(func() bool {
		return a.guideReturnBanner != nil && a.guideReturnBanner.Get() && !a.guideOpen.Get()
	}, func() {
		ui.Row().Style(s.Width(s.Fill), s.Padding(6, 12), s.Gap(8), s.Align(s.Center), s.Background(s.Palette.Accent.Alpha(0.10)), s.BorderWidth(1), s.BorderColor(s.Palette.Accent.Alpha(0.28))).Children(func() {
			ui.Text("配置完成后可一键返回引导").Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.Accent)))
			ui.Spacer()
			ui.PrimaryButton("← 返回引导").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(a.openGuide)
			ui.Button("关闭").Style(s.Height(26), s.FontSize(11), s.Padding(0, 8)).OnClick(func() {
				a.guideReturnBanner.Set(false)
			})
		})
	})
}

func (a *app) ensureGuidePermSignals() {
	if a.guideNotifOK == nil {
		a.guideNotifOK = ui.NewSignal(false)
	}
	if a.guideLocAlways == nil {
		a.guideLocAlways = ui.NewSignal(false)
	}
	if a.guideBatteryOptOK == nil {
		a.guideBatteryOptOK = ui.NewSignal(false)
	}
	if a.guideSmsNotifOK == nil {
		a.guideSmsNotifOK = ui.NewSignal(false)
	}
}

func (a *app) refreshGuidePermissions() {
	a.ensureGuidePermSignals()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		var notifOK, locAlways, battOpt, smsNotif bool
		switch runtime.GOOS {
		case "ios":
			if st, err := charginglive.GetStatus(ctx); err == nil {
				notifOK = st.Granted
			}
			if st, err := ioskeepalive.GetStatus(ctx); err == nil {
				locAlways = st.Always
			}
		case "android":
			if st, err := charginglive.GetStatus(ctx); err == nil {
				notifOK = st.Granted
			}
			if st, err := smsbridge.QueryStatus(ctx); err == nil {
				battOpt = st.BatteryOpt
				smsNotif = st.NotifAccess || st.Granted
			}
		default:
			return
		}
		apply := func() {
			a.guideNotifOK.Set(notifOK)
			a.guideLocAlways.Set(locAlways)
			a.guideBatteryOptOK.Set(battOpt)
			a.guideSmsNotifOK.Set(smsNotif)
		}
		if a.win != nil {
			a.win.Update(apply)
		} else {
			apply()
		}
	}()
}

func (a *app) guideView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.Width(s.Fill), s.MaxWidth(780), s.Padding(16, 16, 24, 28)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("新手引导 · 四步上手").Style(cardTitle)
				ui.Spacer()
				ui.PrimaryButton("完成，开始使用").OnClick(func() {
					a.guideReturnBanner.Set(false)
					a.guideOpen.Set(false)
				})
			})
			ui.Text("实时检查当前配置进度，缺哪步点按钮跳转。").Style(muted)
			ui.Text(func() string {
				st := a.guideStepInfos()
				done := 0
				for _, s := range st {
					if s.Done {
						done++
					}
				}
				return fmt.Sprintf("当前进度：已完成 %d / 4 步", done)
			}).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent)))

			// 本机推荐开关与权限（放在最前，无需跳去别的页面就能直接开启）
			a.guidePermissionsCard()

			ui.Dynamic(func() {
				infos := a.guideStepInfos()
				steps := []struct {
					title, desc, btn string
					target           string
				}{
					{"第 1 步 · 登录平台账号", "从电池来源（小哈智电 / 闪充智行 / 台铃）中登录你要监测的平台；铁塔/麦希充/荟铭/充电啦/雷风按需登录。", "去登录中心", "登录中心"},
					{"第 2 步 · 绑定电池与充电账号", "给电池起别名并勾选它会用到的充电平台账号（可多选）。", "去数据源绑定", "数据源"},
					{"第 3 步 · 验证码自动续签", "", "", ""},
					{"第 4 步 · 配置推送通知", "充电开始/停止/里程碑/低电量时自动推送。", "更多推送通道", "推送通知"},
				}
				for i, sp := range steps {
					info := infos[i]
					title, desc, btn, target := sp.title, sp.desc, sp.btn, sp.target
					ui.Column().Style(cardStyle).Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(title).Style(s.FontWeight(s.Bold))
							ui.Spacer()
							btxt, col := stepBadge(info)
							ui.Text(btxt).Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(col), s.NoWrap(true)))
						})
						if i == 2 {
							if runtime.GOOS == "android" {
								ui.Text("开启「通知使用权」或短信权限，本机直读验证码。").Style(muted)
								ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
									ui.Button("去开启通知使用权").OnClick(func() {
										go func() {
											ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
											defer cancel()
											if err := smsbridge.OpenNotificationSettings(ctx); err != nil {
												_ = smsbridge.OpenSettings(ctx)
											}
										}()
									})
									ui.Button("申请短信权限").OnClick(func() {
										go func() {
											ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
											defer cancel()
											_, _ = smsbridge.RequestPermission(ctx)
											a.refreshGuidePermissions()
										}()
									})
								})
							} else {
								ui.Text("通过 iPhone 快捷指令推送到公网信箱，仅在等码时拉取。").Style(muted)
								ui.Text(func() string { return a.displayNtfyPushURL(a.privacyOn.Get()) }).Style(small)
								ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
									ui.Button("复制公网推送地址").OnClick(func() {
										mygo.Clipboard.WriteText(a.displayNtfyPushURL(false))
										a.relayNote.Set("已复制公网推送地址，去 iPhone 快捷指令粘贴")
									})
									ui.Link("添加快捷指令（iCloud）", iphoneShortcutURL).Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Accent)))
								})
							}
							ui.Text(info.Detail).Style(small)
						} else if i == 3 {
							ui.Text(desc).Style(muted)
							ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
								ui.Switch(a.notifyOn, "启用本机推送通知（推荐）").OnChange(func() {
									a.autoSaveLocalNotify(a.notifyOn.Peek())
									a.srcVersion.Set(a.srcVersion.Peek() + 1)
								})
								ui.Spacer()
								ui.Button(btn).Style(s.Height(28), s.FontSize(12), s.Padding(0, 10)).OnClick(func() {
									a.jumpFromGuide(target)
								})
							})
							ui.Text(info.Detail).Style(small)
						} else {
							ui.Text(desc).Style(muted)
							ui.Text(info.Detail).Style(small)
							ui.Button(btn).OnClick(func() {
								a.jumpFromGuide(target)
							})
						}
					})
				}
			})

			// 常见问题
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("常见问题速查").Style(s.FontWeight(s.Bold))
				qas := [][2]string{
					{"为什么电量十几分钟才变一次？", "BMS 静置时约 22 分钟上报一次，充放电时更密。"},
					{"推送没收到怎么查？", "点对应通道「发送测试」，再看「日志 → 只看推送记录」。"},
					{"更多说明与排查", "详见仓库 docs/使用说明与排查.md。"},
				}
				for _, qa := range qas {
					ui.Column().Style(s.Gap(2)).Children(func() {
						ui.Text("Q："+qa[0]).Style(s.FontSize(13), s.FontWeight(s.Bold))
						ui.Text(qa[1]).Style(small)
					})
				}
			})
		})
	})
}

// guidePermissionItem 描述一项平台权限及其就地操作/跳转入口。
type guidePermissionItem struct {
	Name    string
	Why     string
	Btn     string
	Target  string
	Done    bool
	OnClick func()
	Custom  func() // 若非空，则在行内直接渲染推荐开关或操作控件
}

func guidePlatformName(goos string) string {
	switch goos {
	case "ios":
		return "iOS"
	case "android":
		return "Android"
	case "darwin":
		return "macOS"
	case "windows":
		return "Windows"
	default:
		return goos
	}
}

func (a *app) guidePlatformPermissions(goos string) []guidePermissionItem {
	a.ensureGuidePermSignals()
	c := loadSourcesConfig()
	switch goos {
	case "ios":
		kaOn := a.iosKeepAliveOn != nil && a.iosKeepAliveOn.Get()
		return []guidePermissionItem{
			{
				Name: "本机通知 & 灵动岛（推荐）",
				Why:  "接收充满/停充/低电量提醒，并启用锁屏实时活动与灵动岛。",
				Done: a.guideNotifOK.Get() || (runtime.GOOS != "ios" && c.Notify.LocalEnabled),
				Custom: func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Switch(a.notifyOn, "本机推送").OnChange(func() {
							a.autoSaveLocalNotify(a.notifyOn.Peek())
							a.srcVersion.Set(a.srcVersion.Peek() + 1)
						})
						ui.Button("请求通知权限").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
							go func() {
								ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
								defer cancel()
								st, err := charginglive.RequestPermission(ctx)
								if err == nil && a.win != nil {
									a.win.Update(func() {
										a.guideNotifOK.Set(st.Granted)
									})
								}
								a.refreshGuidePermissions()
							}()
						})
						ui.Button("去系统设置").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
							go func() {
								ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
								defer cancel()
								_ = charginglive.OpenSettings(ctx)
							}()
						})
					})
				},
			},
			{
				Name: "后台保活（推荐开启）",
				Why:  "保持 App 后台运行以便持续监测充电与刷新提醒。",
				Done: kaOn,
				Custom: func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Switch(a.iosKeepAliveOn, "后台保活").OnChange(func() {
							want := a.iosKeepAliveOn.Peek()
							mode := a.iosKeepAliveMode.Peek()
							go a.applyIOSKeepAlive(want, mode, true)
						})
						ui.Button(func() string {
							if a.iosKeepAliveMode.Get() == ioskeepalive.ModeAudio {
								return "方式：静音音频"
							}
							return "方式：低功耗定位"
						}).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
							next := ioskeepalive.ModeAudio
							if a.iosKeepAliveMode.Peek() == ioskeepalive.ModeAudio {
								next = ioskeepalive.ModeLocation
							}
							a.iosKeepAliveMode.Set(next)
							if a.iosKeepAliveOn.Peek() {
								go a.applyIOSKeepAlive(true, next, true)
							} else {
								cfg := loadSourcesConfig()
								cfg.Watch.IOSKeepAliveMode = next
								_ = cfg.Save(effectiveConfigPath())
							}
						})
					})
					ui.Show(func() bool { return a.iosKeepAliveNote.Get() != "" }, func() {
						ui.Text(a.iosKeepAliveNote).Style(small)
					})
				},
			},
			{
				Name: "后台定位（选「始终」）",
				Why:  "使用低功耗定位保活时，系统定位需选「始终」。",
				Btn:  "去系统设置",
				Done: a.guideLocAlways.Get(),
				OnClick: func() {
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						_ = ioskeepalive.OpenSettings(ctx)
					}()
				},
			},
			{Name: "桌面 / 锁屏小组件", Why: "长按桌面添加「电池状态 · 自选」（支持多选 1–3 块电池）。", Done: len(c.Batteries) > 0},
		}
	case "android":
		return []guidePermissionItem{
			{
				Name: "通知 & 实时活动 / 流体云 / 超级岛（推荐）",
				Why:  "用于电量提醒与 ColorOS 流体云、HyperOS 超级岛、Android 16 实时活动。",
				Done: a.guideNotifOK.Get() || (runtime.GOOS != "android" && c.Notify.LocalEnabled),
				Custom: func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Switch(a.notifyOn, "本机推送").OnChange(func() {
							a.autoSaveLocalNotify(a.notifyOn.Peek())
							a.srcVersion.Set(a.srcVersion.Peek() + 1)
						})
						ui.Button("去开启实时活动").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
							go func() {
								ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
								defer cancel()
								_ = charginglive.OpenSettings(ctx)
							}()
						})
					})
				},
			},
			{
				Name: "通知使用权 / 短信读取（自动续签）",
				Why:  "用于本机读取验证码自动续签。",
				Done: a.guideSmsNotifOK.Get() || a.smsReady.Get(),
				Custom: func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Button("去开启通知使用权").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
							go func() {
								ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
								defer cancel()
								if err := smsbridge.OpenNotificationSettings(ctx); err != nil {
									_ = smsbridge.OpenSettings(ctx)
								}
							}()
						})
						ui.Button("申请短信权限").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
							go func() {
								ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
								defer cancel()
								_, _ = smsbridge.RequestPermission(ctx)
								a.refreshGuidePermissions()
							}()
						})
					})
				},
			},
			{
				Name: "电池优化白名单（推荐开启）",
				Why:  "避免系统休眠杀后台影响自动停充与小组件刷新。",
				Btn:  "一键加入白名单",
				Done: a.guideBatteryOptOK.Get(),
				OnClick: func() {
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						if _, err := smsbridge.RequestBatteryWhitelist(ctx); err != nil {
							_ = smsbridge.OpenAppDetails(ctx)
						}
					}()
				},
			},
			{
				Name: "自启动 / 后台运行",
				Why:  "在系统应用管理中允许自启动与后台运行。",
				Btn:  "去系统设置",
				OnClick: func() {
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
						defer cancel()
						if _, err := smsbridge.OpenAutostart(ctx); err != nil {
							_ = smsbridge.OpenAppDetails(ctx)
						}
					}()
				},
			},
			{Name: "后台锁定（防清理）", Why: "从底部上划进入多任务 → 点 evwatch 右上角菜单 → 锁定。"},
			{Name: "桌面小组件", Why: "ColorOS：卡片中心 → 插件；HyperOS：安卓小部件。", Done: len(c.Batteries) > 0},
		}
	case "darwin":
		svcOK := runtime.GOOS == "darwin" && autostart.ServiceInstalled()
		guiOK := runtime.GOOS == "darwin" && autostart.GUIInstalled()
		return []guidePermissionItem{
			{
				Name: "本机推送通知（推荐开启）",
				Why:  "在系统设置中允许 evwatch 通知提醒。",
				Done: c.Notify.LocalEnabled,
				Custom: func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Switch(a.notifyOn, "本机推送").OnChange(func() {
							a.autoSaveLocalNotify(a.notifyOn.Peek())
							a.srcVersion.Set(a.srcVersion.Peek() + 1)
						})
					})
				},
			},
			{
				Name: "系统守护服务（推荐）",
				Why:  "开机后在登录界面阶段即可后台监测与推送。",
				Done: svcOK,
				Custom: func() {
					ui.Button(func() string {
						_ = a.svcNote.Get()
						if autostart.ServiceInstalled() {
							return "服务模式：已开启（点击关闭）"
						}
						return "服务模式：未开启（点击开启）"
					}).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
						a.toggleSystemService(ui.Current())
					})
				},
			},
			{
				Name: "开机自启 / 登录项",
				Why:  "登录后自动打开界面。",
				Done: guiOK || svcOK,
				Custom: func() {
					ui.Button(func() string {
						_ = a.note.Get()
						if autostart.GUIInstalled() {
							return "登录后自启：已开启（点击关闭）"
						}
						return "登录后自启：未开启（点击开启）"
					}).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(a.toggleAutostart)
				},
			},
		}
	case "windows":
		winDaemon := runtime.GOOS == "windows" && autostart.WindowsDaemonInstalled()
		winGUI := runtime.GOOS == "windows" && autostart.GUIInstalled()
		return []guidePermissionItem{
			{
				Name: "本机推送通知（推荐开启）",
				Why:  "在「设置 → 系统 → 通知」允许 evwatch 发送提醒。",
				Done: c.Notify.LocalEnabled,
				Custom: func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Switch(a.notifyOn, "本机推送").OnChange(func() {
							a.autoSaveLocalNotify(a.notifyOn.Peek())
							a.srcVersion.Set(a.srcVersion.Peek() + 1)
						})
					})
				},
			},
			{
				Name: "后台守护自启（推荐）",
				Why:  "无窗口常驻后台监测与推送。",
				Done: winDaemon,
				Custom: func() {
					ui.Button(func() string {
						if a.svcIsOn.Get() {
							return "后台守护：已开启（点击关闭）"
						}
						return "后台守护：未开启（点击开启）"
					}).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
						a.toggleSystemService(ui.Current())
					})
				},
			},
			{
				Name: "登录后自启界面",
				Why:  "登录后自动打开界面。",
				Done: winGUI,
				Custom: func() {
					ui.Button(func() string {
						_ = a.note.Get()
						if autostart.GUIInstalled() {
							return "登录后自启：已开启（点击关闭）"
						}
						return "登录后自启：未开启（点击开启）"
					}).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(a.toggleAutostart)
				},
			},
		}
	default:
		return []guidePermissionItem{
			{Name: "后台运行与通知", Why: "确保进程可在后台持续轮询并允许发送通知。", Btn: "去设置查看", Target: "设置"},
		}
	}
}

func (a *app) guidePermissionsCard() {
	cur := runtime.GOOS
	if cur != "ios" && cur != "android" && cur != "darwin" && cur != "windows" {
		cur = "darwin"
	}
	a.ensureGuidePermSignals()
	a.guidePermOS = initStringSignal(a.guidePermOS, cur)
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Text("系统权限清单（" + guidePlatformName(runtime.GOOS) + " 当前平台）").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			if runtime.GOOS == "ios" || runtime.GOOS == "android" {
				ui.Button("重新检查").Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(a.refreshGuidePermissions)
			}
			ui.Text("切换查看各端").Style(small)
		})
		ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
			for _, osKey := range []string{"ios", "android", "darwin", "windows"} {
				k := osKey
				label := guidePlatformName(k)
				if k == runtime.GOOS {
					label += "（本机）"
				}
				ui.Dynamic(func() {
					if a.guidePermOS.Get() == k {
						ui.PrimaryButton(label).OnClick(func() { a.guidePermOS.Set(k) })
					} else {
						ui.Button(label).OnClick(func() { a.guidePermOS.Set(k) })
					}
				})
			}
		})
		ui.Dynamic(func() {
			sel := a.guidePermOS.Get()
			items := a.guidePlatformPermissions(sel)
			for _, it := range items {
				item := it
				ui.Column().Style(s.Gap(3), s.Padding(8, 10, 8, 10), s.Radius(10), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(item.Name).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold)))
						ui.Spacer()
						if sel == runtime.GOOS {
							if item.Done {
								ui.Text("已就绪 ✓").Style(s.Of(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Success), s.NoWrap(true)))
							} else {
								ui.Text("待检查").Style(s.Of(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Warning), s.NoWrap(true)))
							}
						}
					})
					ui.Text(item.Why).Style(small)
					if sel == runtime.GOOS {
						if item.Custom != nil {
							item.Custom()
						} else if item.Btn != "" && (item.OnClick != nil || item.Target != "") {
							ui.Row().Style(s.Padding(2, 0, 0, 0)).Children(func() {
								ui.Button(item.Btn).Style(s.Height(26), s.FontSize(11), s.Padding(0, 10)).OnClick(func() {
									if item.OnClick != nil {
										item.OnClick()
										return
									}
									a.jumpFromGuide(item.Target)
								})
							})
						}
					}
				})
			}
		})
	})
}

func initStringSignal(sig *ui.Signal[string], def string) *ui.Signal[string] {
	if sig != nil {
		return sig
	}
	return ui.NewSignal(def)
}

// showGuideBanner 首次未配任何电池来源且用户没关过时，在仪表盘顶部显示一条可关闭的引导提示。
func (a *app) showGuideBanner() bool {
	_ = a.srcVersion.Get()
	c := loadSourcesConfig()
	return len(configuredBMSSources(c)) == 0 && c.Str("ui", "guide_dismissed") != "1"
}

func (a *app) dismissGuideBanner() {
	c := loadSourcesConfig()
	c.Src("ui")["guide_dismissed"] = "1"
	_ = c.Save(effectiveConfigPath())
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
}
