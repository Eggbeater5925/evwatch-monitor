package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"evwatch/internal/source/chargeland"
	"evwatch/internal/source/lfcharge"
)

// ---------- 充电啦 watch 循环 ----------

func runChargelandWatch(args []string) int {
	app, c, err := loadApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fs := flag.NewFlagSet("chargeland watch", flag.ContinueOnError)
	f := addPlatformWatchFlags(fs, platformWatchFlags{interval: 300, intervalActive: 60, socCap: 100, noloadAfter: 180, maxPower: chargeland.DefaultMaxPower, progressMin: 30, batteryMaxAge: 300})
	if err := fs.Parse(args); err != nil {
		return 2
	}
	statePath := f.stateFile
	if statePath == "" {
		statePath = filepath.Join(dataDir(), ".chargeland_state.json")
	}
	st := chargeland.LoadWatchState(statePath)
	cl := app.ChargelandClient()
	opt := chargeland.WatchOptions{Interval: f.interval, IntervalActive: f.intervalActive, SocCap: f.socCap, MaxMinutes: f.maxMinutes, MaxCost: f.maxCost, NoAutoStop: f.noAutoStop, NoloadAfter: f.noloadAfter, MaxPower: f.maxPower, ProgressMin: f.progressMin, BatteryCSV: f.batteryCSV, BatteryMaxAge: f.batteryMaxAge}
	rate := chargeland.DefaultRateInfo()
	lastProgress := time.Now()
	stopAttempted := map[string]bool{}
	fmt.Printf("%s 充电啦监控启动  轮询 空闲 %ds / 在充 %ds 自动停: no=%v soc=%.0f maxMin=%.0f maxCost=%.0f\n", time.Now().Format("15:04:05"), opt.Interval, opt.IntervalActive, opt.NoAutoStop, opt.SocCap, opt.MaxMinutes, opt.MaxCost)
	for {
		ctx, cancel := withTimeout()
		sn, e := cl.Snapshot(ctx)
		cancel()
		if e != nil {
			fmt.Fprintln(os.Stderr, "接口报错:", e)
			if f.once {
				return 1
			}
			time.Sleep(time.Duration(opt.Interval) * time.Second)
			continue
		}
		now := time.Now().Unix()
		if sn.Idle {
			if st.Active != nil && *st.Active && st.OrderNo != "" {
				fmt.Printf("%s  · 充电结束 订单 %s\n", time.Now().Format("15:04:05"), st.OrderNo)
				st.LastEndNo = st.OrderNo
			}
			no := false
			st.Active = &no
			st.OrderNo, st.OrderID = "", ""
			st.Save(statePath)
			if f.once {
				return 0
			}
			time.Sleep(time.Duration(opt.Interval) * time.Second)
			continue
		}
		if sn.OrderNo != st.OrderNo {
			st.ResetRound(sn.OrderNo, sn.OrderID, sn.TS)
			lastProgress = time.Now()
			rate = chargeland.LoadRate(ctx, cl, sn.ChargeCode)
			fmt.Printf("%s  · 开始充电 订单 %s %s\n", time.Now().Format("15:04:05"), sn.OrderNo, sn.Station)
			watchPush(c, f.dryRun, chargeland.StartText(sn, rate))
		}
		yes := true
		st.Active = &yes
		st.Save(statePath)
		el := chargeland.ElapsedMinutes(sn, now)
		if sn.Power <= 0 && !st.NoloadAlerted && st.StartedAt > 0 && now-st.StartedAt >= int64(opt.NoloadAfter) {
			st.NoloadAlerted = true
			watchPush(c, f.dryRun, chargeland.IdleText(sn))
		}
		lim := rate.MaxPower
		if lim <= 0 {
			lim = opt.MaxPower
		}
		if sn.Power >= lim && !st.OverPowerAlerted {
			st.OverPowerAlerted = true
			watchPush(c, f.dryRun, chargeland.OverPowerText(sn, lim))
		}
		if rate.Free > 0 && el >= 0 && float64(el) >= rate.Free && !st.FreeWarned {
			st.FreeWarned = true
			watchPush(c, f.dryRun, chargeland.FreeEndText(sn, rate.Free))
		}
		if opt.ProgressMin > 0 && time.Since(lastProgress) >= time.Duration(opt.ProgressMin)*time.Minute {
			lastProgress = time.Now()
			watchPush(c, f.dryRun, chargeland.ProgressText(sn, el))
		}
		if f.once {
			fmt.Println(sn.Text())
			return 0
		}
		soc, _, hasBat := chargeland.ReadBatterySOC(opt.BatteryCSV, opt.BatteryMaxAge)
		if reason := chargeland.StopReason(sn, el, opt, soc, hasBat); reason != "" && !stopAttempted[sn.OrderNo] {
			stopAttempted[sn.OrderNo] = true
			fmt.Println("   → 自动结束：" + reason)
			sctx, scancel := withTimeout()
			_, se := cl.StopCharge(sctx, sn.OrderNo, sn.ChargeCode, sn.Gun, 1)
			scancel()
			if se != nil {
				fmt.Fprintln(os.Stderr, "   停止失败:", se)
				watchPush(c, f.dryRun, fmt.Sprintf("%s自动结束失败：%v（订单 %s）", chargeland.Tag, se, sn.OrderNo))
			} else {
				watchPush(c, f.dryRun, fmt.Sprintf("%s自动结束充电：%s。订单 %s，已充 %d 分钟，%s", chargeland.Tag, reason, sn.OrderNo, el, chargeland.FeeBits(sn)))
			}
		}
		time.Sleep(time.Duration(opt.IntervalActive) * time.Second)
	}
}

// ---------- 雷风 watch 循环 ----------

func runLfchargeWatch(args []string) int {
	app, c, err := loadApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fs := flag.NewFlagSet("lfcharge watch", flag.ContinueOnError)
	f := addPlatformWatchFlags(fs, platformWatchFlags{interval: 300, intervalActive: 60, socCap: 100, noloadAfter: 180, maxPower: lfcharge.DefaultMaxPower, progressMin: 30, batteryMaxAge: 300})
	if err := fs.Parse(args); err != nil {
		return 2
	}
	statePath := f.stateFile
	if statePath == "" {
		statePath = filepath.Join(dataDir(), ".lfcharge_state.json")
	}
	st := lfcharge.LoadWatchState(statePath)
	lc := app.LfchargeClient()
	opt := lfcharge.WatchOptions{Interval: f.interval, IntervalActive: f.intervalActive, SocCap: f.socCap, MaxMinutes: f.maxMinutes, MaxCost: f.maxCost, NoAutoStop: f.noAutoStop, NoloadAfter: f.noloadAfter, MaxPower: f.maxPower, ProgressMin: f.progressMin, BatteryCSV: f.batteryCSV, BatteryMaxAge: f.batteryMaxAge}
	rules := lfcharge.LoadRules(contextBg(), lc, c.Str("lfcharge", "device_qr_no"), 0)
	lastProgress := time.Now()
	stopAttempted := map[string]bool{}
	fmt.Printf("%s 雷风监控启动  轮询 空闲 %ds / 在充 %ds 自动停: no=%v soc=%.0f maxMin=%.0f maxCost=%.0f\n", time.Now().Format("15:04:05"), opt.Interval, opt.IntervalActive, opt.NoAutoStop, opt.SocCap, opt.MaxMinutes, opt.MaxCost)
	for {
		ctx, cancel := withTimeout()
		sn, e := lc.Snapshot(ctx)
		cancel()
		if e != nil {
			fmt.Fprintln(os.Stderr, "接口报错:", e)
			if f.once {
				return 1
			}
			time.Sleep(time.Duration(opt.Interval) * time.Second)
			continue
		}
		now := time.Now().Unix()
		if sn.Idle {
			if st.Active != nil && *st.Active && st.OrderNo != "" {
				fmt.Printf("%s  · 充电结束 订单 %s\n", time.Now().Format("15:04:05"), st.OrderNo)
				st.LastEndNo = st.OrderNo
			}
			no := false
			st.Active = &no
			st.OrderNo, st.OrderID = "", ""
			st.Save(statePath)
			if f.once {
				return 0
			}
			time.Sleep(time.Duration(opt.Interval) * time.Second)
			continue
		}
		if sn.OrderNo != st.OrderNo {
			st.ResetRound(sn.OrderNo, sn.OrderID, sn.TS)
			lastProgress = time.Now()
			fmt.Printf("%s  · 开始充电 订单 %s %s\n", time.Now().Format("15:04:05"), sn.OrderNo, sn.Station)
			watchPush(c, f.dryRun, lfcharge.StartText(sn, rules))
		}
		yes := true
		st.Active = &yes
		st.Save(statePath)
		el := lfcharge.ElapsedMinutes(sn, now)
		est := lfcharge.EstimateFee(sn, rules, now)
		if sn.Power <= 0 && !st.NoloadAlerted && st.StartedAt > 0 && now-st.StartedAt >= int64(opt.NoloadAfter) {
			st.NoloadAlerted = true
			watchPush(c, f.dryRun, lfcharge.IdleText(sn))
		}
		lim := opt.MaxPower
		if sn.Power >= lim && !st.OverPowerAlerted {
			st.OverPowerAlerted = true
			watchPush(c, f.dryRun, lfcharge.OverPowerText(sn, lim))
		}
		if opt.ProgressMin > 0 && time.Since(lastProgress) >= time.Duration(opt.ProgressMin)*time.Minute {
			lastProgress = time.Now()
			watchPush(c, f.dryRun, lfcharge.ProgressText(sn, el, &est))
		}
		if f.once {
			fmt.Println(sn.Text())
			return 0
		}
		soc, _, hasBat := lfcharge.ReadBatterySOC(opt.BatteryCSV, opt.BatteryMaxAge)
		if reason := lfcharge.StopReason(sn, el, opt, soc, hasBat, &est); reason != "" && !stopAttempted[sn.OrderNo] {
			first := st.StopFail == 0
			stopAttempted[sn.OrderNo] = true
			fmt.Println("   → 自动结束：" + reason)
			sctx, scancel := withTimeout()
			d, se := lc.StopCharge(sctx, sn.GatewayMac, sn.DeviceNo, sn.DeviceNum, c.Str("lfcharge", "plug_number"), c.Str("lfcharge", "plug_switch"), sn.OrderNo)
			scancel()
			ok := false
			if se == nil {
				if m, _ := d.(map[string]any); m != nil && fmt.Sprint(m["orderStatus"]) == "2" {
					ok = true
				}
			}
			if ok {
				st.StopFail = 0
				if first {
					watchPush(c, f.dryRun, fmt.Sprintf("%s自动结束充电：%s。订单 %s，已充 %d 分钟，%s", lfcharge.Tag, reason, sn.OrderNo, el, lfcharge.FeeBits(sn, &est)))
				}
			} else {
				st.StopFail++
				watchPush(c, f.dryRun, fmt.Sprintf("%s自动结束未生效（第 %d 次）：订单 %s 仍在充，下一轮继续重试", lfcharge.Tag, st.StopFail, sn.OrderNo))
			}
			st.Save(statePath)
		}
		time.Sleep(time.Duration(opt.IntervalActive) * time.Second)
	}
}

func contextBg() context.Context { return context.Background() }
