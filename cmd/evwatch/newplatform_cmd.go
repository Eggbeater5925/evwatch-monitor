package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/source/chargeland"
	"evwatch/internal/source/lfcharge"
)

// 充电啦 / 雷风 两个充电桩平台的命令行子命令（对齐旧 Python chargeland_watch.py / lfcharge_watch.py）。
// 用法： evwatch chargeland <ping|status|orders|once|fee|sim|watch|stop>
//        evwatch lfcharge   <ping|status|orders|once|fee|sim|watch|stop>

func dataDir() string {
	return filepath.Dir(config.DefaultPath())
}

// ---------- 充电啦 ----------

func cmdChargeland(args []string) int {
	app, c, err := loadApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	if sub == "sim" {
		return chargelandSim()
	}
	if !app.ChargelandConfigured() {
		fmt.Fprintln(os.Stderr, "chargeland 未配置（先在登录中心保存充电啦 token）")
		return 1
	}
	ctx, cancel := withTimeout()
	defer cancel()
	cl := app.ChargelandClient()
	switch sub {
	case "ping":
		sn, e := cl.Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		fmt.Println("充电啦 token 有效 · " + sn.Text())
		return 0
	case "status", "":
		sn, e := cl.Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		fmt.Println(sn.Text())
		if sn.Active {
			fmt.Printf("  订单 %s  %.0fW  %.2fV  %.2fA  %.3f度  ¥%.2f\n", sn.OrderNo, sn.Power, sn.Voltage, sn.Current, sn.Quantity, sn.Cost)
		}
		return 0
	case "orders":
		rows, e := cl.MyOrders(ctx, 1, 1, 10)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		for _, r := range rows {
			b, _ := json.Marshal(r)
			fmt.Println(string(b))
		}
		return 0
	case "once":
		sn, e := cl.Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		b, _ := json.MarshalIndent(sn, "", "  ")
		fmt.Println(string(b))
		return 0
	case "fee":
		sn, e := cl.Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		fmt.Printf("订单 %s  电量 %.3f 度  电费 ¥%.2f 服务费 ¥%.2f 合计 ¥%.2f\n", sn.OrderNo, sn.Quantity, sn.Cost, sn.ServiceAmount, sn.TotalAmount)
		fmt.Println("  " + chargeland.FeeBits(sn))
		return 0
	case "stop":
		sn, e := cl.Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		if !sn.Active {
			fmt.Println("当前没有在充订单，无需停止")
			return 0
		}
		if _, e := cl.StopCharge(ctx, sn.OrderNo, sn.ChargeCode, sn.Gun, 1); e != nil {
			fmt.Fprintln(os.Stderr, "stop:", e)
			return 1
		}
		fmt.Println("已发送停止充电：", sn.OrderNo)
		return 0
	case "watch":
		return cmdChargelandWatch(app, c, args[1:])
	}
	fmt.Fprintln(os.Stderr, "usage: evwatch chargeland ping|status|orders|once|fee|sim|watch|stop")
	return 2
}

func chargelandSim() int {
	sn := &chargeland.Snapshot{OrderNo: "CL20261225", Station: "示例充电站", Gun: 1, Active: true, Power: 120, StartTime: time.Now().Format("2006-01-02 15:04:05"), Quantity: 0.123, Cost: 0.16, ServiceAmount: 0, TotalAmount: 0.16}
	rate := chargeland.DefaultRateInfo()
	fmt.Println(chargeland.StartText(sn, rate))
	sn.Quantity, sn.Power = 1.5, 98
	fmt.Println(chargeland.ProgressText(sn, 45))
	fmt.Println(chargeland.OverPowerText(sn, 1200))
	sn.Active = false
	sn.StopText = "远程APP停止"
	fmt.Println(chargeland.EndText(sn))
	return 0
}

func cmdChargelandWatch(app interface {
	ChargelandClient() *chargeland.Client
}, _ *config.Config, args []string) int {
	// (simple wrapper below in chargeland_watch_loop.go)
	return runChargelandWatch(args)
}

// ---------- 雷风 ----------

func cmdLfcharge(args []string) int {
	app, c, err := loadApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	if sub == "sim" {
		return lfchargeSim()
	}
	if !app.LfchargeConfigured() {
		fmt.Fprintln(os.Stderr, "lfcharge 未配置（先在登录中心保存雷风 userId）")
		return 1
	}
	ctx, cancel := withTimeout()
	defer cancel()
	lc := app.LfchargeClient()
	switch sub {
	case "ping":
		sn, e := lc.Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		fmt.Println("雷风 userId 有效 · " + sn.Text())
		return 0
	case "status", "":
		sn, e := lc.Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		fmt.Println(sn.Text())
		if sn.Active {
			fmt.Printf("  订单 %s  %.0fW  %.2fV  %.2fA  %.3f度  ¥%.2f\n", sn.OrderNo, sn.Power, sn.Voltage, sn.Current, sn.Quantity, sn.Actual)
		}
		return 0
	case "orders":
		rows, e := lc.Orders(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		for _, r := range rows {
			b, _ := json.Marshal(r)
			fmt.Println(string(b))
		}
		return 0
	case "once":
		sn, e := lc.Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		b, _ := json.MarshalIndent(sn, "", "  ")
		fmt.Println(string(b))
		return 0
	case "fee":
		sn, e := lc.Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		r := lfcharge.LoadRules(ctx, lc, c.Str("lfcharge", "device_qr_no"), 0)
		est := lfcharge.EstimateFee(sn, r, time.Now().Unix())
		fmt.Printf("订单 %s  电量 %.3f 度  实扣 ¥%.2f  估算 ¥%.2f（电费 ¥%.2f + 服务费 ¥%.2f）\n", sn.OrderNo, sn.Quantity, sn.Actual, est.Total, est.Elec, est.Service)
		fmt.Println("  " + lfcharge.FeeBits(sn, &est))
		return 0
	case "stop":
		sn, e := lc.Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		if !sn.Active {
			fmt.Println("当前没有在充订单，无需停止")
			return 0
		}
		if _, e := lc.StopCharge(ctx, sn.GatewayMac, sn.DeviceNo, sn.DeviceNum, "", "", sn.OrderNo); e != nil {
			fmt.Fprintln(os.Stderr, "stop:", e)
			return 1
		}
		fmt.Println("已发送停止充电：", sn.OrderNo)
		return 0
	case "watch":
		return runLfchargeWatch(args[1:])
	}
	fmt.Fprintln(os.Stderr, "usage: evwatch lfcharge ping|status|orders|once|fee|sim|watch|stop")
	return 2
}

func lfchargeSim() int {
	sn := &lfcharge.Snapshot{OrderNo: "P20261225", Station: "雷风充电站", Active: true, Power: 120, StartTime: time.Now().Add(-20 * time.Minute).UnixMilli(), Quantity: 0.25, ChargeCost: 0.2, ServiceFee: 0.05, Actual: 0.25}
	r := lfcharge.DefaultRules()
	fmt.Println(lfcharge.StartText(sn, r))
	fmt.Println(lfcharge.ProgressText(sn, 20, nil))
	fmt.Println(lfcharge.OverPowerText(sn, 1500))
	sn.Active = false
	sn.StopText = "设备端：充电器充满或设备停止"
	fmt.Println(lfcharge.EndText(sn, nil))
	return 0
}

// ---------- shared flags helper ----------

type platformWatchFlags struct {
	interval, intervalActive int
	once                     bool
	socCap                   float64
	maxMinutes, maxCost      float64
	noAutoStop               bool
	noloadAfter              int
	maxPower                 float64
	progressMin              int
	batteryCSV               string
	batteryMaxAge            float64
	stateFile                string
	dryRun                   bool
}

func addPlatformWatchFlags(fs *flag.FlagSet, d platformWatchFlags) *platformWatchFlags {
	f := &platformWatchFlags{}
	fs.IntVar(&f.interval, "interval", d.interval, "空闲轮询间隔（秒）")
	fs.IntVar(&f.intervalActive, "interval-active", d.intervalActive, "充电中轮询间隔（秒）")
	fs.BoolVar(&f.once, "once", false, "只跑一轮")
	fs.Float64Var(&f.socCap, "soc-cap", d.socCap, "电池 SOC 到 N% 就停（默认 100=充满；0=关）")
	fs.Float64Var(&f.maxMinutes, "max-minutes", 0, "已充 N 分钟自动停（0=不限）")
	fs.Float64Var(&f.maxCost, "max-cost", 0, "费用到 N 元自动停（0=不限）")
	fs.BoolVar(&f.noAutoStop, "no-auto-stop", false, "只监听，永不自动停")
	fs.IntVar(&f.noloadAfter, "noload-after", d.noloadAfter, "功率持续 0W 多少秒后告警")
	fs.Float64Var(&f.maxPower, "max-power", d.maxPower, "桩额定功率")
	fs.IntVar(&f.progressMin, "progress-min", d.progressMin, "每 N 分钟推一条进度（0=不推）")
	fs.StringVar(&f.batteryCSV, "battery-csv", filepath.Join(dataDir(), "battery.csv"), "电池日志 CSV（读 SOC）")
	fs.Float64Var(&f.batteryMaxAge, "battery-max-age", d.batteryMaxAge, "battery.csv 最大允许旧多少秒")
	fs.StringVar(&f.stateFile, "state", "", "状态文件（默认 data 目录下）")
	fs.BoolVar(&f.dryRun, "dry-run", false, "只打印不推送")
	return f
}

func watchPush(c *config.Config, dry bool, msg string) {
	fmt.Println("   → " + msg)
	if dry {
		return
	}
	pushMergedNotify(c.Notify, msg)
}

var _ = strings.TrimSpace
