package autostart

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 服务模式（LaunchDaemon，/Library/LaunchDaemons 系统域，用户登录前的开机阶段即启动）。
const (
	ServiceLabel     = "com.evwatch.daemon"
	ServicePlistPath = "/Library/LaunchDaemons/" + ServiceLabel + ".plist"
	ServiceBinPath   = "/usr/local/bin/evwatch"
)

// RenderLaunchDaemon 渲染 macOS LaunchDaemon plist：
// 跑在 system launchd 域（开机即启动，不等用户登录），以指定普通用户身份运行以读写其配置与 SQLite。
func RenderLaunchDaemon(userName, userHome, configPath string) string {
	homeEsc := strings.ReplaceAll(userHome, "&", "&amp;")
	cfgEsc := strings.ReplaceAll(configPath, "&", "&amp;")
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>%s</string>
  <key>UserName</key><string>%s</string>
  <key>WorkingDirectory</key><string>%s</string>
  <key>EnvironmentVariables</key><dict>
    <key>HOME</key><string>%s</string>
    <key>PATH</key><string>/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin</string>
  </dict>
  <key>ProgramArguments</key><array>
    <string>%s</string>
    <string>daemon</string>
    <string>--config</string>
    <string>%s</string>
  </array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
  <key>ThrottleInterval</key><integer>30</integer>
  <key>ProcessType</key><string>Background</string>
  <key>StandardOutPath</key><string>%s/Library/Logs/evwatch-daemon.log</string>
  <key>StandardErrorPath</key><string>%s/Library/Logs/evwatch-daemon.err.log</string>
</dict></plist>
`, ServiceLabel, userName, homeEsc, homeEsc, ServiceBinPath, cfgEsc, userHome, userHome)
}

// RenderServiceInstallScript 生成需要 root 执行一次的安装脚本（bash）。
// stagedBin 是已拷好的纯 Go CLI 二进制位置（用户目录下），脚本拷到 /usr/local/bin/evwatch 并写 LaunchDaemon。
func RenderServiceInstallScript(stagedBin, userName, userHome, configPath string, uid int) string {
	// 脚本里只用安全单引号字符串（路径均来自本机固定路径，无单引号）
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	legacyPlist := filepath.Join(userHome, "Library", "LaunchAgents", Label+".plist")
	legacyGuiPlist := filepath.Join(userHome, "Library", "LaunchAgents", GUILabel+".plist")
	return fmt.Sprintf(`#!/bin/bash
set -euo pipefail
# 1. 安装纯 Go 无界面 CLI 到 /usr/local/bin/evwatch
install -m 0755 -o root -g wheel %s %s

# 2. 写系统级 LaunchDaemon（开机即启动、早于用户登录）
cat > %s <<'PLIST'
%sPLIST
chown root:wheel %s
chmod 0644 %s
plutil -lint %s >/dev/null

# 3. 准备日志文件并赋给用户可写
mkdir -p %s
touch %s/Library/Logs/evwatch-daemon.log %s/Library/Logs/evwatch-daemon.err.log
chown %s %s %s

# 4. 清掉旧的错误自启 LaunchAgent（避免重复拉起界面/监听）
launchctl bootout gui/%d %s 2>/dev/null || true
launchctl bootout gui/%d %s 2>/dev/null || true
rm -f %s %s

# 5. 加载系统守护进程并立即启动（预登录即运行）
launchctl bootout system/%s 2>/dev/null || true
launchctl bootstrap system %s
launchctl kickstart -k system/%s
echo "service-installed"
`,
		q(stagedBin), q(ServiceBinPath),
		q(ServicePlistPath), RenderLaunchDaemon(userName, userHome, configPath),
		q(ServicePlistPath), q(ServicePlistPath), q(ServicePlistPath),
		q(filepath.Join(userHome, "Library", "Logs")),
		q(userHome), q(userHome),
		q(userName+":staff"), q(filepath.Join(userHome, "Library/Logs/evwatch-daemon.log")), q(filepath.Join(userHome, "Library/Logs/evwatch-daemon.err.log")),
		uid, q(legacyPlist), uid, q(legacyGuiPlist), q(legacyPlist), q(legacyGuiPlist),
		ServiceLabel, q(ServicePlistPath), ServiceLabel)
}

// RenderServiceUninstallScript 生成卸载系统服务的 root 脚本。
func RenderServiceUninstallScript() string {
	q := func(s string) string { return "'" + s + "'" }
	return fmt.Sprintf(`#!/bin/bash
launchctl bootout system/%s 2>/dev/null || true
rm -f %s %s
echo "service-removed"
`, ServiceLabel, q(ServicePlistPath), q(ServiceBinPath))
}

func ServiceInstalled() bool {
	_, err := os.Stat(ServicePlistPath)
	return err == nil
}
