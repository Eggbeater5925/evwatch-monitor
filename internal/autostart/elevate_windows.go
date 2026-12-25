//go:build windows

package autostart

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

func psQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// defaultElevRunSchtasks 用 Windows 原生 UAC（PowerShell Start-Process -Verb RunAs -Wait）提权执行 schtasks。
// 外层 PowerShell 用 CREATE_NO_WINDOW 隐藏窗口，内层窗口参数也为 Hidden；用户点「是」即完成，点「否」返回非零码。
func defaultElevRunSchtasks(schtasksArgs []string) error {
	quoted := make([]string, 0, len(schtasksArgs))
	for _, a := range schtasksArgs {
		quoted = append(quoted, psQuote(a))
	}
	argList := "@(" + strings.Join(quoted, ",") + ")"
	psCmd := fmt.Sprintf("$p = Start-Process -FilePath %s -ArgumentList %s -Verb RunAs -WindowStyle Hidden -Wait -PassThru; if ($null -ne $p -and $p.ExitCode -ne 0) { exit $p.ExitCode }", psQuote("schtasks.exe"), argList)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-WindowStyle", "Hidden", "-Command", psCmd)
	cmd.Stdin = strings.NewReader("")
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	// CREATE_NO_WINDOW = 0x08000000，防止从 GUI 拉起外层 PowerShell 闪黑框
	cmd.SysProcAttr.CreationFlags |= 0x08000000
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("UAC 提权执行失败或被取消 (%v): %s", err, decodeCmdOutput(out))
	}
	return nil
}
