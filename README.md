# evwatch 电巡 2.0.4

电动车电池与充电桩监控工具：**Go 核心库 + MyGo 原生跨平台 GUI（macOS / Windows / Android / iOS）+ 无界面 CLI + 后台守护服务**。
支持 **小哈智电 BMS**、**台铃（TAILG）整车电压**、**铁塔 / 麦希充 / 荟铭 / 充电啦 / 雷风充电桩** 多账号监控、充电阶段判定与多渠道推送。

> 版本 **2.0.4**：新增 **iOS 自签版**（含 **WidgetKit 灵动岛 & 锁屏实时活动**、**3km 低功耗后台定位保活**、本机通知与授权引导，并提供 **全能签 / LCSign / 轻松签 / AltStore / SideStore** 软件源 `ios-repo.json`）；新增 **Android 16+ 原生 Live Updates** 充电实时进度通知（免上架白名单，原生适配 **ColorOS 17 流体云实时活动** 与 **HyperOS 小米背屏实时显示**，并支持系统权限一键跳转引导）；修复 iOS 桌面图标透明留白边。

## 界面预览

截图均为演示环境截取，开启「脱敏防截图」，不含真实手机号、电池编号或密钥。

**桌面端 · 小哈电池视图**（BMS SOC、剩余容量/续航、电流/电压/功率、桩侧订单、历史电压曲线）

![桌面端小哈仪表盘](docs/screenshots/desktop-xiaoha.png)

**桌面端 · 推送通知中心**（开关即点即生效，输入框在对应卡片右上角保存，下方直接看最近推送记录）

![桌面端推送通知中心](docs/screenshots/desktop-push.png)

**桌面端 · 台铃电池视图**（台铃电压与充电阶段主卡 + 下方的电压策略配置与校准面板）

![桌面端台铃与充电策略](docs/screenshots/desktop-tailg.png)

**Android 手机端**（窄屏布局 + 左侧滑出导航抽屉；左：小哈电量与桩侧订单，右：台铃充电阶段与策略入口）

<p>
  <img src="docs/screenshots/mobile-xiaoha.png" width="280" alt="手机端小哈仪表盘">
  <img src="docs/screenshots/mobile-tailg.png" width="280" alt="手机端台铃充电策略">
</p>

**多端实时充电状态适配**（全部免上架白名单，演示数据）

- **iOS 灵动岛 & 锁屏实时活动**（`ActivityKit` + WidgetKit：紧凑态、展开态、锁屏实时活动卡片）

<p>
  <img src="docs/screenshots/ios-island-1.png" width="200" alt="iOS 灵动岛紧凑态">
  <img src="docs/screenshots/ios-island-2.png" width="280" alt="iOS 灵动岛展开态">
  <img src="docs/screenshots/ios-live-activity.png" width="280" alt="iOS 锁屏实时活动">
</p>

- **HyperOS 超级岛 & 小米背屏**（Android 16+ 原生 Live Updates：焦点胶囊、展开卡片、小米背屏实时显示）

<p>
  <img src="docs/screenshots/hyperos-island-2.png" width="200" alt="HyperOS 灵动岛紧凑态">
  <img src="docs/screenshots/hyperos-island-1.png" width="280" alt="HyperOS 灵动岛展开态">
  <img src="docs/screenshots/hyperos-rear.png" width="260" alt="HyperOS 小米背屏实时显示">
</p>

- **ColorOS 17 流体云**（Android 16+ 原生 Live Updates：流体云胶囊态与展开卡片）

<p>
  <img src="docs/screenshots/coloros-fluid-1.png" width="280" alt="ColorOS 流体云胶囊态">
  <img src="docs/screenshots/coloros-fluid-2.png" width="280" alt="ColorOS 流体云展开态">
</p>

## 主要功能

- **多电池 / 多来源仪表盘**：每块电池绑定 BMS 来源（小哈或台铃）和充电平台账号；一键切换电池卡片，小哈与台铃页面内容完全独立，互不混排。
- **小哈智电 BMS**：BMS SOC、电流/电压/估算功率、剩余容量、预估续航、24 小时电压历史曲线（触摸滑动 / 鼠标悬停十字线读数）、单体电压/限流/GPS（「小哈扩展」）、低电量与充电里程碑提醒。
- **台铃整车电压与充电策略**：接口只提供电压时，用原版无量纲电压序列状态机判定充电阶段（详见下文「台铃电压充电策略」），支持界面参数配置与校准，后台守护进程同步执行并推送。
- **充电桩与自动停充**：支持多平台多账号（`--account` 或界面选择）；查询桩侧订单、自动停桩判据（BMS SOC 满充或充电状态翻转）、铁塔 303 登录态自动发码重登、麦希充/荟铭在充监控。
- **充电防抖与骑行记录**：充电状态翻转需连续确认 + 持续时长才认（治 chargeStatus 抖动刷屏）；车启动/关闭自动记一次骑行并推送行驶时长与电量消耗。
- **推送通知中心**：钉钉、企业微信、Bark 与本机通知；开关即点即生效，阈值/里程碑在对应卡片右上角保存；推送正文多行展示预计充满时间、电流功率与起始/结束电量，页面底部直接显示最近推送记录与各渠道投递结果，日志页可按推送/异常筛选。
- **关于与检查更新**：内置「关于」页（品牌、版本、项目与反馈链接、开源组件说明）；一键从 GitHub Releases 检查最新版，支持查看更新日志、匹配当前平台安装包并带进度下载到 Downloads（Android 唤起浏览器下载 APK）。
- **验证码续签与短信来源**：短信自动发码闸门（同号频控防限流）；收码支持局域网中继（手机快捷指令 POST 转发短信）、ntfy 公网信箱按需拉取（仅等待验证码窗口期间拉取，平时无常驻长连接）。
  - 现成 iPhone 快捷指令（iCloud）：<https://www.icloud.com/shortcuts/48ab5ed5e75444cd8ff3545c4e7929b1>（详见 [跨端验证码续签方案](docs/跨端验证码续签方案.md)）。
- **隐私保护**：默认开启「脱敏防截图」，手机号/电池编号打码、token 以圆点显示；界面统一使用 Lucide 图标与自定义主题图标。
- **iOS 自签与软件源**：
  - 每次发版附带未签名 `.ipa`（含 `EvwatchLiveActivity.appex` 灵动岛扩展与低功耗后台定位保活），可直接导入 **全能签 / LCSign / 轻松签 / AltStore / SideStore / 巨魔商店** 使用；
  - 软件源地址（导入全能签 / LCSign / 轻松签 / AltStore）：`https://raw.githubusercontent.com/Eggbeater5925/evwatch-monitor/main/ios-repo.json`

## 快速开始

### 1. 配置文件与数据目录

默认配置路径由 `os.UserConfigDir()` 决定（Android 在 App 私有 `files/` 下）：

- 配置：`.../evwatch/config.json`（存放登录态、多账号与电池绑定、推送渠道、策略参数）
- 历史数据库：`.../evwatch/evwatch.db`（SQLite，WAL 模式）
- 台铃策略采样点：`.../evwatch/tailg_strategy_points.json`

macOS 上对应 `~/Library/Application Support/evwatch/`。也可给 CLI 传 `--config /path/to/config.json` 指定配置文件。

首次使用建议打开图形界面，按左下角（手机端在抽屉底部）的 **「新手引导」** 四步完成配置；各来源的短信验证码登录入口集中在 **「登录中心」**。

### 2. CLI 构建与常用命令

```bash
go build -o evwatch ./cmd/evwatch
./evwatch help
```

常用子命令：

| 命令 | 作用 |
| --- | --- |
| `evwatch config path` / `show` / `import-legacy` | 查看配置路径、脱敏查看配置、从旧版 JSON 导入统一配置 |
| `evwatch status [--json]` | 一次查看当前电池与充电概览 |
| `evwatch xiaoha status` / `limit` / `gps` / `login` / `relogin` | 小哈状态、限流查询与调整、GPS、短信登录与续签 |
| `evwatch tailg` | 查询台铃整车电压（策略在 GUI 与 daemon 中持续执行） |
| `evwatch tower status` / `watch` / `stop` / `start` / `relogin` | 铁塔订单、自动停充守护、结束/恢复订单、登录续签 |
| `evwatch pile watch` / `huiming watch` | 麦希充、荟铭充电监控（支持 `--once`） |
| `evwatch chargeland ping`/`status`/`orders`/`once`/`fee`/`sim`/`watch`/`stop` | 充电啦充电桩：状态/订单/费用/离线演示/监听自动停（`--soc-cap --max-minutes --max-cost --no-auto-stop --progress-min` 等）/停单 |
| `evwatch lfcharge ping`/`status`/`orders`/`once`/`fee`/`sim`/`watch`/`stop` | 雷风充电桩：同上 |
| `evwatch pile ping`/`status`/`once`/`orders`/`sim`/`settoken`/`watch` | 麦希充：同理（含 settoken 写 token） |
| `evwatch huiming ping`/`status`/`once`/`orders`/`watch` | 荟铭：同理 |
| `evwatch daemon [--once] [--interval N] [--flip-confirm N] [--flip-hold N] [--ride-current A] [--ride-silence S] [--no-ride]` | 后台监控守护进程：自适应轮询小哈 + 按策略间隔采样台铃，触发推送；可临时覆盖防抖/骑行阈值 |
| `evwatch db stats` / `import-csv` | 查看 SQLite 统计、迁移旧 CSV 数据 |
| `evwatch autostart show` / `install` / `uninstall` | 无界面后台自启项管理 |

多账号场景可在命令后加 `--account <ID|手机号|备注名>` 临时指定平台账号。所有命令可用 `-h` 查看参数。

### 3. 图形界面（GUI）构建

需要 **Go 1.27.4+**；MyGo 工具链版本由 `go.mod` 的 `tool` 指令固定（`go tool mygo` 自动调用）。

macOS：

```bash
go build -o build/evwatch-cli ./cmd/evwatch
(cd cmd/evwatch-gui && go tool mygo build -platform darwin/arm64 -skip-dmg -o build)
cp build/evwatch-cli cmd/evwatch-gui/build/darwin-arm64/evwatch.app/Contents/Resources/
codesign --force --deep --sign - cmd/evwatch-gui/build/darwin-arm64/evwatch.app
```

Android（需 Android Studio 的 SDK / NDK，`minSdk 26`）：

```bash
(cd cmd/evwatch-gui && go tool mygo build -platform android/arm64)
# 产物：cmd/evwatch-gui/build/android/evwatch-2.0.3.apk
```

- 若仓库路径含中文导致 Kotlin 编译报路径编码错误，可将 `cmd/evwatch-gui` 连同根目录 `go.mod`、`go.sum`、`internal/` 拷到纯英文路径下再执行构建。
- Windows 打包：`go tool mygo build -platform windows/amd64 -skip-installer`。

## 后台运行与自启（macOS）

「设置」页提供三种互不干扰的方式：

1. **GUI 内常开自适应轮询**：开着窗口时按平时未充电 / 充电时两个间隔自动刷新。
2. **登录后自启（打开界面）**：LaunchAgent 在用户登录后打开 `evwatch.app`（`com.evwatch.gui`）。
3. **服务模式（登录前运行）**：安装 LaunchDaemon（`com.evwatch.daemon`）与 `/usr/local/bin/evwatch daemon`，以指定普通用户身份在开机后、登录前持续运行；需输入管理员密码授权一次。
   - 系统服务读取与界面同一份 `config.json` 和 `evwatch.db`，每轮重读配置，改完参数下一轮自动生效。
   - 服务日志默认在 `~/Library/Logs/evwatch-daemon.log`。
   - 各进程通过文件锁保证单实例运行，不会重复启动 GUI 或重复跑守护进程。

## 台铃电压充电策略（2.0 移植自原版判充规则）

台铃接口只有整车电压、没有可信电流/充电标志，App 内百分比也不可信，因此策略 **只判充电阶段，不估 SoC 百分比**。

- **五个阶段**：`充电中` / `已到顶` / `已充满` / `未充电` / `不确定（观察中）`。
- **判据**：15/45 分钟窗口抬升达到量化步长判「在涨」（停涨确认 8 分钟防台阶抖动）；相对本次峰值回落达化学阈值判「已充满」（A 回落法）；三元锂可用顶部持平 25 分钟辅助判满（B 持平法，铅酸禁用）。充满锁存，中断 30 分钟自动归档会话峰值。
- **默认参数**：化学体系 `lfp`（可选磷酸铁锂 / 三元锂 / 铅酸 / 未声明）、策略轮询间隔 **300 秒**、停涨确认 **8 分钟**、回落系数 **0.8**。
- **校准工具**：支持用充电器满充电压反推串数、保存时对比观测峰值与满充点对账、按当前观测峰值列出候选串数。
- **状态共享与推送**：采样点持久化在 `tailg_strategy_points.json`（跨进程锁 + 最小喂点间隔去抖），GUI 手动刷新与后台守护进程共享同一会话状态，重启续算；进入「已充满」或「充电中」时按开关触发推送。
- **刚启动提示「不确定（样本不足）」属正常**：原版算法要求样本时间跨度满约 5 分钟才开始判斜率，攒够样本后自动判段。

## 项目结构与开发

```text
cmd/evwatch/            无界面 CLI（status / 各平台 / daemon / db / autostart）
cmd/evwatch-gui/        MyGo 原生跨平台 GUI（仪表盘、充电桩、数据源、小哈扩展、推送、登录中心、日志、新手引导）
internal/core/          核心逻辑与充电策略（charge_state.go 电压判充、自动续签、计价等）
internal/source/        xiaoha / tailg / tower / pile / huiming 接口封装
internal/store/         SQLite 持久化（modernc.org/sqlite，无 cgo）
internal/notify/        钉钉 / 企微 / Bark 等推送渠道
internal/smscode/       按需 ntfy 与局域网收码源；internal/smsbridge/、smsgate/ 短信中继与发码闸门
internal/autostart/     LaunchAgent / LaunchDaemon / Windows 计划任务模板与安装脚本
internal/ioskeepalive/  iOS 低功耗后台定位保活插件（CoreLocation 3km 粗略定位）
internal/charginglive/  iOS 灵动岛（ActivityKit）与 Android 16+ Live Updates 通知插件
docs/                   各平台接口与策略分析文档
```

运行测试（纯 Go 单元与界面测试，全部无需真机与网络）：

```bash
go test ./...                         # Go 全部单元与 UI 测试
(cd cmd/evwatch-gui && go tool mygo vet .)
```

## 相关文档

- [数据库存储说明](docs/数据库存储.md)
- [跨端验证码续签方案](docs/跨端验证码续签方案.md)
- [小哈智电接口分析](docs/小哈智电-接口分析.md)
- [台铃接口分析](docs/台铃-接口分析.md)
- [铁塔充电策略](docs/铁塔-充电策略.md)
- [麦希充接口分析](docs/麦希充-接口分析.md)
- [荟铭接口分析](docs/荟铭-接口分析.md) / [荟铭充电策略](docs/荟铭-充电策略.md)
- [充电啦接口分析](docs/充电啦-接口分析.md)
- [雷风接口分析](docs/雷风-接口分析.md)

## 安全提示

- `config/`、`data/`、`captures/` 下的个人会话、token、抓包和运行数据均在 `.gitignore` 中，不会提交到仓库。
- 抓包、token 与短信续签仅限本人账号使用；分享配置或截图前请保持「脱敏防截图」开启。
