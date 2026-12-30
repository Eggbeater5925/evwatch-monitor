package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/store"
)

var sqliteMagic = []byte("SQLite format 3\x00")

// exportBackupZip packs config.json, evwatch.db (after WAL checkpoint), and
// tailg_strategy_points.json into dstZip.
func exportBackupZip(cfgPath, dbPath, dstZip string) (int, error) {
	if dbPath != "" {
		if _, err := os.Stat(dbPath); err == nil {
			if st, err := store.Open(dbPath); err == nil {
				_ = st.Close()
			}
		}
	}

	dir := filepath.Dir(cfgPath)
	candidates := []struct {
		name string
		path string
	}{
		{"config.json", cfgPath},
		{"evwatch.db", dbPath},
		{"tailg_strategy_points.json", filepath.Join(dir, "tailg_strategy_points.json")},
	}

	if err := os.MkdirAll(filepath.Dir(dstZip), 0o755); err != nil {
		return 0, err
	}
	f, err := os.Create(dstZip)
	if err != nil {
		return 0, err
	}
	zw := zip.NewWriter(f)
	count := 0
	for _, c := range candidates {
		if c.path == "" {
			continue
		}
		data, err := os.ReadFile(c.path)
		if err != nil || len(data) == 0 {
			continue
		}
		w, err := zw.Create(c.name)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			return 0, err
		}
		if _, err := w.Write(data); err != nil {
			_ = zw.Close()
			_ = f.Close()
			return 0, err
		}
		count++
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		return 0, err
	}
	if err := f.Close(); err != nil {
		return 0, err
	}
	if count == 0 {
		_ = os.Remove(dstZip)
		return 0, fmt.Errorf("未找到可导出的配置或数据库文件")
	}
	return count, nil
}

// importBackupZip validates and restores config.json, evwatch.db, and
// tailg_strategy_points.json from srcZip.
func importBackupZip(srcZip, cfgPath, dbPath string) (int, error) {
	zr, err := zip.OpenReader(srcZip)
	if err != nil {
		return 0, fmt.Errorf("无法打开备份包: %w", err)
	}
	defer zr.Close()

	extracted := map[string][]byte{}
	for _, zf := range zr.File {
		base := filepath.Base(strings.ReplaceAll(zf.Name, `\`, "/"))
		switch base {
		case "config.json", "evwatch.db", "tailg_strategy_points.json":
			rc, err := zf.Open()
			if err != nil {
				return 0, err
			}
			// Guard against unexpectedly huge entries (>256 MB).
			data, err := io.ReadAll(io.LimitReader(rc, 256<<20))
			_ = rc.Close()
			if err != nil {
				return 0, err
			}
			if len(data) > 0 {
				extracted[base] = data
			}
		}
	}
	if len(extracted["config.json"]) == 0 && len(extracted["evwatch.db"]) == 0 {
		return 0, fmt.Errorf("备份包中未包含 config.json 或 evwatch.db")
	}
	if dbData, ok := extracted["evwatch.db"]; ok {
		if len(dbData) < len(sqliteMagic) || !bytes.Equal(dbData[:len(sqliteMagic)], sqliteMagic) {
			return 0, fmt.Errorf("evwatch.db 不是有效的 SQLite 数据库")
		}
	}

	dir := filepath.Dir(cfgPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return 0, err
	}
	if dbPath != "" {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
			return 0, err
		}
	}

	count := 0
	writeAtomic := func(target string, data []byte) error {
		tmp := target + ".import.tmp"
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return err
		}
		return os.Rename(tmp, target)
	}

	if b, ok := extracted["config.json"]; ok {
		if err := writeAtomic(cfgPath, b); err != nil {
			return count, err
		}
		count++
	}
	if b, ok := extracted["evwatch.db"]; ok && dbPath != "" {
		_ = os.Remove(dbPath + "-wal")
		_ = os.Remove(dbPath + "-shm")
		if err := writeAtomic(dbPath, b); err != nil {
			return count, err
		}
		count++
	}
	if b, ok := extracted["tailg_strategy_points.json"]; ok {
		if err := writeAtomic(filepath.Join(dir, "tailg_strategy_points.json"), b); err != nil {
			return count, err
		}
		count++
	}
	return count, nil
}

func (a *app) backupCard() {
	ui.Column().Style(cardStyle).Children(func() {
		ui.Text("数据备份与迁移（Mac / 手机互通）").Style(s.FontWeight(s.Bold))
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
			ui.Button("导出备份包 (.zip)").OnClick(func() {
				uc := ui.Current()
				a.backupNote.Set("正在打包配置与数据库…")
				go func() {
					name := "evwatch-backup-" + time.Now().Format("20060102-150405") + ".zip"
					tmp := filepath.Join(os.TempDir(), name)
					n, err := exportBackupZip(effectiveConfigPath(), store.DefaultPath(), tmp)
					if err != nil {
						uc.Post(func() { a.backupNote.Set("导出失败: " + err.Error()) })
						return
					}
					defer os.Remove(tmp)
					saved, err := mygo.Dialog.SaveCopy(tmp, name)
					uc.Post(func() {
						if err != nil {
							a.backupNote.Set("导出失败: " + err.Error())
							return
						}
						if saved == "" {
							a.backupNote.Set("已取消导出")
							return
						}
						a.backupNote.Set(fmt.Sprintf("已导出 %d 个文件 ✓（%s）", n, filepath.Base(saved)))
					})
				}()
			})
			ui.Button("导入备份包 (.zip)").OnClick(func() {
				uc := ui.Current()
				a.backupNote.Set("请选择要导入的 evwatch 备份包…")
				go func() {
					var filters []mygo.FileFilter
					if runtime.GOOS != "ios" && runtime.GOOS != "android" {
						filters = []mygo.FileFilter{{Name: "备份包", Extensions: []string{"zip"}}}
					}
					paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
						Title:   "选择 evwatch 备份包 (.zip)",
						Filters: filters,
					})
					if err != nil {
						uc.Post(func() { a.backupNote.Set("打开文件失败: " + err.Error()) })
						return
					}
					if len(paths) == 0 {
						uc.Post(func() { a.backupNote.Set("已取消导入") })
						return
					}
					n, err := importBackupZip(paths[0], effectiveConfigPath(), store.DefaultPath())
					if err != nil {
						uc.Post(func() { a.backupNote.Set("导入失败: " + err.Error()) })
						return
					}
					uc.Post(func() {
						cfg := loadSourcesConfig()
						a.rebuildBatteryDrafts(cfg)
						a.syncAccountDrafts(cfg)
						a.notifyOn.Set(cfg.Notify.LocalEnabled)
						a.autoPollOn.Set(cfg.Watch.AutoPollEnabled())
						if cfg.Watch.IOSKeepAliveMode == "audio" {
							a.iosKeepAliveMode.Set("audio")
						} else {
							a.iosKeepAliveMode.Set("location")
						}
						a.initPushRuleDrafts()
						a.snap.Set(loadSnapshot(a.root.Peek()))
						a.hist.Set(loadHistoryForBattery(a.root.Peek(), 24*time.Hour, 500, a.snap.Peek().XBatteryNo))
						a.refreshTgStrategyState()
						a.srcVersion.Set(a.srcVersion.Peek() + 1)
						a.backupNote.Set(fmt.Sprintf("已导入 %d 个文件并立即生效 ✓", n))
					})
				}()
			})
		})
		ui.Show(func() bool { return a.backupNote.Get() != "" }, func() {
			ui.Text(func() string { return a.backupNote.Get() }).Style(small)
		})
		ui.Text("打包 config.json、evwatch.db 与 tailg_strategy_points.json；可在 Mac 导出后通过隔空投送 / iCloud 云盘直接导入 iPhone 或 Android。").Style(small)
	})
}
