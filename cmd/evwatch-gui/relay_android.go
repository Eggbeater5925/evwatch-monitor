//go:build android

package main

import (
	"context"
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/smsbridge"
	"evwatch/internal/smscode"
)

// Android 端验证码直读引导（多通道 + 保活）：
//   方式① 通知使用权（NotificationListenerService）：读系统短信 App 的通知，不用关「验证码安全保护」；
//   方式② 直接读短信（BroadcastReceiver + 8 秒收件箱轮询）：部分 ROM 需关闭「验证码安全保护」/允许通知类短信；
//   保活：电池优化白名单 + 品牌自启动/耗电管理跳转（含「允许受限制的设置」引导）。

func (a *app) initPlatformRelay() {
	a.smsStatus = ui.NewSignal("正在检查权限状态…")
	a.smsOtpGuide = ui.NewSignal("")
	a.smsKeepTip = ui.NewSignal("")
	a.smsDeduper = smscode.NewDeduper(5 * time.Minute)
	// 通知监听的事件（NotificationListenerService emit）从 App 启动就订阅，不要求先有短信权限
	if a.smsOff == nil {
		a.smsOff = smsbridge.OnSMS(func(text string) {
			if a.smsDeduper != nil && !a.smsDeduper.Accept(text) {
				return
			}
			if a.codeBroker != nil {
				_, _ = a.codeBroker.Push(text)
			}
		})
	}
}

func (a *app) refreshAndroidSMSStatus() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		st, err := smsbridge.QueryStatus(ctx)
		cancel()
		if a.win != nil {
			a.win.Update(func() {
				if err != nil {
					a.smsStatus.Set("读取状态失败: " + err.Error())
					return
				}
				yes := func(ok bool) string {
					if ok {
						return "已开启 ✓"
					}
					return "未开启"
				}
				yesPerm := func(ok bool) string {
					if ok {
						return "已授权 ✓"
					}
					return "未授权"
				}
				brandLine := ""
				if st.Model != "" {
					brandLine = st.Brand + " " + st.Model
				}
				summary := fmt.Sprintf("方式① 通知读取：%s\n方式② 短信权限：%s\n后台白名单：%s",
					yes(st.NotifAccess), yesPerm(st.Granted), yes(st.BatteryOpt))
				if brandLine != "" {
					summary += "（" + brandLine + "）"
				}
				a.smsStatus.Set(summary)
				a.smsReady.Set(st.NotifAccess || st.Granted)
				a.smsOtpGuide.Set(smsbridge.OTPGuide(st.Brand, st.Manufacturer))
				a.smsKeepTip.Set(smsbridge.KeepAliveTip(st.Brand, st.Manufacturer))
			})
		}
	}()
}

func (a *app) startPlatformRelay() {
	a.refreshAndroidSMSStatus()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	st, err := smsbridge.Start(ctx)
	cancel()
	if err == nil && st.Granted {
		a.startSMSInboxPoller()
	}
}

func (a *app) startSMSInboxPoller() {
	if a.smsInboxPolling {
		return
	}
	a.smsInboxPolling = true
	go a.smsInboxPollerLoop()
}

func (a *app) smsInboxPollerLoop() {
	t := time.NewTicker(8 * time.Second)
	defer t.Stop()
	for range t.C {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		texts, err := smsbridge.ReadInbox(ctx, time.Now().Add(-2*time.Minute).UnixMilli())
		cancel()
		if err != nil || a.codeBroker == nil {
			continue
		}
		for i := len(texts) - 1; i >= 0; i-- {
			txt := texts[i]
			if a.smsDeduper != nil && !a.smsDeduper.Accept(txt) {
				continue
			}
			_, _ = a.codeBroker.Push(txt)
		}
	}
}

func (a *app) refreshPlatformSettingsStatus() {
	a.refreshAndroidSMSStatus()
}

func (a *app) requestSMSPermission() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		_, err := smsbridge.RequestPermission(ctx)
		cancel()
		if a.win != nil {
			a.win.Update(func() {
				if err != nil {
					a.relayNote.Set("申请权限失败: " + err.Error())
				}
				a.startPlatformRelay()
			})
		}
	}()
}

func (a *app) openSMSNotifSettings() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = smsbridge.OpenNotificationSettings(ctx)
		cancel()
		if a.win != nil {
			a.win.Update(func() {
				a.relayNote.Set("在列表中勾选「evwatch」允许读取通知；返回后状态会自动刷新")
			})
		}
	}()
}

func (a *app) openBatteryWhitelist() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		opened, err := smsbridge.RequestBatteryWhitelist(ctx)
		cancel()
		if a.win != nil {
			a.win.Update(func() {
				if err != nil {
					a.relayNote.Set("跳转电池白名单失败: " + err.Error())
				} else if opened == "already" {
					a.relayNote.Set("已经在电池优化白名单里，无需重复设置")
				} else {
					a.relayNote.Set("请在系统弹窗/列表里选择「允许 / 不优化」")
				}
			})
		}
	}()
}

func (a *app) openAutostartPage() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		_, err := smsbridge.OpenAutostart(ctx)
		cancel()
		if a.win != nil {
			a.win.Update(func() {
				if err != nil {
					a.relayNote.Set("跳转自启动设置失败: " + err.Error())
				} else {
					a.relayNote.Set("请为 evwatch 打开自启动/后台运行权限（找不到入口时已跳应用详情）")
				}
			})
		}
	}()
}

func (a *app) openAppDetailsForRestricted() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = smsbridge.OpenAppDetails(ctx)
		cancel()
		if a.win != nil {
			a.win.Update(func() {
				a.relayNote.Set("若通知权限提示「受限制的设置」：点本页右上角 ⋮ →「允许受限制的设置」")
			})
		}
	}()
}

func (a *app) readInboxOnce() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		texts, err := smsbridge.ReadInbox(ctx, time.Now().Add(-10*time.Minute).UnixMilli())
		cancel()
		if a.win != nil {
			a.win.Update(func() {
				if err != nil {
					a.relayNote.Set("读收件箱失败（先确认方式②已授权）: " + err.Error())
					return
				}
				n := 0
				for _, t := range texts {
					if a.codeBroker != nil {
						if _, e := a.codeBroker.Push(t); e == nil {
							n++
						}
					}
				}
				a.relayNote.Set(fmt.Sprintf("收件箱查到 %d 条，其中 %d 条提取到验证码", len(texts), n))
			})
		}
	}()
}

func (a *app) reloginCodeSource() smscode.CodeSource {
	return smscode.LocalSource{Broker: a.codeBroker}
}

func (a *app) relaySettingsPanel() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("本机验证码自动读取").Style(s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Button("刷新状态").OnClick(a.refreshAndroidSMSStatus)
		})
		ui.Text("不用关闭系统的「验证码安全保护」也能用：优先开①通知读取，收系统短信 App 弹出的通知即可。").Style(small)
		ui.Text(a.smsStatus).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold)))
		ui.Show(func() bool { return a.relayNote.Get() != "" }, func() {
			ui.Text(a.relayNote).Style(small)
		})
		ui.Divider()

		// ① 通知读取（推荐）
		ui.Text("① 通知读取（推荐，不用关验证码保护）").Style(s.FontSize(14), s.FontWeight(s.Bold))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.PrimaryButton("去开启通知使用权").OnClick(a.openSMSNotifSettings)
			ui.Button("应用详情").OnClick(a.openAppDetailsForRestricted)
		})
		ui.Text("在列表勾选「evwatch」。若提示「受限制的设置」：点上面「应用详情」→ 右上角 ⋮ →「允许受限制的设置」。").Style(small)
		ui.Divider()

		// ② 直接读短信（可选）
		ui.Text("② 直接读短信（可选，部分机型需放开验证码限制）").Style(s.FontSize(14), s.FontWeight(s.Bold))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button("申请短信权限").OnClick(a.requestSMSPermission)
			ui.Button("去短信权限设置").OnClick(a.openSMSSettings)
		})
		ui.Text(a.smsOtpGuide).Style(small)
		ui.Row().Style(s.Gap(8)).Children(func() {
			ui.Button("立即读一次收件箱").OnClick(a.readInboxOnce)
		})
		ui.Divider()

		// ③ 保活
		ui.Text("③ 息屏后台保活（防充电中途掉线漏码）").Style(s.FontSize(14), s.FontWeight(s.Bold))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button("电池优化白名单").OnClick(a.openBatteryWhitelist)
			ui.Button("自启动/后台设置").OnClick(a.openAutostartPage)
		})
		ui.Text(a.smsKeepTip).Style(small)

		ui.Divider()
		ui.Switch(a.relayAutoOn, "铁塔 303 自动发码重登")
		firstA := true
		ui.Watch(func() bool { return a.relayAutoOn.Get() }, func(v, _ bool) {
			if firstA {
				firstA = false
				return
			}
			c := loadSourcesConfig()
			c.CodeRelay.AutoRelogin = v
			_ = c.Save(effectiveConfigPath())
		})
		ui.Button("手动测试铁塔自动重登（会发一条短信）").OnClick(a.manualTestAutoRelogin)
		ui.Text(func() string {
			_ = a.relayVer.Get()
			if a.codeBroker == nil {
				return "最近收到：暂无"
			}
			it, ok := a.codeBroker.Latest()
			if !ok {
				return "最近收到：暂无"
			}
			return fmt.Sprintf("最近收到：%s 提取到验证码 %s", it.At.Format("15:04:05"), maskCode(it.Code))
		}).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold)))
	})
}

// openSMSSettings 兼容旧方法名（系统应用详情权限页）。
func (a *app) openSMSSettings() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = smsbridge.OpenAppDetails(ctx)
		cancel()
	}()
}
