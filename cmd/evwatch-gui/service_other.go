//go:build !darwin

package main

import (
	"os"
	"path/filepath"
	"runtime"

	"evwatch/internal/autostart"
)

func (a *app) syncSystemServiceIfNeeded() {}

func (a *app) refreshServiceNote() {
	if runtime.GOOS == "windows" {
		installed := autostart.WindowsDaemonInstalled()
		if a.svcIsOn != nil {
			a.svcIsOn.Set(installed)
		}
		if installed {
			a.svcNote.Set("后台守护自启当前已开启")
		} else {
			a.svcNote.Set("后台守护自启当前未开启")
		}
	}
}

// toggleSystemService 在 Windows 上开关「后台守护自启」（任务计划程序，免管理员）。
func (a *app) toggleSystemService(uctx interface{ Post(func()) }) {
	if runtime.GOOS != "windows" {
		return
	}
	// UAC 提权期间需要等待用户点击授权框，放到后台 goroutine 执行，绝不卡 UI 线程
	uctx.Post(func() {
		a.svcNote.Set("正在处理后台守护自启（如需管理员授权请在 UAC 弹窗点「是」）…")
	})
	go func() {
		if autostart.WindowsDaemonInstalled() {
			err := autostart.UninstallWindowsDaemon()
			uctx.Post(func() {
				if err != nil {
					a.svcNote.Set("关闭后台自启失败: " + err.Error())
					return
				}
				if a.svcIsOn != nil {
					a.svcIsOn.Set(false)
				}
				a.svcNote.Set("已关闭后台守护自启")
			})
			return
		}
		exe, err := os.Executable()
		if err != nil {
			uctx.Post(func() { a.svcNote.Set("找不到程序路径: " + err.Error()) })
			return
		}
		daemonExe := filepath.Join(filepath.Dir(exe), "evwatch-daemon.exe")
		if fi, statErr := os.Stat(daemonExe); statErr != nil || fi.IsDir() {
			uctx.Post(func() {
				a.svcNote.Set("未找到同目录的 evwatch-daemon.exe（无窗口守护程序）。请完整解压官方 Windows zip 包后再开启，不要只拷单个 evwatch.exe。")
			})
			return
		}
		instErr := autostart.InstallWindowsDaemon(daemonExe, effectiveConfigPath())
		uctx.Post(func() {
			if instErr != nil {
				a.svcNote.Set("开启后台自启失败: " + instErr.Error())
				return
			}
			if a.svcIsOn != nil {
				a.svcIsOn.Set(true)
			}
			a.svcNote.Set("已开启后台守护自启（下次登录自动无窗口后台运行）")
		})
	}()
}
