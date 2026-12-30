// evwatch — control CLI for the evwatch (电巡) project.
//
// This is the CLI shell over internal/core. Both this and cmd/evwatch-gui call
// the same internal packages. Phase 1: config commands + status placeholder.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"evwatch/internal/autostart"
	"evwatch/internal/config"
	"evwatch/internal/core"
	"evwatch/internal/daemonrpc"
	"evwatch/internal/notify"
	"evwatch/internal/proclock"
	"evwatch/internal/source/tower"
	"evwatch/internal/store"
	"evwatch/internal/update"
)

func usage() {
	fmt.Print(`evwatch — 电巡 CLI

Usage:
  evwatch config path
  evwatch config show
  evwatch config import-legacy [--root dir] [--out file]
  evwatch status [--json]
  evwatch xiaoha status|limit [--set N]|gps|login-send|login|relogin --code|--code-file|--code-cmd
  evwatch sczx status [--sn SN] [--json]|list|gps [--sn SN]|login-send [--phone P]|login --code CODE
  evwatch tailg
  evwatch tower status|list|watch|stop|start|login-send|login|relogin|whoami
  evwatch pile [login --phone]|watch [--once]
  evwatch huiming [watch --once]
  evwatch chargeland ping|status|orders|once|fee|sim|watch|stop
  evwatch lfcharge ping|status|orders|once|fee|sim|watch|stop
  evwatch db path|init|stats|import-csv [--battery file]
  evwatch autostart show|status|install|uninstall
  evwatch daemon [--once] [--interval seconds] [--flip-confirm N] [--flip-hold N] [--ride-current A] [--ride-silence S] [--no-ride]

Config file: os.UserConfigDir()/evwatch/config.json
`)
}

var cliAccountKey, cliAccountPlatform string

// stripAccountArg 从子命令参数中取出 --account <ID|手机号|备注名>，让多账号用户
// 不改主用账号也能临时指定某个平台小号执行 tower/pile/huiming 命令。
func stripAccountArg(platform string, args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--account" || a == "-account" {
			if i+1 < len(args) {
				cliAccountPlatform, cliAccountKey = platform, args[i+1]
				i++
			}
			continue
		}
		if strings.HasPrefix(a, "--account=") {
			cliAccountPlatform, cliAccountKey = platform, strings.TrimPrefix(a, "--account=")
			continue
		}
		out = append(out, a)
	}
	return out
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	switch os.Args[1] {
	case "config":
		os.Exit(cmdConfig(os.Args[2:]))
	case "status":
		os.Exit(cmdStatus(os.Args[2:]))
	case "plan-current":
		os.Exit(cmdPlanCurrent(os.Args[2:]))
	case "fee":
		os.Exit(cmdFee(os.Args[2:]))
	case "billing-check":
		os.Exit(cmdBillingCheck(os.Args[2:]))
	case "sim":
		os.Exit(cmdSim(os.Args[2:]))
	case "autostart":
		os.Exit(cmdAutostart(os.Args[2:]))
	case "daemon":
		os.Exit(cmdDaemon(os.Args[2:]))
	case "db":
		os.Exit(cmdDB(os.Args[2:]))
	case "xiaoha":
		os.Exit(cmdXiaoha(os.Args[2:]))
	case "sczx":
		os.Exit(cmdScxz(os.Args[2:]))
	case "tailg":
		os.Exit(cmdTailg(os.Args[2:]))
	case "tower":
		os.Exit(cmdTower(stripAccountArg("tower", os.Args[2:])))
	case "pile":
		os.Exit(cmdPile(stripAccountArg("pile", os.Args[2:])))
	case "huiming":
		os.Exit(cmdHuiming(stripAccountArg("huiming", os.Args[2:])))
	case "chargeland":
		os.Exit(cmdChargeland(stripAccountArg("chargeland", os.Args[2:])))
	case "lfcharge":
		os.Exit(cmdLfcharge(stripAccountArg("lfcharge", os.Args[2:])))
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func redact(s string) string {
	if len(s) > 10 {
		return s[:4] + "…" + s[len(s)-3:]
	}
	return "***"
}

func cmdConfig(args []string) int {
	if len(args) == 0 {
		fmt.Println("usage: evwatch config path|show|import-legacy")
		return 2
	}
	switch args[0] {
	case "path":
		fmt.Println(config.DefaultPath())
	case "show":
		c, err := config.Load("")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		// print a redacted-ish view: never whole token values.
		for name, m := range c.Sources {
			fmt.Printf("[%s]\n", name)
			for k, v := range m {
				sv := fmt.Sprint(v)
				if strings.Contains(strings.ToLower(k), "token") || strings.Contains(strings.ToLower(k), "ticket") || strings.Contains(strings.ToLower(k), "auth") || strings.Contains(strings.ToLower(k), "secret") {
					sv = redact(sv)
				}
				fmt.Printf("  %s = %s\n", k, sv)
			}
		}
		fmt.Printf("watch: interval=%ds low=%d%% milestones=%v\n", c.Watch.IntervalSec, c.Watch.LowPercent, c.Watch.Milestones)
		fmt.Printf("vehicles=%d batteries=%d chargers=%d autostart=%v\n", len(c.Vehicles), len(c.Batteries), len(c.Chargers), c.Autostart)
	case "import-legacy":
		fs := flag.NewFlagSet("import-legacy", flag.ContinueOnError)
		root := fs.String("root", ".", "evwatch repo root")
		out := fs.String("out", "", "output path (default: config.DefaultPath())")
		if err := fs.Parse(args[1:]); err != nil {
			return 2
		}
		c, err := config.ImportLegacy(*root)
		if err != nil {
			fmt.Fprintln(os.Stderr, "import-legacy:", err)
			return 1
		}
		p := *out
		if p == "" {
			p = config.DefaultPath()
		}
		if err := c.Save(p); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("已导入 -> %s\n", p)
		fmt.Printf("sources: ")
		for k := range c.Sources {
			fmt.Printf("%s ", k)
		}
		fmt.Println()
		return 0
	default:
		fmt.Fprintln(os.Stderr, "usage: evwatch config path|show|import-legacy")
		return 2
	}
	return 0
}

// cmdStatus prints configured sources and (when configured) the live Xiaoha snapshot.
func cmdStatus(args []string) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "json output")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	c, err := config.Load("")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}

	out := map[string]any{"sources": map[string]bool{}, "vehicles": len(c.Vehicles), "batteries": len(c.Batteries), "chargers": len(c.Chargers)}
	for k := range c.Sources {
		out["sources"].(map[string]bool)[k] = true
	}
	app := core.New(c)
	var xsn any
	var xerr string
	if app.XiaohaConfigured() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		sn, no, e := app.XiaohaSnapshot(ctx)
		cancel()
		if e != nil {
			xerr = e.Error()
		} else {
			xsn = map[string]any{"batteryNo": no, "volt": sn.Volt, "current": sn.Current, "soc": sn.SOC, "chargeStatus": sn.ChargeStat, "report": sn.Report, "cells": len(sn.Cells)}
		}
	}
	var ssn any
	var serr string
	if app.SczxConfigured() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		s, no, e := app.SczxSnapshot(ctx)
		cancel()
		if e != nil {
			serr = e.Error()
		} else {
			ssn = map[string]any{"batteryNo": no, "volt": s.Voltage, "current": s.Current, "soc": s.SOC,
				"status": s.Status, "statusText": s.StatusText, "charging": s.Charging, "online": s.Online,
				"remain": s.Remain, "rangeKm": s.RangeKm, "soh": s.SOH, "cycles": s.Cycles, "uploadtime": s.UploadTimeRaw}
		}
	}
	var tv float64
	var terr string
	if app.TailgConfigured() {
		ctx2, cancel2 := context.WithTimeout(context.Background(), 20*time.Second)
		v, e := app.TailgVoltage(ctx2)
		cancel2()
		if e != nil {
			terr = e.Error()
		} else {
			tv = v
		}
	}
	if *asJSON {
		if xsn != nil {
			out["xiaoha"] = xsn
		}
		if xerr != "" {
			out["xiaoha_error"] = xerr
		}
		if ssn != nil {
			out["sczx"] = ssn
		}
		if serr != "" {
			out["sczx_error"] = serr
		}
		if terr != "" {
			out["tailg_error"] = terr
		} else if tv > 0 {
			out["tailg_voltage"] = tv
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	fmt.Println("evwatch status")
	for k := range c.Sources {
		fmt.Printf("  source %-8s configured\n", k)
	}
	if xerr != "" {
		fmt.Printf("  xiaoha: ERROR %s\n", xerr)
	} else if m, ok := xsn.(map[string]any); ok {
		fmt.Printf("  xiaoha: %s  %.2fV  %.1fA  SOC %.0f%%  chargeStatus=%v  cells=%v  %v\n", m["batteryNo"], m["volt"], m["current"], m["soc"], m["chargeStatus"], m["cells"], m["report"])
	}
	if serr != "" {
		fmt.Printf("  闪充智行: ERROR %s\n", serr)
	} else if m, ok := ssn.(map[string]any); ok {
		fmt.Printf("  闪充智行: %s  %.2fV  %.2fA  SOC %.0f%%  status=%v(%v)  range=%.0fkm  SOH=%.0f%%  uploadtime=%v\n",
			m["batteryNo"], m["volt"], m["current"], m["soc"], m["status"], m["statusText"], m["rangeKm"], m["soh"], m["uploadtime"])
	}
	if terr != "" {
		fmt.Printf("  tailg: ERROR %s\n", terr)
	} else if tv > 0 {
		fmt.Printf("  tailg: %.1fV\n", tv)
	}
	if app.TowerConfigured() {
		ctx3, cancel3 := context.WithTimeout(context.Background(), 20*time.Second)
		data, e := app.TowerClient().Charging(ctx3)
		cancel3()
		if e != nil {
			fmt.Printf("  tower: ERROR %v\n", e)
		} else {
			fmt.Printf("  tower: %s\n", tower.SnapshotFromData(data).Text())
		}
	}
	fmt.Printf("  vehicles=%d batteries=%d chargers=%d\n", len(c.Vehicles), len(c.Batteries), len(c.Chargers))
	return 0
}

func cmdAutostart(args []string) int {
	if len(args) == 0 {
		fmt.Println("usage: evwatch autostart show|status|install|uninstall")
		return 2
	}
	exe, _ := os.Executable()
	switch args[0] {
	case "show":
		body, err := autostart.Render(runtime.GOOS, exe)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println(body)
		return 0
	case "status":
		fmt.Printf("installed=%v path=%s\n", autostart.Installed(), autostart.Path(runtime.GOOS))
		return 0
	case "install":
		p, err := autostart.Install(exe)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println("installed:", p)
		return 0
	case "uninstall":
		if err := autostart.Uninstall(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println("uninstalled")
		return 0
	}
	fmt.Println("unknown autostart subcommand")
	return 2
}

// daemon 覆盖参数（旧 battery_watch 的 --flip-confirm / --flip-hold / --ride-* 命令行开关）。
type daemonOverrideOpts struct {
	applied               bool
	flipConfirm, flipHold int
	rideCurrent           float64
	rideSilence           int
	noRide                bool
}

var daemonOverrides daemonOverrideOpts

func (o *daemonOverrideOpts) apply(c *config.Config) {
	if !o.applied {
		return
	}
	if o.flipConfirm >= 0 {
		c.Watch.FlipConfirm = o.flipConfirm
	}
	if o.flipHold >= 0 {
		c.Watch.FlipHold = o.flipHold
	}
	if o.noRide {
		c.Watch.RideEnabled = config.BoolPtr(false)
	} else if o.rideSilence > 0 {
		c.Watch.RideEnabled = config.BoolPtr(true)
	}
	if o.rideCurrent > 0 {
		c.Watch.RideCurrent = o.rideCurrent
	}
	if o.rideSilence > 0 {
		c.Watch.RideSilence = o.rideSilence
	}
}

func cmdDaemon(args []string) int {
	fs := flag.NewFlagSet("daemon", flag.ContinueOnError)
	once := fs.Bool("once", false, "run one tick and exit")
	interval := fs.Int("interval", 0, "seconds (0 = adaptive from config watch)")
	cfgPath := fs.String("config", "", "config.json path (default user config dir)")
	flipConfirm := fs.Int("flip-confirm", -1, "充电状态翻转需连续 N 次确认（1=关闭防抖；覆盖 watch.flip_confirm）")
	flipHold := fs.Int("flip-hold", -1, "新状态需持续 N 秒才认（覆盖 watch.flip_hold）")
	rideCurrent := fs.Float64("ride-current", 0, "放电电流阈值 A（默认 2.0，覆盖 watch.ride_current）")
	rideSilence := fs.Int("ride-silence", 0, "静默 N 秒判车关闭（默认 600，覆盖 watch.ride_silence）")
	noRide := fs.Bool("no-ride", false, "关闭骑行记录")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	daemonOverrides = struct {
		applied               bool
		flipConfirm, flipHold int
		rideCurrent           float64
		rideSilence           int
		noRide                bool
	}{applied: *flipConfirm >= 0 || *flipHold >= 0 || *rideCurrent > 0 || *rideSilence > 0 || *noRide,
		flipConfirm: *flipConfirm, flipHold: *flipHold, rideCurrent: *rideCurrent, rideSilence: *rideSilence, noRide: *noRide}
	dir := filepath.Dir(config.DefaultPath())
	if strings.TrimSpace(*cfgPath) != "" {
		dir = filepath.Dir(*cfgPath)
	}
	_ = os.MkdirAll(dir, 0o755)
	release, ok, err := proclock.TryLock(filepath.Join(dir, "daemon.lock"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "daemon lock:", err)
		return 1
	}
	if !ok {
		fmt.Println("evwatch daemon 已有实例在运行（单实例锁生效），本次直接退出")
		return 0
	}
	defer release()

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	runGuarded := func() (bool, bool, core.PollPolicy) {
		daemonTickMu.Lock()
		defer daemonTickMu.Unlock()
		active, fail, pol := runDaemonTick(*cfgPath, *interval)
		if daemonRPCSrv != nil {
			mode := "idle"
			if fail {
				mode = "error"
			} else if active {
				mode = "active"
			}
			daemonRPCSrv.SetStatus(active, mode)
		}
		return active, fail, pol
	}

	if !*once {
		srv, rpcErr := daemonrpc.NewServer(dir, update.CurrentVersion, func() {
			_, _, _ = runGuarded()
		})
		if rpcErr != nil {
			fmt.Fprintf(os.Stderr, "daemon rpc init: %v\n", rpcErr)
		} else {
			daemonRPCSrv = srv
			defer func() {
				srv.Close()
				daemonRPCSrv = nil
			}()
		}
	}

	var fails int
	for {
		active, fail, pol := runGuarded()
		if *once {
			return 0
		}
		if fail {
			fails++
		} else {
			fails = 0
		}
		sleepSec := pol.IdleSec
		if *interval > 0 {
			sleepSec = *interval
		} else if fails >= 3 {
			sleepSec = pol.ErrorBackoffSec
		} else if active {
			sleepSec = pol.ActiveSec
		}
		if cNow, err := config.Load(*cfgPath); err == nil && cNow.Src("tailg") != nil {
			if m := cNow.Src("tailg"); m["authorization"] != nil {
				sc := core.TgStrategyFromConfig(cNow)
				dir := filepath.Dir(config.DefaultPath())
				if strings.TrimSpace(*cfgPath) != "" {
					dir = filepath.Dir(*cfgPath)
				}
				asc := core.TgAutoStopFromConfig(cNow)
				gateSec := sc.IntervalSec
				if asc.Enabled {
					gateSec = 60
				}
				_, _, lastTS, _ := core.LastTailgStrategyState(dir, sc)
				dueIn := gateSec - int(time.Now().Unix()-int64(lastTS))
				if dueIn > 5 && dueIn < sleepSec {
					sleepSec = dueIn
				}
				if asc.Enabled && sleepSec > 45 {
					sleepSec = 45
				}
			}
		}
		if sleepSec < 15 {
			sleepSec = 15
		}
		timer := time.NewTimer(time.Duration(sleepSec) * time.Second)
		select {
		case <-timer.C:
		case <-sigCh:
			timer.Stop()
			return 0
		}
	}
}

var (
	daemonRPCSrv *daemonrpc.Server
	daemonTickMu sync.Mutex
)

func daemonLog(tag, msg string) {
	if daemonRPCSrv != nil {
		daemonRPCSrv.AddLog(tag, msg, nil, false)
	}
}

func daemonLogPush(msg string, chans []string, ok bool) {
	if daemonRPCSrv != nil {
		daemonRPCSrv.AddLog("推送", msg, chans, ok)
	}
}

func runDaemonTick(cfgPath string, secOverride int) (active bool, xErr bool, pol core.PollPolicy) {
	c, err := config.Load(cfgPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		return false, true, core.PollPolicyFromConfig(config.WatchConfig{})
	}
	daemonOverrides.apply(c)
	pol = core.PollPolicyFromConfig(c.Watch)
	app := core.New(c)
	alertDir := filepath.Dir(config.DefaultPath())
	if strings.TrimSpace(cfgPath) != "" {
		alertDir = filepath.Dir(cfgPath)
	}
	eng := core.NewAlertEngine(filepath.Join(alertDir, "alerts_state.json"), c.Watch.Milestones, c.Watch.LowPercent)
	var xsBatt *tower.BattSample
	var xsBattNo string
	var sczxBatt *tower.BattSample
	var sczxBattNo string

	if app.XiaohaConfigured() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		sn, no, e := app.XiaohaSnapshot(ctx)
		cancel()
		if e != nil {
			fmt.Printf("%s xiaoha ERROR %v\n", time.Now().Format("15:04:05"), e)
			daemonLog("错误", "小哈在线刷新失败: "+e.Error())
			xErr = true
		} else {
			charging := sn.ChargeStat == 1
			active = charging || sn.Current > 0.05 || sn.Current < -0.05
			xsBatt = xiaohaBattSample(int(sn.SOC), sn.ChargeStat, sn.Current)
			xsBattNo = no
			fmt.Printf("%s xiaoha %.2fV %.1fA SOC %.0f%% charging=%v\n", time.Now().Format("15:04:05"), sn.Volt, sn.Current, sn.SOC, charging)
			daemonLog("遥测状态", fmt.Sprintf("小哈 %s SOC %.0f%% %.2fV %.1fA %d串", no, sn.SOC, sn.Volt, sn.Current, len(sn.Cells)))
			if b, e := json.Marshal(map[string]any{
				"OK": true, "XVolt": sn.Volt, "XSOC": sn.SOC, "XCurrent": sn.Current,
				"XChargeStat": sn.ChargeStat, "XRemain": sn.Remain, "XEndurance": sn.Endurance,
				"XBatteryNo": no, "XReport": sn.Report, "XSource": "xiaoha",
			}); e == nil {
				if st, e := store.Open(""); e == nil {
					_ = st.SaveLatest("gui_snapshot_xiaoha", time.Now().Unix(), b)
					st.Close()
				}
			}
			if st, e := store.Open(""); e == nil {
				_ = st.AddBatterySample(store.Sample{TS: time.Now().Unix(), Volt: sn.Volt, SOC: sn.SOC, Current: sn.Current, ChargeStatus: sn.ChargeStat, BatteryNo: no, Report: sn.Report, Remain: sn.Remain, Endurance: sn.Endurance})
				st.Close()
			}
			rules := core.ResolveAlertRules(c)
			sample := core.AlertSample{
				BatteryNo:  no,
				Volt:       sn.Volt,
				Current:    sn.Current,
				SOC:        sn.SOC,
				ChargeStat: sn.ChargeStat,
				Charging:   charging,
				Remain:     sn.Remain,
				Endurance:  sn.Endurance,
				CapacityAh: sn.AH,
				EnvTemp:    sn.EnvTemp,
				MosTemp:    sn.MosTemp,
				HasTemp:    sn.EnvTemp != 0 || sn.MosTemp != 0,
			}
			msgs := eng.EvaluateWith(sample, rules, filepath.Join(alertDir, "alerts_state.json"))
			rt := core.NewRideTracker(core.RideStatePathFor(alertDir, no), core.RideConfigFromConfig(c))
			rideMsgs, rideRec := rt.FeedResult(core.RideSample{TS: time.Now().Unix(), Current: sn.Current, SOC: sn.SOC, Cap: core.ParseAh(sn.Remain), Volt: sn.Volt}, charging)
			if rideRec != nil {
				if st, err := store.Open(""); err == nil {
					_ = st.AddRideRecord(store.RideRecord{
						StartTS: rideRec.StartTS, EndTS: rideRec.EndTS, Duration: rideRec.Duration,
						StartSOC: rideRec.StartSOC, EndSOC: rideRec.EndSOC,
						StartCap: rideRec.StartCap, EndCap: rideRec.EndCap,
						StartVolt: rideRec.StartVolt, EndVolt: rideRec.EndVolt,
						UsedAh: rideRec.UsedAh, UsedKWh: rideRec.UsedKWh,
						BatteryNo: no,
					})
					_ = st.Close()
				}
			}
			msgs = append(msgs, rideMsgs...)
			for _, m := range msgs {
				parts := []string{}
				for _, r := range notify.PushResults(c.Notify, m) {
					if !r.Configured {
						continue
					}
					if r.Err == nil {
						parts = append(parts, r.Channel+" ✓")
					} else {
						parts = append(parts, r.Channel+" ✗")
					}
				}
				fmt.Printf("%s 推送告警: %s → %s\n", time.Now().Format("15:04:05"), m, strings.Join(parts, " · "))
			}
		}
	}
	if app.SczxConfigured() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		ss, _, e := app.SczxSnapshot(ctx)
		cancel()
		if e != nil {
			fmt.Printf("%s sczx ERROR %v\n", time.Now().Format("15:04:05"), e)
			daemonLog("错误", "闪充智行在线刷新失败: "+e.Error())
			xErr = true
		} else {
			charging := ss.Charging
			if charging || ss.Current > 0.05 || ss.Current < -0.05 {
				active = true
			}
			if ss.Online {
				status := "0"
				if charging {
					status = "1"
				}
				sczxBatt = &tower.BattSample{SOC: int(math.Round(ss.SOC)), HasSOC: true, Status: status, Current: ss.Current, HasCurrent: true}
				sczxBattNo = ss.SN
			}
			ts := time.Now().Unix()
			if !ss.UploadedAt.IsZero() {
				ts = ss.UploadedAt.Unix()
			}
			norm := 0
			if charging {
				norm = 1
			}
			fmt.Printf("%s sczx %.2fV %.2fA SOC %.0f%% charging=%v status=%s\n", time.Now().Format("15:04:05"), ss.Voltage, ss.Current, ss.SOC, charging, ss.StatusText)
			daemonLog("遥测状态", fmt.Sprintf("闪充智行 %s SOC %.0f%% %.2fV %.2fA %s", ss.SN, ss.SOC, ss.Voltage, ss.Current, ss.StatusText))
			// GUI 后台服务模式通过 latest.gui_snapshot 读取当前快照。
			if b, e := json.Marshal(map[string]any{
				"OK": true, "XVolt": ss.Voltage, "XSOC": ss.SOC, "XCurrent": ss.Current,
				"XChargeStat": norm, "XRemain": ss.Remain, "XEndurance": fmt.Sprintf("%.0fkm", ss.RangeKm),
				"XBatteryNo": ss.SN, "XReport": ss.UploadTimeRaw, "XSource": "sczx",
				"XStatusRaw": ss.Status, "XStatusText": ss.StatusText, "XOnline": ss.Online, "XUploadUnix": ts,
				"XBatteryID": ss.BatteryID, "XBmsSn": ss.BMSSN, "XProviderID": ss.ProviderID, "XBmsType": ss.BMSType,
			}); e == nil {
				if st, e := store.Open(""); e == nil {
					_ = st.SaveLatest("gui_snapshot_sczx", time.Now().Unix(), b)
					st.Close()
				}
			}
			if st, e := store.Open(""); e == nil {
				_ = st.AddBatterySample(store.Sample{TS: ts, Volt: ss.Voltage, SOC: ss.SOC, Current: ss.Current, ChargeStatus: norm, BatteryNo: ss.SN, Report: ss.UploadTimeRaw, Remain: ss.Remain, Endurance: fmt.Sprintf("%.0fkm", ss.RangeKm)})
				st.Close()
			}
			// 离线不是「充电结束」：不喂告警/骑行/自动停桩状态机。
			if ss.Online {
				capAh := 0.0
				if ss.SOC >= 5 && ss.SOC <= 100 && ss.RemainingAh > 0 {
					capAh = ss.RemainingAh / (ss.SOC / 100)
				}
				rules := core.ResolveAlertRules(c)
				sample := core.AlertSample{
					BatteryNo:  ss.SN,
					Volt:       ss.Voltage,
					Current:    ss.Current,
					SOC:        ss.SOC,
					ChargeStat: norm,
					Charging:   charging,
					Remain:     ss.Remain,
					Endurance:  fmt.Sprintf("%.0fkm", ss.RangeKm),
					CapacityAh: capAh,
					EnvTemp:    ss.EnvTempC,
					MosTemp:    ss.MosTempC,
					HasTemp:    true,
				}
				msgs := eng.EvaluateWith(sample, rules, filepath.Join(alertDir, "alerts_state.json"))
				rt := core.NewRideTracker(core.RideStatePathFor(alertDir, ss.SN), core.RideConfigFromConfig(c))
				rideMsgs, rideRec := rt.FeedResult(core.RideSample{TS: time.Now().Unix(), Current: ss.Current, SOC: ss.SOC, Cap: ss.RemainingAh, Volt: ss.Voltage}, charging)
				if rideRec != nil {
					if st, err := store.Open(""); err == nil {
						_ = st.AddRideRecord(store.RideRecord{
							StartTS: rideRec.StartTS, EndTS: rideRec.EndTS, Duration: rideRec.Duration,
							StartSOC: rideRec.StartSOC, EndSOC: rideRec.EndSOC,
							StartCap: rideRec.StartCap, EndCap: rideRec.EndCap,
							StartVolt: rideRec.StartVolt, EndVolt: rideRec.EndVolt,
							UsedAh: rideRec.UsedAh, UsedKWh: rideRec.UsedKWh,
							BatteryNo: ss.SN,
						})
						_ = st.Close()
					}
				}
				msgs = append(msgs, rideMsgs...)
				for _, m := range msgs {
					parts := []string{}
					for _, r := range notify.PushResults(c.Notify, m) {
						if !r.Configured {
							continue
						}
						if r.Err == nil {
							parts = append(parts, r.Channel+" ✓")
						} else {
							parts = append(parts, r.Channel+" ✗")
						}
					}
					fmt.Printf("%s 推送告警: %s → %s\n", time.Now().Format("15:04:05"), m, strings.Join(parts, " · "))
				}
			}
		}
	}
	if app.TailgConfigured() {
		sc := core.TgStrategyFromConfig(c)
		autoStop := core.TgAutoStopFromConfig(c)
		gateSec := sc.IntervalSec
		if autoStop.Enabled {
			gateSec = 60
		}
		_, _, lastTS, hasPts := core.LastTailgStrategyState(alertDir, sc)
		nowSec := float64(time.Now().Unix())
		if !hasPts || nowSec-lastTS >= float64(gateSec) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			v, e := app.TailgVoltage(ctx)
			cancel()
			if e != nil {
				fmt.Printf("%s tailg INFO %v\n", time.Now().Format("15:04:05"), e)
			} else {
				r, prevState, se := core.StepTailgWithVoltage(alertDir, sc, nowSec, v)
				if se != nil {
					fmt.Printf("%s tailg 状态保存失败 %v\n", time.Now().Format("15:04:05"), se)
				}
				fmt.Printf("%s tailg %.2fV %s（%s）\n", time.Now().Format("15:04:05"), v, r.Label(), r.Reason)
				if r.State == core.StateFull && prevState != core.StateFull && sc.NotifyFull {
					pushMergedNotify(c.Notify, core.FormatTailgFullNotice(v, r.Reason))
				}
				if r.State == core.StateCharging && prevState != core.StateCharging && sc.NotifyStart {
					pushMergedNotify(c.Notify, core.FormatTailgStartNotice(v))
				}
				if autoStop.Enabled {
					kind, msg := core.RunTailgAutoStop(context.Background(), c, alertDir, r)
					if kind != "" {
						fmt.Printf("%s tailg-autostop [%s] %s\n", time.Now().Format("15:04:05"), kind, strings.ReplaceAll(msg, "\n", " | "))
						pushMergedNotify(c.Notify, msg)
					}
				}
			}
		}
	}
	if app.TowerConfigured() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		d, e := app.TowerClient().Charging(ctx)
		cancel()
		if e != nil {
			fmt.Printf("%s tower ERROR %v\n", time.Now().Format("15:04:05"), e)
		} else {
			sn := tower.SnapshotFromData(d)
			fmt.Printf("%s tower %s\n", time.Now().Format("15:04:05"), sn.Text())
			bmsBatt := xsBatt
			if bmsBatt == nil {
				bmsBatt = sczxBatt
			}
			if v := daemonTowerGuard.feed(sn, bmsBatt); v != nil {
				fmt.Printf("%s tower STOP [%s] %s\n", time.Now().Format("15:04:05"), v.Source, v.Reason)
				ctx2, c2 := context.WithTimeout(context.Background(), 20*time.Second)
				e := app.TowerClient().EndCharge(ctx2, sn.PlugID, sn.OrderNum, true)
				c2()
				if e != nil {
					fmt.Printf("%s tower 自动停桩失败: %v\n", time.Now().Format("15:04:05"), e)
					daemonLog("错误", fmt.Sprintf("铁塔自动停桩失败 %s: %v", sn.OrderNum, e))
				} else {
					fmt.Printf("%s tower 已结束桩侧订单 %s\n", time.Now().Format("15:04:05"), sn.OrderNum)
					daemonLog("提醒", fmt.Sprintf("已结束桩侧订单 %s（%s）：%s", sn.OrderNum, sn.Station, v.Reason))
					pushMergedNotify(c.Notify, fmt.Sprintf("【电池充满已自动停桩】\n%s\n订单：%s（%s）", v.Reason, sn.OrderNum, sn.Station))
				}
			}
		}
	}
	for _, bt := range []struct {
		source string
		no     string
		batt   *tower.BattSample
	}{{"xiaoha", xsBattNo, xsBatt}, {"sczx", sczxBattNo, sczxBatt}} {
		if bt.batt == nil || !daemonXiaohaAutoStop.ShouldCheck(bt.batt.Status == "1", float64(bt.batt.SOC)) {
			continue
		}
		for _, ev := range daemonXiaohaAutoStop.StepForBattery(context.Background(), c, bt.source, bt.no, bt.batt, "tower") {
			if ev.OK {
				fmt.Printf("%s %s 已结束桩侧订单 %s（%s）\n", time.Now().Format("15:04:05"), ev.Platform, ev.OrderID, ev.AccName)
				daemonLog("提醒", fmt.Sprintf("已自动结束桩侧订单 %s（%s · %s）：%s", ev.OrderID, ev.Label, ev.AccName, ev.Reason))
				pushMergedNotify(c.Notify, ev.Message)
			} else {
				fmt.Printf("%s %s 自动停桩失败: %v\n", time.Now().Format("15:04:05"), ev.Platform, ev.Err)
				daemonLog("错误", ev.Message)
			}
		}
	}
	return active, xErr, pol
}

var daemonXiaohaAutoStop = core.NewXiaohaAutoStopEngine()

func pushMergedNotify(n config.NotifyConfig, msg string) string {
	parts := []string{}
	allOK := true
	attempted := 0
	for _, r := range notify.PushResults(n, msg) {
		if !r.Configured {
			continue
		}
		attempted++
		if r.Err == nil {
			parts = append(parts, r.Channel+" ✓")
		} else {
			parts = append(parts, r.Channel+" ✗")
			allOK = false
		}
	}
	if len(parts) == 0 {
		parts = append(parts, "未配置远程通道")
		allOK = false
	}
	s := strings.Join(parts, " · ")
	fmt.Printf("%s 推送告警: %s → %s\n", time.Now().Format("15:04:05"), msg, s)
	daemonLogPush(msg, parts, attempted > 0 && allOK)
	return s
}
