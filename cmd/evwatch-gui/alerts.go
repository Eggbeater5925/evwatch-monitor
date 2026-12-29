package main

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"time"

	"evwatch/internal/charginglive"
	"evwatch/internal/core"
	"evwatch/internal/notify"
)

// syncChargingLive 在 Android / iOS 上于充电期间发布/更新常驻实时进度通知，
// 充满时先展示「已充满」并延时自动清除，未充电时自动清除。
func (a *app) syncChargingLive(sn snapshot) {
	if runtime.GOOS != "android" && runtime.GOOS != "ios" {
		return
	}
	a.liveMu.Lock()
	if sn.XChargeStat == 1 {
		a.liveWasXiaoha = true
		a.liveWasTailg = false
		a.liveFullUntil = time.Time{}
		a.liveMu.Unlock()

		pct := int(math.Round(sn.XSOC))
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		power := math.Abs(sn.XVolt * sn.XCurrent)
		title := fmt.Sprintf("小哈智电 · 充电中 %d%%", pct)
		body := fmt.Sprintf("%.2fV · %.1fA · %.0fW", sn.XVolt, math.Abs(sn.XCurrent), power)
		if sn.XRemain != "" {
			body += " · " + sn.XRemain
		}
		shortText := fmt.Sprintf("%d%%", pct)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = charginglive.Update(ctx, title, body, shortText, pct)
		}()
		return
	}
	if a.liveWasXiaoha {
		a.liveWasXiaoha = false
		if sn.XSOC >= 99 {
			until := time.Now().Add(2 * time.Minute)
			a.liveFullUntil = until
			a.liveMu.Unlock()
			body := fmt.Sprintf("%.2fV · 已充满", sn.XVolt)
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_, _ = charginglive.Update(ctx, "小哈智电 · 已充满 100%", body, "已充满", 100)
			}()
			time.AfterFunc(2*time.Minute, func() {
				a.liveMu.Lock()
				shouldClear := !a.liveWasXiaoha && !a.liveWasTailg && !a.liveFullUntil.IsZero() && !time.Now().Before(a.liveFullUntil)
				if shouldClear {
					a.liveFullUntil = time.Time{}
				}
				a.liveMu.Unlock()
				if shouldClear {
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
					defer cancel()
					_ = charginglive.Clear(ctx)
				}
			})
			return
		}
	}

	tg := a.tgDash.Peek()
	if tg.R.State == core.StateCharging {
		a.liveWasTailg = true
		a.liveFullUntil = time.Time{}
		a.liveMu.Unlock()
		title := fmt.Sprintf("台铃 · %s", tg.R.Label())
		body := fmt.Sprintf("整车电压 %.2fV", sn.TVolt)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = charginglive.Update(ctx, title, body, "充电中", -1)
		}()
		return
	}
	if a.liveWasTailg && tg.R.State == core.StateFull {
		a.liveWasTailg = false
		until := time.Now().Add(2 * time.Minute)
		a.liveFullUntil = until
		a.liveMu.Unlock()
		body := fmt.Sprintf("整车电压 %.2fV · 已充满", sn.TVolt)
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = charginglive.Update(ctx, "台铃 · 已充满", body, "已充满", 100)
		}()
		time.AfterFunc(2*time.Minute, func() {
			a.liveMu.Lock()
			shouldClear := !a.liveWasXiaoha && !a.liveWasTailg && !a.liveFullUntil.IsZero() && !time.Now().Before(a.liveFullUntil)
			if shouldClear {
				a.liveFullUntil = time.Time{}
			}
			a.liveMu.Unlock()
			if shouldClear {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				_ = charginglive.Clear(ctx)
			}
		})
		return
	}
	a.liveWasTailg = false
	if time.Now().Before(a.liveFullUntil) {
		a.liveMu.Unlock()
		return
	}
	a.liveFullUntil = time.Time{}
	a.liveMu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = charginglive.Clear(ctx)
	}()
}

// pushAlert 把告警推送到所有已启用的远程通道（钉钉/企微/Bark）和「本机推送」渠道，
// 完成后只写一条合并日志：几点推了什么内容、每个渠道结果如何（本机也是其中一条渠道）。
func (a *app) pushAlert(text string) {
	cfg := loadSourcesConfig()
	nc := cfg.Notify

	localSeg := "本机 未开启"
	localOK := false
	if nc.LocalEnabled && mygoNotifSupported() {
		title, body := notify.SplitTitleBody(text)
		if err := newLocalNotification(title, body); err == nil {
			localSeg, localOK = "本机 ✓", true
		} else {
			localSeg = "本机 ✗(" + shortChannelErr(err) + ")"
		}
	}

	go func() {
		res := notify.PushResults(nc, text)
		chans := []string{localSeg}
		failedCnt := 0
		attemptedCnt := 0
		if nc.LocalEnabled {
			attemptedCnt++
			if !localOK {
				failedCnt++
			}
		}
		anyRemoteConfigured := false
		for _, r := range res {
			if !r.Configured {
				continue
			}
			anyRemoteConfigured = true
			attemptedCnt++
			if r.Err == nil {
				chans = append(chans, r.Channel+" ✓")
			} else {
				chans = append(chans, r.Channel+" ✗("+shortChannelErr(r.Err)+")")
				failedCnt++
			}
		}
		if !anyRemoteConfigured {
			chans = append(chans, "远程未配置")
		}
		allOK := attemptedCnt > 0 && failedCnt == 0
		a.logPush(text, chans, allOK)
	}()
}
