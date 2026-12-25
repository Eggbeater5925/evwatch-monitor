package xiaoha

import "testing"

func TestGPSTimeFormatsMillisecondFloat(t *testing.T) {
	// 接口的 locateTime 是毫秒时间戳的 float，不能直接 fmt.Sprint（会变成 1.7981744441871e+12）
	got := gpsTime(float64(1798174444187))
	if got == "1.7981744441871e+12" || got == "" {
		t.Fatalf("gpsTime not formatted: %q", got)
	}
	if len(got) != 19 || got[4] != '-' || got[10] != ' ' {
		t.Fatalf("gpsTime should be 2006-01-02 15:04:05, got %q", got)
	}
	if gpsTime("2026-12-25 10:00:00") != "2026-12-25 10:00:00" {
		t.Fatalf("string time should pass through")
	}
}
