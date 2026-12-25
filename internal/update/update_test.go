package update

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"2.0", "v2.0", 0},
		{"v2.0.0", "2.0", 0},
		{"v2.1", "2.0", 1},
		{"v2.0.1", "v2.0", 1},
		{"v10.0", "v2.0", 1},
		{"2.0", "2.0.1", -1},
		{"v2.1.0-rc1", "v2.1", 0},
	}
	for _, tc := range cases {
		got := CompareVersions(tc.a, tc.b)
		if (got > 0 && tc.want <= 0) || (got < 0 && tc.want >= 0) || (got == 0 && tc.want != 0) {
			t.Errorf("CompareVersions(%q,%q)=%d want sign %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCheckLatestAndAssetPick(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" {
			t.Error("missing UA header")
		}
		fmt.Fprint(w, `{"tag_name":"v2.1","name":"evwatch 2.1","body":"- 修复与优化","html_url":"https://example.com/r/v2.1","assets":[
		  {"name":"evwatch-2.1-macos-universal.dmg","browser_download_url":"http://example/dmg","size":1000},
		  {"name":"evwatch-2.1-windows-amd64.zip","browser_download_url":"http://example/win","size":2000},
		  {"name":"evwatch-2.1-android-arm64.apk","browser_download_url":"http://example/apk","size":3000}
		]}`)
	}))
	defer srv.Close()
	rel, err := CheckLatest(context.Background(), srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	if rel.TagName != "v2.1" || len(rel.Assets) != 3 {
		t.Fatalf("bad release: %+v", rel)
	}
	for _, tc := range []struct{ goos, arch, want string }{
		{"darwin", "arm64", "evwatch-2.1-macos-universal.dmg"},
		{"windows", "amd64", "evwatch-2.1-windows-amd64.zip"},
		{"android", "arm64", "evwatch-2.1-android-arm64.apk"},
	} {
		a, ok := AssetForPlatform(rel.Assets, tc.goos, tc.arch)
		if !ok || a.Name != tc.want {
			t.Errorf("pick %s/%s = %+v ok=%v want %s", tc.goos, tc.arch, a, ok, tc.want)
		}
	}
}

func TestDownloadWithProgress(t *testing.T) {
	payload := make([]byte, 200*1024)
	for i := range payload {
		payload[i] = byte(i % 251)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	var pcts []int
	path, err := Download(context.Background(), srv.Client(), srv.URL+"/evwatch-2.1-android-arm64.apk", dir, func(p int) { pcts = append(pcts, p) })
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || len(b) != len(payload) {
		t.Fatalf("downloaded size mismatch: %d err=%v", len(b), err)
	}
	if len(pcts) == 0 || pcts[len(pcts)-1] != 100 {
		t.Fatalf("progress not reported: %v", pcts)
	}
	if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
		t.Errorf("leftover .part file: %v", err)
	}
	if filepath.Base(path) != "evwatch-2.1-android-arm64.apk" {
		t.Errorf("bad file name: %s", path)
	}
}

func TestDownloadNamedUsesAssetName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("abc"))
	}))
	defer srv.Close()
	p, err := DownloadNamed(context.Background(), srv.Client(), srv.URL+"/pkg.dmg", "evwatch-2.1-macos-universal.dmg", t.TempDir(), nil)
	if err != nil || filepath.Base(p) != "evwatch-2.1-macos-universal.dmg" {
		t.Fatalf("expected asset file name, got %s err=%v", p, err)
	}
}

func TestAssetForSplitMacDMGsAndLinux(t *testing.T) {
	split := []Asset{
		{Name: "evwatch-2.0.2-macos-AppleSilicon-arm64.dmg"},
		{Name: "evwatch-2.0.2-macos-Intel-amd64.dmg"},
		{Name: "evwatch-setup-2.0.2-amd64.exe"},
		{Name: "evwatch-setup-2.0.2-arm64.exe"},
		{Name: "evwatch-2.0.2-android-arm64.apk"},
	}
	for _, tc := range []struct{ goos, arch, want string }{
		{"darwin", "arm64", "evwatch-2.0.2-macos-AppleSilicon-arm64.dmg"},
		{"darwin", "amd64", "evwatch-2.0.2-macos-Intel-amd64.dmg"},
		{"windows", "amd64", "evwatch-setup-2.0.2-amd64.exe"},
		{"windows", "arm64", "evwatch-setup-2.0.2-arm64.exe"},
		{"android", "arm64", "evwatch-2.0.2-android-arm64.apk"},
	} {
		a, ok := AssetForPlatform(split, tc.goos, tc.arch)
		if !ok || a.Name != tc.want {
			t.Errorf("split pick %s/%s = %q ok=%v want %q", tc.goos, tc.arch, a.Name, ok, tc.want)
		}
	}
	lin := []Asset{{Name: "evwatch-2.1-linux-amd64.tar.gz"}}
	if a, ok := AssetForPlatform(lin, "linux", "amd64"); !ok || a.Name != "evwatch-2.1-linux-amd64.tar.gz" {
		t.Fatalf("linux asset pick failed: %+v %v", a, ok)
	}
}
