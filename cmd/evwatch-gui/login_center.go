package main

import (
	"context"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
	"evwatch/internal/source/pile"
	"evwatch/internal/source/sczx"
	"evwatch/internal/source/tower"
	"evwatch/internal/source/xiaoha"
)

// loginCenterState 登录中心：所有平台登录 + 充电平台账号管理，都在这一页完成。
type loginCenterState struct {
	xPhone, xCode, xSSID, xToken *ui.Signal[string]
	tPhone, tCode, tToken        *ui.Signal[string]
	tgPhone, tgToken             *ui.Signal[string]
	scPhone, scCode, scToken     *ui.Signal[string]
	pPhone, pToken, hToken       *ui.Signal[string]
	clToken                      *ui.Signal[string]
	lfUserID, lfOpenID           *ui.Signal[string]
	note                         *ui.Signal[string]
	asNew                        *ui.Signal[bool]
	targetNote                   *ui.Signal[string]
	formTab                      *ui.Signal[string]
	loginMode                    *ui.Signal[string] // "token" | "sms"
	scroll                       *ui.ScrollState
	forBatteryID                 string
}

var loginCenter = &loginCenterState{
	xPhone: ui.NewSignal(""), xCode: ui.NewSignal(""), xSSID: ui.NewSignal(""), xToken: ui.NewSignal(""),
	tPhone: ui.NewSignal(""), tCode: ui.NewSignal(""), tToken: ui.NewSignal(""),
	tgPhone: ui.NewSignal(""), tgToken: ui.NewSignal(""),
	scPhone: ui.NewSignal(""), scCode: ui.NewSignal(""), scToken: ui.NewSignal(""),
	pPhone: ui.NewSignal(""), pToken: ui.NewSignal(""), hToken: ui.NewSignal(""),
	clToken: ui.NewSignal(""), lfUserID: ui.NewSignal(""), lfOpenID: ui.NewSignal(""),
	note: ui.NewSignal(""), asNew: ui.NewSignal(false), targetNote: ui.NewSignal(""),
	formTab: ui.NewSignal("xiaoha"), loginMode: ui.NewSignal("sms"), scroll: ui.NewScrollState(),
}

func loginFormLabel(v string) string {
	switch v {
	case "xiaoha":
		return "小哈智电（电池 BMS）"
	case "tower":
		return "中国铁塔（充电平台）"
	case "pile":
		return "麦希充（充电平台）"
	case "huiming":
		return "荟铭（充电平台）"
	case "chargeland":
		return "充电啦（充电平台）"
	case "lfcharge":
		return "雷风（充电平台）"
	case "tailg":
		return "台铃 TAILG（整车电压）"
	case "sczx":
		return "闪充智行（电池 BMS）"
	default:
		return v
	}
}

var batteryPlatformOrder = []string{"xiaoha", "sczx", "tailg"}

func prepareNeedsAsNew(platform string) bool {
	return platform == "xiaoha" || platform == "sczx" || platform == "tailg" ||
		platform == "tower" || platform == "pile" || platform == "huiming" || platform == "chargeland" || platform == "lfcharge"
}

func (l *loginCenterState) saveManualToken(a *app, platform, tokenKey, tokenVal, phone, label string) {
	tok := strings.TrimSpace(tokenVal)
	if tok == "" {
		l.note.Set("请先粘贴 " + label)
		return
	}
	c := loadSourcesConfig()
	data := config.CopyMap(c.Src(platform))
	data[tokenKey] = tok
	ph := strings.TrimSpace(phone)
	if ph != "" {
		data["mobile"] = ph
	} else {
		ph = strings.TrimSpace(c.Str(platform, "mobile"))
	}
	asNew := l.asNew.Get()
	forBatt := l.forBatteryID
	newAcc := c.UpsertAccount(platform, "", ph, data, asNew)
	extra := ""
	if bname := bindAccountToBattery(c, forBatt, newAcc.ID); bname != "" {
		extra = "，并已绑定到电池「" + bname + "」"
	}
	if err := c.Save(effectiveConfigPath()); err != nil {
		l.note.Set(platformName(platform) + " 凭证保存失败: " + err.Error())
		return
	}
	l.asNew.Set(false)
	l.targetNote.Set("")
	l.forBatteryID = ""
	msg := platformName(platform) + " 凭证已保存（未发送短信，不会顶号）"
	if strings.TrimSpace(phone) != "" {
		msg += "，已记下手机号作续签兜底"
	}
	l.note.Set(msg + extra)
	a.syncAccountDrafts(loadSourcesConfig())
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
}

func (l *loginCenterState) prepareAddNew(platform, batteryID string) {
	l.formTab.Set(platform)
	l.asNew.Set(prepareNeedsAsNew(platform))
	l.forBatteryID = batteryID
	l.targetNote.Set("正在新增「" + platformName(platform) + "」账号：登录后会单独建一个新账号，不顶掉老号。")
}

func (a *app) afterAccountSaved(u *ui.Context, msg string) {
	u.Post(func() {
		loginCenter.asNew.Set(false)
		loginCenter.targetNote.Set("")
		loginCenter.forBatteryID = ""
		loginCenter.note.Set(msg)
		a.syncAccountDrafts(loadSourcesConfig())
		a.srcVersion.Set(a.srcVersion.Peek() + 1)
	})
}

func (a *app) loginCenterView() {
	ui.ScrollView().TrackScroll(loginCenter.scroll).Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(720)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("登录中心").Style(cardTitle)
				ui.Spacer()
				ui.Text("登录在这里管，绑定去「数据源」").Style(small)
			})

			// 1. 登录表单卡：选平台 → 只看一张表单
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("登录 / 添加账号").Style(s.FontWeight(s.Bold))
				ui.SelectNamed(loginCenter.formTab, []string{"xiaoha", "sczx", "tower", "pile", "huiming", "chargeland", "lfcharge", "tailg"}, loginFormLabel).Label("选择平台").Style(s.Width(s.Fill), s.MaxWidth(360))
				ui.Show(func() bool { return prepareNeedsAsNew(loginCenter.formTab.Get()) }, func() {
					ui.Switch(loginCenter.asNew, "作为新账号添加（不覆盖已登录的其他号）")
				})
				ui.Show(func() bool { return loginCenter.targetNote.Get() != "" }, func() {
					ui.Text(loginCenter.targetNote).Style(small)
				})
				ui.Divider()
				ui.Dynamic(func() {
					switch loginCenter.formTab.Get() {
					case "tower":
						a.loginTowerForm()
					case "pile":
						a.loginPileForm()
					case "huiming":
						a.loginHuimingForm()
					case "chargeland":
						a.loginChargelandForm()
					case "lfcharge":
						a.loginLfchargeForm()
					case "tailg":
						a.loginTailgForm()
					case "sczx":
						a.loginScxzForm()
					default:
						a.loginXiaohaForm()
					}
				})
				ui.Show(func() bool { return loginCenter.note.Get() != "" }, func() {
					ui.Text(loginCenter.note).Style(s.TextColor(s.Palette.Success))
				})
			})

			// 2. 电池来源账号管理（支持多账号）
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("电池账号管理").Style(s.FontWeight(s.Bold))
				ui.Text("小哈 / 闪充智行 / 台铃均支持多账号，设主用、改名或删除。").Style(small)
				for i, p := range batteryPlatformOrder {
					if i > 0 {
						ui.Divider()
					}
					p := p
					ui.Column().Style(s.Gap(8)).Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(platformName(p)).Style(s.FontWeight(s.Bold))
							ui.Spacer()
							ui.Button("+ 添加" + platformShortName(p) + "账号").OnClick(func() {
								loginCenter.prepareAddNew(p, "")
								loginCenter.scroll.ScrollTo(0, 0)
							})
						})
						ui.Dynamic(func() {
							_ = a.srcVersion.Get()
							_ = a.srcAccIDs.Get()
							c := loadSourcesConfig()
							accs := accountsOfPlatform(c, p)
							if len(accs) == 0 {
								ui.Text("暂无账号，点右上添加或切换上方平台登录。").Style(small)
								return
							}
							for _, acc := range accs {
								accID := acc.ID
								ui.Column().Style(s.Gap(4)).Children(func() {
									ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
										ui.Text(acc.Name).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
										if acc.Primary {
											ui.Badge("主用")
										}
										ui.Spacer()
										if !acc.Primary {
											ui.Button("设为主用").OnClick(func() { a.setPrimarySourceAccount(accID) })
										}
										ui.Button("改名").OnClick(func() {
											if a.editingAcc.Peek() == accID {
												a.editingAcc.Set("")
											} else {
												a.editingAcc.Set(accID)
											}
										})
										ui.Button("删除").OnClick(func() { a.deleteSourceAccount(accID) })
									})
									ui.Text(func() string { return accountMetaLine(acc, a.privacyOn.Get()) }).Style(small)
									ui.Show(func() bool { return a.editingAcc.Get() == accID }, func() {
										ad := a.srcAccDrafts[accID]
										if ad == nil {
											return
										}
										ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
											ui.TextInput(ad).Label("备注名").Placeholder("输入账号备注名（如：主号 / 副号）").Style(s.Width(200))
											ui.PrimaryButton("保存备注").OnClick(func() {
												a.renameSourceAccount(accID)
												a.editingAcc.Set("")
											})
											ui.Button("取消").OnClick(func() { a.editingAcc.Set("") })
										})
									})
								})
							}
						})
					})
				}
			})

			// 3. 充电账号管理：一张卡内分三组，账号行默认纯文本 + 按钮，改名时才弹输入框
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("充电账号管理").Style(s.FontWeight(s.Bold))
				ui.Text("管理各平台账号：设主用、改名或删除。").Style(small)
				ui.Show(func() bool { return a.srcMsg.Get() != "" }, func() {
					ui.Text(a.srcMsg).Style(s.TextColor(s.Palette.Success))
				})
				for i, p := range platformOrder {
					if i > 0 {
						ui.Divider()
					}
					p := p
					ui.Column().Style(s.Gap(8)).Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(platformName(p)).Style(s.FontWeight(s.Bold))
							ui.Spacer()
							ui.Button("+ 添加" + platformShortName(p) + "账号").OnClick(func() {
								loginCenter.prepareAddNew(p, "")
								loginCenter.scroll.ScrollTo(0, 0)
							})
						})
						ui.Dynamic(func() {
							_ = a.srcVersion.Get()
							_ = a.srcAccIDs.Get()
							c := loadSourcesConfig()
							accs := accountsOfPlatform(c, p)
							if len(accs) == 0 {
								ui.Text("暂无账号，点右上添加或切换上方平台登录。").Style(small)
								return
							}
							for _, acc := range accs {
								accID := acc.ID
								ui.Column().Style(s.Gap(4)).Children(func() {
									ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
										ui.Text(acc.Name).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold)))
										if acc.Primary {
											ui.Badge("主用")
										}
										ui.Spacer()
										if !acc.Primary {
											ui.Button("设为主用").OnClick(func() { a.setPrimarySourceAccount(accID) })
										}
										ui.Button("改名").OnClick(func() {
											if a.editingAcc.Peek() == accID {
												a.editingAcc.Set("")
											} else {
												a.editingAcc.Set(accID)
											}
										})
										ui.Button("删除").OnClick(func() { a.deleteSourceAccount(accID) })
									})
									ui.Text(func() string { return accountMetaLine(acc, a.privacyOn.Get()) }).Style(small)
									ui.Show(func() bool { return a.editingAcc.Get() == accID }, func() {
										ad := a.srcAccDrafts[accID]
										if ad == nil {
											return
										}
										ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
											ui.TextInput(ad).Label("备注名").Placeholder("输入账号备注名（如：主号 / 副号）").Style(s.Width(200))
											ui.PrimaryButton("保存备注").OnClick(func() {
												a.renameSourceAccount(accID)
												a.editingAcc.Set("")
											})
											ui.Button("取消").OnClick(func() { a.editingAcc.Set("") })
										})
									})
								})
							}
						})
					})
				}
			})
		})
	})
}

func (l *loginCenterState) loginModeTabs(smsLabel string) {
	if l.loginMode == nil {
		l.loginMode = ui.NewSignal("token")
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Dynamic(func() {
			if l.loginMode.Get() == "token" {
				ui.PrimaryButton("token + 手机号").Style(s.Height(28), s.FontSize(12), s.Padding(0, 12)).OnClick(func() { l.loginMode.Set("token") })
				ui.Button(smsLabel).Style(s.Height(28), s.FontSize(12), s.Padding(0, 12)).OnClick(func() { l.loginMode.Set("sms") })
			} else {
				ui.Button("token + 手机号").Style(s.Height(28), s.FontSize(12), s.Padding(0, 12)).OnClick(func() { l.loginMode.Set("token") })
				ui.PrimaryButton(smsLabel).Style(s.Height(28), s.FontSize(12), s.Padding(0, 12)).OnClick(func() { l.loginMode.Set("sms") })
			}
		})
	})
}

func (a *app) loginXiaohaForm() {
	ui.Text("小哈智电 · 登录").Style(s.FontWeight(s.Bold))
	ui.Text(func() string {
		_ = loginCenter.note.Get()
		if loadSourcesConfig().Str("xiaoha", "token") != "" {
			return "状态：已配置凭证"
		}
		return "状态：未登录"
	}).Style(muted)
	loginCenter.loginModeTabs("手机号 + 验证码")
	ui.Dynamic(func() {
		if loginCenter.loginMode.Get() == "token" {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.TextInput(loginCenter.xToken).Password(func() bool { return a.privacyOn.Get() }).Label("小哈 token").Placeholder("粘贴抓取的 token（必填）").Style(s.Width(250))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.TextInput(loginCenter.xPhone).Label("手机号").Placeholder("手机号（选填，用于续签兜底）").Style(s.Width(220))
				ui.PrimaryButton("保存 token").OnClick(func() {
					loginCenter.saveManualToken(a, "xiaoha", "token", loginCenter.xToken.Get(), loginCenter.xPhone.Get(), "小哈 token")
				})
			})
			return
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.TextInput(loginCenter.xPhone).Label("手机号").Placeholder("登录手机号").Style(s.Width(210))
			ui.Button("发验证码").OnClick(func() { loginCenter.sendXiaoh(a) })
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.TextInput(loginCenter.xCode).Label("验证码").Placeholder("6 位验证码").Style(s.Width(210))
			ui.PrimaryButton("小哈登录").OnClick(func() { loginCenter.loginXiaoh(a) })
		})
	})
}

func (a *app) loginScxzForm() {
	ui.Text("闪充智行 · 登录").Style(s.FontWeight(s.Bold))
	ui.Text(func() string {
		_ = loginCenter.note.Get()
		c := loadSourcesConfig()
		status := "状态：未登录"
		if c.Str("sczx", "token") != "" {
			status = "状态：已配置凭证"
		}
		phone := c.Str("sczx", "mobile")
		if phone != "" {
			status += " · 手机号 " + a.dispMobile(phone)
		}
		return status
	}).Style(muted)
	loginCenter.loginModeTabs("手机号 + 验证码")
	ui.Dynamic(func() {
		if loginCenter.loginMode.Get() == "token" {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.TextInput(loginCenter.scToken).Password(func() bool { return a.privacyOn.Get() }).Label("闪充智行 token").Placeholder("粘贴抓取的 token（必填）").Style(s.Width(250))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.TextInput(loginCenter.scPhone).Label("手机号").Placeholder("手机号（选填，用于续签兜底）").Style(s.Width(220))
				ui.PrimaryButton("保存 token").OnClick(func() {
					loginCenter.saveManualToken(a, "sczx", "token", loginCenter.scToken.Get(), loginCenter.scPhone.Get(), "闪充智行 token")
				})
			})
			return
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.TextInput(loginCenter.scPhone).Label("手机号").Placeholder("闪充智行登录手机号").Style(s.Width(210))
			ui.Button("发验证码").OnClick(func() { loginCenter.sendSczx(a) })
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.TextInput(loginCenter.scCode).Label("验证码").Placeholder("6 位验证码").Style(s.Width(210))
			ui.PrimaryButton("闪充智行登录").OnClick(func() { loginCenter.loginSczx(a) })
		})
	})
}

func (l *loginCenterState) sendSczx(a *app) {
	uctx := ui.Current()
	c := loadSourcesConfig()
	phone := strings.TrimSpace(l.scPhone.Get())
	if phone == "" {
		phone = strings.TrimSpace(c.Str("sczx", "mobile"))
	}
	if phone == "" {
		l.noteLater(uctx, "请先填写闪充智行手机号")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := sczx.New(c).SendCode(ctx, phone); err != nil {
			l.noteLater(uctx, "闪充智行发码失败: "+err.Error())
			return
		}
		// 记下手机号供自动续签使用（发码成功才保存，避免误填）。
		c2 := loadSourcesConfig()
		c2.Src("sczx")["mobile"] = phone
		_ = c2.Save(effectiveConfigPath())
		l.noteLater(uctx, "闪充智行验证码已发送，请查收短信后填验证码")
	}()
}

func (l *loginCenterState) loginSczx(a *app) {
	uctx := ui.Current()
	c := loadSourcesConfig()
	phone := strings.TrimSpace(l.scPhone.Get())
	if phone == "" {
		phone = strings.TrimSpace(c.Str("sczx", "mobile"))
	}
	code := strings.TrimSpace(l.scCode.Get())
	if phone == "" || code == "" {
		l.noteLater(uctx, "请填写闪充智行手机号和 6 位验证码")
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		res, err := sczx.New(c).LoginSMS(ctx, phone, code)
		if err != nil {
			l.noteLater(uctx, "闪充智行登录失败: "+err.Error())
			return
		}
		c2 := loadSourcesConfig()
		m := config.CopyMap(c2.Src("sczx"))
		m["token"] = res.Token
		m["mobile"] = phone
		if res.UID != 0 {
			m["uid"] = res.UID
		}
		m["obtained_at"] = time.Now().Format("2006-01-02 15:04:05")
		asNew := l.asNew.Get()
		newAcc := c2.UpsertAccount("sczx", "", phone, m, asNew)
		if err := c2.Save(effectiveConfigPath()); err != nil {
			l.noteLater(uctx, "闪充智行登录成功但保存失败: "+err.Error())
			return
		}
		a.afterAccountSaved(uctx, "闪充智行登录成功，已保存账号「"+newAcc.Name+"」")
		uctx.Post(func() {
			l.scCode.Set("")
			if b, ok := a.selectedDashBattery(); ok && b.Source == "sczx" {
				a.refreshScxzOnline()
			}
		})
	}()
}

func (a *app) loginTailgForm() {
	ui.Text("台铃 TAILG · 登录").Style(s.FontWeight(s.Bold))
	ui.Text(func() string {
		_ = loginCenter.note.Get()
		c := loadSourcesConfig()
		m := c.Str("tailg", "mobile")
		status := "状态：未登录"
		if c.Str("tailg", "authorization") != "" {
			status = "状态：已登录"
		}
		return status + " · 当前绑定手机号：" + a.dispMobile(m)
	}).Style(muted)
	loginCenter.loginModeTabs("手机号 + 验证码")
	ui.Dynamic(func() {
		if loginCenter.loginMode.Get() == "token" {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.TextInput(loginCenter.tgToken).Password(func() bool { return a.privacyOn.Get() }).Label("台铃 Authorization").Placeholder("粘贴抓取的 Authorization（必填）").Style(s.Width(260))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.TextInput(loginCenter.tgPhone).Password(func() bool { return a.privacyOn.Get() }).Label("台铃手机号").Placeholder("手机号（选填，用于备注/兜底）").Style(s.Width(220))
				ui.PrimaryButton("保存凭证").OnClick(func() {
					loginCenter.saveManualToken(a, "tailg", "authorization", loginCenter.tgToken.Get(), loginCenter.tgPhone.Get(), "台铃 Authorization")
				})
			})
			return
		}
		ui.Text("先在台铃 App 获取短信验证码，再填入同一手机号与验证码。").Style(small)
		ui.Text("登录手机号（可修改保存）").Style(fieldLabel)
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.TextInput(loginCenter.tgPhone).Password(func() bool { return a.privacyOn.Get() }).Label("台铃手机号").Placeholder("输入台铃账号手机号").Style(s.Width(200))
			ui.Button("保存手机号").OnClick(a.saveTailgPhone)
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.TextInput(a.loginCode).Label("6 位验证码").Placeholder("123456").Style(s.Width(180))
			ui.PrimaryButton("台铃登录").Disabled(func() bool {
				return a.loginBusy.Get() || strings.TrimSpace(a.loginCode.Get()) == ""
			}).OnClick(a.doTailgLogin)
		})
	})
	ui.Show(func() bool { return a.loginNote.Get() != "" }, func() {
		ui.Text(a.loginNote).Style(small)
	})
	ui.Text("脱敏开启时隐藏手机号明文。").Style(small)
}

func (a *app) saveTailgPhone() {
	phone := strings.TrimSpace(loginCenter.tgPhone.Peek())
	if phone == "" {
		a.loginNote.Set("手机号不能为空")
		return
	}
	c := loadSourcesConfig()
	c.Src("tailg")["mobile"] = phone
	if err := c.Save(effectiveConfigPath()); err != nil {
		a.loginNote.Set("保存手机号失败: " + err.Error())
		return
	}
	a.loginInfo.Set(loadTailgLoginInfo(a.root.Peek()))
	loginCenter.note.Set("台铃手机号已保存")
	a.loginNote.Set("手机号已保存到 config.json")
}

func (a *app) doTailgLogin() {
	code := strings.TrimSpace(a.loginCode.Get())
	if len(code) != 6 {
		a.loginNote.Set("请输入 6 位短信验证码")
		return
	}
	phone := strings.TrimSpace(loginCenter.tgPhone.Peek())
	if phone == "" {
		phone = strings.TrimSpace(loadSourcesConfig().Str("tailg", "mobile"))
	}
	if phone == "" {
		a.loginNote.Set("请先填写台铃手机号再登录")
		return
	}
	root := a.root.Peek()
	a.loginBusy.Set(true)
	a.loginNote.Set("正在登录…")
	c := ui.Current()
	go func() {
		uid, err := tailgLoginWithCode(context.Background(), root, code, phone)
		c.Post(func() {
			a.loginBusy.Set(false)
			if err != nil {
				a.loginNote.Set("登录失败: " + err.Error())
				a.logf("错误", "台铃登录失败: "+err.Error())
				return
			}
			a.loginInfo.Set(loadTailgLoginInfo(root))
			a.logf("信息", "台铃登录成功")
			a.loginNote.Set("登录成功" + func() string {
				if uid != "" {
					return "（uid 已隐藏）"
				}
				return ""
			}())
			a.loginCode.Set("")
			a.snap.Set(loadSnapshot(root))
			a.srcVersion.Set(a.srcVersion.Peek() + 1)
		})
	}()
}

func (a *app) loginTowerForm() {
	ui.Text("中国铁塔 · 登录").Style(s.FontWeight(s.Bold))
	ui.Text(func() string {
		_ = loginCenter.note.Get()
		_ = a.srcVersion.Get()
		c := loadSourcesConfig()
		if acc := c.PrimaryAccount("tower"); acc != nil {
			return "主用：" + acc.Name + " · " + map[bool]string{true: "已登录", false: "未配置凭证"}[config.HasAccountCredential("tower", acc.Data)]
		}
		return "状态：未配置铁塔账号"
	}).Style(muted)
	loginCenter.loginModeTabs("手机号 + 验证码")
	ui.Dynamic(func() {
		if loginCenter.loginMode.Get() == "token" {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.TextInput(loginCenter.tToken).Password(func() bool { return a.privacyOn.Get() }).Label("铁塔 token").Placeholder("粘贴抓取的 Authorization（必填）").Style(s.Width(260))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.TextInput(loginCenter.tPhone).Label("手机号").Placeholder("手机号（选填，用于续签兜底）").Style(s.Width(220))
				ui.PrimaryButton("保存 token").OnClick(func() {
					loginCenter.saveManualToken(a, "tower", "authorization", loginCenter.tToken.Get(), loginCenter.tPhone.Get(), "铁塔 token")
				})
			})
			return
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.TextInput(loginCenter.tPhone).Label("手机号").Placeholder("铁塔账号手机号").Style(s.Width(210))
			ui.Button("发验证码").OnClick(func() { loginCenter.sendTower(a) })
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.TextInput(loginCenter.tCode).Label("验证码").Placeholder("6 位验证码").Style(s.Width(210))
			ui.PrimaryButton("铁塔登录").OnClick(func() { loginCenter.loginTower(a) })
		})
	})
}

func (a *app) loginPileForm() {
	ui.Text("麦希充 · 登录").Style(s.FontWeight(s.Bold))
	ui.Text(func() string {
		_ = loginCenter.note.Get()
		if loadSourcesConfig().Str("pile", "token") != "" {
			return "状态：已有主用凭证（默认更新主用，除非勾选「作为新账号添加」）"
		}
		return "状态：未登录"
	}).Style(small)
	loginCenter.loginModeTabs("手机号登录")
	ui.Dynamic(func() {
		if loginCenter.loginMode.Get() == "token" {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.TextInput(loginCenter.pToken).Password(func() bool { return a.privacyOn.Get() }).Label("麦希充 token").Placeholder("粘贴抓取的 token（必填）").Style(s.Width(250))
			})
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.TextInput(loginCenter.pPhone).Label("手机号").Placeholder("手机号（选填，用于备注/兜底）").Style(s.Width(220))
				ui.PrimaryButton("保存 token").OnClick(func() {
					loginCenter.saveManualToken(a, "pile", "token", loginCenter.pToken.Get(), loginCenter.pPhone.Get(), "麦希充 token")
				})
			})
			return
		}
		ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.TextInput(loginCenter.pPhone).Label("手机号").Placeholder("输入麦希充手机号").Style(s.Width(200))
			ui.PrimaryButton("麦希充登录").OnClick(func() { loginCenter.loginPile(a) })
		})
	})
}

func (a *app) loginHuimingForm() {
	ui.Text("荟铭 · token 登录").Style(s.FontWeight(s.Bold))
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.TextInput(loginCenter.hToken).Password(func() bool { return a.privacyOn.Get() }).Label("荟铭 token").Placeholder("粘贴荟铭请求头 token").Style(s.Width(260))
		ui.PrimaryButton("保存 token").OnClick(func() { loginCenter.saveHuiming(a) })
	})
}

func (l *loginCenterState) sendXiaoh(a *app) {
	uctx := ui.Current()
	c := guiConfig(a.root.Get())
	phone := strings.TrimSpace(l.xPhone.Get())
	if phone == "" {
		phone = c.Str("xiaoha", "mobile")
	}
	go func() {
		ssid := xiaoha.MakeSSID()
		_, err := xiaoha.SendCode(context.Background(), phone, ssid)
		if err == nil {
			uctx.Post(func() { l.xSSID.Set(ssid) })
			l.noteLater(uctx, "小哈验证码已发送，请查收短信后填验证码")
		} else {
			l.noteLater(uctx, "小哈发码失败: "+err.Error())
		}
	}()
}
func (l *loginCenterState) loginXiaoh(a *app) {
	uctx := ui.Current()
	c := guiConfig(a.root.Get())
	phone := strings.TrimSpace(l.xPhone.Get())
	if phone == "" {
		phone = c.Str("xiaoha", "mobile")
	}
	go func() {
		d, err := xiaoha.LoginSMS(context.Background(), phone, strings.TrimSpace(l.xCode.Get()), l.xSSID.Get())
		if err != nil {
			l.noteLater(uctx, "小哈登录失败: "+err.Error())
			return
		}
		c2 := loadSourcesConfig()
		m := config.CopyMap(c2.Src("xiaoha"))
		for _, k := range []string{"token", "ticket", "mobile", "guid", "userNewId"} {
			if v, ok := d[k]; ok {
				m[k] = v
			}
		}
		asNew := l.asNew.Get()
		newAcc := c2.UpsertAccount("xiaoha", "", phone, m, asNew)
		_ = c2.Save(effectiveConfigPath())
		a.afterAccountSaved(uctx, "小哈登录成功，已保存账号「"+newAcc.Name+"」")
	}()
}
func (l *loginCenterState) sendTower(a *app) {
	uctx := ui.Current()
	c := guiConfig(a.root.Get())
	phone := strings.TrimSpace(l.tPhone.Get())
	if phone == "" {
		phone = c.Str("tower", "mobile")
	}
	go func() {
		_, err := tower.SendCode(context.Background(), phone, c.Str("tower", "device_id"))
		if err != nil {
			l.noteLater(uctx, "铁塔发码失败: "+err.Error())
		} else {
			l.noteLater(uctx, "铁塔验证码已发送")
		}
	}()
}

// bindAccountToBattery 把账号 ID 追加到目标电池的 account_ids，并同步 platforms。
func bindAccountToBattery(c *config.Config, batteryID, accID string) string {
	if batteryID == "" || accID == "" {
		return ""
	}
	for i := range c.Batteries {
		b := &c.Batteries[i]
		if b.ID != batteryID {
			continue
		}
		has := false
		for _, id := range b.AccountIDs {
			if id == accID {
				has = true
			}
		}
		if !has {
			b.AccountIDs = append(b.AccountIDs, accID)
		}
		c.NormalizeBatteryAccounts()
		return b.Name
	}
	return ""
}

func (l *loginCenterState) loginTower(a *app) {
	uctx := ui.Current()
	phone := strings.TrimSpace(l.tPhone.Get())
	code := strings.TrimSpace(l.tCode.Get())
	asNew := l.asNew.Get()
	forBatt := l.forBatteryID
	c := loadSourcesConfig()
	if phone == "" {
		phone = c.Str("tower", "mobile")
	}
	// 设备/微信 open_id 若新号没有独立配置，沿用 config 里已有的
	openID, devID := c.Str("tower", "open_id"), c.Str("tower", "device_id")
	baseData := config.CopyMap(c.Src("tower"))
	go func() {
		d, err := tower.LoginSMS(context.Background(), phone, code, openID, devID, tower.DefaultLng, tower.DefaultLat)
		if err != nil {
			l.noteLater(uctx, "铁塔登录失败: "+err.Error())
			return
		}
		if tm, _ := d["tokenMap"].(map[string]any); tm != nil {
			if tok, _ := tm["access_token"].(string); tok != "" {
				data := config.CopyMap(baseData)
				for k, v := range d {
					if k != "tokenMap" {
						data[k] = v
					}
				}
				data["authorization"] = tok
				data["mobile"] = phone
				cfgOut := loadSourcesConfig()
				newAcc := cfgOut.UpsertAccount("tower", "", phone, data, asNew)
				extra := ""
				if bname := bindAccountToBattery(cfgOut, forBatt, newAcc.ID); bname != "" {
					extra = "，并已绑定到电池「" + bname + "」"
				}
				if err := cfgOut.Save(effectiveConfigPath()); err != nil {
					l.noteLater(uctx, "铁塔登录成功但保存失败: "+err.Error())
					return
				}
				a.afterAccountSaved(uctx, "铁塔登录成功，已保存账号「"+newAcc.Name+"」（手机 "+maskPhoneShort(phone)+"，"+map[bool]string{true: "新建独立账号", false: "更新账号"}[asNew]+"）"+extra)
				return
			}
		}
		l.noteLater(uctx, "铁塔登录响应无 token")
	}()
}
func (l *loginCenterState) loginPile(a *app) {
	uctx := ui.Current()
	phone := strings.TrimSpace(l.pPhone.Get())
	asNew := l.asNew.Get()
	forBatt := l.forBatteryID
	c := loadSourcesConfig()
	if phone == "" {
		phone = c.Str("xiaoha", "mobile")
	}
	clientCfg := config.Default()
	for k, v := range c.Src("pile") {
		clientCfg.Src("pile")[k] = v
	}
	go func() {
		d, err := pile.New(clientCfg).LoginByPhone(context.Background(), phone)
		if err != nil {
			l.noteLater(uctx, "麦希充登录失败: "+err.Error())
			return
		}
		if tok, _ := d["token"].(string); tok != "" {
			data := config.CopyMap(c.Src("pile"))
			data["token"] = tok
			data["mobile"] = phone
			cfgOut := loadSourcesConfig()
			newAcc := cfgOut.UpsertAccount("pile", "", phone, data, asNew)
			extra := ""
			if bname := bindAccountToBattery(cfgOut, forBatt, newAcc.ID); bname != "" {
				extra = "，并已绑定到电池「" + bname + "」"
			}
			if err := cfgOut.Save(effectiveConfigPath()); err != nil {
				l.noteLater(uctx, "麦希充登录成功但保存失败: "+err.Error())
				return
			}
			a.afterAccountSaved(uctx, "麦希充登录成功，已保存账号「"+newAcc.Name+"」（手机 "+maskPhoneShort(phone)+"）"+extra)
		} else {
			l.noteLater(uctx, "麦希充登录响应无 token")
		}
	}()
}
func (l *loginCenterState) saveHuiming(a *app) {
	c := loadSourcesConfig()
	tok := strings.TrimSpace(l.hToken.Get())
	if tok == "" {
		l.note.Set("请先粘贴荟铭 token")
		return
	}
	data := config.CopyMap(c.Src("huiming"))
	data["token"] = tok
	mobile := c.Str("huiming", "mobile")
	forBatt := l.forBatteryID
	newAcc := c.UpsertAccount("huiming", "", mobile, data, l.asNew.Get())
	extra := ""
	if bname := bindAccountToBattery(c, forBatt, newAcc.ID); bname != "" {
		extra = "，并已绑定到电池「" + bname + "」"
	}
	if err := c.Save(effectiveConfigPath()); err != nil {
		l.note.Set("荟铭 token 保存失败: " + err.Error())
		return
	}
	l.asNew.Set(false)
	l.targetNote.Set("")
	l.forBatteryID = ""
	l.note.Set("荟铭 token 已保存并写入平台账号" + extra)
}

func (l *loginCenterState) noteLater(u *ui.Context, msg string) { u.Post(func() { l.note.Set(msg) }) }

// ── 充电啦（第三家充电平台）登录：粘贴 wxtoken · 雷风（第四家）：填 userId（+可选 openId） ──

func (a *app) loginChargelandForm() {
	ui.Text("充电啦 · token 登录").Style(s.FontWeight(s.Bold))
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.TextInput(loginCenter.clToken).Password(func() bool { return a.privacyOn.Get() }).Label("充电啦 token").Placeholder("粘贴充电啦 wxtoken").Style(s.Width(260))
		ui.PrimaryButton("保存 token").OnClick(func() { loginCenter.saveChargeland(a) })
	})
}

func (a *app) loginLfchargeForm() {
	ui.Text("雷风 · 用户 ID 登录").Style(s.FontWeight(s.Bold))
	ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
		ui.TextInput(loginCenter.lfUserID).Label("雷风 userId").Placeholder("输入雷风 userId（必填）").Style(s.Width(180))
		ui.TextInput(loginCenter.lfOpenID).Label("雷风 openId（可选）").Placeholder("输入 openId（可选）").Style(s.Width(180))
		ui.PrimaryButton("保存雷风账号").OnClick(func() { loginCenter.saveLfcharge(a) })
	})
}

func (l *loginCenterState) saveChargeland(a *app) {
	c := loadSourcesConfig()
	tok := strings.TrimSpace(l.clToken.Get())
	if tok == "" {
		l.note.Set("请先粘贴充电啦 token")
		return
	}
	data := config.CopyMap(c.Src("chargeland"))
	data["token"] = tok
	newAcc := c.UpsertAccount("chargeland", "", c.Str("chargeland", "mobile"), data, l.asNew.Get())
	extra := ""
	if bname := bindAccountToBattery(c, l.forBatteryID, newAcc.ID); bname != "" {
		extra = "，并已绑定到电池「" + bname + "」"
	}
	if err := c.Save(effectiveConfigPath()); err != nil {
		l.note.Set("充电啦 token 保存失败: " + err.Error())
		return
	}
	l.asNew.Set(false)
	l.targetNote.Set("")
	l.forBatteryID = ""
	l.note.Set("充电啦 token 已保存并写入平台账号" + extra)
}

func (l *loginCenterState) saveLfcharge(a *app) {
	c := loadSourcesConfig()
	uid := strings.TrimSpace(l.lfUserID.Get())
	if uid == "" {
		l.note.Set("请先填写雷风 userId")
		return
	}
	data := config.CopyMap(c.Src("lfcharge"))
	data["user_id"] = uid
	if oid := strings.TrimSpace(l.lfOpenID.Get()); oid != "" {
		data["open_id"] = oid
	}
	newAcc := c.UpsertAccount("lfcharge", "", c.Str("lfcharge", "mobile"), data, l.asNew.Get())
	extra := ""
	if bname := bindAccountToBattery(c, l.forBatteryID, newAcc.ID); bname != "" {
		extra = "，并已绑定到电池「" + bname + "」"
	}
	if err := c.Save(effectiveConfigPath()); err != nil {
		l.note.Set("雷风账号保存失败: " + err.Error())
		return
	}
	l.asNew.Set(false)
	l.targetNote.Set("")
	l.forBatteryID = ""
	l.note.Set("雷风账号已保存并写入平台账号" + extra)
}
