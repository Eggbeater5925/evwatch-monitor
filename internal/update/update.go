// Package update 实现从 GitHub Releases 检查新版本、匹配当前平台安装包并下载更新。
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	CurrentVersion = "2.0.10"
	DefaultRepo    = "Eggbeater5925/evwatch-monitor"
)

type Asset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Size               int64  `json:"size"`
}

type Release struct {
	TagName     string  `json:"tag_name"`
	Name        string  `json:"name"`
	Body        string  `json:"body"`
	HTMLURL     string  `json:"html_url"`
	PublishedAt string  `json:"published_at"`
	Assets      []Asset `json:"assets"`
}

// CompareVersions 语义版本比较：忽略前导 v 与预发布后缀（如 -rc1），按点分段数值比较；
// 返回 >0 表示 a 比 b 新，<0 表示 a 比 b 旧，0 表示相等（如 2.0 与 v2.0.0 相等）。
func CompareVersions(a, b string) int {
	pa := versionParts(a)
	pb := versionParts(b)
	n := len(pa)
	if len(pb) > n {
		n = len(pb)
	}
	for i := 0; i < n; i++ {
		va, vb := 0, 0
		if i < len(pa) {
			va = pa[i]
		}
		if i < len(pb) {
			vb = pb[i]
		}
		if va > vb {
			return 1
		}
		if va < vb {
			return -1
		}
	}
	return 0
}

func versionParts(v string) []int {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V")
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	segs := strings.Split(v, ".")
	out := make([]int, 0, len(segs))
	for _, s := range segs {
		n, _ := strconv.Atoi(strings.TrimSpace(s))
		if n < 0 {
			n = 0
		}
		out = append(out, n)
	}
	return out
}

// CheckLatest 请求 GitHub 最新正式版（非 draft、非 prerelease）。apiURL 为空时用默认仓库。
func CheckLatest(ctx context.Context, apiURL string, client *http.Client) (Release, error) {
	if apiURL == "" {
		apiURL = "https://api.github.com/repos/" + DefaultRepo + "/releases/latest"
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return Release{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "evwatch-update-checker")
	resp, err := client.Do(req)
	if err != nil {
		return Release{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return Release{}, fmt.Errorf("GitHub 返回 HTTP %d（%s）", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	var rel Release
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return Release{}, err
	}
	rel.TagName = strings.TrimSpace(rel.TagName)
	if rel.TagName == "" {
		return Release{}, fmt.Errorf("返回结果里缺少版本号 tag_name")
	}
	return rel, nil
}

// AssetForPlatform 从 Release 附件里挑出当前平台最匹配的安装包。
func AssetForPlatform(assets []Asset, goos, goarch string) (Asset, bool) {
	pick := func(pred func(a Asset) bool) (Asset, bool) {
		for _, a := range assets {
			if pred(a) {
				return a, true
			}
		}
		return Asset{}, false
	}
	nameHas := func(sub string) func(a Asset) bool {
		return func(a Asset) bool { return strings.Contains(strings.ToLower(a.Name), sub) }
	}
	suffix := func(ext string) func(a Asset) bool {
		return func(a Asset) bool { return strings.HasSuffix(strings.ToLower(a.Name), ext) }
	}
	both := func(p1, p2 func(Asset) bool) func(a Asset) bool {
		return func(a Asset) bool { return p1(a) && p2(a) }
	}

	switch goos {
	case "darwin":
		// 2.0.2 起 macOS 拆成两个单架构 DMG：macos-AppleSilicon-arm64 / macos-Intel-amd64
		archKeys := []string{"arm64"}
		if goarch == "amd64" || goarch == "x86_64" {
			archKeys = []string{"amd64", "x86_64", "intel"}
		}
		for _, k := range archKeys {
			if a, ok := pick(both(nameHas(k), suffix(".dmg"))); ok {
				return a, true
			}
		}
		if a, ok := pick(both(nameHas("universal"), suffix(".dmg"))); ok {
			return a, true
		}
		if a, ok := pick(suffix(".dmg")); ok {
			return a, true
		}
		return pick(suffix(".zip"))
	case "linux":
		if a, ok := pick(both(nameHas("linux-"+goarch), suffix(".tar.gz"))); ok {
			return a, true
		}
		if a, ok := pick(both(nameHas("linux"), suffix(".tar.gz"))); ok {
			return a, true
		}
		if a, ok := pick(both(nameHas("linux"), suffix(".zip"))); ok {
			return a, true
		}
		return pick(suffix(".tar.gz"))
	case "windows":
		archKey := "windows-amd64"
		if goarch == "arm64" {
			archKey = "windows-arm64"
		}
		// 2.0.2 起 Windows 安装包命名 evwatch-setup-<ver>-<arch>.exe（不含 windows 字样）
		if a, ok := pick(both(nameHas("-"+goarch), suffix(".exe"))); ok {
			return a, true
		}
		if a, ok := pick(both(nameHas(archKey), suffix(".zip"))); ok {
			return a, true
		}
		if a, ok := pick(both(nameHas(archKey), suffix(".exe"))); ok {
			return a, true
		}
		if a, ok := pick(both(nameHas("windows"), suffix(".zip"))); ok {
			return a, true
		}
		return pick(suffix(".exe"))
	case "android":
		if a, ok := pick(both(nameHas(".apk"), suffix(".apk"))); ok {
			return a, true
		}
		return pick(suffix(".apk"))
	}
	return Asset{}, false
}

// Download 下载安装包到 destDir，通过 progress(0..100) 汇报进度；完成前写 .part 临时文件，完成后原子改名。
func Download(ctx context.Context, client *http.Client, url, destDir string, progress func(int)) (string, error) {
	return DownloadNamed(ctx, client, url, "", destDir, progress)
}

// DownloadNamed 优先用调用方给的安装包名称（如 Release 资产名）落盘，为空时再从 URL 提取文件名。
func DownloadNamed(ctx context.Context, client *http.Client, url, fileName, destDir string, progress func(int)) (string, error) {
	if strings.TrimSpace(url) == "" {
		return "", fmt.Errorf("下载地址为空")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Minute}
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "evwatch-update-downloader")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载失败：HTTP %d", resp.StatusCode)
	}

	name := strings.TrimSpace(fileName)
	if name == "" {
		name = filepath.Base(url)
		if i := strings.LastIndex(name, "?"); i >= 0 {
			name = name[:i]
		}
	}
	if name == "" || name == "." || name == "/" {
		name = "evwatch-update.bin"
	}
	// 只保留安全文件名
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == 0 {
			return -1
		}
		return r
	}, name)
	finalPath := filepath.Join(destDir, name)
	partPath := finalPath + ".part"
	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return "", err
	}

	total := resp.ContentLength
	buf := make([]byte, 64*1024)
	var written int64
	lastPct := -1
	cleanup := func() {
		_ = f.Close()
		_ = os.Remove(partPath)
	}
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				cleanup()
				return "", werr
			}
			written += int64(n)
			if progress != nil && total > 0 {
				pct := int(written * 100 / total)
				if pct != lastPct {
					lastPct = pct
					progress(pct)
				}
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			cleanup()
			return "", rerr
		}
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(partPath)
		return "", err
	}
	if progress != nil {
		progress(100)
	}
	if err := os.Rename(partPath, finalPath); err != nil {
		_ = os.Remove(partPath)
		return "", err
	}
	return finalPath, nil
}
