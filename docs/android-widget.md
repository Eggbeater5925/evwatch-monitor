# Android 桌面小组件

`evwatch` 的 Android 小组件由 `internal/batterywidget` 推送数据，Kotlin 插件
（`internal/batterywidget/android/`）负责 RemoteViews 渲染。

## 入口

- **ColorOS / realme UI**：双指捏合桌面 → 卡片中心 → 全部卡片 → 底部「插件」→ evwatch
- **HyperOS / MIUI**：长按桌面 / 双指捏合 → 卡片或小部件 → 搜索「evwatch」；
  标准 AppWidget 可在「安卓小部件」中找到
- **其他 Android 桌面**：标准 Android AppWidget 入口

提供两种尺寸：

- `电池状态 · 宽卡片`（4×2，推荐）：添加时或在卡片右上角点「选择」，可勾选 1–3 块电池展示（默认全选，最多 3 块），点按打开 App
- `电池状态 · 小卡片`（2×2）：每张卡片可独立绑定一块电池，点「切换」可改绑

卡片显示当前查看电池的电量/电压/电流/充电状态和更新时间；点按卡片打开 App 刷新数据。

## 厂商适配

- 两个 provider 均声明了 `miuiWidget=true`、`miuiWidgetRefresh=exposure`、
  `miuiWidgetRefreshMinInterval=10000`，并监听
  `miui.appwidget.action.APPWIDGET_UPDATE`，可在 HyperOS 曝光刷新链路中工作；
  要进入小米「小部件」精选入口仍需小米小部件开放平台审核上架（应用外流程）。
- 使用独立 `:widgetProvider` 进程，仅使用 RemoteViews 与文件缓存，不启动主进程。
- ColorOS 的「速览卡片」是负一屏/服务卡片合作通道（需 OPPO 服务接入），
  桌面端第三方入口是「卡片中心 → 插件」的标准 AppWidget；本实现已验证在 ColorOS
  卡片中心的插件列表中显示并可添加。

## 数据

Go 每次收到小哈/闪充/台铃新数据时把各电池摘要写到应用私有文件
`files/evwatch_widget.json`，并调用插件刷新全部 widget。无变化时不重复写。
标准 30 分钟 `updatePeriodMillis` 只在系统唤醒 provider 时重绘缓存，不发起网络请求。
