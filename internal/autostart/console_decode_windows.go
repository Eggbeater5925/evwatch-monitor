//go:build windows

package autostart

import (
	"syscall"
	"unsafe"
)

var multiByteToWideChar = syscall.NewLazyDLL("kernel32.dll").NewProc("MultiByteToWideChar")

// decodeCmdOutput 按系统 ANSI 代码页（中文 Windows 为 CP936/GBK）解码外部命令输出，错误信息不再乱码。
func decodeCmdOutput(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	// CP_ACP = 0；先取需要的 UTF-16 长度
	n, _, _ := multiByteToWideChar.Call(0, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 0, 0)
	if n == 0 {
		return string(b)
	}
	buf := make([]uint16, n)
	n2, _, _ := multiByteToWideChar.Call(0, 0, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), uintptr(unsafe.Pointer(&buf[0])), n)
	if n2 == 0 {
		return string(b)
	}
	return syscall.UTF16ToString(buf[:n2])
}
