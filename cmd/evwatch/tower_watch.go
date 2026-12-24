package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"evwatch/internal/config"

	"evwatch/internal/core"
	"evwatch/internal/source/tower"
)

// cmdTowerWatch is the first Go port of tower.py cmd_watch: poll the pile
// snapshot + Xiaoha battery and feed StopDecider; end the pile order on verdict.
func cmdTowerWatch(app *core.App, args []string) int {
	fs := flag.NewFlagSet("tower watch", flag.ContinueOnError)
	once := fs.Bool("once", false, "one tick then exit")
	interval := fs.Int("interval", 10, "seconds")
	dry := fs.Bool("dry-run", false, "do not call endCharge")
	socTarget := fs.Float64("soc-target", 0, "BMS SOC 达到该百分比就停桩（如 90）；0=用默认判据（SOC≥100/chargeStatus 1→0）")
	reloginFile := fs.String("relogin-code-file", "", "303 踢下线时：发码并等这个文件里的验证码自动重登（旧 iCloud 方式）")
	autoRelogin := fs.Bool("relogin", false, "303 踢下线时：自动走跨端 HTTP 收码中继发码重登（需快捷指令 POST 到收码服务）")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	d := tower.NewStopDecider()
	if *socTarget > 0 {
		d.TargetSOC = *socTarget
	}
	vs := tower.NewValueStop()
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		data, err := app.TowerClient().Charging(ctx)
		if err != nil {
			cancel()
			fmt.Fprintln(os.Stderr, "tower:", err)
			if te, ok := err.(*tower.Error); ok && te.Code == tower.KickedCode && *autoRelogin {
				fmt.Println("303 被踢下线 → 走收码中继自动短信重登…")
				src, base, rerr := core.ResolveCodeSource(context.Background(), app.Cfg)
				if rerr != nil {
					fmt.Fprintln(os.Stderr, "收码服务不可用:", rerr)
				} else {
					fmt.Printf("收码服务地址 %s（快捷指令 POST %s/sms）\n", base, core.LANBaseURL(app.Cfg.CodeRelay.Addr))
					mobile := app.Cfg.Str("tower", "mobile")
					cx, cc := context.WithTimeout(context.Background(), 5*time.Minute)
					_, rerr = core.ReloginTower(cx, app.Cfg, src, core.ReloginOpts{Mobile: mobile, Timeout: 4 * time.Minute})
					cc()
					if rerr != nil {
						fmt.Fprintln(os.Stderr, "自动重登失败:", rerr)
					} else {
						fmt.Println("自动重登成功，继续监听")
						cancel()
						time.Sleep(2 * time.Second)
						continue
					}
				}
			}
			if te, ok := err.(*tower.Error); ok && te.Code == tower.KickedCode && *reloginFile != "" {
				fmt.Println("303 被踢下线 → 短信自动重登…")
				cx, cc := context.WithTimeout(context.Background(), 5*time.Minute)
				mobile := app.Cfg.Str("tower", "mobile")
				if mobile == "" {
					fmt.Fprintln(os.Stderr, "tower mobile 未配置")
				} else if _, e := tower.SendCode(cx, mobile, app.Cfg.Str("tower", "device_id")); e == nil {
					if cd, e := core.WaitCodeFile(cx, *reloginFile, 4*time.Minute); e == nil {
						if d, e := tower.LoginSMS(cx, mobile, cd, app.Cfg.Str("tower", "open_id"), app.Cfg.Str("tower", "device_id"), tower.DefaultLng, tower.DefaultLat); e == nil {
							if tm, _ := d["tokenMap"].(map[string]any); tm != nil {
								if tok, _ := tm["access_token"].(string); tok != "" {
									app.Cfg.Src("tower")["authorization"] = tok
									_ = app.Cfg.Save(config.DefaultPath())
									fmt.Println("重登成功，token 已写回")
								}
							}
						}
					}
				}
				cc()
			}
			if *once {
				return 1
			}
			time.Sleep(time.Duration(*interval) * time.Second)
			continue
		}
		sn := tower.SnapshotFromData(data)
		if sn == nil {
			cancel()
			fmt.Println("当前没有进行中的充电")
			if *once {
				return 0
			}
			time.Sleep(time.Duration(*interval) * time.Second)
			continue
		}
		p := tower.PileSample{OrderNum: sn.OrderNum, Current: sn.Current, HasCurrent: sn.Current != 0, ElapsedS: sn.ElapsedS}
		var b *tower.BattSample
		if app.XiaohaConfigured() {
			xs, _, e := app.XiaohaSnapshot(ctx)
			if e == nil {
				status := "0"
				if xs.ChargeStat == 1 {
					status = "1"
				} else if xs.ChargeStat == -1 {
					status = "-1"
				}
				b = &tower.BattSample{SOC: int(xs.SOC), HasSOC: true, Status: status, Current: xs.Current, HasCurrent: true}
			}
		}
		cancel()
		fmt.Printf("%s tower %s | batt SOC %v\n", time.Now().Format("15:04:05"), sn.Text(), battInfo(b))
		v := d.Feed(p, b)
		if v == nil && b != nil {
			v = vs.Feed(tower.ValueSnap{OrderNum: sn.OrderNum, ElapsedS: sn.ElapsedS, Cost: sn.Cost}, b)
		}
		if v != nil {
			fmt.Printf("STOP [%s] %s\n", v.Source, v.Reason)
			if *dry {
				fmt.Println("dry-run: 不调用 endCharge")
			} else {
				ctx2, c2 := context.WithTimeout(context.Background(), 20*time.Second)
				e := app.TowerClient().EndCharge(ctx2, sn.PlugID, sn.OrderNum, true)
				c2()
				if e != nil {
					fmt.Fprintln(os.Stderr, "endCharge:", e)
					if *once {
						return 1
					}
				} else {
					fmt.Println("已结束桩侧订单", sn.OrderNum)
				}
			}
			if *once {
				return 0
			}
		}
		if *once {
			return 0
		}
		time.Sleep(time.Duration(*interval) * time.Second)
	}
}
func battInfo(b *tower.BattSample) string {
	if b == nil {
		return "—"
	}
	return fmt.Sprintf("%d%% %s %.2fA", b.SOC, b.Status, b.Current)
}
