# evwatch 电巡 GUI（MyGo 原生界面，v2.0）

跨平台桌面 / 手机图形界面，Go + [MyGo](https://mygo.run/) native UI（GPU 绘制，无 webview），
与 `cmd/evwatch` CLI 共用 `internal/` 下的核心逻辑与 SQLite 数据库。完整功能说明见根目录 [README.md](../../README.md)。

## 开发与构建

要求 Go 1.27.4+；MyGo 版本由根目录 `go.mod` 的 `tool` 指令固定。

```bash
# 在本目录执行：
go tool mygo vet .            # 原生 UI 静态检查（修改界面后必跑）
go tool mygo dev              # 开发热重载
go tool mygo build -platform darwin/arm64 -skip-dmg -o build
go tool mygo build -platform windows/amd64 -skip-installer
go tool mygo build -platform android/arm64
```

- Android 需要 Android SDK + NDK（`minSdk: 26`），输出 `build/android/evwatch-2.0.apk` / `.aab`。
- 若仓库路径含中文导致 Kotlin 编译报路径编码错误，可将仓库或 `cmd/evwatch-gui` 拷到纯 ASCII 路径（并连同根目录 `go.mod`/`go.sum`/`internal/` 一起）再构建。
- macOS 的「服务模式（登录前运行）」依赖随 App 内嵌的 CLI：打包后将 `go build -o .../evwatch.app/Contents/Resources/evwatch-cli ./cmd/evwatch` 放入 `Resources/` 并重签名。
