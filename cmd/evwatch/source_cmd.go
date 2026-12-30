package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/core"
	"evwatch/internal/smscode"
	"evwatch/internal/smsgate"
	"evwatch/internal/source/huiming"
	"evwatch/internal/source/pile"
	"evwatch/internal/source/sczx"
	"evwatch/internal/source/tower"
	"evwatch/internal/source/xiaoha"
)

func withTimeout() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 20*time.Second)
}

func loadApp() (*core.App, *config.Config, error) {
	c, err := config.Load("")
	if err != nil {
		return nil, nil, err
	}
	if cliAccountKey != "" {
		cc, err := core.WithAccount(c, cliAccountPlatform, cliAccountKey)
		if err != nil {
			return nil, nil, err
		}
		c = cc
	}
	return core.New(c), c, nil
}

func cmdXiaoha(args []string) int {
	app, c, err := loadApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !app.XiaohaConfigured() {
		fmt.Fprintln(os.Stderr, "xiaoha 未配置")
		return 1
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Println("usage: evwatch xiaoha status|limit [--set N]|gps|login-send|login --code [--ssid]")
		return 0
	}
	ctx, cancel := withTimeout()
	defer cancel()
	switch args[0] {
	case "login-send":
		fs := flag.NewFlagSet("xiaoha login-send", flag.ContinueOnError)
		ssid := fs.String("ssid", "", "ssid (default random)")
		force := fs.Bool("force", false, "忽略发码闸门")
		fs.Parse(args[1:])
		mobile := c.Str("xiaoha", "mobile")
		if mobile == "" {
			fmt.Fprintln(os.Stderr, "xiaoha mobile 未配置")
			return 1
		}
		sid := *ssid
		if sid == "" {
			sid = xiaoha.MakeSSID()
		}
		if !smsGateOK(mobile, *force) {
			return 2
		}
		d, e := xiaoha.SendCode(ctx, mobile, sid)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		smsgate.Record(mobile)
		fmt.Println("验证码已发送:", d)
		fmt.Println("ssid:", sid)
	case "login":
		fs := flag.NewFlagSet("xiaoha login", flag.ContinueOnError)
		code := fs.String("code", "", "短信验证码")
		ssid := fs.String("ssid", "", "login-send 返回的 ssid")
		fs.Parse(args[1:])
		if *code == "" {
			fmt.Fprintln(os.Stderr, "需要 --code")
			return 2
		}
		d, e := xiaoha.LoginSMS(ctx, c.Str("xiaoha", "mobile"), *code, *ssid)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		m := c.Src("xiaoha")
		for _, k := range []string{"token", "ticket", "mobile", "guid", "userNewId"} {
			if v, ok := d[k]; ok {
				m[k] = v
			}
		}
		_ = c.Save(config.DefaultPath())
		fmt.Println("xiaoha token/ticket 已写回 config")
	case "relogin":
		fs := flag.NewFlagSet("xiaoha relogin", flag.ContinueOnError)
		code := fs.String("code", "", "短信验证码")
		codeFile := fs.String("code-file", "", "轮询这个文件里的验证码")
		codeCmd := fs.String("code-cmd", "", "外部命令的输出里取验证码")
		timeout := fs.Int("timeout", 180, "等验证码秒数")
		force := fs.Bool("force", false, "忽略发码闸门")
		fs.Parse(args[1:])
		mobile := c.Str("xiaoha", "mobile")
		if mobile == "" {
			fmt.Fprintln(os.Stderr, "xiaoha mobile 未配置")
			return 1
		}
		sid := xiaoha.MakeSSID()
		if !smsGateOK(mobile, *force) {
			return 2
		}
		if d, e := xiaoha.SendCode(ctx, mobile, sid); e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		} else {
			smsgate.Record(mobile)
			fmt.Println("验证码已发送:", d)
			fmt.Println("ssid:", sid)
		}
		cd := *code
		if cd == "" && *codeFile != "" {
			v, e := core.WaitCodeFile(ctx, *codeFile, time.Duration(*timeout)*time.Second)
			if e != nil {
				fmt.Fprintln(os.Stderr, e)
				return 1
			}
			cd = v
		}
		if cd == "" && *codeCmd != "" {
			v, e := core.CodeFromCmd(ctx, *codeCmd)
			if e != nil {
				fmt.Fprintln(os.Stderr, e)
				return 1
			}
			cd = v
		}
		if cd == "" {
			fmt.Fprintln(os.Stderr, "需要 --code，或 --code-file/--code-cmd")
			return 2
		}
		d, e := xiaoha.LoginSMS(ctx, mobile, cd, sid)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		m := c.Src("xiaoha")
		for _, k := range []string{"token", "ticket", "mobile", "guid", "userNewId"} {
			if v, ok := d[k]; ok {
				m[k] = v
			}
		}
		_ = c.Save(config.DefaultPath())
		fmt.Println("xiaoha token/ticket 已写回 config")
	case "status":
		sn, no, err := app.XiaohaSnapshot(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("xiaoha %s %.2fV %.1fA SOC %.0f%% chargeStatus=%d cells=%d report=%s\n", no, sn.Volt, sn.Current, sn.SOC, sn.ChargeStat, len(sn.Cells), sn.Report)
	case "limit":
		fs := flag.NewFlagSet("xiaoha limit", flag.ContinueOnError)
		set := fs.Int("set", -1, "set the max charging current (A)")
		fs.Parse(args[1:])
		no, err := app.XiaohaBatteryNo(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		cr := app.XiaohaCredentials()
		if *set >= 0 {
			if err := cr.SetChargeLimit(ctx, no, *set); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			fmt.Printf("充电限流已设为 %dA\n", *set)
		}
		lim, err := cr.ChargeLimit(ctx, no)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("当前 %dA（允许 %d~%dA）\n", lim.Current, lim.MinCurrent, lim.MaxCurrent)
	case "gps":
		no, err := app.XiaohaBatteryNo(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		g, err := app.XiaohaCredentials().GPS(ctx, no)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("GPS: %s  %.6f,%.6f  %s\n", g.Address, g.Lat, g.Lng, g.Time)
	default:
		fmt.Fprintln(os.Stderr, "usage: evwatch xiaoha status|limit [--set N]|gps")
		return 2
	}
	return 0
}

func cmdTailg(args []string) int {
	app, _, err := loadApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !app.TailgConfigured() {
		fmt.Fprintln(os.Stderr, "tailg 未配置")
		return 1
	}
	ctx, cancel := withTimeout()
	defer cancel()
	v, err := app.TailgVoltage(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("tailg %.1fV\n", v)
	return 0
}

func cmdScxz(args []string) int {
	app, c, err := loadApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	const sczxUsage = "usage: evwatch sczx status [--sn SN] [--json] | list | gps [--sn SN] | login-send [--phone P] | login [--phone P] --code CODE"
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Println(sczxUsage)
		return 0
	}
	fs := flag.NewFlagSet("sczx "+args[0], flag.ContinueOnError)
	sn := fs.String("sn", "", "电池 SN（默认按配置/BatteryNo/唯一绑定电池解析）")
	asJSON := fs.Bool("json", false, "json output")
	phone := fs.String("phone", "", "手机号（默认 sources.sczx.mobile）")
	code := fs.String("code", "", "6 位短信验证码")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	ctx, cancel := withTimeout()
	defer cancel()
	switch args[0] {
	case "login-send":
		ph := strings.TrimSpace(*phone)
		if ph == "" {
			ph = strings.TrimSpace(c.Str("sczx", "mobile"))
		}
		if ph == "" {
			fmt.Fprintln(os.Stderr, "需要 --phone 或 sources.sczx.mobile")
			return 2
		}
		if e := app.SczxClient().SendCode(ctx, ph); e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		c.Src("sczx")["mobile"] = ph
		if e := c.Save(config.DefaultPath()); e != nil {
			fmt.Fprintln(os.Stderr, "发码成功但保存手机号失败:", e)
		}
		fmt.Println("闪充智行验证码已发送，收到后运行 evwatch sczx login --code <6位验证码>")
		return 0
	case "login":
		ph := strings.TrimSpace(*phone)
		if ph == "" {
			ph = strings.TrimSpace(c.Str("sczx", "mobile"))
		}
		cd := strings.TrimSpace(*code)
		if ph == "" || cd == "" {
			fmt.Fprintln(os.Stderr, "需要 --phone（或 sources.sczx.mobile）与 --code")
			return 2
		}
		res, e := app.SczxClient().LoginSMS(ctx, ph, cd)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		m := c.Src("sczx")
		m["token"] = res.Token
		m["mobile"] = ph
		if res.UID != 0 {
			m["uid"] = res.UID
		}
		m["obtained_at"] = time.Now().Format("2006-01-02 15:04:05")
		if e := c.Save(config.DefaultPath()); e != nil {
			fmt.Fprintln(os.Stderr, "登录成功但保存失败:", e)
			return 1
		}
		fmt.Println("闪充智行登录成功，token 已写回 config")
		return 0
	}
	if !app.SczxConfigured() {
		fmt.Fprintln(os.Stderr, "sczx 未配置（sources.sczx.token 为空）")
		return 1
	}
	switch args[0] {
	case "status", "once":
		var s sczx.Snapshot
		var no string
		if strings.TrimSpace(*sn) != "" {
			no = strings.TrimSpace(*sn)
			s, err = app.SczxSnapshotFor(ctx, no)
		} else {
			s, no, err = app.SczxSnapshot(ctx)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		if *asJSON {
			b, _ := json.MarshalIndent(s, "", "  ")
			fmt.Println(string(b))
			return 0
		}
		fmt.Printf("闪充智行 %s  %s  SOC %.0f%%  %.2fV  %.2fA  %.2fW\n", no, s.StatusText, s.SOC, s.Voltage, s.Current, s.PowerW)
		fmt.Printf("  剩余 %s · 预估续航 %.0fkm · SOH %.0f%% · 参考充电次数 %d · 更新于 %s\n",
			orDashCLI(s.Remain), s.RangeKm, s.SOH, s.Cycles, s.UploadTimeRaw)
		if len(s.Cells) > 0 {
			fmt.Printf("  单体 %d 节 · %.3f~%.3fV · 压差 %.3fV · 温度 %.1f℃/%.1f℃/%.1f℃\n",
				len(s.Cells), s.CellMinV, s.CellMaxV, s.CellDiffV, s.TempC, s.EnvTempC, s.MosTempC)
		}
		return 0
	case "list":
		list, e := app.SczxClient().BindList(ctx)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		for _, b := range list {
			st := -99
			soc := 0.0
			if b.BatteryData != nil {
				st = b.BatteryData.Status
				soc = b.BatteryData.SOC
			}
			fmt.Printf("%s  bindStatus=%d  cellType=%s  status=%s  SOC=%.0f%%\n", b.SN, b.Status, cellTypeText(b.CellType), sczx.StatusText(st), soc)
		}
		return 0
	case "gps":
		snVal := strings.TrimSpace(*sn)
		if snVal == "" {
			snVal, err = app.SczxBatteryNo(ctx)
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
		}
		p, e := app.SczxClient().GPS(ctx, snVal)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		if *asJSON {
			b, _ := json.MarshalIndent(p, "", "  ")
			fmt.Println(string(b))
			return 0
		}
		fmt.Printf("%s  lat=%.6f lng=%.6f odo=%.0f ts=%s\n", snVal, p.Lat, p.Lng, p.Odo, p.TS)
		return 0
	default:
		fmt.Fprintln(os.Stderr, sczxUsage)
		return 2
	}
}

func orDashCLI(s string) string {
	if strings.TrimSpace(s) == "" {
		return "—"
	}
	return s
}

func cellTypeText(p *int) string {
	if p == nil {
		return "?"
	}
	switch *p {
	case 0:
		return "三元锂"
	case 1:
		return "磷酸铁锂"
	case 2:
		return "锰酸钾"
	case 3:
		return "多元复合锂"
	case 4:
		return "钛酸锂"
	case 5:
		return "氢燃料电池"
	}
	return fmt.Sprintf("%d", *p)
}

func cmdTower(args []string) int {
	app, c, err := loadApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !app.TowerConfigured() {
		fmt.Fprintln(os.Stderr, "tower 未配置")
		return 1
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" {
		fmt.Println("usage: evwatch tower status|list|watch|stop|start|login-send|login|relogin|whoami")
		return 0
	}
	ctx, cancel := withTimeout()
	defer cancel()
	switch args[0] {
	case "relogin":
		fs := flag.NewFlagSet("tower relogin", flag.ContinueOnError)
		code := fs.String("code", "", "短信验证码")
		codeFile := fs.String("code-file", "", "轮询这个文件里的验证码（旧 iCloud 方式）")
		codeCmd := fs.String("code-cmd", "", "外部命令输出里取验证码")
		relayURL := fs.String("relay-url", "", "远端收码服务地址（如 http://192.168.1.10:18765），默认用本机服务")
		timeout := fs.Int("timeout", 180, "等验证码秒数")
		force := fs.Bool("force", false, "忽略发码闸门")
		fs.Parse(args[1:])
		mobile := c.Str("tower", "mobile")
		if mobile == "" {
			fmt.Fprintln(os.Stderr, "tower mobile 未配置")
			return 1
		}
		// 新默认：不带 --code/--code-file/--code-cmd 时直接走跨端 HTTP 收码中继自动重登
		if *code == "" && *codeFile == "" && *codeCmd == "" {
			var src smscode.CodeSource
			if *relayURL != "" {
				core.EnsureCodeRelayToken(c)
				src = smscode.RemoteSource{BaseURL: *relayURL, Token: c.CodeRelay.Token}
			} else {
				lctx, lcancel := context.WithCancel(context.Background())
				defer lcancel()
				var err error
				src, _, err = core.ResolveCodeSource(lctx, c)
				if err != nil {
					fmt.Fprintln(os.Stderr, "启动收码服务失败:", err)
					return 1
				}
				_ = core.EnsureCodeRelayToken(c)
				fmt.Printf("等待手机快捷指令 POST 验证码到 %s/sms（也可用 GUI 里已运行的收码服务）\n", core.LANBaseURL(c.CodeRelay.Addr))
			}
			acc, err := core.ReloginTower(ctx, c, src, core.ReloginOpts{
				Mobile: mobile, Timeout: time.Duration(*timeout) * time.Second, Force: *force,
			})
			if err != nil {
				fmt.Fprintln(os.Stderr, "自动续签失败:", err)
				return 1
			}
			fmt.Println("铁塔自动重登成功，已更新账号:", acc.Name, "（", maskMid(acc.Mobile), "）")
			return 0
		}
		if !smsGateOK(mobile, *force) {
			return 2
		}
		if _, e := tower.SendCode(ctx, mobile, c.Str("tower", "device_id")); e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		smsgate.Record(mobile)
		cd := *code
		if cd == "" && *codeFile != "" {
			v, e := core.WaitCodeFile(ctx, *codeFile, time.Duration(*timeout)*time.Second)
			if e != nil {
				fmt.Fprintln(os.Stderr, e)
				return 1
			}
			cd = v
		}
		if cd == "" && *codeCmd != "" {
			v, e := core.CodeFromCmd(ctx, *codeCmd)
			if e != nil {
				fmt.Fprintln(os.Stderr, e)
				return 1
			}
			cd = v
		}
		if cd == "" {
			fmt.Fprintln(os.Stderr, "需要 --code，或 --code-file/--code-cmd")
			return 2
		}
		d, e := tower.LoginSMS(ctx, mobile, cd, c.Str("tower", "open_id"), c.Str("tower", "device_id"), tower.DefaultLng, tower.DefaultLat)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		tm, _ := d["tokenMap"].(map[string]any)
		tok, _ := tm["access_token"].(string)
		if tok == "" {
			fmt.Println(d)
			return 1
		}
		c.Src("tower")["authorization"] = tok
		_ = c.Save(config.DefaultPath())
		fmt.Println("铁塔 token 已更新并写回 config")
	case "whoami":
		tok := c.Str("tower", "authorization")
		if tok == "" {
			fmt.Fprintln(os.Stderr, "tower authorization 未配置")
			return 1
		}
		fmt.Println(tower.TokenInfo(tok))
	case "token-inbox":
		fs := flag.NewFlagSet("tower token-inbox", flag.ContinueOnError)
		path := fs.String("path", tower.DefaultTokenInbox(), "token inbox file")
		apply := fs.Bool("apply", false, "write token into config")
		fs.Parse(args[1:])
		tok, dev, mt := tower.ReadTokenInbox(*path)
		if tok == "" {
			fmt.Println("token 收件箱为空或没有 JWT:", *path)
			return 1
		}
		fmt.Printf("收件箱有 token（%d 字节，mtime %d）\n", len(tok), mt)
		if dev != "" {
			fmt.Println("deviceId:", dev)
		}
		if *apply {
			c.Src("tower")["authorization"] = tok
			if dev != "" {
				c.Src("tower")["device_id"] = dev
			}
			_ = c.Save(config.DefaultPath())
			fmt.Println("已写入 config")
		} else {
			fmt.Println("加 --apply 才写入")
		}
	case "use-capture":
		fs := flag.NewFlagSet("tower use-capture", flag.ContinueOnError)
		tokFlag := fs.String("token", "", "JWT")
		file := fs.String("file", "", "含 Authorization 的文本文件")
		capDir := fs.String("capture-dir", "captures/铁塔充电_raw", "抓包目录")
		dev := fs.String("device-id", "", "deviceId")
		apply := fs.Bool("apply", true, "write into config")
		fs.Parse(args[1:])
		tok := *tokFlag
		if tok == "" && *file != "" {
			if b, e := os.ReadFile(*file); e == nil {
				tok, _ = tower.ParseTokenFile(string(b))
			}
		}
		if tok == "" {
			if t, d, _ := tower.ReadTokenInbox(""); t != "" {
				tok = t
				if *dev == "" {
					*dev = d
				}
			}
		}
		if tok == "" {
			if t, d, _ := tower.FindCaptureToken(*capDir); t != "" {
				tok = t
				if *dev == "" {
					*dev = d
				}
			}
		}
		if tok == "" {
			fmt.Fprintln(os.Stderr, "没找到 token（--token / --file / 收件箱 / 抓包）")
			return 2
		}
		c.Src("tower")["authorization"] = tok
		if *dev != "" {
			c.Src("tower")["device_id"] = *dev
		}
		if *apply {
			_ = c.Save(config.DefaultPath())
			fmt.Println("tower authorization 已写入 config")
		}
		fmt.Println(tower.TokenInfo(tok))
	case "login-send":
		fs := flag.NewFlagSet("tower login-send", flag.ContinueOnError)
		force := fs.Bool("force", false, "忽略发码闸门")
		fs.Parse(args[1:])
		mobile := c.Str("tower", "mobile")
		if mobile == "" {
			fmt.Fprintln(os.Stderr, "tower mobile 未配置")
			return 1
		}
		if !smsGateOK(mobile, *force) {
			return 2
		}
		d, e := tower.SendCode(ctx, mobile, c.Str("tower", "device_id"))
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		smsgate.Record(mobile)
		fmt.Println("验证码已发送:", d)
	case "login":
		fs := flag.NewFlagSet("tower login", flag.ContinueOnError)
		code := fs.String("code", "", "短信验证码")
		fs.Parse(args[1:])
		if *code == "" {
			fmt.Fprintln(os.Stderr, "需要 --code <验证码>")
			return 2
		}
		d, e := tower.LoginSMS(ctx, c.Str("tower", "mobile"), *code, c.Str("tower", "open_id"), c.Str("tower", "device_id"), tower.DefaultLng, tower.DefaultLat)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		tm, _ := d["tokenMap"].(map[string]any)
		tok, _ := tm["access_token"].(string)
		if tok == "" {
			fmt.Println("登录响应:", d)
			return 1
		}
		c.Src("tower")["authorization"] = tok
		_ = c.Save(config.DefaultPath())
		fmt.Println("铁塔 token 已更新并写回 config")
	case "status":
		d, err := app.TowerClient().Charging(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println(towerSnapText(d))
	case "list":
		d, err := app.TowerClient().Post(ctx, "/charge/primary/toc/order/query/charging/list", map[string]any{"cardUid": ""})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println(string(d))
	case "watch":
		return cmdTowerWatch(app, args[1:])
	case "stop":
		fs := flag.NewFlagSet("tower stop", flag.ContinueOnError)
		yes := fs.Bool("yes", false, "confirm endCharge")
		fs.Parse(args[1:])
		d, err := app.TowerClient().Charging(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		sn := towerSnap(d)
		if sn == nil {
			fmt.Println("当前没有进行中的充电")
			return 0
		}
		if !*yes {
			fmt.Printf("会结束订单 %s（插口 %s）；加 --yes 确认\n", sn.OrderNum, sn.PlugNum)
			return 2
		}
		if err := app.TowerClient().EndCharge(ctx, sn.PlugID, sn.OrderNum, true); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Println("已结束桩侧订单", sn.OrderNum)
	case "start":
		fs := flag.NewFlagSet("tower start", flag.ContinueOnError)
		plug := fs.String("plug", "", "plugNum (HBLF...)")
		full := fs.Bool("full", false, "chargeType=0 (full stop)")
		hours := fs.Int("hours", 2, "hours for time-based charge")
		money := fs.Float64("money", -1, "payMoney override (default site price)")
		yes := fs.Bool("yes", false, "confirm")
		fs.Parse(args[1:])
		if *plug == "" {
			fmt.Fprintln(os.Stderr, "需要 --plug <plugNum>")
			return 2
		}
		d, err := app.TowerClient().Post(ctx, "/charge/bridge/toc/charge/scanQrCode", map[string]any{"plugNum": *plug})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		var info map[string]any
		_ = json.Unmarshal(d, &info)
		plugID := info["plugId"]
		if plugID == nil {
			fmt.Println("扫码返回没有 plugId：", string(d))
			return 1
		}
		bal, _ := info["balance"].(float64)
		sid := info["plugSid"]
		if sid == nil {
			sid = info["stationId"]
		}
		fullMoney, startMoney := 5.0, 2.0
		if sid != nil {
			if cd, e := app.TowerClient().Post(ctx, "/charge/core/toc/prepaid/money/details", map[string]any{"stationId": sid}); e == nil {
				var cfg map[string]any
				_ = json.Unmarshal(cd, &cfg)
				if v, ok := cfg["fullStopMoney"].(float64); ok && v > 0 {
					fullMoney = v
				}
				if v, ok := cfg["startChargingMoney"].(float64); ok && v > 0 {
					startMoney = v
				}
			}
		}
		pay := startMoney
		if *full {
			pay = fullMoney
		}
		if *money >= 0 {
			pay = *money
		}
		if bal > 0 && pay > bal {
			pay = bal
		}
		payload := tower.StartPayload(plugID, *full, *hours, pay, 1, 2, nil, 1)
		js, _ := json.Marshal(payload)
		fmt.Printf("站点: %v  插口 %v -> plugId=%v  余额 %.2f\n", info["stationName"], *plug, plugID, bal)
		fmt.Println("报文:", string(js))
		if !*yes {
			fmt.Println("（没加 --yes，只打印报文，没有开充）")
			return 0
		}
		res, e := app.TowerClient().StartCharge(ctx, payload)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		fmt.Println("开充成功:", string(res))
	default:
		fmt.Fprintln(os.Stderr, "usage: evwatch tower status|list|watch|stop --yes|start --plug ...")
		return 2
	}
	return 0
}

func towerSnap(d json.RawMessage) *towerSnapshot { return towerSnapshotFrom(d) }

func cmdPile(args []string) int {
	app, c, err := loadApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if len(args) > 0 {
		switch args[0] {
		case "ping", "status", "once", "orders", "sim", "settoken":
			if !app.PileConfigured() && args[0] != "sim" {
				fmt.Fprintln(os.Stderr, "pile 未配置")
				return 1
			}
			if args[0] == "sim" {
				fake := &pile.Snapshot{OrderID: "PILEDEMO", Active: true, Power: 120, RealTime: 20, RealPrice: 1.5}
				fmt.Println(fake.Text())
				return 0
			}
			ctx, cancel := withTimeout()
			defer cancel()
			switch args[0] {
			case "orders":
				rows, e := app.PileClient().Orders(ctx)
				if e != nil {
					fmt.Fprintln(os.Stderr, e)
					return 1
				}
				for _, r := range rows {
					b, _ := json.Marshal(r)
					fmt.Println(string(b))
				}
				return 0
			case "settoken":
				if len(args) < 2 || strings.TrimSpace(args[1]) == "" {
					fmt.Fprintln(os.Stderr, "usage: evwatch pile settoken <token>")
					return 2
				}
				c.Src("pile")["token"] = strings.TrimSpace(args[1])
				if e := c.Save(config.DefaultPath()); e != nil {
					fmt.Fprintln(os.Stderr, e)
					return 1
				}
				fmt.Println("pile token 已写入 config")
				return 0
			}
			sn, e := app.PileClient().Snapshot(ctx)
			if e != nil {
				fmt.Fprintln(os.Stderr, e)
				return 1
			}
			if args[0] == "once" {
				b, _ := json.MarshalIndent(sn, "", "  ")
				fmt.Println(string(b))
				return 0
			}
			if args[0] == "ping" {
				fmt.Println("pile token 有效 · " + sn.Text())
				return 0
			}
			fmt.Println(sn.Text())
			return 0
		}
	}
	if len(args) > 0 && args[0] == "watch" {
		fs := flag.NewFlagSet("pile watch", flag.ContinueOnError)
		once := fs.Bool("once", false, "one tick")
		interval := fs.Int("interval", 15, "seconds")
		fs.Parse(args[1:])
		st := pile.NewPileState(filepath.Join(filepath.Dir(config.DefaultPath()), "pile_state.json"), 180)
		for {
			ctx, cancel := withTimeout()
			sn, e := app.PileClient().Snapshot(ctx)
			cancel()
			if e != nil {
				fmt.Fprintln(os.Stderr, e)
			} else {
				fmt.Println(sn.Text())
				for _, m := range st.Feed(sn) {
					fmt.Println("ALERT", m)
				}
			}
			if *once {
				return 0
			}
			time.Sleep(time.Duration(*interval) * time.Second)
		}
	}
	if len(args) > 0 && args[0] == "login" {
		fs := flag.NewFlagSet("pile login", flag.ContinueOnError)
		phone := fs.String("phone", c.Str("xiaoha", "mobile"), "手机号（默认 session mobile）")
		fs.Parse(args[1:])
		ctx, cancel := withTimeout()
		defer cancel()
		d, e := app.PileClient().LoginByPhone(ctx, *phone)
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		tok, _ := d["token"].(string)
		if tok == "" {
			fmt.Println(d)
			return 1
		}
		c.Src("pile")["token"] = tok
		_ = c.Save(config.DefaultPath())
		fmt.Println("pile token 已更新并写回 config")
		return 0
	}
	if !app.PileConfigured() {
		fmt.Fprintln(os.Stderr, "pile 未配置")
		return 1
	}
	ctx, cancel := withTimeout()
	defer cancel()
	sn, err := app.PileClient().Snapshot(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println(sn.Text())
	return 0
}

func cmdHuiming(args []string) int {
	app, _, err := loadApp()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if len(args) > 0 {
		switch args[0] {
		case "ping", "status", "once", "orders":
			if !app.HuimingConfigured() {
				fmt.Fprintln(os.Stderr, "huiming 未配置")
				return 1
			}
			ctx, cancel := withTimeout()
			defer cancel()
			if args[0] == "orders" {
				rows, e := app.HuimingClient().Orders(ctx)
				if e != nil {
					fmt.Fprintln(os.Stderr, e)
					return 1
				}
				for _, r := range rows {
					b, _ := json.Marshal(r)
					fmt.Println(string(b))
				}
				return 0
			}
			sn, e := app.HuimingClient().Snapshot(ctx)
			if e != nil {
				fmt.Fprintln(os.Stderr, e)
				return 1
			}
			if args[0] == "once" {
				b, _ := json.MarshalIndent(sn, "", "  ")
				fmt.Println(string(b))
				return 0
			}
			if args[0] == "ping" {
				fmt.Println("huiming token 有效 · " + sn.Text())
				return 0
			}
			fmt.Println(sn.Text())
			return 0
		}
	}
	if len(args) > 0 && args[0] == "watch" {
		fs := flag.NewFlagSet("huiming watch", flag.ContinueOnError)
		once := fs.Bool("once", false, "one tick")
		interval := fs.Int("interval", 15, "seconds")
		auto := fs.Bool("auto-stop", false, "判定后调用 closeCharge")
		fullMin := fs.Float64("full-minutes", 10, "空载持续分钟判满")
		loadW := fs.Float64("load-watts", 100, "有载功率阈值")
		idleW := fs.Float64("idle-watts", 10, "空载功率阈值")
		droop := fs.Float64("droop-ratio", 0.15, "降到峰值的比例算降压")
		droopHold := fs.Float64("droop-hold", 5, "降压持续分钟")
		fs.Parse(args[1:])
		opts := huiming.HmStopOptions{LoadWatts: *loadW, IdleWatts: *idleW, FullMinutes: *fullMin, DroopRatio: *droop, DroopHold: *droopHold}
		st := huiming.NewHmState(filepath.Join(filepath.Dir(config.DefaultPath()), "huiming_state.json"))
		for {
			ctx, cancel := withTimeout()
			sn, e := app.HuimingClient().Snapshot(ctx)
			cancel()
			if e != nil {
				fmt.Fprintln(os.Stderr, e)
			} else {
				fmt.Println(sn.Text())
				for _, m := range st.Feed(sn) {
					fmt.Println("ALERT", m)
				}
				if r := st.StopReason(sn, opts, time.Now().Unix()); r != "" {
					fmt.Println("STOP [荟铭]", r)
					if *auto {
						ctx2, c2 := withTimeout()
						if _, e := app.HuimingClient().CloseCharge(ctx2, sn.OrderID); e != nil {
							fmt.Fprintln(os.Stderr, e)
						} else {
							fmt.Println("已 closeCharge", sn.OrderID)
						}
						c2()
					}
				}
			}
			if *once {
				return 0
			}
			time.Sleep(time.Duration(*interval) * time.Second)
		}
	}
	if !app.HuimingConfigured() {
		fmt.Fprintln(os.Stderr, "huiming 未配置")
		return 1
	}
	ctx, cancel := withTimeout()
	defer cancel()
	sn, err := app.HuimingClient().Snapshot(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println(sn.Text())
	return 0
}

func smsGateOK(mobile string, force bool) bool {
	if ok, left := smsgate.Allow(mobile); !ok && !force {
		fmt.Fprintf(os.Stderr, "发码太频繁：还要等 %d 秒（%s）；手动调试可加 --force\n", left, smsgate.Status(mobile))
		return false
	}
	return true
}

func maskMid(p string) string {
	r := []rune(p)
	if len(r) < 7 {
		return "***"
	}
	return string(r[:3]) + "****" + string(r[len(r)-4:])
}
