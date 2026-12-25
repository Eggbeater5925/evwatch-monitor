package main

import (
	"fmt"
	"os"
)

// cmdChargeland 充电啦充电桩（第三家平台，贡献提交 d615505）：status / stop。
func cmdChargeland(args []string) int {
	app, _, err := loadApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !app.ChargelandConfigured() {
		fmt.Fprintln(os.Stderr, "chargeland 未配置（先在登录中心保存充电啦 token）")
		return 1
	}
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	ctx, cancel := withTimeout()
	defer cancel()
	switch sub {
	case "status":
		sn, e := app.ChargelandClient().Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		fmt.Println(sn.Text())
		return 0
	case "stop":
		sn, e := app.ChargelandClient().Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		if !sn.Active {
			fmt.Println("当前没有在充订单，无需停止")
			return 0
		}
		if _, e := app.ChargelandClient().StopCharge(ctx, sn.OrderNo, sn.ChargeCode, sn.Gun, 1); e != nil {
			fmt.Fprintln(os.Stderr, "stop:", e)
			return 1
		}
		fmt.Println("已发送停止充电：", sn.OrderNo)
		return 0
	}
	fmt.Fprintln(os.Stderr, "usage: evwatch chargeland status|stop")
	return 2
}

// cmdLfcharge 雷风充电桩（第四家平台，贡献提交 78dbee1）：status / stop。
func cmdLfcharge(args []string) int {
	app, _, err := loadApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !app.LfchargeConfigured() {
		fmt.Fprintln(os.Stderr, "lfcharge 未配置（先在登录中心保存雷风 userId）")
		return 1
	}
	sub := "status"
	if len(args) > 0 {
		sub = args[0]
	}
	ctx, cancel := withTimeout()
	defer cancel()
	switch sub {
	case "status":
		sn, e := app.LfchargeClient().Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		fmt.Println(sn.Text())
		return 0
	case "stop":
		sn, e := app.LfchargeClient().Snapshot(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		if !sn.Active {
			fmt.Println("当前没有在充订单，无需停止")
			return 0
		}
		if _, e := app.LfchargeClient().StopCharge(ctx, sn.GatewayMac, sn.DeviceNo, sn.DeviceNum, "", "", sn.OrderNo); e != nil {
			fmt.Fprintln(os.Stderr, "stop:", e)
			return 1
		}
		fmt.Println("已发送停止充电：", sn.OrderNo)
		return 0
	}
	fmt.Fprintln(os.Stderr, "usage: evwatch lfcharge status|stop")
	return 2
}
