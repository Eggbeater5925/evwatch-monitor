package main

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// LogItem 一条运行日志；推送事件合并成一条（Time+Msg 是推了什么、几点推的，Channels 是各渠道投递结果）。
type LogItem struct {
	Seq      int
	Time     string
	Tag      string // 推送 / 遥测 / 轮询 / 提醒 / 错误 / 信息
	Msg      string
	Channels []string
	PushOK   bool
}

func equalLogItems(a, b []LogItem) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Seq != b[i].Seq || a[i].Time != b[i].Time || a[i].Tag != b[i].Tag || a[i].Msg != b[i].Msg || a[i].PushOK != b[i].PushOK {
			return false
		}
		if len(a[i].Channels) != len(b[i].Channels) {
			return false
		}
		for j := range a[i].Channels {
			if a[i].Channels[j] != b[i].Channels[j] {
				return false
			}
		}
	}
	return true
}

// appendLogItem 可从任意后台 goroutine 安全调用：日志切片由 logMu 保护，而 MyGo Signal.Set
// 必须在 UI 线程执行（Signal.Set 同步触发 effect 并使用全局上下文栈，后台 goroutine 直接 Set
// 会和主线程帧内重建并发踩踏同一根栈，曾引发 pop slice bounds out of range panic）。
func (a *app) appendLogItem(it LogItem) {
	a.logMu.Lock()
	a.nextLogSeq++
	it.Seq = a.nextLogSeq
	if it.Time == "" {
		it.Time = time.Now().Format("15:04:05")
	}
	it.Msg = redactSensitiveText(it.Msg)
	n := append(append([]LogItem{}, a.logBuf...), it)
	if len(n) > 200 {
		n = n[len(n)-200:]
	}
	a.logBuf = n
	out := append([]LogItem(nil), n...)
	host := a.logHost
	a.logMu.Unlock()

	if host != nil {
		host.Post(func() { a.logs.Set(out) })
	}
	// 窗口/Tester 尚未挂载时先只写入 logBuf，挂载首帧由 view() 在 UI 线程一次性同步到 a.logs。
}

// logSnapshot 线程安全地返回当前日志快照（供后台或测试在无 UI 帧时读取，不直接 Peek 无锁 Signal）。
func (a *app) logSnapshot() []LogItem {
	a.logMu.Lock()
	defer a.logMu.Unlock()
	return append([]LogItem(nil), a.logBuf...)
}

func (a *app) syncLogsOnMount() {
	a.logMu.Lock()
	defer a.logMu.Unlock()
	if len(a.logBuf) > 0 {
		a.logs.Set(append([]LogItem(nil), a.logBuf...))
	}
}

// logf 记录一条普通运行/状态日志（不订阅信号，goroutine 与 UI 线程都可调用）。
func (a *app) logf(tag, msg string) {
	a.appendLogItem(LogItem{Tag: tag, Msg: msg})
}

// logPush 把一次推送的所有渠道结果合并为一条日志（本机也是渠道之一）。
func (a *app) logPush(title string, channels []string, ok bool) {
	a.appendLogItem(LogItem{Tag: "推送", Msg: title, Channels: channels, PushOK: ok})
}

func shortChannelErr(err error) string {
	s := strings.ReplaceAll(err.Error(), "\n", " ")
	s = redactSensitiveText(s)
	r := []rune(s)
	if len(r) > 24 {
		return string(r[:24]) + "…"
	}
	return s
}

func (a *app) filteredLogs() []LogItem {
	all := a.logs.Get()
	f := a.logFilter.Get()
	var out []LogItem
	for i := len(all) - 1; i >= 0; i-- { // 新的在前
		it := all[i]
		switch f {
		case 1: // 只看推送
			if it.Tag != "推送" {
				continue
			}
		case 2: // 异常与错误
			if it.Tag != "错误" && it.Tag != "提醒" && it.Tag != "离线" && !(it.Tag == "推送" && !it.PushOK) {
				continue
			}
		}
		out = append(out, it)
	}
	return out
}

func tagStyle(tag string) s.Attr {
	switch tag {
	case "推送":
		return s.Of(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent))
	case "错误", "提醒":
		return s.Of(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Danger))
	case "离线":
		return s.Of(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.Warning))
	default:
		return s.Of(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
	}
}

func (a *app) logView() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("运行日志").Style(cardTitle)
			ui.Text("推送事件合并成一条，看清时间、内容、各渠道结果").Style(small)
			ui.Spacer()
			ui.Button("清空日志").OnClick(func() { a.logMu.Lock(); a.logBuf = nil; a.logMu.Unlock(); a.logs.Set(nil) })
		})
		// 筛选切换按钮
		ui.Row().Style(s.Gap(8)).Children(func() {
			labels := []string{"全部", "只看推送记录", "异常与失败"}
			for i, lab := range labels {
				idx := i
				l := lab
				ui.Dynamic(func() {
					if a.logFilter.Get() == idx {
						ui.PrimaryButton(l).OnClick(func() { a.logFilter.Set(idx) })
					} else {
						ui.Button(l).OnClick(func() { a.logFilter.Set(idx) })
					}
				})
			}
		})
		ui.Text(func() string {
			return "当前显示 " + strconv.Itoa(len(a.filteredLogs())) + " 条（手机号/密钥已自动打码）"
		}).Style(small)

		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.For(func() []LogItem { return a.filteredLogs() }, func(it LogItem) int { return it.Seq }, func(it LogItem) {
					ui.Column().Style(s.Gap(4), s.Padding(10, 6)).Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
							ui.Column().Style(s.Width(64), s.Gap(2)).Children(func() {
								ui.Text(it.Tag).Style(tagStyle(it.Tag))
								ui.Text(it.Time).Style(small)
							})
							ui.Text(it.Msg).Style(s.FontSize(13), s.Grow(1))
						})
						if len(it.Channels) > 0 {
							chColor := pushColor(it.PushOK)
							ui.Text("渠道结果：" + strings.Join(it.Channels, "  ·  ")).Style(s.Of(s.FontSize(12), s.TextColor(chColor)))
						}
					})
					ui.Divider()
				})
				ui.Text(func() string {
					if len(a.filteredLogs()) == 0 {
						return "暂无记录"
					}
					return ""
				}).Style(muted)
			})
		})
	})
}

func pushColor(ok bool) s.Color {
	if ok {
		return s.Palette.Success
	}
	return s.Palette.Danger
}
