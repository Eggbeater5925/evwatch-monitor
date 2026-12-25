package main

import "evwatch/internal/notify"

// pushAlert 把告警推送到所有已启用的远程通道（钉钉/企微/Bark）和「本机推送」渠道，
// 完成后只写一条合并日志：几点推了什么内容、每个渠道结果如何（本机也是其中一条渠道）。
func (a *app) pushAlert(text string) {
	cfg := loadSourcesConfig()
	nc := cfg.Notify

	localSeg := "本机 未开启"
	localOK := false
	if nc.LocalEnabled && mygoNotifSupported() {
		title, body := notify.SplitTitleBody(text)
		if err := newLocalNotification(title, body); err == nil {
			localSeg, localOK = "本机 ✓", true
		} else {
			localSeg = "本机 ✗(" + shortChannelErr(err) + ")"
		}
	}

	go func() {
		res := notify.PushResults(nc, text)
		chans := []string{localSeg}
		failedCnt := 0
		attemptedCnt := 0
		if nc.LocalEnabled {
			attemptedCnt++
			if !localOK {
				failedCnt++
			}
		}
		anyRemoteConfigured := false
		for _, r := range res {
			if !r.Configured {
				continue
			}
			anyRemoteConfigured = true
			attemptedCnt++
			if r.Err == nil {
				chans = append(chans, r.Channel+" ✓")
			} else {
				chans = append(chans, r.Channel+" ✗("+shortChannelErr(r.Err)+")")
				failedCnt++
			}
		}
		if !anyRemoteConfigured {
			chans = append(chans, "远程未配置")
		}
		allOK := attemptedCnt > 0 && failedCnt == 0
		a.logPush(text, chans, allOK)
	}()
}
