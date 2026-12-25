//go:build !android

package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/smscode"
)

// 桌面端（Mac / Windows）收码：iPhone 快捷指令 POST 到公网 ntfy 信箱（跨网 4G/5G 可用）
// 或同一局域网/隧道的本地 /sms 接口。这里负责本地服务 + ntfy 拉取器与桌面设置卡。

func (a *app) initPlatformRelay() {
	c := loadSourcesConfig()
	a.ntfyStatus = ui.NewSignal("")
	a.ntfyServerDraft = ui.NewSignal(c.CodeRelay.NtfyServer)
	a.relayEnabledOn = ui.NewSignal(c.CodeRelay.Enabled)
}

// reloginCodeSource 桌面端等码来源：按需拉取公网信箱 + 本地直连 Broker 双通道，只在 Wait 期间工作。
func (a *app) reloginCodeSource() smscode.CodeSource {
	c, err := ensureSavedRelayConfig()
	if err != nil {
		c = loadSourcesConfig()
	}
	return smscode.NewOnDemandNtfySource(a.codeBroker, smscode.NtfyOptions{
		Server: c.CodeRelay.NtfyServer, Topic: c.CodeRelay.NtfyTopic, Token: c.CodeRelay.NtfyToken,
	})
}

// testNtfyWindow 手动开启 60 秒按需收码测试窗口：收到第一条码或超时立刻停止访问公网信箱。
func (a *app) testNtfyWindow() {
	c, err := ensureSavedRelayConfig()
	if err != nil {
		a.ntfyTestNote.Set("读配置失败: " + err.Error())
		return
	}
	if a.ntfyTestCancel != nil {
		a.ntfyTestCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.ntfyTestCancel = cancel
	puller := smscode.NewNtfyPuller(a.codeBroker, smscode.NtfyOptions{
		Server: c.CodeRelay.NtfyServer, Topic: c.CodeRelay.NtfyTopic, Token: c.CodeRelay.NtfyToken,
	})
	startSeq := a.codeBroker.CurrentSeq()
	uctx := ui.Current()
	postNote := func(s string) { uctx.Post(func() { a.ntfyTestNote.Set(s) }) }
	a.ntfyTestNote.Set("测试窗口已开启（60 秒内访问公网信箱等测试码）…")
	go func() {
		defer cancel()
		deadline := time.Now().Add(60 * time.Second)
		for time.Now().Before(deadline) {
			if latest, ok := a.codeBroker.Latest(); ok && latest.Seq > startSeq {
				postNote(fmt.Sprintf("已收到手机推送的验证码 %s ✓ 已提前结束窗口、停止访问公网信箱", maskCode(latest.Code)))
				return
			}
			_, perr := puller.PollOnce(ctx)
			if ctx.Err() != nil {
				return
			}
			wait := 5 * time.Second
			if perr != nil && strings.Contains(perr.Error(), "429") {
				wait = 15 * time.Second
			}
			rem := int(time.Until(deadline).Seconds())
			note := fmt.Sprintf("正在等手机 POST 测试短信到公网地址…（窗口剩余 %d 秒）", rem)
			if perr != nil {
				note = fmt.Sprintf("公网信箱暂忙，%d 秒后再试（剩余窗口 %d 秒）", int(wait.Seconds()), rem)
			}
			postNote(note)
			time.Sleep(wait)
		}
		postNote("60 秒测试窗口已结束，已停止访问公网信箱")
	}()
}

func (a *app) refreshPlatformSettingsStatus() { a.refreshServiceNote() }

func (a *app) startPlatformRelay() {
	// 平时只可选启动本地直连 HTTP（同 Wi-Fi/隧道用），公网信箱不在后台跑任何长连接
	a.startRelayServer()
}

func (a *app) startRelayServer() {
	a.relayMu.Lock()
	defer a.relayMu.Unlock()
	if a.relayCancel != nil {
		return
	}
	c, err := ensureSavedRelayConfig()
	if err != nil {
		a.relayNote.Set("保存收码配置失败（未启动）: " + err.Error())
		return
	}
	if !c.CodeRelay.Enabled {
		return
	}
	srv := smscode.NewServer(a.codeBroker, c.CodeRelay.Token)
	ctx, cancel := context.WithCancel(context.Background())
	bound, err := srv.ListenAndServe(ctx, c.CodeRelay.Addr)
	if err != nil {
		cancel()
		a.relayNote.Set("本地直连接口启动失败: " + err.Error())
		return
	}
	a.relayCancel = cancel
	a.relayBound = bound
}

func (a *app) stopRelayServer() {
	a.relayMu.Lock()
	defer a.relayMu.Unlock()
	if a.relayCancel != nil {
		a.relayCancel()
		a.relayCancel = nil
	}
}

func (a *app) relaySettingsPanel() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Text("iPhone 验证码公网信箱（按需拉取）").Style(s.FontWeight(s.Bold))
		ui.Text("平时完全不访问公网信箱、零后台连接。只在自动重登等码时（或手动测试窗口内）临时拉取手机 POST 到公网地址的验证码，拿到码或超时立即停止。").Style(small)

		ui.Text("手机快捷指令 POST 这个公网地址（正文填短信原文，不用 Header）：").Style(s.FontSize(13), s.FontWeight(s.Bold))
		ui.Text(func() string { return a.displayNtfyPushURL(a.privacyOn.Get()) }).Style(s.FontSize(13), s.Font("monospace"))
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.PrimaryButton("复制公网推送地址").OnClick(func() {
				mygo.Clipboard.WriteText(a.displayNtfyPushURL(false))
				a.relayNote.Set("已复制公网推送地址到剪贴板")
			})
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Button("重新生成主题").OnClick(a.regenerateNtfyTopic)
			ui.Text("旧地址立即失效；需把 iPhone 快捷指令里的「推送地址 URL」同步换成新地址").Style(small)
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Button("测试公网收码（60 秒窗口）").OnClick(a.testNtfyWindow)
			ui.Text(a.ntfyTestNote).Style(small)
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.TextInput(a.ntfyServerDraft).Label("公网信箱服务器").Placeholder("https://ntfy.sh").Style(s.Width(210))
			ui.Button("保存服务器").OnClick(func() {
				c := loadSourcesConfig()
				srv := strings.TrimRight(strings.TrimSpace(a.ntfyServerDraft.Peek()), "/")
				if srv == "" {
					srv = "https://ntfy.sh"
				}
				c.CodeRelay.NtfyServer = srv
				if err := c.Save(effectiveConfigPath()); err == nil {
					a.relayNote.Set("已保存公网信箱服务器（下次拉取时生效）")
				}
			})
		})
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
		ui.Show(func() bool { return a.relayNote.Get() != "" }, func() {
			ui.Text(a.relayNote).Style(small)
		})
		ui.Text(func() string {
			_ = a.relayVer.Get()
			if a.codeBroker == nil {
				return "最近收到：暂无"
			}
			it, ok := a.codeBroker.Latest()
			if !ok {
				return "最近收到：暂无"
			}
			return fmt.Sprintf("最近收到：%s 收到一条验证码 %s", it.At.Format("15:04:05"), maskCode(it.Code))
		}).Style(s.FontSize(13), s.FontWeight(s.Bold))

		// 本地直连仅作辅助
		ui.Divider()
		ui.Switch(a.relayEnabledOn, "启用本地直连 HTTP（仅同一 Wi-Fi / 隧道时用）")
		firstL := true
		ui.Watch(func() bool { return a.relayEnabledOn.Get() }, func(v, _ bool) {
			if firstL {
				firstL = false
				return
			}
			c := loadSourcesConfig()
			c.CodeRelay.Enabled = v
			_ = c.Save(effectiveConfigPath())
			if v {
				a.startRelayServer()
			} else {
				a.stopRelayServer()
			}
		})

		ui.Text("iPhone 快捷指令配法：自动化「信息包含验证码」→「获取 URL 内容」→ 方法 POST、URL 填公网地址、请求体文本填变量「内容」。手机随时能发，电脑只在等码窗口才拉取。").Style(small)
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Link("iPhone 快捷指令 · iCloud 一键添加", iphoneShortcutURL).Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Accent)))
			ui.Text("打开链接→「获取快捷指令」→ 添加到「快捷指令」App；把里边的「推送地址 URL」换成上面的公网地址。").Style(small)
		})
	})
}
