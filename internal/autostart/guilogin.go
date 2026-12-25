package autostart

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// GUILabel 是「登录后打开 GUI 界面」的 LaunchAgent 标签（与后台 daemon 的 Label 完全分开）。
const GUILabel = "com.evwatch.gui"

func GUIPath(goos string) string {
	if goos != "darwin" {
		return ""
	}
	return filepath.Join(home(), "Library", "LaunchAgents", GUILabel+".plist")
}

// RenderGUI 渲染「登录后打开界面」的定义：
// 直接启动 GUI 可执行文件（绝不拼 daemon 参数！），KeepAlive=false（用户关窗后 launchd 不再拉起来）。
func RenderGUI(goos, guiExe string) (string, error) {
	guiExe = strings.ReplaceAll(guiExe, `\`, `\\`)
	if goos == "windows" {
		return `"` + guiExe + `"`, nil
	}
	switch goos {
	case "darwin":
		return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
  <key>Label</key><string>%s</string>
  <key>ProgramArguments</key><array><string>%s</string></array>
  <key>RunAtLoad</key><true/>
  <key>KeepAlive</key><false/>
</dict></plist>
`, GUILabel, guiExe), nil
	}
	return "", fmt.Errorf("登录后界面自启仅桌面系统支持: %s", goos)
}

func GUIInstalled() bool {
	if runtime.GOOS == "windows" {
		return WindowsGUIInstalled()
	}
	p := GUIPath("darwin")
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

// InstallGUI 安装登录后自启 GUI；同时清理早期误装的 com.evwatch.agent（它曾错误地把 GUI 当 daemon 启动）。
func InstallGUI(guiExe string) (string, error) {
	if runtime.GOOS == "windows" {
		if err := InstallWindowsGUI(guiExe); err != nil {
			return "", err
		}
		return guiExe, nil
	}
	body, err := RenderGUI("darwin", guiExe)
	if err != nil {
		return "", err
	}
	p := GUIPath("darwin")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", err
	}
	_ = exec.Command("launchctl", "bootout", fmt.Sprintf("gui/%d", os.Getuid()), p).Run()
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		return "", err
	}
	_ = exec.Command("launchctl", "bootstrap", fmt.Sprintf("gui/%d", os.Getuid()), p).Run()
	// 清理历史上误建的 com.evwatch.agent（KeepAlive=true 会把 GUI 当 daemon 拉两个）
	_ = Uninstall()
	return p, nil
}

func UninstallGUI() error {
	if runtime.GOOS == "windows" {
		return UninstallWindowsGUI()
	}
	p := GUIPath("darwin")
	if p == "" {
		return nil
	}
	_ = exec.Command("launchctl", "bootout", fmt.Sprintf("gui/%d", os.Getuid()), p).Run()
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}
