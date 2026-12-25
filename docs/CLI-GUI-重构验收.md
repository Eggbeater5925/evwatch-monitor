# CLI + GUI 重构验收记录（2026-12-24 · 轮18）

## 桌面端
- `gofmt -l cmd internal` → 空
- `go test ./... -count=1` → 全 PASS（cmd/evwatch-gui, internal/autostart, config, core, notify, pile, tower, xiaoha 等）
- `go vet ./...` → 空
- `go build -o /tmp/evwatch-cli ./cmd/evwatch` → 9.3M
- `go tool mygo vet .` → 空
- `go tool mygo build -platform darwin/arm64 -skip-dmg -o build` → evwatch.app 12.6 MB

## CLI 实跑
- `evwatch status` → xiaoha 65.83V SOC53 cells20 / tailg 65.9V / tower 当前没有进行中的充电
- `evwatch xiaoha limit` → 当前 17A（允许 1~20A）
- `evwatch daemon --once` → 三源 tick 0.97s
- `evwatch autostart show` → launchd plist（com.evwatch.agent，<exe> daemon）
- `evwatch tower watch --once` → 当前没有进行中的充电

## ColorOS AVD（emulator-5574）
- 重新 build APK（/tmp ASCII 路径）15.5 MB → `adb install -r` Success
- 启动 → 空态「还没有数据」→ 点「在线刷新（小哈 + 台铃）」
- 结果：`台铃 65.9 V − 小哈 65.83 V = +0.07 V（+0.11%）· 电压匹配 ✓`
- 文字：65.83 V / 65.9 V / 在线刷新成功: 65.83 V
- 截图：/tmp/evwatch-final-avd.png

## 轮25 最终复验（2026-12-24）
- gofmt clean；go test ./... -count=1 全 PASS（9 个包）；go vet 空
- go build cmd/evwatch：OK；mygo vet；darwin 12.6MB
- go test 新增通过：charge_state、pile state/snapshot、huiming state、tower login/value stop、xiaoha login
- Android：/tmp 重建 APK 15.5MB → adb install -r Success → 空态按钮点击 → 电压匹配 ✓（截图 /tmp/evwatch-final-avd-2.png）
- CLI：status/xiaoha limit/daemon --once/autostart show/tower watch --once 可用（此前轮18）
