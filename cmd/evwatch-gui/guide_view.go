package main

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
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

func (a *app) guideStepInfos() [4]guideStepStatus {
	_ = a.srcVersion.Get() // 跳转/保存后回来刷新状态
	c := loadSourcesConfig()
	c.NormalizeBatteryAccounts()

	// 1. 登录账号：小哈（BMS）必需，充电平台至少一个更好
	xOK := c.Str("xiaoha", "token") != "" || c.Str("xiaoha", "ticket") != ""
	chargeLogins := 0
	for _, p := range []string{"tower", "pile", "huiming", "chargeland", "lfcharge"} {
		if config.HasAccountCredential(p, c.Src(p)) {
			chargeLogins++
		}
	}
	s1 := guideStepStatus{
		Done:   xOK && chargeLogins > 0,
		Detail: fmt.Sprintf("小哈电池凭证：%s · 已登录的充电平台：%d 个（铁塔/麦希充/荟铭）", map[bool]string{true: "已配置", false: "未配置"}[xOK], chargeLogins),
	}
	if !xOK {
		s1.Detail = "小哈智电还没登录（不登读不到电池电量）；充电平台已登录 " + fmt.Sprint(chargeLogins) + " 个"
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

func (a *app) openGuide() {
	a.guideOpen.Set(true)
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
}

func (a *app) guideView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.Width(s.Fill), s.MaxWidth(780), s.Padding(16, 16, 24, 28)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("新手引导 · 四步上手").Style(cardTitle)
				ui.Spacer()
				ui.PrimaryButton("完成，开始使用").OnClick(func() { a.guideOpen.Set(false) })
			})
			ui.Text("这不是说明书——每一步都实时检查你当前的配置状态，缺哪步点右边按钮直接跳过去配。").Style(muted)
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

			ui.Dynamic(func() {
				infos := a.guideStepInfos()
				steps := []struct {
					title, desc, btn string
					target           string
				}{
					{"第 1 步 · 登录平台账号", "小哈智电用来读电池电量（必须登）；铁塔/麦希充/荟铭是你充电的平台，常去哪个登哪个。同一平台还能登多个号（小号）。", "去登录中心", "登录中心"},
					{"第 2 步 · 绑定电池与充电账号", "给电池起个好记的别名（如「主电池」），选它的 BMS 来源（小哈/台铃），并勾它会去哪些充电平台账号充电（可多选）。", "去数据源绑定", "数据源"},
					{"第 3 步 · 验证码自动续签", "", "", ""},
					{"第 4 步 · 配置推送通知", "充电开始、充电停止、电量到 80/90/100% 或低电量时会自动推送。配好后建议点一下卡片里的「发送测试」确认能收到。", "去推送通知配置", "推送通知"},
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
								ui.Text("安卓手机：直接在设置里开启「本机短信/通知读取」权限即可，收到验证码完全在本机处理，不走公网、不受手机与电脑是否同一网络影响。").Style(muted)
								ui.Row().Style(s.Gap(8)).Children(func() {
									ui.Button("去开启本机短信权限").OnClick(func() { a.guideOpen.Set(false); a.selectTab(tabIndex("设置")) })
								})
							} else {
								ui.Text("iPhone 手机：把验证码通过快捷指令 POST 到公网信箱，电脑等码时才拉取（手机在外 4G/5G 也能用）。").Style(muted)
								ui.Text(func() string { return a.displayNtfyPushURL(a.privacyOn.Get()) }).Style(small)
								ui.Row().Style(s.Gap(8)).Children(func() {
									ui.Button("复制公网推送地址").OnClick(func() {
										// 复用 relay 的复制逻辑
										mygo.Clipboard.WriteText(a.displayNtfyPushURL(false))
										a.relayNote.Set("已复制公网推送地址，去 iPhone 快捷指令粘贴")
									})
									ui.Button("去设置查看详情").OnClick(func() { a.guideOpen.Set(false); a.selectTab(tabIndex("设置")) })
								})
								ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
									ui.Link("添加 iPhone 快捷指令（iCloud）", iphoneShortcutURL).Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Accent)))
								})
							}
							ui.Text(info.Detail).Style(small)
						} else {
							ui.Text(desc).Style(muted)
							ui.Text(info.Detail).Style(small)
							ui.Button(btn).OnClick(func() {
								a.guideOpen.Set(false)
								a.selectTab(tabIndex(target))
							})
						}
					})
				}
			})

			// 常见问题
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("常见问题速查").Style(s.FontWeight(s.Bold))
				qas := [][2]string{
					{"为什么电量十几分钟才变一次？", "小哈电池（BMS）在静置时约 22 分钟才主动向云端上报一次数据，充电/有电流时才变密。App 里「刷新」不会让休眠电池立刻醒来，数据时间看「BMS 报告」。"},
					{"推送没收到怎么查？", "去「推送通知」页点对应通道的「发送测试」，再去「日志 → 只看推送记录」看每个渠道 ✓ 或 ✗ 的具体原因（钉钉最常见是关键词要填「电池」或 SEC 加签不对）。"},
					{"公网信箱平时不访问，会不会收不到验证码？", "不会漏「自动续签」：重登是 evwatch 先发短信再开始拉取的。建议用界面里的「手动测试铁塔自动重登」走完整流程，或快捷指令设好自动化收到即发。"},
					{"截图怕泄露手机号、电池编号或 Webhook？", "顶栏「脱敏防截图」默认是开启的：手机号/编号/密钥圆点或打码显示。需要核对完整值时临时关一下即可。"},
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

// showGuideBanner 首次未配小哈凭证且用户没关过时，在仪表盘顶部显示一条可关闭的引导提示。
func (a *app) showGuideBanner() bool {
	_ = a.srcVersion.Get()
	c := loadSourcesConfig()
	return c.Str("xiaoha", "token") == "" && c.Str("ui", "guide_dismissed") != "1"
}

func (a *app) dismissGuideBanner() {
	c := loadSourcesConfig()
	c.Src("ui")["guide_dismissed"] = "1"
	_ = c.Save(effectiveConfigPath())
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
}
