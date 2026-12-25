package autostart

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"
)

const (
	// WindowsDaemonTask 是任务计划程序里的后台守护任务名。
	WindowsDaemonTask = "evwatch-daemon"
	// WindowsRunKey 是当前用户「登录后运行」注册表键（普通用户权限即可写，无需管理员）。
	WindowsRunKey = `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	// WindowsGUIRunValue 是 GUI 登录自启在 Run 键下的值名。
	WindowsGUIRunValue = "evwatch-gui"
)

// cmdRunner 允许测试注入假执行器，验证 schtasks / reg 调用参数而不真正执行。
type cmdRunner func(name string, args ...string) (string, error)

var (
	winCmdRunner cmdRunner = defaultCmdRunner
	// winElevRunner 通过 UAC 提权执行 schtasks 子命令（默认走 Windows 原生 Start-Process -Verb RunAs）。
	winElevRunner  = defaultElevRunSchtasks
	winIsWindowsOS = func() bool { return runtime.GOOS == "windows" }
)

func defaultCmdRunner(name string, args ...string) (string, error) {
	// 15 秒超时 + 空 stdin：子进程就算异常交互追问也不会永久挂起
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stdin = bytes.NewReader(nil)
	b, err := cmd.CombinedOutput()
	return decodeCmdOutput(b), err
}

func xmlEsc(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

var winCurrentUser = func() string {
	// Windows 下 USERNAME 环境变量是干净的账户短名（如 "lt"），避免 user.Current 返回带机器名前缀在部分系统下解析差异
	if u := strings.TrimSpace(os.Getenv("USERNAME")); u != "" {
		return u
	}
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return "user"
}

// RenderWindowsDaemonXML 生成任务计划程序 XML：
// - 单反斜杠 Windows 路径（不做多余的双反斜杠转义），正确 XML 转义；
// - InteractiveToken（以当前用户登录运行，免密码、无需管理员）；
// - 允许使用电池运行、不因电池停止、无 3 天超时（PT0S）、已有实例忽略不重复拉起。
func RenderWindowsDaemonXML(daemonExe, configPath string) string {
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>evwatch (电巡) 后台监控守护进程（无界面）</Description></RegistrationInfo>
  <Triggers><LogonTrigger><Enabled>true</Enabled></LogonTrigger></Triggers>
  <Principals>
    <Principal id="Author">
      <UserId>%s</UserId>
      <LogonType>InteractiveToken</LogonType>
      <RunLevel>LeastPrivilege</RunLevel>
    </Principal>
  </Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <AllowHardTerminate>true</AllowHardTerminate>
    <StartWhenAvailable>true</StartWhenAvailable>
    <RunOnlyIfNetworkAvailable>false</RunOnlyIfNetworkAvailable>
    <AllowStartOnDemand>true</AllowStartOnDemand>
    <Enabled>true</Enabled>
    <Hidden>false</Hidden>
    <RunOnlyIfIdle>false</RunOnlyIfIdle>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <RestartOnFailure><Interval>PT2M</Interval><Count>3</Count></RestartOnFailure>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>%s</Command>
      <Arguments>%s</Arguments>
    </Exec>
  </Actions>
</Task>`, xmlEsc(winCurrentUser()), xmlEsc(daemonExe), xmlEsc("daemon --config \""+configPath+"\""))
}

// EncodeUTF16LE 编码为带 BOM（FF FE）的 UTF-16LE 字节，schtasks /XML 可直接读取。
func EncodeUTF16LE(s string) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, 2+2*len(u))
	out[0], out[1] = 0xFF, 0xFE
	for i, v := range u {
		out[2+2*i] = byte(v)
		out[2+2*i+1] = byte(v >> 8)
	}
	return out
}

// ValidateWindowsTaskXML 校验生成的任务 XML 语法合法（测试与自检用）。
func ValidateWindowsTaskXML(s string) error {
	// 传入的是 UTF-8 字符串形式，而声明写的是 UTF-16（落盘时才编码为 UTF-16LE）；仅做语法树校验时替换声明
	return xml.Unmarshal([]byte(strings.Replace(s, `encoding="UTF-16"`, `encoding="UTF-8"`, 1)), new(any))
}

func windowsTaskXMLPath() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		d = os.TempDir()
	}
	return filepath.Join(d, "evwatch", "evwatch-daemon-task.xml")
}

// DefaultWindowsConfigPath 与 config.DefaultPath() 在同一目录的 config.json。
func DefaultWindowsConfigPath() string {
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		d = os.TempDir()
	}
	return filepath.Join(d, "evwatch", "config.json")
}

// InstallWindowsDaemon 注册任务计划程序：登录后后台运行 evwatch-daemon（免管理员）。
func InstallWindowsDaemon(daemonExe, configPath string) error {
	if strings.TrimSpace(daemonExe) == "" {
		return fmt.Errorf("daemon 程序路径为空")
	}
	if strings.TrimSpace(configPath) == "" {
		configPath = DefaultWindowsConfigPath()
	}
	p := windowsTaskXMLPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	xmlText := RenderWindowsDaemonXML(daemonExe, configPath)
	if err := ValidateWindowsTaskXML(xmlText); err != nil {
		return fmt.Errorf("任务 XML 校验失败: %w", err)
	}
	if err := os.WriteFile(p, EncodeUTF16LE(xmlText), 0o600); err != nil {
		return err
	}
	_, err := winCmdRunner("schtasks.exe", "/Create", "/TN", WindowsDaemonTask, "/XML", p, "/F")
	if err != nil && winIsWindowsOS() {
		// Windows 非提升（UAC Medium Integrity）令牌创建计划任务常被系统拒绝访问：
		// 请求一次 Windows 原生 UAC 提权执行 schtasks；XML 内的 <UserId> 仍是当前交互用户，任务仍跑在用户会话里。
		if eerr := winElevRunner([]string{"/Create", "/TN", WindowsDaemonTask, "/XML", p, "/F"}); eerr != nil {
			return fmt.Errorf("管理员授权未完成，未能注册后台自启: %v", eerr)
		}
	}
	if !WindowsDaemonInstalled() {
		return fmt.Errorf("注册计划任务失败（若刚取消 UAC 弹窗请重试）")
	}
	return nil
}

// UninstallWindowsDaemon 删除计划任务（未安装时直接成功）。
func UninstallWindowsDaemon() error {
	if !WindowsDaemonInstalled() {
		return nil
	}
	_, err := winCmdRunner("schtasks.exe", "/Delete", "/TN", WindowsDaemonTask, "/F")
	if err != nil && winIsWindowsOS() {
		if eerr := winElevRunner([]string{"/Delete", "/TN", WindowsDaemonTask, "/F"}); eerr != nil {
			return fmt.Errorf("管理员授权未完成，未能关闭后台自启: %v", eerr)
		}
	}
	if WindowsDaemonInstalled() {
		return fmt.Errorf("计划任务仍存在，卸载未完成")
	}
	return nil
}

// WindowsDaemonInstalled 通过 schtasks /Query 退出码判断真实是否已注册（不靠本地文件存在猜测）。
func WindowsDaemonInstalled() bool {
	_, err := winCmdRunner("schtasks.exe", "/Query", "/TN", WindowsDaemonTask)
	return err == nil
}

// InstallWindowsGUI 注册当前用户登录后打开 GUI 界面（HKCU Run 键，免管理员）。
func InstallWindowsGUI(guiExe string) error {
	if strings.TrimSpace(guiExe) == "" {
		return fmt.Errorf("GUI 程序路径为空")
	}
	quoted := `"` + guiExe + `"`
	_, err := winCmdRunner("reg.exe", "ADD", WindowsRunKey, "/v", WindowsGUIRunValue, "/t", "REG_SZ", "/d", quoted, "/f")
	if err != nil {
		return fmt.Errorf("写入注册表自启失败: %w", err)
	}
	return nil
}

// UninstallWindowsGUI 删除 GUI 登录自启注册表项。
func UninstallWindowsGUI() error {
	if !WindowsGUIInstalled() {
		return nil
	}
	_, err := winCmdRunner("reg.exe", "DELETE", WindowsRunKey, "/v", WindowsGUIRunValue, "/f")
	if err != nil {
		return fmt.Errorf("删除注册表自启失败: %w", err)
	}
	return nil
}

// WindowsGUIInstalled 用 reg QUERY 退出码判断 GUI 自启是否已开启。
func WindowsGUIInstalled() bool {
	_, err := winCmdRunner("reg.exe", "QUERY", WindowsRunKey, "/v", WindowsGUIRunValue)
	return err == nil
}
