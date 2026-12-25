//go:build !windows

package autostart

import "fmt"

func defaultElevRunSchtasks(schtasksArgs []string) error {
	return fmt.Errorf("UAC 提权仅 Windows 支持")
}
