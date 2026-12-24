package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// Android-only helpers:
//   BleScanner.parseName — 广播名 HBB<编号>SOC<三位电量> → 设备 ID + %
//   HbCredentialImporter — root 下读哈啰 App 的 shared_prefs 拿 token/ticket

// parseBleName mirrors BleScanner.parseName: lowercase, find "soc", digits after it.
func parseBleName(name string) (id string, percent int, ok bool) {
	lower := strings.ToLower(name)
	i := strings.Index(lower, "soc")
	if i < 0 {
		return "", 0, false
	}
	digits := lower[i+3:]
	pct := 0
	for _, c := range digits {
		if c < '0' || c > '9' {
			break
		}
		pct = pct*10 + int(c-'0')
	}
	// must consume all digits as a number (strconv.Atoi semantics)
	tail := digits
	for _, c := range digits {
		if c < '0' || c > '9' {
			tail = digits[:strings.Index(digits, string(c))]
			break
		}
	}
	if tail == "" {
		return "", 0, false
	}
	if _, err := fmt.Sscanf(tail, "%d", &pct); err != nil || pct < 0 || pct > 100 {
		return "", 0, false
	}
	id = strings.TrimSpace(name[:i])
	if id == "" {
		return "", 0, false
	}
	return id, pct, true
}

func xmlString(xml, name string) string {
	re := regexp.MustCompile(`(?s)<string\s+name="` + regexp.QuoteMeta(name) + `">(.*?)</string>`)
	m := re.FindStringSubmatch(xml)
	if m == nil {
		return ""
	}
	r := strings.NewReplacer("&quot;", `"`, "&apos;", "'", "&lt;", "<", "&gt;", ">", "&amp;", "&", "&#10;", "\n", "&#13;", "\r", "&#9;", "\t")
	return r.Replace(m[1])
}

// importHelloBikeCredentials reads the HelloBike app's shared prefs through
// `su -M -c` (KernelSU/Magisk) and writes token/ticket into config/session.json.
func importHelloBikeCredentials(root string) (string, error) {
	if runtime.GOOS != "android" {
		return "", fmt.Errorf("仅支持 Android（需要 /system/bin/su + 已 root）")
	}
	userinfo := "/data/data/com.jingyao.easybike/shared_prefs/sp_user_login_success_userinfo.xml"
	tokcache := "/data/data/com.jingyao.easybike/shared_prefs/sp_hello_token_cache.xml"
	script := fmt.Sprintf("/system/bin/id -u; echo __EVW_UID__; /system/bin/cat '%s'; echo; echo __EVW_INFO__; /system/bin/cat '%s'; echo; echo __EVW_END__", userinfo, tokcache)
	out, err := exec.Command("/system/bin/su", "-M", "-c", script).Output()
	if err != nil {
		return "", fmt.Errorf("su 执行失败: %v", err)
	}
	txt := string(out)
	uid := strings.TrimSpace(strings.Split(txt, "__EVW_UID__")[0])
	if uid != "0" {
		return "", fmt.Errorf("无法获取 root（id=%s），请在 KernelSU / Magisk 授权本 App root", uid)
	}
	body := strings.SplitN(txt, "__EVW_UID__", 2)[1]
	parts := strings.SplitN(body, "__EVW_INFO__", 2)
	infoXml := parts[0]
	cacheXml := ""
	if len(parts) > 1 {
		cacheXml = strings.SplitN(parts[1], "__EVW_END__", 2)[0]
	}
	j := xmlString(infoXml, "user_login_success_userinfo")
	if j == "" {
		return "", fmt.Errorf("读不到哈啰登录信息：哈啰 App 未登录或 root 权限不足")
	}
	var obj map[string]any
	if json.Unmarshal([]byte(j), &obj) != nil {
		return "", fmt.Errorf("哈啰登录信息解析失败")
	}
	token, _ := obj["token"].(string)
	ticket, _ := obj["ticket"].(string)
	if token == "" {
		token = xmlString(cacheXml, "key_hello_token")
	}
	if token == "" || ticket == "" {
		return "", fmt.Errorf("凭证不完整（token 或 ticket 为空），请在哈啰 App 重新登录")
	}

	// write token/ticket to config/session.json
	p := filepath.Join(root, "config", "session.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	var cfg map[string]any
	if json.Unmarshal(b, &cfg) != nil {
		return "", fmt.Errorf("config/session.json 解析失败")
	}
	cfg["token"], cfg["ticket"] = token, ticket
	nb, _ := json.MarshalIndent(cfg, "", " ")
	_ = os.WriteFile(p, append(nb, '\n'), 0o644)
	return "已从哈啰 App 导入凭证（token/ticket）并写入 config/session.json", nil
}
