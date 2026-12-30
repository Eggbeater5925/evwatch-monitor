package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"evwatch/internal/config"
	"evwatch/internal/smscode"
	"evwatch/internal/smsgate"
	"evwatch/internal/source/sczx"
	"evwatch/internal/source/tower"
	"evwatch/internal/source/xiaoha"
)

// 测试可替换的短信函数指针；默认走真实接口。
var (
	towerReloginMu  sync.Mutex
	xiaohaReloginMu sync.Mutex
	sczxReloginMu   sync.Mutex
)

var (
	towerSendSMS       = tower.SendCode
	towerLoginWithSMS  = tower.LoginSMS
	xiaohaSendSMS      = xiaoha.SendCode
	xiaohaLoginWithSMS = xiaoha.LoginSMS
	sczxSendSMS        = sczx.SendCode
	sczxLoginWithSMS   = sczx.LoginSMS
)

func waitMatchingCode(ctx context.Context, src smscode.CodeSource, beforeSeq uint64, timeout time.Duration, keywords ...string) (smscode.Item, error) {
	if m, ok := src.(smscode.CodeMatcher); ok && len(keywords) > 0 {
		return m.WaitMatching(ctx, beforeSeq, timeout, func(cand smscode.Item) bool {
			return smscode.MatchServiceKeywords(cand.Text, cand.Code, keywords...)
		})
	}
	return src.Wait(ctx, beforeSeq, timeout)
}

// IsXiaohaAuthExpired 判断小哈接口错误是否为登录态失效（code=103）。
func IsXiaohaAuthExpired(err error) bool {
	return err != nil && strings.Contains(err.Error(), "code=103")
}

// EnsureCodeRelay 确保收码配置齐全（token、公网 ntfy 私密主题、服务器地址）。
func EnsureCodeRelay(c *config.Config) {
	if strings.TrimSpace(c.CodeRelay.Token) == "" {
		var b [16]byte
		_, _ = rand.Read(b[:])
		c.CodeRelay.Token = hex.EncodeToString(b[:])
	}
	if strings.TrimSpace(c.CodeRelay.NtfyServer) == "" {
		c.CodeRelay.NtfyServer = "https://ntfy.sh"
	}
	if strings.TrimSpace(c.CodeRelay.NtfyTopic) == "" {
		var b [12]byte
		_, _ = rand.Read(b[:])
		c.CodeRelay.NtfyTopic = "evwatch-" + hex.EncodeToString(b[:])
	}
}

// EnsureCodeRelayToken 确保收码服务有固定密钥（写回 config 由调用方决定）。
func EnsureCodeRelayToken(c *config.Config) string {
	EnsureCodeRelay(c)
	return c.CodeRelay.Token
}

type ReloginOpts struct {
	Mobile   string        // 要重登的手机号（默认读 c.Sources.tower.mobile）
	Timeout  time.Duration // 等短信超时（默认 180s）
	Force    bool          // 忽略 smsgate 发码闸门（谨慎）
	GatePath string        // 闸门记录文件路径（测试隔离用，默认 smsgate.DefaultPath）
	SavePath string        // 保存 config.json 路径（默认 config.DefaultPath）
}

// ReloginTower 自动给铁塔重登换 token：
// 发码闸门检查 → 记录当前码序号 → 发验证码 → 等序号之后的新码（绝不拿旧码）→ 短信登录 →
// 按手机号写回对应多账号条目并同步 Sources（主用）→ 落盘 config.json。
func ReloginTower(ctx context.Context, c *config.Config, src smscode.CodeSource, opts ReloginOpts) (*config.Account, error) {
	towerReloginMu.Lock()
	defer towerReloginMu.Unlock()
	mobile := strings.TrimSpace(opts.Mobile)
	if mobile == "" {
		mobile = c.Str("tower", "mobile")
	}
	if mobile == "" {
		return nil, fmt.Errorf("铁塔手机号未配置")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	gatePath := opts.GatePath
	if gatePath == "" {
		gatePath = smsgate.DefaultPath()
	}
	savePath := opts.SavePath
	if savePath == "" {
		savePath = config.DefaultPath()
	}

	// 1. 记录起始序号（在发码之前取，防止把发码途中刚到的其它码漏掉或拿到旧码）
	beforeSeq, err := src.CurrentSeq(ctx)
	if err != nil {
		return nil, fmt.Errorf("连接收码服务失败: %w", err)
	}
	// 2. 发码闸门
	if !opts.Force {
		if ok, left := smsgate.AllowAt(gatePath, mobile, time.Now()); !ok {
			return nil, fmt.Errorf("发码闸门限流保护：还需等 %d 分 %d 秒（防止短信轰炸）", left/60, left%60)
		}
	}
	deviceID := c.Str("tower", "device_id")
	if _, err := towerSendSMS(ctx, mobile, deviceID); err != nil {
		return nil, fmt.Errorf("铁塔发验证码失败: %w", err)
	}
	smsgate.RecordAt(gatePath, mobile, time.Now())

	// 3. 等发码后的新验证码（若快捷指令附带短信正文，则过滤非铁塔验证码）
	it, err := waitMatchingCode(ctx, src, beforeSeq, timeout, "铁塔", "中国铁塔")
	if err != nil {
		return nil, err
	}
	// 4. 短信登录
	d, err := towerLoginWithSMS(ctx, mobile, it.Code, c.Str("tower", "open_id"), deviceID, tower.DefaultLng, tower.DefaultLat)
	if err != nil {
		return nil, fmt.Errorf("铁塔短信登录失败: %w", err)
	}
	var tok string
	if tm, ok := d["tokenMap"].(map[string]any); ok {
		tok, _ = tm["access_token"].(string)
	}
	if tok == "" {
		tok, _ = d["access_token"].(string)
	}
	if tok == "" {
		return nil, fmt.Errorf("铁塔登录响应里没有 access_token")
	}
	data := config.CopyMap(c.Src("tower"))
	for k, v := range d {
		if k != "tokenMap" {
			data[k] = v
		}
	}
	data["authorization"] = tok
	data["mobile"] = mobile
	acc := c.UpsertAccount("tower", "", mobile, data, false)
	accCopy := *acc
	if err := c.Save(savePath); err != nil {
		return nil, fmt.Errorf("保存重登结果失败: %w", err)
	}
	return &accCopy, nil
}

// ReloginXiaoha 自动给小哈智电（哈啰）重登换 token/ticket：
// 沿用旧 Python login.py 经验：同一次发码与登录必须复用同一个 ssid，且走发码闸门防连发；
// 发码前先取起始序号/清空信箱，等码时按「哈啰 / 小哈」关键词过滤防串码。
func ReloginXiaoha(ctx context.Context, c *config.Config, src smscode.CodeSource, opts ReloginOpts) error {
	xiaohaReloginMu.Lock()
	defer xiaohaReloginMu.Unlock()
	mobile := strings.TrimSpace(opts.Mobile)
	if mobile == "" {
		mobile = c.Str("xiaoha", "mobile")
	}
	if mobile == "" {
		return fmt.Errorf("小哈手机号未配置")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	gatePath := opts.GatePath
	if gatePath == "" {
		gatePath = smsgate.DefaultPath()
	}
	savePath := opts.SavePath
	if savePath == "" {
		savePath = config.DefaultPath()
	}

	beforeSeq, err := src.CurrentSeq(ctx)
	if err != nil {
		return fmt.Errorf("连接收码服务失败: %w", err)
	}
	if !opts.Force {
		if ok, left := smsgate.AllowAt(gatePath, mobile, time.Now()); !ok {
			return fmt.Errorf("发码闸门限流保护：还需等 %d 分 %d 秒（防止短信轰炸）", left/60, left%60)
		}
	}
	ssid := xiaoha.MakeSSID()
	if _, err := xiaohaSendSMS(ctx, mobile, ssid); err != nil {
		return fmt.Errorf("小哈发验证码失败: %w", err)
	}
	smsgate.RecordAt(gatePath, mobile, time.Now())

	it, err := waitMatchingCode(ctx, src, beforeSeq, timeout, "哈啰", "小哈", "HelloBike")
	if err != nil {
		return err
	}
	d, err := xiaohaLoginWithSMS(ctx, mobile, it.Code, ssid)
	if err != nil {
		return fmt.Errorf("小哈短信登录失败: %w", err)
	}
	tok, _ := d["token"].(string)
	ticket, _ := d["ticket"].(string)
	if tok == "" || ticket == "" {
		return fmt.Errorf("小哈登录响应里缺少 token/ticket")
	}
	m := c.Src("xiaoha")
	m["token"] = tok
	m["ticket"] = ticket
	m["mobile"] = mobile
	if guid, _ := d["guid"].(string); guid != "" {
		m["guid"] = guid
	}
	if uid, _ := d["userNewId"].(string); uid != "" {
		m["userNewId"] = uid
	}
	m["obtained_at"] = time.Now().Format("2006-01-02 15:04:05")
	if err := c.Save(savePath); err != nil {
		return fmt.Errorf("保存小哈重登结果失败: %w", err)
	}
	return nil
}

// ReloginSczx 自动给闪充智行（sczx）短信重登换 token：
// 发码闸门 → 记录收码序号 → 发码 → 等含「闪充」关键词的新码 → login/mobile → 写回 sources.sczx。
func ReloginSczx(ctx context.Context, c *config.Config, src smscode.CodeSource, opts ReloginOpts) error {
	sczxReloginMu.Lock()
	defer sczxReloginMu.Unlock()
	mobile := strings.TrimSpace(opts.Mobile)
	if mobile == "" {
		mobile = c.Str("sczx", "mobile")
	}
	if mobile == "" {
		return fmt.Errorf("闪充智行手机号未配置")
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	gatePath := opts.GatePath
	if gatePath == "" {
		gatePath = smsgate.DefaultPath()
	}
	savePath := opts.SavePath
	if savePath == "" {
		savePath = config.DefaultPath()
	}
	beforeSeq, err := src.CurrentSeq(ctx)
	if err != nil {
		return fmt.Errorf("连接收码服务失败: %w", err)
	}
	if !opts.Force {
		if ok, left := smsgate.AllowAt(gatePath, mobile, time.Now()); !ok {
			return fmt.Errorf("发码闸门限流保护：还需等 %d 分 %d 秒（防止短信轰炸）", left/60, left%60)
		}
	}
	if err := sczxSendSMS(ctx, mobile); err != nil {
		return fmt.Errorf("闪充智行发验证码失败: %w", err)
	}
	smsgate.RecordAt(gatePath, mobile, time.Now())
	it, err := waitMatchingCode(ctx, src, beforeSeq, timeout, "闪充", "闪充智行", "闪充电动之家")
	if err != nil {
		return err
	}
	res, err := sczxLoginWithSMS(ctx, mobile, it.Code)
	if err != nil {
		return fmt.Errorf("闪充智行短信登录失败: %w", err)
	}
	m := c.Src("sczx")
	m["token"] = res.Token
	m["mobile"] = mobile
	if res.UID != 0 {
		m["uid"] = res.UID
	}
	m["obtained_at"] = time.Now().Format("2006-01-02 15:04:05")
	if err := c.Save(savePath); err != nil {
		return fmt.Errorf("保存闪充智行重登结果失败: %w", err)
	}
	return nil
}

// RelayLoopbackBase 把监听地址（如 0.0.0.0:18765）换算成本机回环访问地址 http://127.0.0.1:18765。
func RelayLoopbackBase(addr string) string {
	if addr == "" {
		addr = "0.0.0.0:18765"
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		port = "18765"
	}
	return "http://127.0.0.1:" + port
}

// ResolveCodeSource 给 CLI 找一个验证码来源：
//  1. 本机 127.0.0.1 已有 GUI 的收码服务在跑 → 直接远程共享它（不抢端口）；
//  2. 没有 → 在当前进程内启动一个收码 HTTP 服务，返回本地 Broker。
//
// 第二个返回值为实际收码服务对外地址（方便打印给手机快捷指令用）。
func ResolveCodeSource(ctx context.Context, c *config.Config) (smscode.CodeSource, string, error) {
	EnsureCodeRelayToken(c)
	base := RelayLoopbackBase(c.CodeRelay.Addr)
	remote := smscode.RemoteSource{BaseURL: base, Token: c.CodeRelay.Token}
	probeCtx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	_, err := remote.CurrentSeq(probeCtx)
	cancel()
	if err == nil {
		return remote, base, nil
	}
	addr := c.CodeRelay.Addr
	if addr == "" {
		addr = "0.0.0.0:18765"
	}
	b := smscode.NewBroker()
	srv := smscode.NewServer(b, c.CodeRelay.Token)
	lnAddr, err := srv.ListenAndServe(ctx, addr)
	if err != nil {
		return nil, "", err
	}
	_ = lnAddr
	_ = c.Save(config.DefaultPath())
	if c.CodeRelay.NtfyEnabled {
		puller := smscode.NewNtfyPuller(b, smscode.NtfyOptions{Server: c.CodeRelay.NtfyServer, Topic: c.CodeRelay.NtfyTopic, Token: c.CodeRelay.NtfyToken})
		go puller.Run(ctx, nil) // 随 ctx 结束退出，CLI 独立运行也能从公网信箱收码
	}
	return smscode.LocalSource{Broker: b}, base, nil
}

// LANBaseURL 返回适合手机快捷指令访问的本机局域网 IP 地址（如 http://192.168.1.20:18765）。
func LANBaseURL(addr string) string {
	port := "18765"
	if _, p, err := net.SplitHostPort(addr); err == nil && p != "" {
		port = p
	}
	ip := firstLANIPv4()
	if ip == "" {
		return "http://<本机局域网IP>:" + port
	}
	return "http://" + ip + ":" + port
}

func firstLANIPv4() string {
	ifs, err := net.Interfaces()
	if err != nil {
		return ""
	}
	var fallback string
	for _, in := range ifs {
		if in.Flags&net.FlagUp == 0 || in.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := in.Addrs()
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok || ipnet.IP.To4() == nil {
				continue
			}
			ip := ipnet.IP.String()
			if strings.HasPrefix(ip, "192.168.") {
				return ip
			}
			if fallback == "" {
				fallback = ip
			}
		}
	}
	return fallback
}
