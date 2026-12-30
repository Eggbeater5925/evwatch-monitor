package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
	"evwatch/internal/core"
	"evwatch/internal/smscode"
	"evwatch/internal/source/sczx"
)

// 验证码收码与自动续签（跨平台共用部分）：
//   - 桌面端（Mac/Windows）：iPhone 快捷指令 POST 到公网信箱（ntfy）或局域网直连 → Broker（见 relay_desktop.go）。
//   - 安卓端：原生插件直接读本机短信 → 同一个 Broker（见 relay_android.go）。
// Broker 对两条路完全一致，因此 tower 303 自动续签逻辑无需区分来源。

var (
	reloginTowerFn  = core.ReloginTower
	reloginXiaohaFn = core.ReloginXiaoha
	reloginSczxFn   = core.ReloginSczx
)

var towerAutoReloginGate = struct {
	sync.Mutex
	lastTry map[string]time.Time
	running map[string]bool
}{lastTry: map[string]time.Time{}, running: map[string]bool{}}

var xiaohaAutoReloginGate = struct {
	sync.Mutex
	lastTry time.Time
	running bool
}{}

var sczxAutoReloginGate = struct {
	sync.Mutex
	lastTry time.Time
	running bool
}{}

func (a *app) initRelayBroker() {
	b := smscode.NewBroker()
	b.SetOnPush(func(it smscode.Item) {
		if a.win != nil {
			a.win.Update(func() {
				a.logf("信息", fmt.Sprintf("收到新验证码（序号 %d，%s）", it.Seq, maskCode(it.Code)))
				a.relayVer.Set(a.relayVer.Peek() + 1)
			})
		}
	})
	a.codeBroker = b
	a.relayVer = ui.NewSignal(0)
	a.ntfyTestNote = ui.NewSignal("")
	a.relayNote = ui.NewSignal("")
	a.relayAutoOn = ui.NewSignal(loadSourcesConfig().CodeRelay.AutoRelogin)
	a.initPlatformRelay()
}

func ensureSavedRelayConfig() (*config.Config, error) {
	c, err := config.Load(effectiveConfigPath())
	if err != nil {
		return nil, err
	}
	core.EnsureCodeRelay(c)
	if err := c.Save(effectiveConfigPath()); err != nil {
		return nil, err
	}
	return c, nil
}

func maskCode(c string) string {
	r := []rune(strings.TrimSpace(c))
	if len(r) < 4 {
		return "****"
	}
	return string(r[:2]) + "****"
}

func chargeTransitionAlert(prev, cur int, soc, current float64, hadData bool) string {
	if !hadData || prev == cur {
		return ""
	}
	switch cur {
	case 1:
		abs := current
		if abs < 0 {
			abs = -abs
		}
		return fmt.Sprintf("检测到开始充电：BMS SOC %.0f%%，电流 %.2f A", soc, abs)
	case 0, -1:
		if prev == 1 {
			return fmt.Sprintf("检测到充电停止/断电：BMS SOC %.0f%%（%s）", soc, chargeLabel(cur))
		}
	}
	return fmt.Sprintf("电池充电状态变化：%s → %s（SOC %.0f%%）", chargeLabel(prev), chargeLabel(cur), soc)
}

func (a *app) maybeAutoReloginExpired(c *config.Config, results []accountChargeResult, onDone func()) {
	if !c.CodeRelay.AutoRelogin || a.codeBroker == nil {
		return
	}
	for _, r := range results {
		if !r.AuthExpired {
			continue
		}
		acc := c.FindAccount(r.AccID)
		if acc == nil {
			continue
		}
		if acc.Platform == "pile" && acc.Mobile != "" {
			accID, mobile := acc.ID, acc.Mobile
			towerAutoReloginGate.Lock()
			if towerAutoReloginGate.running[accID] || time.Since(towerAutoReloginGate.lastTry[accID]) < 5*time.Minute {
				towerAutoReloginGate.Unlock()
				continue
			}
			towerAutoReloginGate.running[accID] = true
			towerAutoReloginGate.lastTry[accID] = time.Now()
			towerAutoReloginGate.Unlock()

			a.logf("提醒", "麦希充账号 "+acc.Name+" 登录过期，正在按手机号自动续签…")
			cfgCopy := loadSourcesConfig()
			go func(accID, mobile string, baseCfg *config.Config) {
				defer func() {
					towerAutoReloginGate.Lock()
					towerAutoReloginGate.running[accID] = false
					towerAutoReloginGate.Unlock()
				}()
				accNow := baseCfg.FindAccount(accID)
				if accNow == nil {
					return
				}
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				d, err := core.New(core.AccountConfig(baseCfg, accNow)).PileClient().LoginByPhone(ctx, mobile)
				cancel()
				msg := "麦希充自动续签成功，已刷新 token"
				if err != nil {
					msg = "麦希充自动续签失败: " + err.Error()
				} else if tok, _ := d["token"].(string); tok != "" {
					data := config.CopyMap(accNow.Data)
					data["token"] = tok
					data["mobile"] = mobile
					baseCfg.UpsertAccount("pile", accNow.Name, mobile, data, false)
					_ = baseCfg.Save(effectiveConfigPath())
				}
				a.logf("信息", msg)
				if a.win != nil {
					a.win.Update(func() {
						a.pileMultiNote.Set(msg)
						if err == nil {
							a.queryDashPileOrders()
						}
						if onDone != nil {
							onDone()
						}
					})
				}
			}(accID, mobile, cfgCopy)
			continue
		}
		if acc.Platform != "tower" {
			continue
		}
		accID, mobile := acc.ID, acc.Mobile
		towerAutoReloginGate.Lock()
		if towerAutoReloginGate.running[accID] || time.Since(towerAutoReloginGate.lastTry[accID]) < 5*time.Minute {
			towerAutoReloginGate.Unlock()
			continue
		}
		towerAutoReloginGate.running[accID] = true
		towerAutoReloginGate.lastTry[accID] = time.Now()
		towerAutoReloginGate.Unlock()

		a.logf("提醒", "铁塔账号 "+acc.Name+" 登录过期（303），触发自动短信重登…")
		cfgCopy := loadSourcesConfig()
		go func(accID, mobile string, baseCfg *config.Config) {
			_, err := reloginTowerFn(context.Background(), baseCfg, a.reloginCodeSource(), core.ReloginOpts{Mobile: mobile})
			towerAutoReloginGate.Lock()
			towerAutoReloginGate.running[accID] = false
			towerAutoReloginGate.Unlock()
			msg := "铁塔自动续签成功，已刷新 token"
			if err != nil {
				msg = "铁塔自动续签未完成: " + err.Error()
			}
			a.logf("信息", msg)
			if a.win != nil {
				a.win.Update(func() {
					a.pileMultiNote.Set(msg)
					if err == nil {
						a.queryDashPileOrders()
					}
					if onDone != nil {
						onDone()
					}
				})
			}
		}(accID, mobile, cfgCopy)
	}
}

// maybeAutoReloginXiaoha 在小哈接口返回 code=103（登录失效）时，若开启了自动续签且已配手机号，
// 自动发短信并等待含「哈啰 / 小哈」关键词的验证码重登刷新 token/ticket。
func (a *app) maybeAutoReloginXiaoha(err error) {
	if !core.IsXiaohaAuthExpired(err) {
		return
	}
	c := loadSourcesConfig()
	if !c.CodeRelay.AutoRelogin || a.codeBroker == nil {
		return
	}
	mobile := strings.TrimSpace(c.Str("xiaoha", "mobile"))
	if mobile == "" {
		return
	}
	xiaohaAutoReloginGate.Lock()
	if xiaohaAutoReloginGate.running || time.Since(xiaohaAutoReloginGate.lastTry) < 5*time.Minute {
		xiaohaAutoReloginGate.Unlock()
		return
	}
	xiaohaAutoReloginGate.running = true
	xiaohaAutoReloginGate.lastTry = time.Now()
	xiaohaAutoReloginGate.Unlock()

	a.logf("提醒", "小哈智电登录失效（code=103），触发自动短信续签…")
	go func(baseCfg *config.Config) {
		err := reloginXiaohaFn(context.Background(), baseCfg, a.reloginCodeSource(), core.ReloginOpts{
			Mobile:   mobile,
			SavePath: effectiveConfigPath(),
		})
		xiaohaAutoReloginGate.Lock()
		xiaohaAutoReloginGate.running = false
		xiaohaAutoReloginGate.Unlock()
		msg := "小哈智电自动续签成功，已刷新 token/ticket"
		if err != nil {
			msg = "小哈智电自动续签未完成: " + err.Error()
		}
		a.logf("信息", msg)
		if a.win != nil {
			a.win.Update(func() {
				a.xNote.Set(msg)
				if err == nil {
					a.refreshXiaohaOnline()
				}
			})
		}
	}(c)
}

// maybeAutoReloginSczx 在闪充智行接口返回 HTTP/业务 401 时，若开启了自动续签、
// 已保存手机号且有收码源，自动发短信并等含「闪充」关键词的新码重登刷新 token。
func (a *app) maybeAutoReloginSczx(err error) {
	if !errors.Is(err, sczx.ErrTokenInvalid) {
		return
	}
	c := loadSourcesConfig()
	if !c.CodeRelay.AutoRelogin || a.codeBroker == nil {
		return
	}
	mobile := strings.TrimSpace(c.Str("sczx", "mobile"))
	if mobile == "" {
		a.logf("提醒", "闪充智行 token 失效，但未保存手机号；请在登录中心填写手机号并重新登录")
		return
	}
	sczxAutoReloginGate.Lock()
	if sczxAutoReloginGate.running || time.Since(sczxAutoReloginGate.lastTry) < 5*time.Minute {
		sczxAutoReloginGate.Unlock()
		return
	}
	sczxAutoReloginGate.running = true
	sczxAutoReloginGate.lastTry = time.Now()
	sczxAutoReloginGate.Unlock()

	a.logf("提醒", "闪充智行登录失效（401），触发自动短信续签…")
	go func(baseCfg *config.Config) {
		e := reloginSczxFn(context.Background(), baseCfg, a.reloginCodeSource(), core.ReloginOpts{
			Mobile:   mobile,
			SavePath: effectiveConfigPath(),
		})
		sczxAutoReloginGate.Lock()
		sczxAutoReloginGate.running = false
		sczxAutoReloginGate.Unlock()
		msg := "闪充智行自动续签成功，已刷新 token"
		if e != nil {
			msg = "闪充智行自动续签未完成: " + e.Error()
		}
		a.logf("信息", msg)
		if a.win != nil {
			a.win.Update(func() {
				a.xNote.Set(msg)
				if e == nil {
					a.xFailCount.Set(0)
					a.refreshScxzOnline()
				}
			})
		}
	}(c)
}

// manualTestAutoRelogin 手动触发一次铁塔自动重登（会发一条短信，等码期间按需拉取收码源）。
func (a *app) manualTestAutoRelogin() {
	c := loadSourcesConfig()
	mobile := strings.TrimSpace(c.Str("tower", "mobile"))
	if mobile == "" {
		if acc := c.PrimaryAccount("tower"); acc != nil {
			mobile = acc.Mobile
		}
	}
	if mobile == "" {
		a.relayNote.Set("未配置铁塔手机号，先去「登录中心」登录一次")
		return
	}
	if a.codeBroker == nil {
		a.relayNote.Set("验证码 Broker 未初始化")
		return
	}
	a.relayNote.Set("正在发重登短信并等新验证码（只在等码窗口内访问收码源）…")
	go func() {
		base := loadSourcesConfig()
		_, err := reloginTowerFn(context.Background(), base, a.reloginCodeSource(), core.ReloginOpts{Mobile: mobile, Timeout: 3 * time.Minute})
		finish := func() {
			if err != nil {
				a.relayNote.Set("自动重登未完成: " + err.Error())
			} else {
				a.relayNote.Set("自动重登成功！token 已写回账号（收码拉取已停止）")
			}
		}
		if a.win != nil {
			a.win.Update(finish)
		} else {
			finish()
		}
	}()
}

// regenerateNtfyTopic 重新生成公网 ntfy 私密主题（旧地址立即弃用）。
func (a *app) regenerateNtfyTopic() {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		a.relayNote.Set("生成新主题失败: " + err.Error())
		return
	}
	c := loadSourcesConfig()
	c.CodeRelay.NtfyTopic = "evwatch-" + hex.EncodeToString(b[:])
	if c.CodeRelay.NtfyServer == "" {
		c.CodeRelay.NtfyServer = "https://ntfy.sh"
	}
	if err := c.Save(effectiveConfigPath()); err != nil {
		a.relayNote.Set("保存新主题失败: " + err.Error())
		return
	}
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
	a.relayNote.Set("已重新生成公网主题：旧地址立即失效，请把 iPhone 快捷指令的「推送地址 URL」换成新的公网地址")
}

func (a *app) displayNtfyPushURL(privacy bool) string {
	_ = a.srcVersion.Get()
	c := loadSourcesConfig()
	full := smscode.NtfyPushURL(smscode.NtfyOptions{Server: c.CodeRelay.NtfyServer, Topic: c.CodeRelay.NtfyTopic})
	if !privacy {
		return full
	}
	srv := strings.TrimRight(c.CodeRelay.NtfyServer, "/")
	if len(c.CodeRelay.NtfyTopic) > 10 {
		return srv + "/" + c.CodeRelay.NtfyTopic[:10] + "…（已脱敏）"
	}
	return srv + "/****"
}
