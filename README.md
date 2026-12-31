<div align="center">

<img src="cmd/evwatch-gui/resources/icon-ios.png" width="88" alt="evwatch icon" />

# evwatch 电巡

**基于电池 BMS 真实电量主动停桩省钱的电动车监控工具**

Go 核心库 · MyGo 原生跨平台 GUI（macOS / Windows / Android / iOS）· 无界面 CLI · 后台守护服务

[![Release](https://img.shields.io/github/v/release/Eggbeater5925/evwatch-monitor?style=flat-square&color=2563EB&label=Release)](https://github.com/Eggbeater5925/evwatch-monitor/releases/latest)
[![Go](https://img.shields.io/badge/Go-1.27.4+-00ADD8?style=flat-square&logo=go&logoColor=white)](https://go.dev/)
[![Platforms](https://img.shields.io/badge/Platforms-macOS%20%7C%20Windows%20%7C%20Android%20%7C%20iOS-10B981?style=flat-square)](#安装与-ios-自签源)
[![License](https://img.shields.io/github/license/Eggbeater5925/evwatch-monitor?style=flat-square)](LICENSE)
[![Listed on Awesome MyGo](https://awesomemygo.dev/badge.svg)](https://awesomemygo.dev/apps/evwatch-monitor)

[界面预览](#界面预览) · [安装与 iOS 自签源](#安装与-ios-自签源) · [核心功能](#核心功能) · [快速开始](#快速开始) · [台铃判充策略](#台铃电压充电策略20-移植自原版判充规则) · [项目结构](#项目结构与开发)

</div>

---

> [!IMPORTANT]
> **项目初衷：根据电池 BMS 真实电量主动停止充电桩计费**
> - 市面大部分品牌的充电桩在电池充满后，仍会假借「涓流」名义继续计费，并且往往**按充电最高功率计档、不满 1 小时按 1 小时收费**，有些充电桩甚至能**多吃 2 小时以上服务费**（**特别是铅酸电池更为明显**）。
> - 本项目直接盯住电池端 BMS 真实电量（或整车电压拐点策略），一旦确认充满或进入低效补电即主动向充电桩发停单指令并推送结算账单。
> - **实测**：小哈 6445 电池在不同充电桩充电，**每次最少省 1～4 元服务费**。

> [!NOTE]
> **v2.0.35 更新亮点**
> - **「电流测算」小白友好重做与移动端适配**：
>   - 新增 7 档常见电压快捷预设（`48V / 52V / 60V / 64V / 72V / 76V / 96V`）与 3 类电池化学预设（`磷酸铁锂 93%` / `三元锂 93%` / `铅酸 85%`），校准为真实恒流工作电压，高级参数默认折叠。
>   - 自动读取当前电池电量（并附 `读电池` 按钮随时刷新）；支持 **`按分钟` / `按半小时` / `按小时`** 三种服务费计费方式。
>   - 支持**一键复制 JSON 转换提示词**（含三种 `billing_unit` 与 `元/半小时 → ×2` 换算说明）与**从剪贴板导入**价格表。
>   - 优化手机窄屏排版：电池类型按钮同行、档位删除改用垃圾桶图标、各档电流对比采用双行紧凑卡片避免横向裁切。
> - **「数据源」与「登录中心」多账号 / 多车体验优化**：
>   - 新增 **`来源账号`** 下拉选择（`config.Battery.SourceAccountID`），支持一键 **`拉取电池列表` / `拉取车辆列表`**（小哈、闪充智行、台铃）并下拉选择。
>   - 台铃多车支持：`userCarPage` 拉取车辆列表，读数时通过 `changeUsingCar` 串行临时切车读取并自动恢复原车；切换不同台铃车时清空旧车电压缓存避免误显。
>   - 移除「数据源」中重复的闪充智行 token 输入框（凭证统一归口「登录中心」）；修复电池账号误显「绑定的电池：暂无」。


---

## 界面预览

> 截图均为演示环境截取，开启「脱敏防截图」，不含真实手机号、电池编号或密钥。

### 1. 满电主动停桩防多扣费（核心效果）

> 当电池 BMS 确认已充满并停止充电，而充电桩仍在以「涓流」名义继续计时扣费时，立即主动结束桩侧订单并推送实扣账单：

<p align="center">
  <img src="docs/screenshots/autostop-bill-notice.png" width="520" alt="满电主动停桩并推送账单效果"/>
</p>

### 2. 多端实时充电状态适配（免上架白名单）

<table>
  <tr>
    <th colspan="3" align="center">iOS 灵动岛 & 锁屏实时活动（ActivityKit + WidgetKit）</th>
  </tr>
  <tr>
    <td align="center" width="33%"><img src="docs/screenshots/ios-island-1.png" width="190" alt="iOS 灵动岛紧凑态"/><br/><sub>灵动岛 · 紧凑态</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/ios-island-2.png" width="260" alt="iOS 灵动岛展开态"/><br/><sub>灵动岛 · 展开态</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/ios-live-activity.png" width="260" alt="iOS 锁屏实时活动"/><br/><sub>锁屏 · 实时活动卡片</sub></td>
  </tr>
</table>

<table>
  <tr>
    <th colspan="3" align="center">HyperOS 超级岛 & 小米背屏（Android 16+ Live Updates）</th>
  </tr>
  <tr>
    <td align="center" width="33%"><img src="docs/screenshots/hyperos-island-2.png" width="190" alt="HyperOS 灵动岛紧凑态"/><br/><sub>超级岛 · 胶囊态</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/hyperos-island-1.png" width="260" alt="HyperOS 灵动岛展开态"/><br/><sub>超级岛 · 展开卡片</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/hyperos-rear.png" width="240" alt="HyperOS 小米背屏实时显示"/><br/><sub>小米背屏 · 实时显示</sub></td>
  </tr>
</table>

<table>
  <tr>
    <th colspan="2" align="center">ColorOS 17 流体云（Android 16+ Live Updates）</th>
  </tr>
  <tr>
    <td align="center" width="50%"><img src="docs/screenshots/coloros-fluid-1.png" width="260" alt="ColorOS 流体云胶囊态"/><br/><sub>流体云 · 胶囊态</sub></td>
    <td align="center" width="50%"><img src="docs/screenshots/coloros-fluid-2.png" width="260" alt="ColorOS 流体云展开态"/><br/><sub>流体云 · 展开卡片</sub></td>
  </tr>
</table>

<table>
  <tr>
    <th colspan="3" align="center">桌面 & 锁屏小组件（iOS 16.2+ / Android 8.0+）</th>
  </tr>
  <tr>
    <td align="center" width="33%"><img src="docs/screenshots/ios-widget-1.png" width="260" alt="iOS 桌面小组件"/><br/><sub>iOS 桌面 · 多选与手动刷新</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/ios-widget-2.png" width="260" alt="iOS 锁屏小组件"/><br/><sub>iOS 锁屏 · 矩形 & 圆形环</sub></td>
    <td align="center" width="33%"><img src="docs/screenshots/android-widget-1.png" width="260" alt="Android 桌面小组件"/><br/><sub>Android 桌面 · 小/宽卡片</sub></td>
  </tr>
</table>

### 3. 移动端 & 桌面端主界面

<table>
  <tr>
    <th colspan="2" align="center">Android 手机端（窄屏布局 + 左侧导航抽屉）</th>
  </tr>
  <tr>
    <td align="center" width="50%"><img src="docs/screenshots/mobile-xiaoha.png" width="260" alt="手机端小哈仪表盘"/><br/><sub>小哈电量与桩侧订单</sub></td>
    <td align="center" width="50%"><img src="docs/screenshots/mobile-tailg.png" width="260" alt="手机端台铃充电策略"/><br/><sub>台铃充电阶段与策略</sub></td>
  </tr>
</table>

<details>
<summary><b>展开查看桌面端截图（小哈视图 · 推送通知中心 · 台铃视图）</b></summary>

<br/>

**桌面端 · 小哈电池视图**（BMS SOC、剩余容量/续航、电流/电压/功率、桩侧订单、历史电压曲线）

![桌面端小哈仪表盘](docs/screenshots/desktop-xiaoha.png)

**桌面端 · 推送通知中心**（开关即点即生效，下方直接看最近推送记录）

![桌面端推送通知中心](docs/screenshots/desktop-push.png)

**桌面端 · 台铃电池视图**（台铃电压与充电阶段主卡 + 电压策略配置与校准面板）

![桌面端台铃与充电策略](docs/screenshots/desktop-tailg.png)

</details>

---

## 安装与 iOS 自签源

从 [GitHub Releases](https://github.com/Eggbeater5925/evwatch-monitor/releases/latest) 下载对应平台安装包：

| 平台 | 安装包 | 说明 |
| --- | --- | --- |
| **macOS (Apple Silicon)** | `evwatch-2.0.35-macos-AppleSilicon-arm64.dmg` | M 系列芯片原生版（含 GUI 与 CLI） |
| **macOS (Intel)** | `evwatch-2.0.35-macos-Intel-amd64.dmg` | Intel Mac 版 |
| **Windows (x64 / ARM64)** | `evwatch-setup-2.0.35-amd64.exe` / `-arm64.exe` | 安装向导（含无控制台后台守护） |
| **Android (ARM64)** | `evwatch-2.0.35-android-arm64.apk` | Android 8.0+，Android 16+ 支持 Live Updates |
| **iOS (未签名)** | `evwatch-2.0.35-ios-arm64-unsigned.ipa` | iOS 16.2+，供自签 / 巨魔商店安装 |

### iOS 软件源（全能签 / LCSign / 轻松签 / AltStore / SideStore）

复制下方源地址导入自签工具，即可直接获取更新并覆盖安装（**保持同一证书与 Bundle ID `com.evwatch.gui` 覆盖安装，不丢本地数据**）：

```text
https://raw.githubusercontent.com/Eggbeater5925/evwatch-monitor/main/ios-repo.json
```

> [!TIP]
> **iOS 后台保活与灵动岛提示**
> - 在 App 内 **「设置」→「后台常驻保活」** 开启后，将使用 3km 最低精度后台定位维持轮询与自动停充（不持续唤醒 GPS）；建议在系统定位设置中选择 **「始终」**。
> - 在 **「推送通知」** 页可通过 **「去开启通知权限」** 与 **「测试充电实时进度」** 验证灵动岛与锁屏通知。

---

## 核心功能

| 模块 | 能力说明 |
| --- | --- |
| **多电池 / 多来源仪表盘** | 每块电池独立绑定 BMS 来源（小哈 / 闪充智行 / 台铃）、来源账号与充电平台账号，支持一键拉取电池 SN / 车辆列表下拉选择 |
| **小哈智电 & 闪充智行 BMS** | BMS SOC、电流/电压/估算功率、剩余容量、预估续航、24h 电压曲线、单体电压/限流/蜂鸣器/MOS/GPS、低电量与里程碑提醒 |
| **台铃整车电压策略** | 无可信电流时用无量纲电压序列状态机判定充电阶段；支持**多车拉取与读数自动切车恢复**、参数配置、串数反推校准与守护进程同步 |
| **多平台充电桩主动停充（核心）** | 支持 **铁塔 / 麦希充 / 荟铭 / 充电啦 / 雷风** 多账号；以电池 BMS 真实满电 / 整车电压策略主动停桩，杜绝涓流整小时多扣费；可选**整点计费守卫**与**慢充超时自动停** |
| **电流测算与阶梯计费** | 独立「电流测算」页：多站点价格表、7 档电压与 3 类化学预设、自动读当前电池电量、**按分钟 / 按半小时 / 按小时**计费、一键复制 JSON 提示词与剪贴板导入 |
| **充电防抖 & 骑行记录** | 状态翻转需连续确认 + 持续时长防抖；车启动/关闭自动记录骑行时长与电量消耗，支持按电池筛选 |
| **桌面小组件与推送通知** | 支持 **钉钉 / 企业微信 / Bark / 本机通知**；iOS 16+ 灵动岛与锁屏活动、Android 16+ Live Updates（ColorOS 流体云 / HyperOS 超级岛）；桌面小组件支持 1–3 块电池自选、手动刷新与点击直达 |
| **验证码续签与短信中继** | 同号频控闸门；支持 Android 本机直读短信、局域网中继（iPhone 快捷指令 POST）、ntfy 公网信箱按需拉取（[iPhone 快捷指令](https://www.icloud.com/shortcuts/48ab5ed5e75444cd8ff3545c4e7929b1) · [方案文档](docs/跨端验证码续签方案.md)） |
| **隐私与在线更新** | 默认开启「脱敏防截图」；内置「关于」页一键检查 GitHub Releases 更新并下载；左下角提供「新手引导」权限自检与一键配置 |

---

## 快速开始

### 1. 配置文件与数据目录

默认配置路径由 `os.UserConfigDir()` 决定（Android 在 App 私有 `files/` 下，macOS 为 `~/Library/Application Support/evwatch/`）：

- `config.json`：登录态、多账号与电池绑定、推送渠道、策略参数
- `evwatch.db`：SQLite 历史数据库（WAL 模式）
- `tailg_strategy_points.json`：台铃策略采样点

首次使用建议打开图形界面，按左下角（手机端在抽屉底部）的 **「新手引导」** 四步完成配置；各来源的短信验证码登录入口集中在 **「登录中心」**。

### 2. CLI 构建与常用命令

```bash
go build -o evwatch ./cmd/evwatch
./evwatch help
```

<details>
<summary><b>展开查看全部 CLI 子命令</b></summary>

| 命令 | 作用 |
| --- | --- |
| `evwatch config path` / `show` / `import-legacy` | 查看配置路径、脱敏查看配置、从旧版 JSON 导入统一配置 |
| `evwatch status [--json]` | 一次查看当前电池与充电概览 |
| `evwatch xiaoha status` / `limit` / `gps` / `login` / `relogin` | 小哈状态、限流查询与调整、GPS、短信登录与续签 |
| `evwatch sczx status [--sn SN] [--json]` / `list` / `gps` | 闪充智行电池快照 / 已绑定电池 / 位置 |
| `evwatch tailg` | 查询台铃整车电压（策略在 GUI 与 daemon 中持续执行） |
| `evwatch tower status` / `watch` / `stop` / `start` / `relogin` | 铁塔订单、自动停充守护、结束/恢复订单、登录续签 |
| `evwatch pile watch` / `huiming watch` | 麦希充、荟铭充电监控（支持 `--once`） |
| `evwatch chargeland ping`/`status`/`orders`/`once`/`fee`/`sim`/`watch`/`stop` | 充电啦充电桩：状态/订单/费用/离线演示/监听自动停（`--soc-cap --max-minutes --max-cost --no-auto-stop --progress-min` 等）/停单 |
| `evwatch lfcharge ping`/`status`/`orders`/`once`/`fee`/`sim`/`watch`/`stop` | 雷风充电桩：同上 |
| `evwatch pile ping`/`status`/`once`/`orders`/`sim`/`settoken`/`watch` | 麦希充：同理（含 settoken 写 token） |
| `evwatch huiming ping`/`status`/`once`/`orders`/`watch` | 荟铭：同理 |
| `evwatch daemon [--once] [--interval N] [--flip-confirm N] [--flip-hold N] [--ride-current A] [--ride-silence S] [--no-ride]` | 后台监控守护进程：自适应轮询小哈 + 按策略间隔采样台铃，触发推送；可临时覆盖防抖/骑行阈值 |
| `evwatch db stats` / `import-csv` | 查看 SQLite 统计、迁移旧 CSV 数据 |
| `evwatch plan-current` / `billing-check` | 充电电流档位推荐测算、历史订单计费模型反推与分时电价统计 |
| `evwatch autostart show` / `install` / `uninstall` | 无界面后台自启项管理 |

多账号场景可在命令后加 `--account <ID|手机号|备注名>` 临时指定平台账号，所有命令可用 `-h` 查看参数。

</details>

### 3. 图形界面（GUI）构建

需要 **Go 1.27.4+**；MyGo 工具链版本由 `go.mod` 的 `tool` 指令固定（`go tool mygo` 自动调用）。

```bash
# macOS
go build -o build/evwatch-cli ./cmd/evwatch
(cd cmd/evwatch-gui && go tool mygo build -platform darwin/arm64 -skip-dmg -o build)
cp build/evwatch-cli cmd/evwatch-gui/build/darwin-arm64/evwatch.app/Contents/Resources/
codesign --force --deep --sign - cmd/evwatch-gui/build/darwin-arm64/evwatch.app

# Android（需 Android Studio SDK / NDK，minSdk 26；若路径含中文请拷到纯英文路径构建）
(cd cmd/evwatch-gui && go tool mygo build -platform android/arm64)

# iOS（未签名 IPA，需先用 swiftc 编译 EvwatchLiveActivity.appex）
xcrun --sdk iphoneos swiftc -target arm64-apple-ios16.2 -parse-as-library -application-extension -Xlinker -e -Xlinker _NSExtensionMain -o cmd/evwatch-gui/build/ios-ext/EvwatchLiveActivity.appex/EvwatchLiveActivity internal/charginglive/ios-shared/EvwatchChargingAttributes.swift internal/charginglive/ios-widget/EvwatchLiveActivity.swift internal/charginglive/ios-widget/EvwatchBatteryWidget.swift
# iOS 17+ 自选电池小组件扩展（可选，但 mygo.json 已引用此路径）
xcrun --sdk iphoneos swiftc -target arm64-apple-ios17.0 -parse-as-library -application-extension -Xlinker -e -Xlinker _NSExtensionMain -o cmd/evwatch-gui/build/ios-ext/EvwatchBatteryWidgets.appex/EvwatchBatteryWidgets internal/charginglive/ios-widget/EvwatchBatteryWidget.swift internal/charginglive/ios-widget/EvwatchConfigurableWidgetBundle.swift
(cd cmd/evwatch-gui && go tool mygo build -platform ios/arm64)

# Windows
(cd cmd/evwatch-gui && go tool mygo build -platform windows/amd64 -skip-installer)
```

---

## 后台运行与自启（macOS）

「设置」页提供三种互不干扰的方式：

1. **GUI 内常开自适应轮询**：开着窗口时按平时未充电 / 充电时两个间隔自动刷新。
2. **登录后自启（打开界面）**：LaunchAgent 在用户登录后打开 `evwatch.app`（`com.evwatch.gui`）。
3. **服务模式（登录前运行）**：安装 LaunchDaemon（`com.evwatch.daemon`）与 `/usr/local/bin/evwatch daemon`，以指定普通用户身份在开机后、登录前持续运行；需输入管理员密码授权一次（日志位于 `~/Library/Logs/evwatch-daemon.log`）。

---

## 台铃电压充电策略（2.0 移植自原版判充规则）

台铃接口只有整车电压、没有可信电流/充电标志，App 内百分比也不可信，因此策略 **只判充电阶段，不估 SoC 百分比**。

- **五个阶段**：`充电中` / `已到顶` / `已充满` / `未充电` / `不确定（观察中）`。
- **判据**：15/45 分钟窗口抬升达到量化步长判「在涨」（停涨确认 8 分钟防台阶抖动）；相对本次峰值回落达化学阈值判「已充满」（A 回落法）；三元锂可用顶部持平 25 分钟辅助判满（B 持平法，铅酸禁用）。充满锁存，中断 30 分钟自动归档会话峰值。
- **默认参数**：化学体系 `lfp`（可选磷酸铁锂 / 三元锂 / 铅酸 / 未声明）、策略轮询间隔 **300 秒**、停涨确认 **8 分钟**、回落系数 **0.8**。
- **校准与共享**：支持用充电器满充电压反推串数、保存时对比观测峰值与满充点对账；采样点持久化在 `tailg_strategy_points.json`（跨进程锁），GUI 与后台守护进程共享同一会话状态。
- **刚启动提示「不确定（样本不足）」属正常**：原版算法要求样本时间跨度满约 5 分钟才开始判斜率，攒够样本后自动判段。

---

## 项目结构与开发

```text
cmd/evwatch/            无界面 CLI（status / 各平台 / daemon / db / autostart）
cmd/evwatch-gui/        MyGo 原生跨平台 GUI（仪表盘、充电桩、数据源、电池扩展、推送、登录中心、日志、新手引导）
internal/core/          核心逻辑与充电策略（charge_state.go 电压判充、自动续签、计价等）
internal/source/        xiaoha / tailg / sczx / tower / pile / huiming / chargeland / lfcharge 接口封装
internal/store/         SQLite 持久化（modernc.org/sqlite，无 cgo）
internal/notify/        钉钉 / 企微 / Bark 等推送渠道
internal/smscode/       按需 ntfy 与局域网收码源；internal/smsbridge/、smsgate/ 短信中继与发码闸门
internal/autostart/     LaunchAgent / LaunchDaemon / Windows 计划任务模板与安装脚本
internal/ioskeepalive/  iOS 低功耗后台定位保活插件（CoreLocation 3km 粗略定位）
internal/charginglive/  iOS 灵动岛（ActivityKit）与 Android 16+ Live Updates 通知插件
docs/                   各平台接口与策略分析文档
```

```bash
go test ./...                         # Go 全部单元与 UI 测试
(cd cmd/evwatch-gui && go tool mygo vet .)
```

---

## 相关文档

- [数据库存储说明](docs/数据库存储.md) · [跨端验证码续签方案](docs/跨端验证码续签方案.md)
- [小哈智电接口分析](docs/小哈智电-接口分析.md) · [台铃接口分析](docs/台铃-接口分析.md) · [台铃电压刷新验证](docs/台铃-电压刷新验证.md) · [铁塔充电策略](docs/铁塔-充电策略.md)
- [麦希充接口分析](docs/麦希充-接口分析.md) · [荟铭接口分析](docs/荟铭-接口分析.md) · [荟铭充电策略](docs/荟铭-充电策略.md)
- [闪充智行（闪充电动之家）数据源 specs](specs/闪充智行/README.md)
- [充电啦接口分析](docs/充电啦-接口分析.md) · [雷风接口分析](docs/雷风-接口分析.md)

## 安全提示与使用声明

- `config/`、`data/`、`captures/` 下的个人会话、token、抓包和运行数据均在 `.gitignore` 中，不会提交到仓库。
- 抓包、token 与短信续签仅限本人账号使用；分享配置或截图前请保持「脱敏防截图」开启。
- 本项目基于标准 [MIT License](LICENSE) 开源；其中涉及的协议分析仅供个人学习、研究及用于本人拥有或经明确授权访问的账号与设备，请勿用于访问他人数据、绕过鉴权或付费功能或任何商业用途，相关客户端及其商标权归各自所有者所有。
