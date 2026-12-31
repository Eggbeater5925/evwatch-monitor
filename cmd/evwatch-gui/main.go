// evwatch 电巡 — 充电管理控制台.
//
// MyGo native UI: one Go program, no web page, drawn by the GPU.
// Data comes from SQLite (internal/store) and internal/core source clients.
//
//	go run .           # 开发运行
//	go test ./...      # 视图测试（不需要窗口）
package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"evwatch/internal/autostart"
	"evwatch/internal/config"
	"evwatch/internal/core"
	"evwatch/internal/ioskeepalive"
	"evwatch/internal/smscode"
	"evwatch/internal/source/sczx"
	"evwatch/internal/source/tailg"
	"evwatch/internal/update"
)

// 托盘图标是 macOS 模板图（黑字透明底，32×32）：IconIsTemplate 只看 alpha 通道，
// 不能拿带蓝底的 icon.png 当模板——那样整个圆角方块都会变成一块白方块。
//
//go:embed resources/tray.png
var trayIconData []byte

type app struct {
	tab               *ui.Signal[int]
	snap              *ui.Signal[snapshot]
	root              *ui.Signal[string]
	draft             *ui.Signal[string]
	note              *ui.Signal[string]
	busy              *ui.Signal[bool]
	liveNote          *ui.Signal[string]
	xBusy             *ui.Signal[bool]
	sBusy             *ui.Signal[bool]
	xFailCount        *ui.Signal[int]
	autoPollOn        *ui.Signal[bool]
	pollNote          *ui.Signal[string]
	pollIdleDraft     *ui.Signal[string]
	pollActiveDraft   *ui.Signal[string]
	pollSaveMsg       *ui.Signal[string]
	pnDingHook        *ui.Signal[string]
	pnDingSecret      *ui.Signal[string]
	pnWeComHook       *ui.Signal[string]
	pnBarkURL         *ui.Signal[string]
	pnDingNote        *ui.Signal[string]
	pnWeComNote       *ui.Signal[string]
	pnBarkNote        *ui.Signal[string]
	pnSaveNote        *ui.Signal[string]
	pnLowPct          *ui.Signal[string]
	pnMilestones      *ui.Signal[string]
	pnRuleStart       *ui.Signal[bool]
	pnRuleEnd         *ui.Signal[bool]
	pnRuleMile        *ui.Signal[bool]
	pnRuleLow         *ui.Signal[bool]
	pnRuleRide        *ui.Signal[bool]
	pnTgStart         *ui.Signal[bool]
	pnTgFull          *ui.Signal[bool]
	pnAllNote         *ui.Signal[string]
	upd               *ui.Signal[updateState]
	updAPIURL         string
	downloadDir       string
	updAutoDone       bool
	tgAutoStopOn      *ui.Signal[bool]
	tgAutoStopMin     *ui.Signal[string]
	tgAutoStopConfirm *ui.Signal[string]
	tgAutoNote        *ui.Signal[string]
	tgAutoStopMu      sync.Mutex
	tgAutoStopRun     bool
	xAutoStopMu       sync.Mutex
	xAutoStopRun      bool
	xAutoStop         *core.XiaohaAutoStopEngine
	billPushedMu      sync.Mutex
	billPushed        map[string]int64
	daemonMu          sync.Mutex
	daemonLastLogSeq  int
	liveMu            sync.Mutex
	liveWasXiaoha     bool
	liveWasTailg      bool
	widgetMu          sync.Mutex
	widgetSig         string
	liveFullUntil     time.Time
	xNote             *ui.Signal[string]
	win               *mygo.Window
	loginInfo         *ui.Signal[tailgLoginInfo]
	loginCode         *ui.Signal[string]
	loginBusy         *ui.Signal[bool]
	loginNote         *ui.Signal[string]
	notifyOn          *ui.Signal[bool]
	hist              *ui.Signal[[]historyPoint]
	histSel           *ui.Signal[int]
	cells             *ui.Signal[[]float64]
	limit             *ui.Signal[chargeLimit]
	gps               *ui.Signal[gpsPoint]
	limitDraft        *ui.Signal[string]
	extraBusy         *ui.Signal[bool]
	extraNote         *ui.Signal[string]
	privacyOn         *ui.Signal[bool]
	xDetail           *ui.Signal[string]
	srcDrafts         map[string]*batteryDraft
	srcAccDrafts      map[string]*ui.Signal[string]
	srcIDs            *ui.Signal[[]string]
	srcAccIDs         *ui.Signal[[]string]
	srcVersion        *ui.Signal[int]
	srcSelected       *ui.Signal[string]
	srcMsg            *ui.Signal[string]
	xTab              *ui.Signal[int]
	editingAcc        *ui.Signal[string]
	pileBattFilter    *ui.Signal[string]
	pileMultiNote     *ui.Signal[string]
	pileMultiResults  *ui.Signal[[]accountChargeResult]
	pileQueryBusy     *ui.Signal[bool]
	codeBroker        *smscode.Broker
	relayVer          *ui.Signal[int]
	relayNote         *ui.Signal[string]
	relayAutoOn       *ui.Signal[bool]
	relayEnabledOn    *ui.Signal[bool]
	relayMu           sync.Mutex
	relayCancel       context.CancelFunc
	relayBound        string
	relayFxInit       bool
	relayFxAutoInit   bool
	ntfyEnabledOn     *ui.Signal[bool]
	ntfyStatus        *ui.Signal[string]
	ntfyServerDraft   *ui.Signal[string]
	ntfyCancel        context.CancelFunc
	ntfyMu            sync.Mutex
	ntfyTestNote      *ui.Signal[string]
	ntfyTestCancel    context.CancelFunc
	smsStatus         *ui.Signal[string]
	smsOtpGuide       *ui.Signal[string]
	smsKeepTip        *ui.Signal[string]
	smsDeduper        *smscode.Deduper
	smsInboxPolling   bool
	smsOff            func()
	alerts            *core.AlertEngine
	logs              *ui.Signal[[]LogItem]
	logFilter         *ui.Signal[int]
	logMu             sync.Mutex
	logBuf            []LogItem
	logHost           *ui.Context
	nextLogSeq        int
	themeApplied      bool
	guideOpen         *ui.Signal[bool]
	guideReturnBanner *ui.Signal[bool]
	guidePermOS       *ui.Signal[string]
	hgEnabled         *ui.Signal[bool]
	hgMinSOC          *ui.Signal[string]
	hgPreMin          *ui.Signal[string]
	hgNote            *ui.Signal[string]
	mgEnabled         *ui.Signal[bool]
	mgMinSOC          *ui.Signal[string]
	mgMaxMinPct       *ui.Signal[string]
	guideNotifOK      *ui.Signal[bool]
	guideLocAlways    *ui.Signal[bool]
	guideBatteryOptOK *ui.Signal[bool]
	guideSmsNotifOK   *ui.Signal[bool]
	iosKeepAliveOn    *ui.Signal[bool]
	iosKeepAliveMode  *ui.Signal[string]
	iosKeepAliveNote  *ui.Signal[string]
	backupNote        *ui.Signal[string]
	drawerOpen        *ui.Signal[bool]
	unsavedWarn       *ui.Signal[string]
	pendingTab        int
	pendingGuide      bool
	svcNote           *ui.Signal[string]
	svcMsg            *ui.Signal[string]
	svcIsOn           *ui.Signal[bool]
	dashBattID        *ui.Signal[string]
	tgStrat           *tgStrategyDraft
	tgDash            *ui.Signal[tgDashSummary]
	tgSaveNote        *ui.Signal[string]
	smsReady          *ui.Signal[bool]
	size              ui.Reader[ui.Size]
	tabName           *ui.Signal[string]
	rideRecords       *ui.Signal[[]core.RideRecord]
	rideActive        *ui.Signal[core.RideState]
	rideFilter        *ui.Signal[int]
	rideBatteryFilter *ui.Signal[string]
	rideNote          *ui.Signal[string]
	tray              *mygo.Tray
	trayPanel         *mygo.Window
}

func newApp() *app {
	root := loadSavedRoot()
	if root == "" {
		root = appDataRoot()
	}
	_ = os.MkdirAll(filepath.Join(root, "config"), 0o755)
	_ = os.MkdirAll(filepath.Join(root, "data"), 0o755)
	first := loadSnapshot(root)
	if !first.OK {
		if cached, ok := loadSnapshotFromDB(); ok {
			first = cached
		} else {
			first = snapshot{}
		}
	}
	info := loadTailgLoginInfo(root)
	hist := loadHistoryForBattery(root, 24*time.Hour, 500, first.XBatteryNo)
	// GUI 与后台 daemon 共用配置目录下的 alerts_state.json（跨进程锁内重读），避免两边各推一遍
	alerts := core.NewAlertEngine(sharedAlertStatePath(), loadSourcesConfig().Watch.Milestones, loadSourcesConfig().Watch.LowPercent)
	a := &app{
		tab:             ui.NewSignal(0),
		snap:            ui.NewSignal(first),
		root:            ui.NewSignal(root),
		draft:           ui.NewSignal(root),
		note:            ui.NewSignal(""),
		busy:            ui.NewSignal(false),
		liveNote:        ui.NewSignal(""),
		xBusy:           ui.NewSignal(false),
		sBusy:           ui.NewSignal(false),
		xFailCount:      ui.NewSignal(0),
		autoPollOn:      ui.NewSignal(loadSourcesConfig().Watch.AutoPollEnabled()),
		pollNote:        ui.NewSignal("自适应轮询：启动准备中"),
		pollIdleDraft:   ui.NewSignal(strconv.Itoa(loadSourcesConfig().Watch.IntervalSec)),
		pollActiveDraft: ui.NewSignal(strconv.Itoa(loadSourcesConfig().Watch.IntervalActiveSec)),
		pollSaveMsg:     ui.NewSignal(""),
		pnDingHook:      ui.NewSignal(loadSourcesConfig().Notify.DingTalkWebhook),
		pnDingSecret:    ui.NewSignal(loadSourcesConfig().Notify.DingTalkSecret),
		pnWeComHook:     ui.NewSignal(loadSourcesConfig().Notify.WeComWebhook),
		pnBarkURL:       ui.NewSignal(loadSourcesConfig().Notify.BarkURL),
		pnDingNote:      ui.NewSignal(""),
		pnWeComNote:     ui.NewSignal(""),
		pnBarkNote:      ui.NewSignal(""),
		pnSaveNote:      ui.NewSignal(""),
		xNote:           ui.NewSignal(""),
		loginInfo:       ui.NewSignal(info),
		loginCode:       ui.NewSignal(""),
		loginBusy:       ui.NewSignal(false),
		loginNote:       ui.NewSignal(""),
		notifyOn:        ui.NewSignal(true),
		hist: ui.NewSignalFunc(hist, func(a, b []historyPoint) bool {
			if len(a) != len(b) {
				return false
			}
			for i := range a {
				if a[i] != b[i] {
					return false
				}
			}
			return true
		}),
		cells:      ui.NewSignalFunc([]float64(nil), func(a, b []float64) bool { return len(a) == len(b) }),
		limit:      ui.NewSignal(chargeLimit{}),
		gps:        ui.NewSignal(gpsPoint{}),
		limitDraft: ui.NewSignal(""),
		extraBusy:  ui.NewSignal(false),
		extraNote:  ui.NewSignal(""),
		privacyOn:  ui.NewSignal(true),
		xDetail:    ui.NewSignal(""),
		srcIDs: ui.NewSignalFunc([]string(nil), func(a, b []string) bool {
			return equalStrings(a, b)
		}),
		srcAccIDs: ui.NewSignalFunc([]string(nil), func(a, b []string) bool {
			return equalStrings(a, b)
		}),
		srcVersion:     ui.NewSignal(0),
		srcSelected:    ui.NewSignal(""),
		srcMsg:         ui.NewSignal(""),
		xTab:           ui.NewSignal(0),
		editingAcc:     ui.NewSignal(""),
		pileQueryBusy:  ui.NewSignal(false),
		pileBattFilter: ui.NewSignal(""),
		pileMultiNote:  ui.NewSignal(""),
		pileMultiResults: ui.NewSignalFunc([]accountChargeResult(nil), func(a, b []accountChargeResult) bool {
			if len(a) != len(b) {
				return false
			}
			for i := range a {
				if a[i] != b[i] {
					return false
				}
			}
			return true
		}),
		alerts:    alerts,
		logs:      ui.NewSignalFunc([]LogItem(nil), equalLogItems),
		logFilter: ui.NewSignal(0),
		tabName:   ui.NewSignal("仪表盘"),
	}
	initSrcCfg := loadSourcesConfig()
	a.notifyOn.Set(loadSourcesConfig().Notify.LocalEnabled)
	a.initPushRuleDrafts()
	initTailgAutoStopDrafts(a)
	a.upd = ui.NewSignal(updateState{StatusText: "尚未检查更新"})
	a.relayNote = ui.NewSignal("")
	a.initRelayBroker()
	a.rebuildBatteryDrafts(initSrcCfg)
	a.syncAccountDrafts(initSrcCfg)
	if first.XBatteryNo != "" {
		for _, d := range a.srcDrafts {
			if d.batteryNo.Peek() == "" {
				d.batteryNo.Set(first.XBatteryNo)
			}
		}
	}
	a.guideOpen = ui.NewSignal(false)
	a.guideReturnBanner = ui.NewSignal(false)
	a.drawerOpen = ui.NewSignal(false)
	a.unsavedWarn = ui.NewSignal("")
	a.pendingTab = -1
	a.svcNote = ui.NewSignal("")
	a.svcIsOn = ui.NewSignal(false)
	a.svcMsg = ui.NewSignal("")
	initKA := initSrcCfg.Watch.IOSKeepAliveMode
	if initKA != ioskeepalive.ModeAudio {
		initKA = ioskeepalive.ModeLocation
	}
	a.iosKeepAliveOn = ui.NewSignal(initSrcCfg.Watch.IOSKeepAlive)
	a.iosKeepAliveMode = ui.NewSignal(initKA)
	a.iosKeepAliveNote = ui.NewSignal("")
	a.backupNote = ui.NewSignal("")
	if runtime.GOOS == "ios" && initSrcCfg.Watch.IOSKeepAlive {
		go a.applyIOSKeepAlive(true, initKA, false)
	}
	a.dashBattID = ui.NewSignal(loadSourcesConfig().Str("ui", "dash_battery_id"))
	a.tgDash = ui.NewSignal(tgDashSummary{})
	a.tgSaveNote = ui.NewSignal("")
	a.tgStrat = newTgStrategyDraft()
	a.seedTailgHistoryOnce()
	a.refreshTgStrategyState()
	loginCenter.tgPhone.Set(loadSourcesConfig().Str("tailg", "mobile"))
	a.refreshServiceNote()
	a.histSel = ui.NewSignal(-1)
	a.smsReady = ui.NewSignal(false)
	a.rideRecords = ui.NewSignalFunc([]core.RideRecord(nil), equalRideRecords)
	a.rideActive = ui.NewSignal(core.RideState{})
	a.rideFilter = ui.NewSignal(0)
	a.rideBatteryFilter = ui.NewSignal("")
	a.rideNote = ui.NewSignal("")
	return a
}

var (
	pageStyle       = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(24), s.Gap(16))
	pageStyleNarrow = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Padding(12), s.Gap(10))
	titleStyle      = s.Of(s.FontSize(22), s.FontWeight(s.Bold))
	muted           = s.TextColor(s.Palette.TextMuted)
	small           = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	cardStyle       = s.Of(s.Padding(20), s.Gap(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(14))
	cardTitle       = s.Of(s.FontSize(15), s.FontWeight(s.Bold))
	matchText       = s.Of(s.FontSize(20), s.FontWeight(s.Bold), s.TextColor(s.Palette.Success))
	fieldLabel      = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
)

func chargeLabel(n int) string {
	switch n {
	case 1:
		return "充电中"
	case -1:
		return "已断电"
	default:
		return "未充电"
	}
}

var tabLabels = []string{"仪表盘", "骑行记录", "充电桩", "数据源", "电池扩展", "推送通知", "登录中心", "日志", "设置", "关于", "电流测算"}

func tabIndex(name string) int {
	for i, n := range tabLabels {
		if n == name {
			return i
		}
	}
	return 0
}

// selectTab switches the active page; blocks switching if the current page has unsaved changes.
func (a *app) selectTab(idx int) {
	if idx < 0 || idx >= len(tabLabels) {
		return
	}
	if a.tab != nil && idx != a.tab.Peek() && a.isCurrentTabDirty() {
		if a.drawerOpen != nil {
			a.drawerOpen.Set(false)
		}
		a.pendingTab = idx
		a.unsavedWarn.Set(fmt.Sprintf("当前「%s」有未保存的更改，请先「保存并应用」或「放弃」后再切换。", tabLabels[a.tab.Peek()]))
		return
	}
	a.selectTabForce(idx)
}

func (a *app) selectTabForce(idx int) {
	if idx < 0 || idx >= len(tabLabels) {
		return
	}
	a.pendingTab = -1
	a.pendingGuide = false
	a.unsavedWarn.Set("")
	a.guideOpen.Set(false)
	if a.drawerOpen != nil {
		a.drawerOpen.Set(false)
	}
	if tabLabels[idx] == "数据源" {
		c := loadSourcesConfig()
		a.rebuildBatteryDrafts(c)
		a.syncAccountDrafts(c)
	} else if tabLabels[idx] == "骑行记录" {
		a.refreshRideRecords()
	} else if tabLabels[idx] == "登录中心" {
		a.syncAccountDrafts(loadSourcesConfig())
	} else if tabLabels[idx] == "设置" {
		a.ensureHourGuardSignals()
		a.refreshPlatformSettingsStatus()
	} else if tabLabels[idx] == "电流测算" {
		feePlanner.ensureInit()
	}
	a.tab.Set(idx)
	a.tabName.Set(tabLabels[idx])
}

func (a *app) isNarrow() bool { return a.size != nil && a.size.Get().Width < 600 }

// view is the window: header, tabs, and the selected page.
// On a phone (<600 DIP) the header stacks and the tabs become a dropdown.
func (a *app) view() {
	if a.logHost == nil {
		a.logHost = ui.Current()
		a.logHost.Post(a.syncLogsOnMount)
	}
	a.size = ui.Current().Size()
	applyBrandTheme(a)
	ui.Show(func() bool { return a.guideOpen.Get() }, a.guideView, func() {
		ui.Show(func() bool { return a.isNarrow() }, a.mobileShell, a.desktopShell)
	})
}

// mobileShell：手机上顶部保留标题 + 脱敏/自动刷新开关，下面两行导航按钮直达 7 个页面。
func (a *app) mobileShell() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(0)).Children(func() {
		// 窄顶栏（约 50 DIP）：菜单按钮 + 当前页标题 + 脱敏开关 + 刷新图标，把屏幕留给内容
		ui.Row().Style(s.Width(s.Fill), s.Padding(6, 12), s.Gap(10), s.Align(s.Center), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
			mb := ui.Button("")
			mb.Label("打开导航菜单").Style(s.Width(36), s.Height(36), s.Padding(0), s.BorderWidth(0), s.Background(s.Transparent), s.Justify(s.Center), s.Align(s.Center)).OnClick(func() { a.drawerOpen.Set(true) })
			mb.Children(func() { ui.Icon(svgFor("menu")).Style(s.Width(22), s.Height(22)) })
			ui.Text(func() string { return tabLabels[a.tab.Get()] }).Style(s.FontSize(17), s.FontWeight(s.Bold))
			ui.Spacer()
			ui.Switch(a.privacyOn, "脱敏")
			rb := ui.Button("")
			rb.Label("刷新").Style(s.Width(36), s.Height(36), s.Padding(0), s.BorderWidth(0), s.Background(s.Transparent), s.Justify(s.Center), s.Align(s.Center)).OnClick(a.manualRefreshOnline)
			rb.Children(func() { ui.Icon(svgFor("refresh")).Style(s.Width(20), s.Height(20)) })
		})
		a.guideReturnBar()
		a.unsavedBar()
		ui.TabPanels(a.tab, a.dashboardView, a.rideView, a.pileView, a.sourcesView, a.batteryExtraView, a.pushNotifyView, a.loginCenterView, a.logView, a.settingsView, a.aboutView, a.feePlannerView).Style(s.Padding(12, 12, 0, 14))
		// 原生侧滑抽屉（支持手势滑关、点遮罩关闭）
		a.mobileDrawer(a.drawerOpen, 272, a.mobileDrawerContent)
	})
}

func (a *app) mobileDrawerContent() {
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(8), s.Padding(18, 14, 16, 16)).Children(func() {
		ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Padding(6, 4)).Children(func() {
			ui.Column().Style(s.Width(32), s.Height(32), s.Radius(8), s.Background(s.Palette.Accent), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
				ui.Icon(svgFor("batteryMark")).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.AccentText))
			})
			ui.Column().Style(s.Gap(2)).Children(func() {
				ui.Text("evwatch 电巡").Style(s.FontSize(16), s.FontWeight(s.Bold))
				ui.Text("充电管理控制台").Style(small)
			})
		})
		ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
			ui.Column().Style(s.Gap(3)).Children(func() {
				a.renderNavGroups(17)
			})
		})
		ui.Divider()
		gb := ui.Button("")
		gb.Label("新手引导").Style(sidebarItemStyle(false)).OnClick(func() { a.drawerOpen.Set(false); a.openGuide() })
		gb.Children(func() {
			ui.Icon(svgFor("compass")).Style(s.Width(16), s.Height(16))
			ui.Text("新手引导").Style(sidebarLabelStyle(false))
		})
		ui.Text("v" + update.CurrentVersion).Style(small)
	})
}

// desktopShell: a Lobe-style left rail (sidebar) replaces the old top tab row.
func (a *app) desktopShell() {
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Gap(0)).Children(func() {
		a.sidebarRail()
		ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Padding(0), s.Gap(0)).Children(func() {
			// 顶部细工具栏：左侧实时电量小胶囊，右侧脱敏/自动刷新/刷新，不再重复大标题
			ui.Row().Style(s.Width(s.Fill), s.Gap(12), s.Align(s.Center), s.Padding(10, 20), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Padding(4, 10), s.Radius(12), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border)).Children(func() {
					ui.Text(func() string {
						return a.topStatusText()
					}).Style(s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted)))
				})
				ui.Spacer()
				ui.Switch(a.privacyOn, "脱敏防截图")
				ui.Text("自适应轮询").Style(small)
				ui.Button("刷新").OnClick(a.manualRefreshOnline)
			})
			a.guideReturnBar()
			a.unsavedBar()
			ui.TabPanels(a.tab, a.dashboardView, a.rideView, a.pileView, a.sourcesView, a.batteryExtraView, a.pushNotifyView, a.loginCenterView, a.logView, a.settingsView, a.aboutView, a.feePlannerView).Style(s.Padding(20, 20, 18, 28))
		})
	})
}

// notifyVoltageChange shows a system notification when a refresh changes the voltage.

// refreshAllOnline refreshes both sources: the zero=empty first-run screen uses it.
func (a *app) refreshAllOnline() {
	a.refreshXiaohaOnline()
	a.refreshScxzOnline()
	a.refreshTailgOnline()
	a.queryDashPileOrders()
}

// refreshSelectedBMSOnline dispatches the configured BMS source for the
// selected dashboard battery. Tailg uses its voltage strategy instead.
func (a *app) refreshSelectedBMSOnline() {
	if b, ok := a.selectedDashBattery(); ok && b.Source == "sczx" {
		a.refreshScxzOnline()
		return
	}
	a.refreshXiaohaOnline()
}

func (a *app) capturePoster() func(func()) {
	if w := a.win; w != nil {
		return w.Update
	}
	c := ui.Current()
	return c.Post
}

// refreshXiaohaOnline calls the HelloBike (小哈智电) battery.status and
// battery.detail APIs from Go (AES-CBC + HMAC-SHA1 ported from hb_crypto.py).
func (a *app) refreshXiaohaOnline() {
	if a.xBusy.Get() {
		return
	}
	root := a.root.Get()
	no := ""
	if b, ok := a.selectedDashBattery(); ok && b.Source == "xiaoha" && b.BatteryNo != "" {
		no = b.BatteryNo
	} else {
		for _, b := range loadSourcesConfig().Batteries {
			if b.Source == "xiaoha" && strings.TrimSpace(b.BatteryNo) != "" {
				no = b.BatteryNo
				break
			}
		}
	}
	viewThis := a.viewingBattery("xiaoha", no)
	a.xBusy.Set(true)
	if viewThis {
		a.xNote.Set("正在请求小哈电池接口…")
	}
	post := a.capturePoster()
	go func() {
		if no == "" {
			if bs, e := fetchXiaohaBatteryList(context.Background(), root); e == nil && len(bs) > 0 {
				no = bs[0]
			}
		}
		v, err := fetchXiaohaLive(context.Background(), root, no)
		post(func() {
			a.xBusy.Set(false)
			if err != nil {
				a.xFailCount.Set(a.xFailCount.Peek() + 1)
				if viewThis {
					a.xNote.Set("在线刷新失败: " + err.Error())
				}
				a.logf("错误", "小哈在线刷新失败: "+err.Error())
				a.maybeAutoReloginXiaoha(err)
				for _, msg := range a.settleIdleRide() {
					a.logf("提醒", msg)
					a.pushAlert(msg)
				}
				return
			}
			a.xFailCount.Set(0)
			sn := a.snap.Get()
			sn.XSource = "xiaoha"
			sn.XStatusRaw = 0
			sn.XStatusText = ""
			sn.XOnline = false
			sn.XUploadUnix = 0
			sn.XBatteryID = 0
			sn.XBmsSn = ""
			sn.XProviderID = 0
			sn.XBmsType = 0
			// 切换电池后必须跟着当前小哈电池号走；只在为空时设置会把上一块
			// 闪充智行的 SN 留在这里，把小哈样本写进 sczx 的历史里。
			sn.XBatteryNo = no
			sn.XVolt = v.Volt
			sn.XCurrent = v.Current
			sn.XSOC = v.SOC
			sn.XChargeStat = v.ChargeStat
			sn.OK = sn.XVolt > 0 || sn.XSOC > 0
			if v.Remain != "" {
				sn.XRemain = v.Remain
			}
			if v.Endurance != "" {
				sn.XEndurance = v.Endurance
			}
			if v.Report != "" {
				sn.XReport = v.Report
			}
			recalc(&sn)
			saveSourceSnapshot(sn)
			a.pushAndroidBatteryWidget()
			if viewThis {
				a.snap.Set(sn)
				a.syncChargingLive(sn)
				saveSnapshotDB(sn)
				a.hist.Set(loadHistoryForBattery(root, 24*time.Hour, 500, sn.XBatteryNo))
				a.cells.Set(v.Cells)
				a.xDetail.Set(xiaohaDetailLine(v))
				a.xNote.Set(fmt.Sprintf("在线刷新成功: %.2f V", v.Volt))
			}
			a.logf("遥测状态", fmt.Sprintf("小哈 %s SOC %.0f%% %.2fV %.1fA %d串", sn.XBatteryNo, sn.XSOC, sn.XVolt, sn.XCurrent, len(v.Cells)))
			for _, msg := range a.evaluateAlerts(sn) {
				a.logf("提醒", msg)
				a.pushAlert(msg)
				if strings.HasPrefix(msg, "【电池已充满】") || (strings.HasPrefix(msg, "【电池充电结束】") && sn.XSOC >= 98) {
					a.pushFullChargeBillAsync(a.batteryAliasFor(sn.XBatteryNo))
				}
			}
			for _, msg := range a.evaluateRide(sn) {
				a.logf("提醒", msg)
				a.pushAlert(msg)
			}
			a.runXiaohaAutoStop(sn)
		})
	}()
}

// refreshScxzOnline fetches the 闪充智行 (sczx) battery snapshot. The selected
// Battery.BatteryNo is the SN; when empty core.SczxSnapshot resolves it
// (config fallback or the single bound battery from bind/list).
func (a *app) refreshScxzOnline() {
	if a.sBusy.Get() {
		return
	}
	if !core.New(loadSourcesConfig()).SczxConfigured() {
		return
	}
	root := a.root.Get()
	no := ""
	if b, ok := a.selectedDashBattery(); ok && b.Source == "sczx" {
		no = strings.TrimSpace(b.BatteryNo)
	}
	viewThis := a.viewingBattery("sczx", no)
	a.sBusy.Set(true)
	if viewThis {
		a.xNote.Set("正在请求闪充智行电池接口…")
	}
	post := a.capturePoster()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		app := core.New(loadSourcesConfig())
		v, err := app.SczxSnapshotFor(ctx, no)
		post(func() {
			a.sBusy.Set(false)
			if err != nil {
				a.xFailCount.Set(a.xFailCount.Peek() + 1)
				if viewThis {
					if errors.Is(err, sczx.ErrTokenInvalid) {
						a.xNote.Set("闪充智行 token 失效，请到「登录中心」重新填入")
					} else {
						a.xNote.Set("闪充智行在线刷新失败: " + err.Error())
					}
				}
				a.logf("错误", "闪充智行在线刷新失败: "+err.Error())
				a.maybeAutoReloginSczx(err)
				for _, msg := range a.settleIdleRide() {
					a.logf("提醒", msg)
					a.pushAlert(msg)
				}
				return
			}
			a.xFailCount.Set(0)
			sn := a.snap.Get()
			sn.XSource = "sczx"
			sn.XVolt = v.Voltage
			sn.XCurrent = v.Current
			sn.XSOC = v.SOC
			sn.XChargeStat = 0
			if v.Charging {
				sn.XChargeStat = 1
			}
			sn.XStatusRaw = v.Status
			sn.XStatusText = v.StatusText
			sn.XOnline = v.Online
			sn.XUploadUnix = 0
			if !v.UploadedAt.IsZero() {
				sn.XUploadUnix = v.UploadedAt.Unix()
			}
			sn.XBatteryNo = v.SN
			sn.XBatteryID = v.BatteryID
			sn.XBmsSn = v.BMSSN
			sn.XProviderID = v.ProviderID
			sn.XBmsType = v.BMSType
			sn.XRemain = v.Remain
			sn.XEndurance = ""
			if v.RangeKm > 0 {
				sn.XEndurance = fmt.Sprintf("%.0fkm", v.RangeKm)
			}
			sn.XReport = v.UploadTimeRaw
			sn.OK = sn.XVolt > 0 || sn.XSOC > 0
			recalc(&sn)
			saveSourceSnapshot(sn)
			dispStatus := sczxStatusLabel(v.Status, v.Current, v.StatusText)
			if viewThis {
				a.snap.Set(sn)
				a.syncChargingLive(sn)
				saveSnapshotDB(sn)
				a.hist.Set(loadHistoryForBattery(root, 24*time.Hour, 500, v.SN))
				a.cells.Set(v.Cells)
				a.xDetail.Set("")
				a.xNote.Set(fmt.Sprintf("在线刷新成功: %.2f V · %s", v.Voltage, dispStatus))
			}
			a.logf("遥测状态", fmt.Sprintf("闪充智行 %s SOC %.0f%% %.2fV %.2fA %s 更新于 %s",
				v.SN, v.SOC, v.Voltage, v.Current, dispStatus, v.UploadTimeRaw))
			if !v.Online {
				// 离线时不要误发「充电结束/充满」，也不要推进自动停桩。
				return
			}
			for _, msg := range a.evaluateAlerts(sn) {
				a.logf("提醒", msg)
				a.pushAlert(msg)
				if strings.HasPrefix(msg, "【电池已充满】") || (strings.HasPrefix(msg, "【电池充电结束】") && sn.XSOC >= 98) {
					a.pushFullChargeBillAsync(a.batteryAliasFor(sn.XBatteryNo))
				}
			}
			for _, msg := range a.evaluateRide(sn) {
				a.logf("提醒", msg)
				a.pushAlert(msg)
			}
			a.runXiaohaAutoStop(sn)
		})
	}()
}

// refreshTailgOnline asks the Tailg carStatus endpoint for the live voltage,
// off the main thread, and posts the result back with Context.Post.
func (a *app) refreshTailgOnline() {
	if a.busy.Get() {
		return
	}
	root := a.root.Get()
	a.busy.Set(true)
	a.liveNote.Set("正在请求台铃电池接口…")
	post := a.capturePoster()
	var targetCarID int64
	if b, ok := a.selectedDashBattery(); ok && b.Source == "tailg" {
		if id, e := strconv.ParseInt(strings.TrimSpace(b.BatteryNo), 10, 64); e == nil && id > 0 {
			targetCarID = id
		}
	}
	go func() {
		auth, err := tailgAuthorization(root)
		var v float64
		if err == nil {
			if targetCarID > 0 {
				v, err = tailg.FetchVoltageForCar(context.Background(), tailg.Credentials{Authorization: auth}, targetCarID)
			} else {
				v, err = fetchTailgVoltage(context.Background(), tailgBatteryURL, auth)
			}
		}
		post(func() {
			a.busy.Set(false)
			if err != nil {
				if isTailgOfflineErr(err) {
					a.liveNote.Set("台铃暂未上报电压（电池离线/休眠，登录正常）")
					a.logf("离线", "台铃在线查询："+err.Error())
				} else {
					a.liveNote.Set("在线刷新失败: " + err.Error())
					a.logf("错误", "台铃在线刷新失败: "+err.Error())
				}
				return
			}
			sn := a.snap.Get()
			sn.TVolt = v
			sn.TTime = time.Now().Format("2006-01-02 15:04:05")
			recalc(&sn)
			sn.OK = sn.XVolt > 0 || sn.XSOC > 0
			a.snap.Set(sn)
			saveSnapshotDB(sn)
			a.liveNote.Set(fmt.Sprintf("在线刷新成功: %.1f V", v))
			a.stepTailgAfterFetch(v)
			a.pushAndroidBatteryWidget()
			a.logf("遥测状态", fmt.Sprintf("台铃 %.2fV %s", v, a.tgDash.Peek().R.Label()))
		})
	}()
}

func (a *app) settingsView() {
	ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1)).Children(func() {
		ui.Column().Style(s.Gap(14), s.MaxWidth(680)).Children(func() {
			ui.Text("设置").Style(cardTitle)

			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("数据源登录状态").Style(s.FontWeight(s.Bold))
				ui.Text("凭证管理在「登录中心」，这里只看是否已配置。").Style(small)
				for _, item := range [][3]string{
					{"xiaoha", "token", "小哈智电"}, {"tailg", "authorization", "台铃 TAILG"},
					{"sczx", "token", "闪充智行"},
					{"tower", "authorization", "中国铁塔"}, {"pile", "token", "麦希充"}, {"huiming", "token", "荟铭"},
					{"chargeland", "token", "充电啦"}, {"lfcharge", "user_id", "雷风"},
				} {
					it := item
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(it[2]).Style(s.FontSize(14))
						ui.Spacer()
						ui.Text(func() string {
							_ = loginCenter.note.Get()
							_ = a.srcVersion.Get()
							if loadSourcesConfig().Str(it[0], it[1]) != "" {
								return "已配置"
							}
							return "未配置"
						}).Style(muted)
					})
				}
				ui.Text(func() string { return "配置文件：" + config.DefaultPath() }).Style(small)
			})

			if runtime.GOOS == "ios" {
				ui.Column().Style(cardStyle).Children(func() {
					ui.Text("iOS 小组件显示哪块电池").Style(s.FontWeight(s.Bold))
					ui.Text("桌面小号 / 锁屏小组件跟随这里的选择；中号始终展示全部电池。").Style(small)
					ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
						c := loadSourcesConfig()
						curID := strings.TrimSpace(c.Str("ui", "ios_widget_battery_id"))
						ui.PrimaryButton("跟随仪表盘").OnClick(func() {
							c := loadSourcesConfig()
							c.Src("ui")["ios_widget_battery_id"] = ""
							_ = c.Save(effectiveConfigPath())
							a.pushAndroidBatteryWidget()
						})
						for _, b := range c.Batteries {
							bb := b
							label := bb.Name
							if label == "" {
								label = trayPanelSourceName(bb.Source)
							}
							ui.Button(label).OnClick(func() {
								c := loadSourcesConfig()
								c.Src("ui")["ios_widget_battery_id"] = bb.ID
								_ = c.Save(effectiveConfigPath())
								a.pushAndroidBatteryWidget()
							})
						}
						_ = curID
					})
				})
			}

			if runtime.GOOS == "android" {
				ui.Column().Style(cardStyle).Children(func() {
					ui.Text("桌面小组件").Style(s.FontWeight(s.Bold))
					ui.Text("长按桌面添加「电池状态 · 宽卡片」或「小卡片」，点按卡片直达对应电池。").Style(small)
				})
			}

			ui.Column().Style(cardStyle).Children(func() {
				ui.Text("偏好设置").Style(s.FontWeight(s.Bold))
				ui.Switch(a.privacyOn, "脱敏防截图（隐藏电池编号/手机号/token）")
				ui.Switch(a.autoPollOn, "自动轮询").OnChange(func() {
					a.toggleAutoPoll()
				})
				ui.Text(a.pollNote).Style(s.FontSize(13))
				ui.Row().Style(s.Gap(10), s.Align(s.End), s.Wrap(true)).Children(func() {
					ui.Column().Style(s.Gap(4), s.Width(170)).Children(func() {
						ui.Text("平时未充电（秒）").Style(fieldLabel)
						ui.TextInput(a.pollIdleDraft).Label("静默轮询间隔秒数").Placeholder("60").Style(s.Width(s.Fill))
					})
					ui.Column().Style(s.Gap(4), s.Width(185)).Children(func() {
						ui.Text("充电时（秒，0=自动）").Style(fieldLabel)
						ui.TextInput(a.pollActiveDraft).Label("充电活跃间隔秒数，填0自动").Placeholder("0=自动30秒").Style(s.Width(s.Fill))
					})
					ui.Button("保存轮询设置").OnClick(a.savePollSettings)
				})
				ui.Show(func() bool { return a.pollSaveMsg.Get() != "" }, func() {
					ui.Text(func() string { return a.pollSaveMsg.Get() }).Style(small)
				})
				if runtime.GOOS == "darwin" {
					ui.Divider()
					ui.Text("后台自启与服务模式").Style(s.FontWeight(s.Bold))
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Button(func() string {
							_ = a.note.Get()
							if autostart.GUIInstalled() {
								return "登录后自启（打开界面）：已开启（点击关闭）"
							}
							return "登录后自启（打开界面）：未开启（点击开启）"
						}).OnClick(a.toggleAutostart)
						ui.Text(a.note).Style(small)
					})
					ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
						ui.Button(func() string {
							_ = a.svcNote.Get()
							if autostart.ServiceInstalled() {
								return "服务模式（登录前运行）：已开启（点击关闭）"
							}
							return "服务模式（登录前运行）：未开启（点击开启）"
						}).OnClick(func() { a.toggleSystemService(ui.Current()) })
					})
					ui.Text(a.svcNote).Style(small)
					ui.Text(a.svcMsg).Style(small)
				} else if runtime.GOOS == "windows" {
					ui.Divider()
					ui.Text("开机/登录自启（Windows）").Style(s.FontWeight(s.Bold))
					ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Button(func() string {
							_ = a.note.Get()
							if autostart.GUIInstalled() {
								return "登录后自启（打开界面）：已开启（点击关闭）"
							}
							return "登录后自启（打开界面）：未开启（点击开启）"
						}).OnClick(a.toggleAutostart)
						ui.Text(func() string { return a.note.Get() }).Style(small)
					})
					ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Button(func() string {
							if a.svcIsOn.Get() {
								return "后台守护自启（无窗口运行）：已开启（点击关闭）"
							}
							return "后台守护自启（无窗口运行）：未开启（点击开启）"
						}).OnClick(func() { a.toggleSystemService(ui.Current()) })
						ui.Text(func() string { return a.svcNote.Get() }).Style(small)
					})
				} else if runtime.GOOS == "ios" {
					ui.Divider()
					ui.Text("后台常驻保活（iOS 自签）").Style(s.FontWeight(s.Bold))
					ui.Row().Style(s.Gap(10), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Button(func() string {
							if a.iosKeepAliveOn.Get() {
								return "后台保活：已开启（点击关闭）"
							}
							return "后台保活：未开启（点击开启）"
						}).OnClick(func() {
							want := !a.iosKeepAliveOn.Peek()
							mode := a.iosKeepAliveMode.Peek()
							go a.applyIOSKeepAlive(want, mode, true)
						})
						ui.Button(func() string {
							if a.iosKeepAliveMode.Get() == ioskeepalive.ModeAudio {
								return "保活方式：静音音频（点击切定位）"
							}
							return "保活方式：低功耗定位（点击切静音音频）"
						}).OnClick(func() {
							next := ioskeepalive.ModeAudio
							if a.iosKeepAliveMode.Peek() == ioskeepalive.ModeAudio {
								next = ioskeepalive.ModeLocation
							}
							a.iosKeepAliveMode.Set(next)
							if a.iosKeepAliveOn.Peek() {
								go a.applyIOSKeepAlive(true, next, true)
							} else {
								c := loadSourcesConfig()
								c.Watch.IOSKeepAliveMode = next
								_ = c.Save(effectiveConfigPath())
								if next == ioskeepalive.ModeAudio {
									a.iosKeepAliveNote.Set("已切换为混音静音音频保活（零状态栏图标占用）")
								} else {
									a.iosKeepAliveNote.Set("已切换为 3km 低功耗定位保活（建议系统设置选「始终」）")
								}
							}
						})
						ui.Button("系统定位设置").OnClick(func() {
							go func() { _ = ioskeepalive.OpenSettings(context.Background()) }()
						})
					})
					ui.Show(func() bool { return a.iosKeepAliveNote.Get() != "" }, func() {
						ui.Text(func() string { return a.iosKeepAliveNote.Get() }).Style(small)
					})
				}

				ui.Text(func() string {
					c := loadSourcesConfig()
					return fmt.Sprintf("后台监控参数：每 %ds 检查 · 低电提醒 %d%% · 里程碑 %v", c.Watch.IntervalSec, c.Watch.LowPercent, c.Watch.Milestones)
				}).Style(small)
			})

			a.hourGuardCard()
			a.backupCard()
			a.relaySettingsPanel()
		})
	})
}

func (a *app) toggleAutoPoll() {
	on := a.autoPollOn.Peek()
	c := loadSourcesConfig()
	c.Watch.AutoPoll = &on
	if err := c.Save(effectiveConfigPath()); err != nil {
		a.pollSaveMsg.Set("保存轮询总开关失败: " + err.Error())
		return
	}
	if on {
		pol := core.PollPolicyFromConfig(c.Watch)
		a.pollNote.Set(pol.ModeText("idle", pol.IdleSec))
		a.pollSaveMsg.Set("已开启自动轮询")
	} else {
		a.pollNote.Set("自动轮询已关闭（仅手动点击「刷新」时请求接口）")
		a.pollSaveMsg.Set("已关闭自动轮询（多端并发时推荐只留一台设备开启）")
	}
}

func (a *app) savePollSettings() {
	idle, err1 := strconv.Atoi(strings.TrimSpace(a.pollIdleDraft.Peek()))
	if err1 != nil || idle < 15 {
		a.pollSaveMsg.Set("静默间隔需 ≥15 秒（建议 60~180 秒）")
		return
	}
	active, err2 := strconv.Atoi(strings.TrimSpace(a.pollActiveDraft.Peek()))
	if err2 != nil || active < 0 {
		a.pollSaveMsg.Set("活跃间隔填数字秒数（0 表示自动取静默/3，最低 30 秒）")
		return
	}
	c := loadSourcesConfig()
	c.Watch.IntervalSec = idle
	c.Watch.IntervalActiveSec = active
	if err := c.Save(effectiveConfigPath()); err != nil {
		a.pollSaveMsg.Set("保存失败: " + err.Error())
		return
	}
	pol := core.PollPolicyFromConfig(c.Watch)
	a.pollNote.Set(pol.ModeText("idle", pol.IdleSec))
	a.pollSaveMsg.Set(fmt.Sprintf("已保存：静默 %ds / 活跃 %ds（下一轮自动生效）", pol.IdleSec, pol.ActiveSec))
}

func (a *app) toggleAutostart() {
	if runtime.GOOS == "darwin" {
		// macOS 顺手清理旧的历史误装 agent（Windows 下绝不调用，否则会把后台 daemon 自启任务删掉）
		_ = autostart.Uninstall()
	}
	if autostart.GUIInstalled() {
		if err := autostart.UninstallGUI(); err != nil {
			a.note.Set("关闭自启失败: " + err.Error())
			return
		}
		a.note.Set("已关闭登录后界面自启")
		return
	}
	exe, err := os.Executable()
	if err != nil {
		a.note.Set("找不到程序路径: " + err.Error())
		return
	}
	if _, err := autostart.InstallGUI(exe); err != nil {
		a.note.Set("开启自启失败: " + err.Error())
		return
	}
	if runtime.GOOS == "windows" {
		a.note.Set("已开启登录后界面自启（下次登录自动打开，位置：" + exe + "）")
	} else {
		a.note.Set("已开启登录后界面自启（重开界面即生效）")
	}
}
func (a *app) reload() {
	root := strings.TrimSpace(a.root.Get())
	a.snap.Set(loadSnapshot(root))
	a.hist.Set(loadHistoryForBattery(root, 24*time.Hour, 500, a.snap.Peek().XBatteryNo))
	a.note.Set("已重新读取 " + time.Now().Format("15:04:05"))
}

func (a *app) applyRoot() {
	r := strings.TrimSpace(a.draft.Get())
	if r == "" {
		a.note.Set("数据目录不能为空")
		return
	}
	if err := saveRoot(r); err != nil {
		a.note.Set("保存设置失败：" + err.Error())
	} else {
		a.note.Set("已保存数据目录")
	}
	a.root.Set(r)
	a.snap.Set(loadSnapshot(r))
	a.hist.Set(loadHistoryForBattery(r, 24*time.Hour, 500, a.snap.Peek().XBatteryNo))
}

// --- settings: a tiny JSON file under the user config dir ---

func settingsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "evwatch-gui", "settings.json")
}

func loadSavedRoot() string {
	p := settingsPath()
	if p == "" {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	// keep it dependency-free: {"root":"..."}
	s := string(b)
	const key = `"root"`
	i := strings.Index(s, key)
	if i < 0 {
		return ""
	}
	rest := s[i+len(key):]
	if j := strings.Index(rest, ":"); j >= 0 {
		rest = rest[j+1:]
	}
	return strings.Trim(strings.TrimSpace(rest), `"{} `)
}

func saveRoot(root string) error {
	p := settingsPath()
	if p == "" {
		return fmt.Errorf("找不到用户配置目录")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, []byte(fmt.Sprintf("{\"root\":%q}\n", root)), 0o644)
}

// autoLoop ticks every 30s. The toggle switch is a signal; window.Update is
// the safe way for a goroutine to read it and change UI state.
// autoLoop 自动刷新常开（无开关）：每 15 秒刷新电池 BMS 与绑定平台订单，并监听充电状态变化推送。
func (a *app) hasActivePileOrder() bool {
	for _, r := range a.pileMultiResults.Peek() {
		if r.Active {
			return true
		}
	}
	return false
}

// autoLoop 自适应轮询（常开，无开关，还原旧 battery_watch.py 策略）：
//
//	静默（未充电且 |电流|≤0.05A）低频拉电池，充电/有电流切活跃档；
//	桩侧订单独立按 60s(活跃)/120s(空闲) 节流，不跟着电池每次空刷；
//	连续失败 ≥3 次退避 15 分钟。
func (a *app) autoLoop() {
	lastPile := time.Time{}
	lastMode := ""
	var backoffGate core.BackoffGate
	timer := time.NewTimer(5 * time.Second) // 启动 5 秒后拉第一轮
	defer timer.Stop()
	for {
		<-timer.C
		pol := core.PollPolicyFromConfig(loadSourcesConfig().Watch)
		if cl := a.discoverDaemon(); cl != nil && a.syncFromDaemon(cl) {
			st := a.snap.Peek()
			pileActive := pol.IsBatteryActive(st.XChargeStat, st.XCurrent) || a.hasActivePileOrder()
			if w := a.win; w != nil && !a.pileQueryBusy.Peek() && time.Since(lastPile) >= time.Duration(pol.PileInterval(pileActive))*time.Second {
				w.Update(func() { a.queryDashPileOrders() })
				lastPile = time.Now()
			}
			timer.Reset(10 * time.Second)
			continue
		}
		st := a.snap.Peek()
		fails := a.xFailCount.Peek()
		nextSec, mode := pol.NextDelay(st.XChargeStat, st.XCurrent, fails)
		// mode==backoff 不是「从此不再请求」：睡满退避后要放行一次探测请求，
		// 否则 xFailCount 永远清不掉，会永久卡在 backoff（见 2026-12-29 轮询退避卡死诊断）。
		allowBattery := backoffGate.Allow(mode)

		w := a.win
		if w != nil {
			w.Update(func() {
				if !a.autoPollOn.Peek() {
					if lastMode != "paused" {
						lastMode = "paused"
						a.pollNote.Set("自动轮询已关闭（仅手动点击「刷新」时请求接口）")
					}
					return
				}
				if lastMode != mode {
					lastMode = mode
					msg := pol.ModeText(mode, nextSec)
					a.pollNote.Set(msg)
					a.logf("信息", "轮询切换："+msg)
				} else {
					a.pollNote.Set(pol.ModeText(mode, nextSec))
				}
				if allowBattery {
					if !a.xBusy.Peek() {
						a.refreshXiaohaOnline()
					}
					if !a.sBusy.Peek() {
						a.refreshScxzOnline()
					}
				}
				// 从共享状态文件同步后台守护进程最新的策略读数到界面
				a.refreshTgStrategyState()
				if allowBattery && !a.busy.Peek() {
					cNow := loadSourcesConfig()
					sc := core.TgStrategyFromConfig(cNow)
					gateSec := sc.IntervalSec
					if core.TgAutoStopFromConfig(cNow).Enabled && gateSec > 60 {
						gateSec = 60
					}
					_, _, lastTS, hasPts := core.LastTailgStrategyState(a.tgConfigDir(), sc)
					if cNow.Str("tailg", "authorization") != "" && (!hasPts || float64(time.Now().Unix())-lastTS >= float64(gateSec)) {
						a.refreshTailgOnline()
					}
				}
				pileActive := pol.IsBatteryActive(st.XChargeStat, st.XCurrent) || a.hasActivePileOrder()
				if !a.pileQueryBusy.Peek() && time.Since(lastPile) >= time.Duration(pol.PileInterval(pileActive))*time.Second {
					a.queryDashPileOrders()
					lastPile = time.Now()
				}
			})
		}
		timer.Reset(time.Duration(nextSec) * time.Second)
	}
}

func newMainWindow(a *app) *mygo.Window {
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:     "evwatch 电巡",
		Width:     980,
		Height:    720,
		MinWidth:  760,
		MinHeight: 560,
		StateKey:  "main",
		Content:   ui.View(a.view),
	})
	w.OnClose(func(e *mygo.CloseEvent) {
		if e.Quitting {
			return // App.Quit / 托盘「退出」：正常放行，否则退出会被上面的 PreventDefault 取消
		}
		e.PreventDefault()
		w.Hide()
		mygo.App.Dock.Hide()
	})
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		w.OnFocus(func() {
			if a.guideOpen.Peek() {
				a.refreshGuidePermissions()
			}
		})
		w.OnShow(func() {
			if a.guideOpen.Peek() {
				a.refreshGuidePermissions()
			}
		})
	}
	return w
}

func (a *app) showWindow() {
	mygo.App.Dock.Show()
	if a.win == nil || a.win.IsDestroyed() {
		a.win = newMainWindow(a)
	}
	a.win.Show()
}

func main() {
	unlock, ok := acquireGUILock()
	if !ok {
		// 已有另一个 evwatch 图形界面在运行，直接退出避免双开窗口
		return
	}
	defer unlock()
	a := newApp()
	app := mygo.App
	app.OnOpenURL(func(rawURL string) {
		a.handleOpenURL(rawURL)
	})
	app.WhenReady(func() {
		a.win = newMainWindow(a)
		a.startPlatformRelay()
		go a.autoLoop()

		// 托盘：单击图标展开快捷面板（macOS NSPopover），右键仍弹原生菜单。
		a.initTray()
		go a.syncSystemServiceIfNeeded()
	})
	app.OnWindowAllClosed(func() {})
	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *app) handleOpenURL(rawURL string) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "evwatch" {
		return
	}
	if u.Host != "battery" {
		return
	}
	id := strings.TrimSpace(u.Query().Get("id"))
	if id == "" {
		return
	}
	apply := func() {
		c := loadSourcesConfig()
		var target config.Battery
		found := false
		for _, b := range c.Batteries {
			if b.ID == id {
				target = b
				found = true
				break
			}
		}
		if !found {
			for _, b := range c.Batteries {
				if b.Source == id {
					target = b
					found = true
					break
				}
			}
		}
		if !found {
			return
		}
		a.tab.Set(0)
		a.selectDashBattery(target)
	}
	if w := a.win; w != nil {
		w.Update(apply)
	} else {
		apply()
	}
}

// manualRefreshOnline 顶栏「刷新」：若本机后台服务在线则通知其立即执行一轮采集并同步结果，
// 否则清零退避计数并在本地直接联网拉取电量与桩侧订单。
func (a *app) manualRefreshOnline() {
	a.xFailCount.Set(0)
	a.pileMultiNote.Set("手动刷新中…")
	if cl := a.discoverDaemon(); cl != nil {
		a.xNote.Set("已通知后台服务立即刷新…")
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
			_, err := cl.Refresh(ctx)
			cancel()
			if err != nil {
				if w := a.win; w != nil {
					w.Update(func() { a.refreshAllOnline() })
				}
				return
			}
			if !a.syncFromDaemon(cl) {
				// 旧版 daemon 不支持 sczx 时上面的调用返回 false，改由本地轮询。
				if w := a.win; w != nil {
					w.Update(func() {
						a.refreshSelectedBMSOnline()
						a.queryDashPileOrders()
					})
				} else {
					a.refreshSelectedBMSOnline()
					a.queryDashPileOrders()
				}
				return
			}
			if w := a.win; w != nil {
				w.Update(func() { a.queryDashPileOrders() })
			}
		}()
		return
	}
	a.refreshAllOnline()
}

func (a *app) applyIOSKeepAlive(enable bool, mode string, saveCfg bool) {
	if mode != ioskeepalive.ModeAudio {
		mode = ioskeepalive.ModeLocation
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var (
		st  ioskeepalive.Status
		err error
	)
	if enable {
		st, err = ioskeepalive.Start(ctx, mode)
	} else {
		st, err = ioskeepalive.Stop(ctx)
	}
	updateUI := func(fn func()) {
		if a.win != nil {
			a.win.Update(fn)
			return
		}
		fn()
	}
	if err != nil {
		updateUI(func() {
			a.iosKeepAliveNote.Set("后台保活操作失败: " + err.Error())
		})
		return
	}
	if saveCfg {
		c := loadSourcesConfig()
		c.Watch.IOSKeepAlive = st.Active
		c.Watch.IOSKeepAliveMode = mode
		_ = c.Save(effectiveConfigPath())
	}
	var note string
	switch {
	case !enable:
		note = "后台保活已关闭（切后台后系统将按默认策略挂起进程）"
	case st.Active && st.Mode == ioskeepalive.ModeAudio:
		note = "混音静音音频保活运行中 ✓（状态栏/灵动岛零图标占用）"
	case st.Active && st.Always:
		note = "低功耗定位保活运行中 ✓（权限：始终允许，已隐藏灵动岛蓝标）"
	case st.Active:
		note = "低功耗定位保活运行中（当前为「使用期间」，系统仍会显示蓝标；改「始终」或切「静音音频」可消除）"
	case st.Status == "denied" || st.Status == "restricted":
		note = "定位权限被拒绝；可点「系统定位设置」授权，或切换为「静音音频」保活"
	default:
		note = "后台保活未激活（状态：" + st.Status + "）"
	}
	updateUI(func() {
		a.iosKeepAliveOn.Set(st.Active)
		a.iosKeepAliveNote.Set(note)
	})
}
