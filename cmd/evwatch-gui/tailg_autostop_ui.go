package main

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/config"
	"evwatch/internal/core"
)

func initTailgAutoStopDrafts(a *app) {
	sc := core.TgAutoStopFromConfig(loadSourcesConfig())
	a.tgAutoStopOn = ui.NewSignal(sc.Enabled)
	a.tgAutoStopMin = ui.NewSignal(strconv.Itoa(int(sc.MinMinutes)))
	a.tgAutoStopConfirm = ui.NewSignal(strconv.Itoa(sc.Confirm))
	a.tgAutoNote = ui.NewSignal("")
}

func (a *app) tailgAutoStopPanel() {
	ui.Box().Style(s.Radius(10), s.Padding(12), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface)).Children(func() {
		ui.Column().Style(s.Gap(8)).Children(func() {
			ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
				ui.Text("台铃充满自动停桩").Style(s.FontWeight(s.Bold))
				ui.Spacer()
				ui.PrimaryButton("保存自动停参数").OnClick(a.saveTailgAutoStopParams)
			})
			ui.Text("只在下方开关开启后执行（默认关闭）。开启后，当前台铃电池绑定的充电平台账号若有在充订单，台铃策略判「已充满」并连续确认达到次数后自动结束订单（支持铁塔 / 麦希充 / 荟铭）。开启期间电压采样自动加密到 60 秒；同一订单只自动停一次，停失败最多重试 3 次并推送提醒。").Style(small)
			ui.Row().Style(s.Gap(12), s.Wrap(true)).Children(func() {
				ui.Column().Style(s.Gap(4), s.Grow(1), s.Shrink(1)).Children(func() {
					ui.Text("最少充电分钟（1~120）").Style(fieldLabel)
					ui.TextInput(a.tgAutoStopMin).Label("自动停最少充电分钟").Placeholder("默认 10").Style(s.Width(s.Fill))
				})
				ui.Column().Style(s.Gap(4), s.Grow(1), s.Shrink(1)).Children(func() {
					ui.Text("连续确认次数（2~10）").Style(fieldLabel)
					ui.TextInput(a.tgAutoStopConfirm).Label("自动停连续确认次数").Placeholder("默认 2").Style(s.Width(s.Fill))
				})
			})
			ui.Switch(a.tgAutoStopOn, "开启台铃充满自动停桩（开关即点即生效）").OnChange(func() {
				a.autoSaveTailgAutoStopEnabled(a.tgAutoStopOn.Peek())
			})
			ui.Dynamic(func() {
				_ = a.srcVersion.Get()
				_ = a.tgDash.Get()
				ui.Text(a.tailgAutoStopStatusText()).Style(small)
			})
		})
	})
}

func (a *app) tailgAutoStopStatusText() string {
	lines := []string{}
	if n := strings.TrimSpace(a.tgAutoNote.Get()); n != "" {
		lines = append(lines, n)
	}
	sc := core.TgAutoStopFromConfig(loadSourcesConfig())
	if !sc.Enabled {
		lines = append(lines, "自动停桩状态：未开启（不会自动结束任何充电桩订单）")
		return strings.Join(lines, "\n")
	}
	st := core.LoadTailgAutoStopState(a.tgConfigDir())
	if st.OrderKey != "" {
		lines = append(lines, fmt.Sprintf("正在跟踪在充订单：阶段「%s」 · 判满确认 %d/%d 次 · 最近电压 %.2f V", core.StateLabel[st.LastState], st.Streak, sc.Confirm, st.LastVolt))
	} else if st.LastCheckedAt > 0 {
		lines = append(lines, fmt.Sprintf("自动停桩已开启：当前台铃绑定账号无在充订单（最近检查 %s）", time.Unix(st.LastCheckedAt, 0).Format("15:04:05")))
	} else {
		lines = append(lines, "自动停桩已开启：等待下一轮后台检查（可点上方开关下方说明查看绑定）")
	}
	if st.LastAction != "" {
		t := ""
		if st.LastActionAt > 0 {
			t = time.Unix(st.LastActionAt, 0).Format("01-02 15:04")
		}
		lines = append(lines, "最近自动停动作："+st.LastAction+" "+t)
	}
	return strings.Join(lines, "\n")
}

func (a *app) autoSaveTailgAutoStopEnabled(v bool) {
	prefix := "自动停桩已关闭（已保存）"
	if v {
		prefix = "自动停桩已开启（已保存，60 秒节奏监测）"
	}
	a.persistConfigNow(func(c *config.Config) {
		c.Src("tailg")["auto_stop_enabled"] = v
	}, a.tgAutoNote, prefix)
}

func (a *app) saveTailgAutoStopParams() {
	minF, err1 := strconv.ParseFloat(strings.TrimSpace(a.tgAutoStopMin.Peek()), 64)
	cf, err2 := strconv.Atoi(strings.TrimSpace(a.tgAutoStopConfirm.Peek()))
	if err1 != nil || minF < 1 || minF > 120 || err2 != nil || cf < 2 || cf > 10 {
		a.tgAutoNote.Set("保存失败：最少充电分钟需为 1~120，连续确认次数需为 2~10 的整数")
		return
	}
	c := loadSourcesConfig()
	c.Src("tailg")["auto_stop_min_minutes"] = minF
	c.Src("tailg")["auto_stop_confirm"] = float64(cf)
	if err := c.Save(effectiveConfigPath()); err != nil {
		a.tgAutoNote.Set("保存失败: " + err.Error())
		return
	}
	a.tgAutoStopMin.Set(strconv.Itoa(int(minF)))
	a.srcVersion.Set(a.srcVersion.Peek() + 1)
	a.tgAutoNote.Set("自动停参数已保存生效 " + time.Now().Format("15:04:05"))
}

// runTailgAutoStopBgAsync 在后台线程执行一次自动停检查（与后台 daemon 共享文件锁，绝不重复停单）。
func (a *app) runTailgAutoStopBgAsync(r core.Reading) {
	a.tgAutoStopMu.Lock()
	if a.tgAutoStopRun {
		a.tgAutoStopMu.Unlock()
		return
	}
	a.tgAutoStopRun = true
	a.tgAutoStopMu.Unlock()

	uctx := ui.Current()
	go func() {
		defer func() {
			a.tgAutoStopMu.Lock()
			a.tgAutoStopRun = false
			a.tgAutoStopMu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		kind, msg := core.RunTailgAutoStop(ctx, loadSourcesConfig(), a.tgConfigDir(), r)
		cancel()
		if kind != "" && msg != "" {
			a.logf("提醒", msg)
			a.pushAlert(msg)
		}
		uctx.Post(func() { a.srcVersion.Set(a.srcVersion.Peek() + 1) })
	}()
}
