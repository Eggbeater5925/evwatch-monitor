package autostart

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestRenderWindowsDaemonXMLCorrectness(t *testing.T) {
	origU := winCurrentUser
	winCurrentUser = func() string { return `LTCORE\tester` }
	defer func() { winCurrentUser = origU }()
	xmlStr := RenderWindowsDaemonXML(`C:\Program Files\evwatch & tools\evwatch-daemon.exe`, `C:\Users\tester\AppData\Roaming\evwatch\config.json`)
	if err := ValidateWindowsTaskXML(xmlStr); err != nil {
		t.Fatalf("invalid XML: %v", err)
	}
	// 路径里单反斜杠不被翻倍，& 正确转义
	if strings.Contains(xmlStr, `\\`) {
		t.Fatalf("backslash doubled in XML: %s", xmlStr)
	}
	if !strings.Contains(xmlStr, `C:\Program Files\evwatch &amp; tools\evwatch-daemon.exe`) {
		t.Fatalf("path or escaping wrong:\n%s", xmlStr)
	}
	for _, want := range []string{"<UserId>LTCORE\\tester</UserId>", "InteractiveToken", "IgnoreNew", "PT0S", "<DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>", "daemon --config"} {
		if !strings.Contains(xmlStr, want) {
			t.Errorf("XML missing %q", want)
		}
	}

	raw := EncodeUTF16LE(xmlStr)
	if len(raw) < 4 || raw[0] != 0xFF || raw[1] != 0xFE || !bytes.Equal(raw[2:], utf16Bytes(xmlStr)) {
		t.Fatal("UTF16LE BOM/encoding mismatch")
	}
}

func utf16Bytes(s string) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, 0, 2*len(u))
	for _, v := range u {
		out = append(out, byte(v), byte(v>>8))
	}
	return out
}

func TestWindowsAutostartCommandWiring(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("APPDATA", tmp) // os.UserConfigDir() on Windows uses APPDATA (test sets override via injection below? On darwin UserConfigDir uses HOME!)
	t.Setenv("HOME", tmp)
	defer func() { winCmdRunner = defaultCmdRunner }()

	// 用内存状态模拟 Windows 已注册集合
	registeredTask := false
	registeredGUI := false
	var calls [][]string
	winCmdRunner = func(name string, args ...string) (string, error) {
		calls = append(calls, append([]string{name}, args...))
		switch name {
		case "schtasks.exe":
			switch args[0] {
			case "/Query":
				if registeredTask {
					return "", nil
				}
				return "", errors.New("exit status 1")
			case "/Create":
				registeredTask = true
				return "", nil
			case "/Delete":
				registeredTask = false
				return "", nil
			}
		case "reg.exe":
			switch args[0] {
			case "QUERY":
				if registeredGUI {
					return "", nil
				}
				return "", errors.New("exit status 1")
			case "ADD":
				registeredGUI = true
				return "", nil
			case "DELETE":
				registeredGUI = false
				return "", nil
			}
		}
		return "", nil
	}

	// GUI Run 键
	if WindowsGUIInstalled() {
		t.Fatal("GUI initially not installed")
	}
	if err := InstallWindowsGUI(`D:\Apps\evwatch\evwatch.exe`); err != nil {
		t.Fatal(err)
	}
	if !WindowsGUIInstalled() {
		t.Fatal("GUI should be installed after reg ADD")
	}
	// 检查 ADD 参数带引号路径且参数独立传递（避免空格拆断）
	foundAdd := false
	for _, c := range calls {
		if c[0] == "reg.exe" && c[1] == "ADD" {
			foundAdd = true
			joined := strings.Join(c, " ")
			if !strings.Contains(joined, `D:\Apps\evwatch\evwatch.exe`) {
				t.Errorf("reg ADD args wrong: %v", c)
			}
		}
	}
	if !foundAdd {
		t.Fatal("reg ADD not called")
	}
	if err := UninstallWindowsGUI(); err != nil || WindowsGUIInstalled() {
		t.Fatalf("UninstallWindowsGUI failed: %v", err)
	}

	// 后台计划任务
	if err := InstallWindowsDaemon(`D:\Apps\evwatch\evwatch-daemon.exe`, `C:\cfg\config.json`); err != nil {
		t.Fatal(err)
	}
	if !WindowsDaemonInstalled() {
		t.Fatal("daemon task should be registered")
	}
	// 验证 XML 文件真实写入且带 UTF-16LE BOM
	foundXMLPath := ""
	for _, c := range calls {
		if c[0] == "schtasks.exe" && c[1] == "/Create" {
			for i, a := range c {
				if a == "/XML" && i+1 < len(c) {
					foundXMLPath = c[i+1]
				}
			}
		}
	}
	if foundXMLPath == "" {
		t.Fatal("schtasks /XML file arg missing")
	}
	raw, err := os.ReadFile(foundXMLPath)
	if err != nil || len(raw) < 2 || raw[0] != 0xFF || raw[1] != 0xFE {
		t.Fatalf("XML file not UTF-16LE BOM: err=%v", err)
	}
	// 解码回字符串确认编码内容完整一致
	u16 := make([]uint16, 0, (len(raw)-2)/2)
	for i := 2; i+1 < len(raw); i += 2 {
		u16 = append(u16, uint16(raw[i])|uint16(raw[i+1])<<8)
	}
	if !strings.Contains(string(utf16.Decode(u16)), `D:\Apps\evwatch\evwatch-daemon.exe`) {
		t.Fatal("decoded UTF-16LE XML does not contain daemon path")
	}
	if err := UninstallWindowsDaemon(); err != nil || WindowsDaemonInstalled() {
		t.Fatalf("UninstallWindowsDaemon failed: %v", err)
	}
}

func TestWindowsDaemonUACElevationFallback(t *testing.T) {
	origRunner := winCmdRunner
	origElev := winElevRunner
	origWin := winIsWindowsOS
	defer func() {
		winCmdRunner, winElevRunner, winIsWindowsOS = origRunner, origElev, origWin
	}()

	winIsWindowsOS = func() bool { return true }
	installed := false
	elevCalls := 0

	// Case A: direct schtasks fails (non-elevated access denied) -> UAC elevate succeeds
	winCmdRunner = func(name string, args ...string) (string, error) {
		if args[0] == "/Query" {
			if installed {
				return "", nil
			}
			return "", errors.New("exit status 1")
		}
		if args[0] == "/Create" || args[0] == "/Delete" {
			return "拒绝访问", errors.New("exit status 1")
		}
		return "", nil
	}
	winElevRunner = func(schArgs []string) error {
		elevCalls++
		if schArgs[0] == "/Create" {
			installed = true
			return nil
		}
		installed = false
		return nil
	}

	if err := InstallWindowsDaemon(`C:\test\evwatch-daemon.exe`, `C:\cfg\config.json`); err != nil {
		t.Fatalf("expected UAC fallback install success: %v", err)
	}
	if elevCalls != 1 || !installed {
		t.Fatalf("expected elevate called once, got %d installed=%v", elevCalls, installed)
	}
	// Uninstall: direct delete fails -> UAC elevate delete -> query returns not found
	winCmdRunner = func(name string, args ...string) (string, error) {
		if args[0] == "/Query" {
			if installed {
				return "", nil
			}
			return "", errors.New("exit status 1")
		}
		return "拒绝访问", errors.New("exit status 1")
	}
	if err := UninstallWindowsDaemon(); err != nil {
		t.Fatalf("expected UAC fallback uninstall success: %v", err)
	}
	if installed {
		t.Fatal("expected task uninstalled after elevated delete")
	}

	// Case B: user cancels UAC (elev fails, task still not installed) -> clear error, no panic
	winElevRunner = func(schArgs []string) error { return errors.New("user cancelled") }
	if err := InstallWindowsDaemon(`C:\test\evwatch-daemon.exe`, ""); err == nil {
		t.Fatal("expected error when UAC declined")
	}
}
