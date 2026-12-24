//go:build darwin

package main

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"evwatch/internal/autostart"
)

func (a *app) refreshServiceNote() {
	if a.svcNote == nil {
		return
	}
	if autostart.ServiceInstalled() {
		a.svcNote.Set("系统服务：已安装（/Library/LaunchDaemons，开机即启动、无需登录）")
	} else {
		a.svcNote.Set("系统服务：未开启（开启后即使停留在登录界面也会后台监测与推送）")
	}
}

// toggleSystemService 安装或卸载 /Library/LaunchDaemons 系统守护服务。
// 安装会弹一次 macOS 原生 Touch ID / 密码授权框（由用户本人输入，程序不接触密码）。
func (a *app) toggleSystemService(uctx interface{ Post(func()) }) {
	remove := autostart.ServiceInstalled()
	a.svcNote.Set("正在请求管理员授权（请在系统弹窗中确认）…")
	go func() {
		var out string
		if remove {
			out = runRootScript("uninstall-service.sh", autostart.RenderServiceUninstallScript(), nil)
		} else {
			staged, err := stageDaemonCLI()
			if err != nil {
				out = "准备后台程序失败: " + err.Error()
			} else {
				defer os.Remove(staged)
				u := currentUserName()
				homeDir, _ := os.UserHomeDir()
				script := autostart.RenderServiceInstallScript(staged, u, homeDir, effectiveConfigPath(), os.Getuid())
				out = runRootScript("install-service.sh", script, []string{"tail", "-1"})
			}
		}
		uctx.Post(func() {
			a.refreshServiceNote()
			a.srcVersion.Set(a.srcVersion.Peek() + 1)
			if out != "" {
				a.svcMsg.Set(out)
			} else {
				a.svcMsg.Set("操作未完成或被取消")
			}
		})
	}()
}

func runRootScript(name, body string, tailCmd []string) string {
	dir := filepath.Join(os.TempDir(), "evwatch-svc")
	_ = os.MkdirAll(dir, 0o700)
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
		return "写安装脚本失败: " + err.Error()
	}
	// 用 AppleScript do shell script 触发原生管理员授权（密码/Touch ID 交给系统）
	scriptEsc := strings.ReplaceAll(strings.ReplaceAll(p, `\`, `\\`), `"`, `\"`)
	var asExpr string
	if len(tailCmd) == 2 {
		// 提取最后一行标记，避免把大段 stdout 回传
		asExpr = `do shell script "bash " & quoted form of "` + scriptEsc + `" & " | tail -1" with administrator privileges`
	} else {
		asExpr = `do shell script "bash " & quoted form of "` + scriptEsc + `" with administrator privileges`
	}
	_ = tailCmd
	cmd := exec.Command("osascript", "-e", asExpr)
	b, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(b))
		if strings.Contains(msg, "canceled") || strings.Contains(msg, "取消") || strings.Contains(msg, "-128") {
			return "已取消管理员授权，未改动系统服务"
		}
		if msg == "" {
			return "授权或执行失败: " + err.Error()
		}
		return msg
	}
	s := strings.TrimSpace(string(b))
	if strings.Contains(s, "service-installed") {
		return "系统服务已启动 ✓ 现在登录前也会持续后台监测（日志在 ~/Library/Logs/evwatch-daemon.log）"
	}
	if strings.Contains(s, "service-removed") {
		return "系统服务已停止并移除（LaunchDaemon 与 /usr/local/bin/evwatch 已清理）"
	}
	return "执行结果: " + s
}

// stageDaemonCLI 把随 App 打包的无界面 evwatch-cli 拷到稳定的用户目录暂存，供 root 安装脚本读取。
func stageDaemonCLI() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	candidates := []string{
		filepath.Join(filepath.Dir(exe), "..", "Resources", "evwatch-cli"),
		filepath.Join(filepath.Dir(exe), "evwatch-cli"),
	}
	var src string
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && fi.Mode().IsRegular() {
			src = c
			break
		}
	}
	if src == "" {
		return "", errMissingCLIBin{}
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return "", err
	}
	_ = os.MkdirAll("/Users/Shared", 0o777)
	dst := filepath.Join("/Users/Shared", "evwatch-cli-stage-"+strconv.Itoa(os.Getuid()))
	if err := os.WriteFile(dst, b, 0o755); err != nil {
		return "", err
	}
	return dst, nil
}

func currentUserName() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	return "root"
}

type errMissingCLIBin struct{}

func (errMissingCLIBin) Error() string {
	return "未找到随包的后台 evwatch-cli 二进制，请先用完整构建脚本打包 App"
}
