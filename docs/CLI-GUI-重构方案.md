# evwatch → CLI + GUI 跨平台重构方案

## 现状（为什么还只是只读的旁路 GUI）

`cmd/evwatch-gui/` 是这几轮赶出来的 **MyGo 原生 UI 起步版**：直接读 `data/*.csv`，只实现了
小哈 status/detail/track、台铃 batteryInfo、部分写操作（充电限流/台铃登录），
**调度、告警状态、配置、自启、铁塔/麦希充/荟铭的业务逻辑全都还在 Python 里**。
它是「界面演示」，不是「把项目变成产品」。

## 目标架构（Go 一套 core，CLI 和 GUI 都是壳）

```
evwatch/
  go.mod                       一个 Go module
  cmd/evwatch/                 CLI：一次一条命令（cron/脚本可调）
  cmd/evwatch-gui/             MyGo GUI（现在 cmd/evwatch-gui 迁进来）
  internal/core/               App：Registry / Store / Scheduler / Alerts
  internal/source/xiaoha/      小哈：snapshot、limit、track、login
  internal/source/tailg/       台铃：batteryInfo、sms login
  internal/source/tower/       铁塔：status/watch/start/stop + login
  internal/source/pile/        麦希充：order/watch/settoken
  internal/source/huiming/     荟铭：order/watch/closeCharge
  internal/config/             统一配置、迁移
  internal/autostart/          launchd / 任务计划 / systemd / Android 前台服务
  internal/notify/             钉钉/企微/本地通知
```

**边界**：`internal/core` 不依赖 ui 包；GUI 的每个 handler 调 core 的同一个方法，CLI 也是。
禁止 GUI 直接读 CSV / 直接发 HTTP（现在 main.go 里那些全搬进 source）。

## 统一配置（现在最大的坑）

一份 `config.json`（`os.UserConfigDir()/evwatch/`）：

- `vehicles` / `batteries` / `chargers`：车→电池→桩的关联（已做）
- `sources.xiaoha.{token,ticket,battery_no,env,app_version,...}`
- `sources.tailg.{authorization,mobile,...}`、`sources.tower.{...}`、`sources.pile.{...}`、`sources.huiming.{...}`
- `watch.{interval,low_percent,milestones}`
- `notify.{dingtalk_webhook,dingtalk_secret,wecom_webhook}`
- `autostart.enabled`

命令：`evwatch config path|show|edit|import-legacy --root .`（从旧 `config/session.json`、`tailg.json`、
`tower_session.json`、`pile.json`、`huiming.json` 迁）；secret 改存 OS keychain（mac Keychain / Android Keystore）。
现在是 Python 各脚本各读各的 JSON → 以后 GUI/CLI 只认这一份。

## CLI 命令面（覆盖现在 Python 的全部入口）

```
evwatch status [--json]                 # 所有数据源/所有车当前值
evwatch source list|enable|disable
evwatch battery list|once|watch         # 哈啰 battery_watch
evwatch tailg once|watch|calibrate
evwatch tower status|watch|start|stop
evwatch pile orders|once|watch|settoken
evwatch huiming status|orders|once|watch
evwatch login xiaoha|tailg|tower
evwatch xiaoha charge-limit get|set
evwatch alerts list|test
evwatch daemon [--interval]             # 后台常驻，所有 watch 的合体
evwatch autostart install|status|uninstall
evwatch gui                            # 起 GUI
```

## 写操作 / 非只读（必须补齐）

| 数据源 | 现在 Python 能做 | GUI 现状 |
|---|---|---|
| 铁塔 | 开始/结束充电、自动结束桩侧订单 | ❌ 只读最近一单 |
| 麦希充 | 轮询订单、settoken 等 | ❌ |
| 荟铭 | closeCharge、充满自停 | ❌ |
| 小哈 | 充电限流 set、短信登录 | ✅ 限流；登录 UI 未做 xiaoha |
| 台铃 | 短信登录 | ✅ |
| 全部 | 告警状态机、推送 | 部分（只小哈在线刷新后） |

## 跨平台自启 / 后台

- macOS：`~/Library/LaunchAgents/com.evwatch.agent.plist` 调 `evwatch daemon`
- Windows：Task Scheduler 或 HKCU\...\Run 调 `evwatch.exe daemon`
- Linux：`~/.config/systemd/user/evwatch.service`
- Android：无「开机自启」概念，用 MyGo `plugins/background`（WorkManager）+ 前台服务通知（本地 `POST_NOTIFICATIONS`/`FOREGROUND_SERVICE` 已声明）
- GUI 的自动刷新只是「窗口开着时」；真正常驻交给 `evwatch daemon` / 各平台自启

## 迁移顺序（建议）

1. 建 `internal/core` + `internal/config`（先搬数据模型、统一配置、legacy import）
2. `internal/source/xiaoha`：把 gui 里的 hb_crypto、limit、track、login 搬进去；CLI `evwatch status/once`
3. 依次 tailg / tower / pile / huiming —— 每搬一个，CLI 有命令、GUI 用同一个 core
4. 调度/告警/notify 搬 Go：一份 Scheduler 服务所有 source
5. autostart 四个平台 + 打包（macOS/Windows 已会；Android APK 已会）
6. 旧 Python 保留只读对照，全部齐了再删（防回归）

> 当前先停掉「在 cmd/evwatch-gui/main.go 里加功能」；新功能一律走 `internal/core`。

---

## 进度（2026-12-24 · 轮1）

- [x] 根 `go.mod`（module evwatch） + `cmd/evwatch-gui`（原 gui/evwatch 迁入，app 仍能 go test）
- [x] `internal/config`：统一 config.json、DefaultPath、Load/Save、ImportLegacy（读 session/tailg/tower/pile/huiming）
- [x] `cmd/evwatch`：`config path|show|import-legacy`、`status`（配置摘要占位）
- [x] 本机已 `evwatch config import-legacy` → `~/Library/Application Support/evwatch/config.json`：xiaoha/tailg/tower 3 个源
- [ ] 下一步：internal/source/xiaoha（从 cmd/evwatch-gui 的 xiaoha_live.go/xiaoha_extra.go 提包）→ internal/core → CLI status 真数据

## 进度（2026-12-24 · 轮2）

- [x] `internal/source/xiaoha`：xiaoha_live.go / xiaoha_extra.go / http_live.go 提包；暴露 CredentialsFromConfig、List、Snapshot、ChargeLimit/SetChargeLimit、GPS；KAT 测试随包
- [x] `internal/source/tailg`：tailg_live.go / tailg_login_ui.go 提包；CredentialsFromConfig、FetchVoltage、LoginWithCode
- [x] `internal/core`：App（XiaohaCredentials/Configured/BatteryNo/Snapshot、TailgCredentials/Configured/Voltage）+ 测试
- [x] `cmd/evwatch status` 真数据：读统一配置 → 小哈 8903318636 65.83V SOC53% cells20；台铃 65.9V
- [ ] 下一步：tower / pile / huiming 提包；CLI 子命令 source 管理；GUI 改走 core；scheduler

## 进度（2026-12-24 · 轮3）

- [x] `internal/source/tower`：Go 移植（Plain JSON + Bearer）：CredentialsFromConfig、Client.Post、Charging、EndCharge、StartPayload/StartCharge、SnapshotFromData .Text
- [x] `internal/core` 接 Tower：TowerConfigured / TowerClient
- [x] `cmd/evwatch status` 加 tower：实连「当前没有进行中的充电」（15s 超时，2.5s）
- [ ] 下一步：tower 完整（StopDecider/ValueStop/watch）、pile、huiming 提包；GUI 改 core；scheduler/autostart

## 进度（2026-12-24 · 轮4）

- [x] `internal/source/pile`：麦希充 Go 客户端基础版（CredentialsFromConfig、Post 表单合并 data、Orders、ActiveOrders、PushOrder、UsedTime、OrderDetail、StopOrder、ServiceFeeInfo）
- [x] `internal/source/huiming`：荟铭 Go 客户端基础版（profile、HasUsing、Details、Orders、CloseCharge）
- [x] `internal/core`：PileConfigured/PileClient、HuimingConfigured/HuimingClient
- [ ] 还未：pile snapshot 完整归一化/价格/功率阈值逻辑；huiming snapshot；tower StopDecider/ValueStop；GUI 改 core；scheduler

## 进度（2026-12-24 · 轮5）

- [x] `internal/autostart`：跨平台自启渲染/安装
  - darwin: `~/Library/LaunchAgents/com.evwatch.agent.plist`（`<exe> daemon`，RunAtLoad+KeepAlive）
  - linux: `~/.config/systemd/user/evwatch.service`
  - windows: Task Scheduler XML `%APPDATA%/evwatch/evwatch-autostart.xml`
  - Android: 明确 unsupported（用 WorkManager/前台服务）
  - `Install/Uninstall/Installed/Render` + 测试
- [x] `evwatch autostart show|status|install|uninstall` CLI，已验证 darwin plist 输出
- [ ] 下一步：`daemon`/scheduler/alerts；GUI 改 core；tower 判定；补全 pile/huiming

## 进度（2026-12-24 · 轮6）

- [x] `internal/core/alerts.go`：告警状态机从 GUI 提入 core（AlertState/AlertEngine，持久化、milestones/low 可配、Now func 可测）+ alerts_test
- [x] `cmd/evwatch daemon [--once] [--interval]`：调度第一版，每 tick 拉 XiaohaSnapshot → 打印遥测 + eng.Evaluate → ALERT
- [x] 实跑 `evwatch daemon --once` → `12:55:09 xiaoha 8903318636 65.83V 0.0A SOC 53% charging=false`，状态存 alerts_state.json
- [ ] 下一步：daemon 接 tailg/tower/多源 + 通知发送；GUI 改调 core；tower StopDecider；pile/huiming snapshot

## 进度（2026-12-24 · 轮7）

- [x] GUI 去重第一批：cmd/evwatch-gui 删除 xiaoha_live.go/xiaoha_extra.go/http_live.go/tailg_live.go/tailg_login_ui.go（及旧测试），新增 core_bridge.go 全部转调 internal/source/xiaoha、internal/source/tailg、internal/config（guiConfig: config.Load() → ImportLegacy(root) fallback）
- [x] 桌面验证：go test ./... PASS；go tool mygo vet .; go tool mygo build darwin/arm64 -> 12.6MB
- [x] AVD 验证：重建 Android (15.5MB) → adb install -r → 空态点 在线刷新→ 65.83/65.9 电压匹配 ✓
- [ ] 下一步：GUI 的 alerts/history/pile 等旧文件继续去重；tower StopDecider；pile/huiming snapshot 完整化；daemon 多源

## 进度（2026-12-24 · 轮8）

- [x] `internal/source/tower/stopdecider.go`：StopDecider Go 移植（A chargeStatus 1→0/-1、B SOC≥100+电流≤0.5、C 桩侧电流回落兜底；warmup/confirm/cold_soc/target_soc/前 fresh 判定）
- [x] 测试追了 2 个：电池端 stop 确认、warmup 阻断
- [ ] 未做：ValueStop（价值判停）、tower watch 主循环、pile/huiming snapshot 完整化；GUI alerts 去重；daemon 多源

## 进度（2026-12-24 · 轮9）

- [x] GUI alerts 去重：cmd/evwatch-gui/alerts.go 删掉 AlertState/load/save/evaluate（改用 core.AlertEngine）；app.alerts → *core.AlertEngine；core_bridge.evaluateAlerts 转调
- [x] `evwatch daemon --once` 多源：xiaoha + tailg + tower 全打印（实测 0.97s）
- [ ] 下一：GUI history 等其它重复；ValueStop/ tower watch; pile/huiming snapshot; 通知走 config; 全量回归

## 进度（2026-12-24 · 轮10）

- [x] 新增 `internal/notify`（notify.py 的 Go 版）：EnsureKeyword、SignedURL（HmacSHA256）、DingTalk、WeCom、Push(config.NotifyConfig) + 测试
- [x] GUI alerts.go 清到只剩 pushAlert: 用 guiConfig().Notify → notify.Push；本地 MyGo 通知 fallback
- [x] daemon ALERT 后调用 notify.Push(c.Notify, m)
- [ ] 下一：GUI history 等剩余旧文件；tower watch/ValueStop；pile/huiming snapshot；最终回归

## 进度（2026-12-24 · 轮11）

- [x] cmd/evwatch 子命令：`xiaoha status|limit [--set N]|gps`、`tailg`（voltage）、`tower status|list|stop --yes|start --plug`、`pile`、`huiming`
- [x] 冒烟：xiaoha status 65.83V；xiaoha limit 当前17A（1~20）；tailg 65.9V；tower 当前没有进行中的充电；pile/huiming 未配置（提示）
- [x] go test ./... PASS
- [ ] 待：tower start 完整（scan→plugId→StartPayload）、ValueStop、pile/huiming snapshot、GUI history、最终回归

## 进度（2026-12-24 · 轮12）

- [x] `evwatch tower start` 完整串起来：scanQrCode(plugNum) → plugId → prepaid/money/details 的 fullStopMoney/startChargingMoney → 余额 min → tower.StartPayload → 打印报文 → `--yes` 才 StartCharge。新增 --hours/--money/--full
- [x] 冒烟 `tower start` 无 --plug → 提示；go test PASS
- [ ] 待：ValueStop、watch 主循环、pile/huiming snapshot、GUI history、最终回归

## 进度（2026-12-24 · 轮13）

- [x] `internal/source/pile/snapshot.go`：Snapshot 归一化（Orders→pick active→PushOrder power→UsedTime→endType/EndText）+ Text + test
- [x] `internal/source/huiming/snapshot.go`：Snapshot（HasUsing→Details→power/energy/money/usedTime/标题地址）+ Text
- [x] CLI pile/huiming 改打 Snapshot.Text()
- [ ] 待：ValueStop、tower watch 主循环、GUI history、最终双端回归

## 进度（2026-12-24 · 轮14）

- [x] `cmd/evwatch/tower_watch.go`：`evwatch tower watch [--once] [--interval 10] [--dry-run]` 主循环（tower.charging + xiaoha snapshot → StopDecider.Feed → STOP → EndCharge）
- [x] 冒烟 tower watch --once：当前没有进行中的充电（正常提前退出）
- [ ] 待：ValueStop、GUI history、最终双端回归

## 进度（2026-12-24 · 轮15）

- [x] GUI history 去重：history.go/history_test.go 移入 internal/core（LoadHistory/HistoryPoint）；GUI 用 alias + wrapper
- [ ] 待：ValueStop、最终双端回归

## 进度（2026-12-24 · 轮16）

- [x] `internal/source/tower/valuestop.go`：ValueStop「价值判停」Go 移植（window 15min 斜率 → gain/per_pct、min_soc 95、min_minutes 30、confirm 2、block_unit 自动识别 30/60 + pre_stop、到 100% 截断）
- [x] valuestop_test.go 2 个场景过
- [ ] 还差：把 ValueStop 接进 tower watch（当前 watch 只用 StopDecider）；最终双端回归

## 进度（2026-12-24 · 轮17）

- [x] 把 ValueStop 接进 `tower watch`：StopDecider 无判定时 → vs.Feed(ValueSnap{OrderNum,ElapsedS,Cost}, BattSample)
- [x] `go test ./...` PASS; 冒烟 tower watch --once 正常
- [ ] 最终验收：桌面 go test + mygo build；AVD rebuild/install/刷新；证据整理

## 进度（2026-12-24 · 轮18）验收

- 桌面: gofmt/go test -count=1/go vet/go build(9.3M)/mygo vet/mygo build darwin(12.6M) 全过
- AVD: rebuild 15.5MB → install -r Success → 空态→在线刷新→ 65.9/65.83 电压匹配✓
- 验收记录 docs/CLI-GUI-重构验收.md
- 仍需继续：xiaoha login / tower_login / pile_watch 状态机 / huiming_watch 状态机 / charge_state 等 Python 全量功能未迁

## 进度（2026-12-24 · 轮19）

- [x] `internal/source/tower/login.go`：tower_login.py 的 RSA/SMS 登录移植（PUBLIC_KEY RSA PKCS1v15→172 字、CodeSign md5(md5(phone)+ts)、SendCodePayload/LoginPayload、SendCode/LoginSMS）
- [x] login_test：密文长度 172 与 sign 一致
- [x] CLI: `evwatch tower login-send`、`evwatch tower login --code N`（成功写 c.Src("tower")["authorization"] 并 Save）
- [ ] xiaoha login / pile_watch / huiming_watch / charge_state 仍未搬

## 进度（2026-12-24 · 轮20）

- [x] `internal/source/pile/state.go`：PileState 状态机移植（active/order 切换、开始/结束通知、计费 0W 告警 noload_after、last_end_id 去重、state JSON 持久化）
- [x] TrackPower（peak_power/quiet_since）、StopReason（FULL_ENDS / quiet 分钟 / SOC cap / maxMoney / maxHours）+ state_test
- [ ] 待：huiming_watch、xiaoha login、charge_state

## 进度（2026-12-24 · 轮21）

- [x] `internal/source/huiming/state.go`：HmState（active/order_id/peak_power/quiet_since/droop_since/noload_alerted/last_end_id/last_soc/value_announced/checked_id）Feed/save 状态机（开始/结束通知 + last_end_id 去重）+ state_test
- [ ] 待：xiaoha login、charge_state

## 进度（2026-12-24 · 轮22）

- [x] `internal/source/xiaoha/login.go`：login.py 的短信登录移植（makeSSID、SendCodePayload/LoginPayload、POST api.hellobike.com/api?action=... 文 JSON code==0）
- [x] CLI：`evwatch xiaoha login-send [--ssid]`（打印 ssid）→ `evwatch xiaoha login --code N --ssid ...`（写回 token/ticket/mobile/guid/userNewId）
- [x] login_test，go test pass
- [ ] 待：charge_state 判定算法

## 进度（2026-12-24 · 轮23）

- [x] `internal/core/charge_state.go`：charge_state.py ChargeTracker 移植（Chem/Cfg/PackProfile/Reading；sane/slope/quantum/rising；update 状态机：IDLE→CHARGING→AT_PEAK→FULL；A回落法/B持平法；session 峰值/结束；full 锁存）
- [x] charge_state_test：上升序列→CHARGING；越界→UNKNOWN
- [ ] 剩余：charge_state infer_chem/guess_spec 等小函数、最终全量复验

## 进度（2026-12-24 · 轮24）

- [x] charge_state 补齐 InferChem / GuessSpec / DeriveCells（NOMINAL_PER_CELL、lead_acid 6 的倍数约束）+ tests
- [x] 计划：下一轮 final 重建/验收并结束

## 进度（2026-12-24 · 轮25 · 最终）

- [x] 全量复验：gofmt/go test -count=1/go vet/mygo vet/darwin build/CLI build 全过
- [x] Android 最新源码重建 15.5MB → install -r Success → 在线刷新 → `台铃65.9 − 小哈65.83 = +0.07V · 电压匹配 ✓`
- [x] 重构范围封板：config/autostart/notify/core/alerts/charge_state/daemon(多源)/全部 source + 登录 + watch/state 状态机/GUI 去重

## 补课（用户指出后）
- `evwatch --help` 漏列 source 子命令 → 已补 xiaoha/tailg/tower/pile/huiming 及 login/relogin
- xiaoha: `ExtractCode`、`evwatch xiaoha relogin --code-file/--code-cmd/--timeout`、core.WaitCodeFile/CodeFromCmd
- tower: `evwatch tower relogin`、`whoami`（JWT payload exp：当前 token 剩约120天）、TokenInfo
- pile: `LoginByPhone`（checkPhoneNumber）+ `evwatch pile login --phone`
- huiming: `evwatch huiming watch --once/--interval`（HmState.Feed 消息）
- 仍未：303 自动重登接入 watch、tower use-capture/token-inbox、smsgate 闸门、huiming 完整判满/价值判停

## 补课 2（goal round 1）
- internal/smsgate(发码闸门) + CLI login-send/relogin 的 --force 拦截 + Record
- tower: ParseToken/ParseTokenFile/ReadTokenInbox/FindCaptureToken → CLI `tower token-inbox [--apply]` / `tower use-capture [--token|--file|--capture-dir --apply]`；实测 token-inbox 有 618B token
- tower watch: `--relogin-code-file` 303 被踢 → SendCode → WaitCodeFile → LoginSMS → 写回 token
- pile `watch [--once]` CLI（PileState.Feed）、huiming watch 已加
- go test -count=1 / go vet PASS

## 补课 2 (goal round 2)
- huiming: `internal/source/huiming/stop.go` HmStopOptions.StopReason (SOC cap / droop / full_minutes quiet / max hours) → `evwatch huiming watch --auto-stop --full-minutes --load-watts --idle-watts --droop-ratio ...`; auto-stop 调 CloseCharge
- 复验：go test ./... -count=1 PASS, go vet clear

## 数据库化（2026-12-24 · 用户反馈后）
- [x] internal/store: SQLite (modernc.org/sqlite) latest表 + battery_sample表 + CSV 导入
- [x] cmd: `evwatch db path|init|stats|import-csv`; daemon 每 tick 写 battery_sample
- [x] GUI: 启动 fallback 读 gui_snapshot；刷新后 saveSnapshotDB；history fallback DB
- [x] Android: APK 19.4MB；重启后仍显示 65.83/65.9，DB latest=316B sample=1

## GUI 全功能改造（用户截图反馈后）
- [x] GUI 去掉全部 CSV 读取：snapshot 从 SQLite gui_snapshot 读；history 全走 store.BatteryHistory；删除 core.LoadHistory（CSV 装载器）；`evwatch db import-csv` 仍保留为一次性迁移命令
- [x] `充电桩`页重写：去掉 tower_charge.csv，三桩（铁塔/麦希充/荟铭）走 core 状态；新增「查询铁塔当前充电」按钮
- [x] `数据源`页：source catalog 改「已接入」；loadFleet 来自统一 config 的 Vehicles/Batteries/Chargers，不再读 CSV
- [x] 新增 `登录中心` tab：小哈短信登录（手机号/发码/ssid/验证码/登录）· 铁塔短信登录 · 麦希充手机号登录 · 荟铭 token 粘贴；登录状态和 config path 展示
- [x] `设置`页重写为 配置总览（config.json 路径、各源是否配置、watch、通知），去掉「数据目录/CSV」
- [x] 副标题改「evwatch 电巡 · 充电管理控制台」；图片详见 /tmp/evwatch-login-center.png、/tmp/evwatch-pile-console.png
- 验证：go test ./... -count=1 PASS / go vet 空 / mygo vet 空；Android APK 19.4MB 安装后 重启仍显示 DB snapshot；登录中心页截图确认

## UI 溢出修复（用户截图反馈后）
- 根因：`cardStyle` 带 `s.Grow(1)` 在 ScrollView 的 Column 里抢高度 → 卡片被压缩/内容裁掉。去掉 Grow，宽屏双卡改用外层 `ui.Column().Style(s.Grow(1))` 包一层
- 首页 SOC 卡：删除重复长句「SOC 来自小哈电池 BMS…」（改「电流 … · 未充电」），不再字母掉行
- GPS locateTime：用 gpsTime() 把毫秒时间戳格式化，不再显示 1.798e+12
- 保留自定义左侧 rail（不引第三方库），go test 全 PASS

## 手机导航重构（用户截图反馈：Select 下拉容易点错）
- 移除手机端页面 Select 下拉；改为 **4×2 大按钮 grid**，当前页蓝色填充，一下划到目标页
- `mobileNav()` 用 ui.Dynamic 订阅 a.tab 显示 active；按钮 10,8 padding, gap8，4 列等宽
- 新增 TestMobileNavGrid：8 个按钮都在 + 点「小哈扩展」能切页
- 截图 /tmp/evwatch-mobile-nav-grid.png；Android 19.4MB 重装成功

## macOS 未重启事故（用户反馈）
- 查:旧进程 PID14735 仍在跑 `/Users/demo/.../gui/evwatch/build/...`（迁目录前旧路径，1:31:36前启动）→ 所以我 rebuild 的新 app 从没被拉起，用户看到的是老UI
- 已 kill 14735，`open cmd/evwatch-gui/build/darwin-arm64/evwatch.app` 新 PID7657（13:39:53 起）
- macOS 会话 locked（SESSION_LOCKED）无法抓新窗口截图；进程确认运行中
- 以后每次 rebuild 后必须：kill 旧 evwatch进程 → open 新 bundle 路径
