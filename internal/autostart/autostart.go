// Package autostart renders and installs the per-OS login-time launcher for
// `evwatch daemon` (macOS LaunchAgent, Linux systemd user unit, Windows Task
// Scheduler XML). Android has no user autostart — use WorkManager/foreground.
package autostart

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const Label = "com.evwatch.agent"

func home() string { h, _ := os.UserHomeDir(); return h }

// Path is where the current OS keeps the evwatch autostart definition.
func Path(goos string) string {
	switch goos {
	case "darwin":
		return filepath.Join(home(), "Library", "LaunchAgents", Label+".plist")
	case "linux":
		return filepath.Join(home(), ".config", "systemd", "user", "evwatch.service")
	case "windows":
		return windowsTaskXMLPath()
	}
	return ""
}

// Render returns the content for the given OS. darwin: launchd plist,
// linux: systemd user unit, windows: Task Scheduler XML.
func Render(goos, exe string) (string, error) {
	if goos == "windows" {
		// Windows XML 路径保持单反斜杠（不做反斜杠翻倍），在写入磁盘时编码为 UTF-16LE
		return RenderWindowsDaemonXML(exe, DefaultWindowsConfigPath()), nil
	}
	exe = strings.ReplaceAll(exe, `\`, `\\`)
	switch goos {
	case "darwin":
		return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array><string>%s</string><string>daemon</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><true/>
  <key>StandardOutPath</key><string>%s</string>
  <key>StandardErrorPath</key><string>%s</string>
</dict></plist>
`, Label, exe, filepath.Join(home(), "Library", "Logs", "evwatch-agent.log"), filepath.Join(home(), "Library", "Logs", "evwatch-agent.err.log")), nil
	case "linux":
		return fmt.Sprintf(`[Unit]
Description=evwatch (电巡) daemon
After=network-online.target
[Service]
ExecStart=%s daemon
Restart=always
RestartSec=10
[Install]
WantedBy=default.target
`, exe), nil
	case "windows":
		return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <Triggers><LogonTrigger><Enabled>true</Enabled></LogonTrigger></Triggers>
  <Settings><MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy><StartWhenAvailable>true</StartWhenAvailable></Settings>
  <Actions Context="Author"><Exec><Command>%s</Command><Arguments>daemon</Arguments></Exec></Actions>
</Task>`, exe), nil
	}
	return "", fmt.Errorf("autostart: 不支持的平台 %s（Android 用前台服务/WorkManager，不支持用户自启）", goos)
}

// Install writes the file for the current OS and (macOS) bootstraps it.
func Install(exe string) (string, error) {
	goos := runtime.GOOS
	if goos == "windows" {
		target := exe
		// 优先使用随包附带的无控制台窗口守护程序，避免登录后弹黑窗
		sibling := filepath.Join(filepath.Dir(exe), "evwatch-daemon.exe")
		if fi, err := os.Stat(sibling); err == nil && !fi.IsDir() {
			target = sibling
		}
		if err := InstallWindowsDaemon(target, DefaultWindowsConfigPath()); err != nil {
			return "", err
		}
		return windowsTaskXMLPath(), nil
	}
	p := Path(goos)
	if p == "" {
		return "", fmt.Errorf("autostart: 不支持的平台 %s", goos)
	}
	body, err := Render(goos, exe)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		return "", err
	}
	if goos == "darwin" {
		_ = exec.Command("launchctl", "bootstrap", fmt.Sprintf("gui/%d", os.Getuid()), p).Run()
	}
	return p, nil
}

func Uninstall() error {
	goos := runtime.GOOS
	if goos == "windows" {
		return UninstallWindowsDaemon()
	}
	p := Path(goos)
	if p == "" {
		return nil
	}
	if goos == "darwin" {
		_ = exec.Command("launchctl", "bootout", fmt.Sprintf("gui/%d", os.Getuid()), p).Run()
	}
	err := os.Remove(p)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func Installed() bool {
	if runtime.GOOS == "windows" {
		return WindowsDaemonInstalled()
	}
	p := Path(runtime.GOOS)
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}
