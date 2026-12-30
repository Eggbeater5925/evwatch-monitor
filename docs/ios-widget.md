# iOS 桌面与锁屏小组件

WidgetKit 扩展包含：

- `EvwatchLiveActivity.appex`（`MinimumOSVersion = 16.2`）：按系统版本自动分流（`EvwatchLiveActivityEntry`）：
  - **iOS 16.2–16.x**：注册 `EvwatchChargingLiveActivity` 灵动岛 + `EvwatchBatteryHomeWidget`（桌面小/中号，中号最多显示 3 块）+ `EvwatchBatteryLockWidget`（锁屏圆/矩形/行内）
  - **iOS 17.0+**：仅注册 `EvwatchChargingLiveActivity` 灵动岛 / 实时活动（避免与下方的可配置扩展在图库里重复）
- **iOS 17+ 独立配置扩展** `EvwatchBatteryWidgets.appex`（`MinimumOSVersion = 17.0`）：
  - `电池状态 · 自选`（桌面 `.systemSmall` / `.systemMedium`）：动态读取真实电池列表，中号支持**多选 1–3 块**并排显示（未选时默认显示前 3 块），小号显示第一块；右上角提供手动刷新按钮（`RefreshBatteryWidgetIntent`，调用 `WidgetCenter.shared.reloadAllTimelines()` 立即重读 App Group 最新缓存）
  - `锁屏 · 自选`（锁屏 `.accessoryCircular` / `.accessoryRectangular` / `.accessoryInline`）：单选任意一块电池

## 数据流

1. Go 每次轮询到小哈/闪充/台铃新数据后调用 `batterywidget.Update`（与 Android 同一 payload）。
2. `BatteryWidgetPlugin.swift` 把 JSON 写入 App Group `group.com.evwatch.gui` 的
   `UserDefaults` 和 `evwatch_widget_payload.json`，然后调用
   `WidgetCenter.shared.reloadAllTimelines()`。
3. WidgetKit 扩展读取 App Group 文件生成 TimelineEntry。若没有 App Group 权限，
   TrollStore 环境会尝试回退到 `/var/mobile/Library/Application Support/evwatch/`。

## 更新限制（Apple 规则）

- 小组件不是常驻进程，不能自己后台定时联网；只能由 App 主动
  `WidgetCenter.shared.reloadAllTimelines()`，或系统调用 TimelineProvider。
- WidgetKit 每日刷新预算不是固定承诺，通常约 **40–70 次/天**，随系统状态变化；
  锁屏小组件预算可能不同。频繁刷新会被节流，低电量模式会更保守。
- 前台/后台 App 主动 reload 通常更快，但仍可能被系统延迟数秒到数分钟；
  预算耗尽时会等到下一次时间线刷新。这里时间线 fallback 设为 30 分钟，
  仅用于刷新「更新于 / 数据较旧」，不联网。
- 没有 App 后台保活或 App 被杀死时，小组件只能显示最后一次缓存的数据。

## 构建

扩展需要先按 README 的 swiftc 命令重新编译（包含
`internal/charginglive/ios-widget/EvwatchBatteryWidget.swift`），再
`go tool mygo build -platform ios/arm64`。正式签名的 App 与扩展的 provisioning
profile 需要开启 App Group `group.com.evwatch.gui`；未签名/TrollStore 包可使用
上述共享目录回退。

**重签注意事项（iOS 17+ AppIntent 可配置小组件必填权限）**：
使用 `codesign --entitlements` 手动重签主 App 和两个 `.appex` 扩展时，除
`com.apple.security.application-groups` 外，还必须给每个包补齐对应的
`application-identifier` 和 `com.apple.developer.team-identifier`（例如主 App 为
`<TEAM>.com.evwatch.gui`，扩展为 `<TEAM>.com.evwatch.gui.batterywidgets` /
`<TEAM>.com.evwatch.gui.liveactivity`）。否则 `siriactionsd` 会拒绝扩展连接
`com.apple.siri.VoiceShortcuts.xpc`（`insufficient privileges: entitlements=`），
导致 `-[INAppIntent linkAction]` 返回 `nil`、`chronod` 报 `CHSErrorDomain Code=1101`，
可配置小组件会一直停留在占位骨架屏。
