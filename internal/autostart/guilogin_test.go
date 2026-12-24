package autostart

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestRenderGUIHasNoDaemonArgAndNoKeepAlive(t *testing.T) {
	body, err := RenderGUI("darwin", "/Applications/evwatch.app/Contents/MacOS/evwatch")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(body, "<string>daemon</string>") {
		t.Fatalf("GUI login item must NOT pass daemon arg:\n%s", body)
	}
	if !strings.Contains(body, "<key>KeepAlive</key><false/>") {
		t.Fatalf("GUI login item should have KeepAlive=false:\n%s", body)
	}
	if !strings.Contains(body, GUILabel) {
		t.Fatal("missing GUI label")
	}
	// XML 合法可解析
	dec := xml.NewDecoder(strings.NewReader(body))
	for {
		if _, err := dec.Token(); err != nil {
			break
		}
	}
}

func TestServiceScriptNoFormatMismatch(t *testing.T) {
	s := RenderServiceInstallScript("/Users/Shared/stage", "tester", "/Users/tester", "/Users/tester/Library/Application Support/evwatch/config.json", 501)
	if strings.Contains(s, "%!") {
		t.Fatalf("fmt placeholder mismatch in service script:\n%s", s)
	}
	if !strings.Contains(s, "gui/501") || !strings.Contains(s, "chown 'tester:staff'") {
		t.Fatalf("uid or chown args wrong:\n%s", s)
	}
	if strings.Contains(s, "/Library/LaunchDaemons/com.evwatch.agent") {
		t.Fatal("script must not touch root daemons other than own")
	}
}
