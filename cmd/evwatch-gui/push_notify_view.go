package main

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/notify"
)

// 推送通知配置中心：钉钉（加签/关键词）、企业微信、Bark 三种机器人通道 + 本机系统通知开关。
// 测试按钮直接测当前输入框里的草稿（不写文件），「保存推送配置」才统一写回 config.json 的 notify。

func (a *app) pushNotifyView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(720)).Children(func() {
			ui.Text("推送通知 · 配置中心").Style(cardTitle)
			ui.Text("填入地址即启用对应通道（留空停用）。充电开始/停止、SOC 里程碑与低电告警会推给所有已配置通道。").Style(muted)

			// 钉钉
			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("钉钉群自定义机器人").Style(s.FontWeight(s.Bold))
					ui.Spacer()
					ui.Text(func() string {
						_ = a.srcVersion.Get()
						if strings.TrimSpace(a.pnDingHook.Peek()) != "" {
							if strings.TrimSpace(a.pnDingSecret.Peek()) != "" {
								return "已配置 · 加签模式"
							}
							return "已配置 · 关键词模式"
						}
						return "未配置"
					}).Style(muted)
				})
				ui.TextInput(a.pnDingHook).Password(func() bool { return a.privacyOn.Get() }).Label("Webhook 地址").Placeholder("粘贴钉钉机器人 Webhook（脱敏时圆点显示）").Style(s.Width(s.Fill), s.MaxWidth(440))
				ui.TextInput(a.pnDingSecret).Password(func() bool { return a.privacyOn.Get() }).Label("加签密钥 SEC（可选）").Placeholder("SEC 开头密钥；用关键词模式可留空").Style(s.Width(s.Fill), s.MaxWidth(440))
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Button("发送钉钉测试").OnClick(func() { a.testPushChannel("ding") })
					ui.Text(a.pnDingNote).Style(small)
				})
				ui.Text("安全设置二选一：填 SEC 加签密钥，或在钉钉机器人后台把自定义关键词设为「电池」（消息会自动带「电池」前缀）。").Style(small)
			})

			// 企业微信
			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("企业微信群机器人").Style(s.FontWeight(s.Bold))
					ui.Spacer()
					ui.Text(func() string {
						_ = a.srcVersion.Get()
						if strings.TrimSpace(a.pnWeComHook.Peek()) != "" {
							return "已配置"
						}
						return "未配置"
					}).Style(muted)
				})
				ui.TextInput(a.pnWeComHook).Password(func() bool { return a.privacyOn.Get() }).Label("Webhook 地址").Placeholder("粘贴企业微信机器人 Webhook 地址").Style(s.Width(s.Fill), s.MaxWidth(440))
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Button("发送企业微信测试").OnClick(func() { a.testPushChannel("wecom") })
					ui.Text(a.pnWeComNote).Style(small)
				})
			})

			// Bark
			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text("Bark（推送到 iPhone / iPad / Mac）").Style(s.FontWeight(s.Bold))
					ui.Spacer()
					ui.Text(func() string {
						_ = a.srcVersion.Get()
						if strings.TrimSpace(a.pnBarkURL.Peek()) != "" {
							return "已配置"
						}
						return "未配置"
					}).Style(muted)
				})
				ui.TextInput(a.pnBarkURL).Password(func() bool { return a.privacyOn.Get() }).Label("Bark 推送地址（含设备 Key）").Placeholder("https://api.day.app/你的Key").Style(s.Width(s.Fill), s.MaxWidth(440))
				ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
					ui.Button("发送 Bark 测试").OnClick(func() { a.testPushChannel("bark") })
					ui.Text(a.pnBarkNote).Style(small)
				})
				ui.Text("打开 iPhone 上的 Bark App 复制首页示例 URL（形如 https://api.day.app/xxxx）粘贴即可，可自建 Bark 服务器。").Style(small)
			})

			// 本机通知 + 保存
			ui.Column().Style(cardStyle).Children(func() {
				ui.Switch(a.notifyOn, "本机推送（发本机系统通知，也是推送渠道之一）")
				ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
					ui.PrimaryButton("保存推送配置").OnClick(a.savePushChannels)
					ui.Text(a.pnSaveNote).Style(small)
				})
				ui.Text("测试按钮测的是当前输入框草稿；点「保存推送配置」后才会写入 config.json 并生效。").Style(small)
			})
		})
	})
}

func (a *app) savePushChannels() {
	c := loadSourcesConfig()
	c.Notify.DingTalkWebhook = strings.TrimSpace(a.pnDingHook.Peek())
	c.Notify.DingTalkSecret = strings.TrimSpace(a.pnDingSecret.Peek())
	c.Notify.WeComWebhook = strings.TrimSpace(a.pnWeComHook.Peek())
	c.Notify.BarkURL = strings.TrimSpace(a.pnBarkURL.Peek())
	c.Notify.LocalEnabled = a.notifyOn.Peek()
	if err := c.Save(effectiveConfigPath()); err != nil {
		a.pnSaveNote.Set("保存失败: " + err.Error())
		return
	}
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
	a.pnSaveNote.Set("已保存并生效")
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
	msg := "电池推送测试：通道配置正常，这是一条测试消息"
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
