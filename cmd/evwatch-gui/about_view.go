package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/update"
)

const (
	projectRepoURL = "https://github.com/" + update.DefaultRepo
	projectRelPage = projectRepoURL + "/releases"
	// iphoneShortcutURL 是现成的 iPhone「验证码推送」快捷指令（iCloud 链接）。
	iphoneShortcutURL = "https://www.icloud.com/shortcuts/48ab5ed5e75444cd8ff3545c4e7929b1"
)

// updateState 检查更新与下载的界面状态（全部为可比较标量，便于 Signal 直接比较去抖）。
type updateState struct {
	Checking    bool
	Downloading bool
	Checked     bool
	IsErr       bool
	HasUpdate   bool
	LatestTag   string
	ReleaseName string
	PublishedAt string
	Notes       string
	HTMLURL     string
	AssetName   string
	AssetURL    string
	AssetSize   int64
	Percent     int
	SavedPath   string
	StatusText  string
	LastCheck   string
}

func (a *app) updateUpd(fn func(*updateState)) {
	st := a.upd.Peek()
	fn(&st)
	a.upd.Set(st)
}

func (a *app) aboutView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(760)).Children(func() {
			// 品牌卡
			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Gap(14), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(54), s.Height(54), s.Shrink(0), s.Radius(14), s.Background(s.Palette.Accent), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
						ui.Icon(svgFor("batteryMark")).Style(s.Width(32), s.Height(32), s.TextColor(s.Palette.AccentText))
					})
					ui.Column().Style(s.Gap(3), s.Grow(1), s.Shrink(1)).Children(func() {
						ui.Text("evwatch 电巡").Style(s.Of(s.FontSize(21), s.FontWeight(s.Bold)))
						ui.Text("版本 v" + update.CurrentVersion + " · MIT 开源许可").Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Palette.Accent)))
						ui.Text("电动车电池与充电桩全平台监控工具").Style(muted)
					})
				})
				ui.Text("MyGo 原生跨平台界面（macOS / Windows / Android / iOS）· 无界面 CLI · 后台守护服务，配置与历史数据只保存在本机。").Style(small)
				ui.Row().Style(s.Gap(18), s.Wrap(true)).Children(func() {
					ui.Link("GitHub 项目主页", projectRepoURL).Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Accent)))
					ui.Link("提交问题反馈 (Issues)", projectRepoURL+"/issues").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Accent)))
					ui.Link("使用说明 README", projectRepoURL+"/blob/main/README.md").Style(s.Of(s.FontSize(13), s.TextColor(s.Palette.Accent)))
				})
			})

			// 检查更新卡（所有会变的内容都用 ui.Show / 绑定函数，固定父容器子槽位，避免高频状态切换时节点错位）
			ui.Column().Style(cardStyle).Children(func() {
				ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Icon(svgFor("refresh")).Style(s.Width(16), s.Height(16), s.TextColor(s.Palette.Accent))
					ui.Text("检查更新").Style(s.FontWeight(s.Bold))
					ui.Spacer()
					ui.Dynamic(func() {
						st := a.upd.Get()
						txt, col := "尚未检查", s.Palette.TextMuted
						if st.HasUpdate {
							txt, col = "有新版本可用", s.Palette.Success
						} else if st.IsErr {
							txt, col = "检查失败", s.Palette.Danger
						} else if st.Checked {
							txt, col = "已是最新", s.Palette.Success
						}
						ui.Text(txt).Style(s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(col)))
					})
				})
				ui.Row().Style(s.Gap(14), s.Wrap(true)).Children(func() {
					ui.Text("当前版本：v" + update.CurrentVersion).Style(s.FontSize(13))
					ui.Text(fmt.Sprintf("运行平台：%s/%s", runtime.GOOS, runtime.GOARCH)).Style(small)
				})
				ui.Dynamic(func() {
					st := a.upd.Get()
					txt := st.StatusText
					if txt == "" {
						txt = "尚未检查更新"
					}
					col := s.Palette.TextMuted
					if st.IsErr {
						col = s.Palette.Danger
					} else if st.HasUpdate {
						col = s.Palette.Success
					} else if st.Checked {
						col = s.Palette.Text
					}
					ui.Text(txt).Style(s.Of(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(col)))
				})
				ui.Row().Style(s.Gap(10), s.Wrap(true)).Children(func() {
					ui.Dynamic(func() {
						st := a.upd.Get()
						lbl := "立即检查更新"
						if st.Checking {
							lbl = "正在检查…"
						}
						ui.PrimaryButton(lbl).OnClick(a.checkUpdatesNow)
					})
					ui.Button("打开发布页").OnClick(func() {
						u := a.upd.Peek().HTMLURL
						if u == "" {
							u = projectRelPage
						}
						ui.Current().OpenURL(u)
					})
				})

				ui.Show(func() bool { return a.upd.Get().HasUpdate }, func() {
					ui.Column().Style(s.Gap(10)).Children(func() {
						ui.Column().Style(s.Gap(4), s.Padding(10, 12), s.Radius(10), s.Background(s.Palette.Success.Alpha(0.1))).Children(func() {
							ui.Text(func() string {
								st := a.upd.Peek()
								relTitle := st.ReleaseName
								if relTitle == "" {
									relTitle = st.LatestTag
								}
								return "发现 " + relTitle + "（" + st.LatestTag + "）"
							}).Style(s.Of(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Success)))
							ui.Show(func() bool { return a.upd.Get().PublishedAt != "" }, func() {
								ui.Text(func() string { return "发布于 " + a.upd.Get().PublishedAt }).Style(small)
							})
						})
						ui.Show(func() bool { return a.upd.Get().AssetName != "" }, func() {
							ui.Text(func() string {
								st := a.upd.Peek()
								return fmt.Sprintf("匹配当前平台的安装包：%s（约 %.1f MB）", st.AssetName, float64(st.AssetSize)/(1024*1024))
							}).Style(small)
						}, func() {
							ui.Text("当前平台暂未匹配到预编译附件，可点「打开发布页」手动下载。").Style(small)
						})
						ui.Show(func() bool {
							st := a.upd.Get()
							return st.Downloading || st.Percent > 0 && st.SavedPath == ""
						}, func() {
							ui.Column().Style(s.Gap(4)).Children(func() {
								ui.ProgressBar(func() float64 { return float64(a.upd.Get().Percent) / 100 }).Style(s.Height(8), s.Radius(4))
								ui.Text(func() string { return fmt.Sprintf("下载进度：%d%%", a.upd.Get().Percent) }).Style(small)
							})
						})
						ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
							ui.Show(func() bool { return a.upd.Get().AssetName != "" }, func() {
								ui.Dynamic(func() {
									st := a.upd.Get()
									dlLabel := "下载安装包"
									if st.Downloading {
										dlLabel = fmt.Sprintf("下载中 %d%%", st.Percent)
									} else if st.SavedPath != "" {
										dlLabel = "重新下载"
									}
									if runtime.GOOS == "android" && st.SavedPath == "" {
										dlLabel = "下载 APK 安装包"
									}
									ui.PrimaryButton(dlLabel).OnClick(a.downloadUpdateAsset)
								})
							})
							ui.Show(func() bool {
								return a.upd.Get().SavedPath != "" && runtime.GOOS != "android"
							}, func() {
								ui.Button("打开安装包").OnClick(a.openUpdatePath)
							})
							ui.Button("浏览器直接下载").OnClick(func() {
								st := a.upd.Peek()
								u := st.AssetURL
								if u == "" {
									u = st.HTMLURL
								}
								ui.Current().OpenURL(u)
							})
						})
						ui.Show(func() bool { return a.upd.Get().SavedPath != "" }, func() {
							ui.Text(func() string { return "已保存到：" + a.upd.Get().SavedPath }).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.Success)))
						})
						ui.Show(func() bool { return strings.TrimSpace(a.upd.Get().Notes) != "" }, func() {
							ui.Column().Style(s.Gap(4)).Children(func() {
								ui.Text("更新内容").Style(fieldLabel)
								ui.Text(func() string { return a.upd.Peek().Notes }).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.Text)))
							})
						})
					})
				})
				ui.Show(func() bool { return a.upd.Get().LastCheck != "" }, func() {
					ui.Text(func() string { return "上次检查时间：" + a.upd.Get().LastCheck }).Style(small)
				})
			})

			// 数据与隐私卡
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("数据存储与隐私").Style(s.FontWeight(s.Bold))
				ui.Text("配置文件 config.json 与历史数据库 evwatch.db 存放在系统用户配置目录的 evwatch/ 文件夹下；登录态、token 与手机号只保存在你自己的设备上。").Style(small)
				ui.Text("默认开启「脱敏防截图」，分享截图或日志时会自动打码手机号、电池编号和密钥。").Style(small)
			})

			// 开源组件
			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("开源组件与许可").Style(s.FontWeight(s.Bold))
				ui.Text("界面：MyGo native UI（GPU 原生绘制）  ·  数据库：modernc.org/sqlite（纯 Go，无 cgo）  ·  图标：Lucide Icons").Style(small)
				ui.Row().Style(s.Gap(18)).Children(func() {
					ui.Link("MIT 许可证全文", projectRepoURL+"/blob/main/LICENSE").Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.Accent)))
					ui.Link("Releases 历史版本", projectRelPage).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.Accent)))
				})
			})
		})
	})
}

func (a *app) checkUpdatesNow() {
	st := a.upd.Peek()
	if st.Checking || st.Downloading {
		return
	}
	uctx := ui.Current()
	apiURL := a.updAPIURL
	if apiURL == "" {
		apiURL = os.Getenv("EVWATCH_UPDATE_API_URL")
	}
	a.updateUpd(func(s *updateState) {
		s.Checking, s.IsErr = true, false
		s.StatusText = "正在从 GitHub 检查最新版本…"
	})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		rel, err := update.CheckLatest(ctx, apiURL, nil)
		uctx.Post(func() {
			nowTxt := time.Now().Format("2006-01-02 15:04:05")
			if err != nil {
				a.updateUpd(func(s *updateState) {
					s.Checking, s.Checked, s.IsErr = false, true, true
					s.StatusText = "检查失败：" + err.Error()
					s.LastCheck = nowTxt
				})
				return
			}
			hasUpd := update.CompareVersions(rel.TagName, update.CurrentVersion) > 0
			asset, hasAsset := update.AssetForPlatform(rel.Assets, runtime.GOOS, runtime.GOARCH)
			status := fmt.Sprintf("已是最新版本（当前 v%s · 最新发布 %s）", update.CurrentVersion, rel.TagName)
			if hasUpd {
				status = "发现新版本 " + rel.TagName + "，可下载更新（当前 v" + update.CurrentVersion + "）"
			}
			pub := ""
			if t, e := time.Parse(time.RFC3339, rel.PublishedAt); e == nil {
				pub = t.Local().Format("2006-01-02 15:04")
			}
			notes := rel.Body
			if len([]rune(notes)) > 4000 {
				notes = string([]rune(notes)[:4000]) + "\n…（内容较长，完整说明请点「打开发布页」）"
			}
			a.updateUpd(func(s *updateState) {
				s.Checking, s.Checked, s.IsErr, s.HasUpdate = false, true, false, hasUpd
				s.LatestTag, s.ReleaseName, s.PublishedAt = rel.TagName, rel.Name, pub
				s.Notes, s.HTMLURL = notes, rel.HTMLURL
				s.AssetName, s.AssetURL, s.AssetSize = "", "", 0
				if hasAsset {
					s.AssetName, s.AssetURL, s.AssetSize = asset.Name, asset.BrowserDownloadURL, asset.Size
				}
				s.Percent, s.SavedPath = 0, ""
				s.StatusText, s.LastCheck = status, nowTxt
			})
		})
	}()
}

func (a *app) updateDestDir() string {
	if a.downloadDir != "" {
		return a.downloadDir
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, "Downloads")
	}
	return os.TempDir()
}

func (a *app) downloadUpdateAsset() {
	st := a.upd.Peek()
	if st.AssetURL == "" || st.Downloading {
		return
	}
	// Android 直接交系统浏览器下载，下载完成后通知栏一点即可走系统安装流程（无需额外安装权限）
	if runtime.GOOS == "android" && a.downloadDir == "" {
		ui.Current().OpenURL(st.AssetURL)
		a.updateUpd(func(s *updateState) {
			s.StatusText = "已调用系统浏览器下载 APK，下载完成后请在通知栏点击安装"
		})
		return
	}

	uctx := ui.Current()
	destDir := a.updateDestDir()
	url, name := st.AssetURL, st.AssetName
	a.updateUpd(func(s *updateState) {
		s.Downloading, s.Percent, s.IsErr, s.SavedPath = true, 0, false, ""
		s.StatusText = "正在下载更新包 " + name + " …"
	})
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
		defer cancel()
		path, err := update.DownloadNamed(ctx, nil, url, name, destDir, func(pct int) {
			uctx.Post(func() {
				a.updateUpd(func(s *updateState) {
					if s.Downloading {
						s.Percent = pct
					}
				})
			})
		})
		uctx.Post(func() {
			if err != nil {
				a.updateUpd(func(s *updateState) {
					s.Downloading, s.IsErr = false, true
					s.StatusText = "下载失败：" + err.Error() + "（也可点「浏览器直接下载」）"
				})
				return
			}
			a.updateUpd(func(s *updateState) {
				s.Downloading, s.Percent, s.SavedPath = false, 100, path
				s.StatusText = "安装包下载完成，点「打开安装包」即可安装"
			})
			a.logf("信息", "更新包下载完成："+filepath.Base(path))
		})
	}()
}

func (a *app) openUpdatePath() {
	st := a.upd.Peek()
	if st.SavedPath == "" {
		return
	}
	switch runtime.GOOS {
	case "darwin":
		_ = exec.Command("open", st.SavedPath).Start()
	case "windows":
		_ = exec.Command("explorer", "/select,", st.SavedPath).Start()
	}
}
