package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

type DesktopInput struct {
	Value bool `json:"value"`
}
type DesktopReply struct {
	Mode              string  `json:"mode,omitempty"`
	ProfessionalScale float64 `json:"professionalScale,omitempty"`
	Role              string  `json:"role"`
}

type usagePatch struct {
	ActiveSubscriptionID string                      `json:"activeSubscriptionId"`
	SubscriptionTraffic  *biz.PersistentTrafficStats `json:"subscriptionTraffic,omitempty"`
	Traffic              biz.PersistentTrafficStats  `json:"traffic"`
	Runtime              biz.RuntimeStats            `json:"runtime"`
}

var SnapshotChanged = mygo.NewEvent[uint64]("youyu:changed")
var UsageUpdated = mygo.NewEvent[usagePatch]("youyu:usage")
var ShortcutTriggered = mygo.NewEvent[string]("youyu:shortcut")

const trayClickDebounce = 260 * time.Millisecond

type desktopRequest struct {
	ctx    context.Context
	fn     func() (DesktopReply, error)
	result chan desktopResult
}
type desktopResult struct {
	reply DesktopReply
	err   error
}
type stateStep struct {
	state string
	until time.Time
}

// Desktop serializes native actions on its worker, never holding a mutex across
// synchronous UI calls. Native event handlers enqueue asynchronously so the UI
// thread stays free to service those calls.
type Desktop struct {
	rolesMu              sync.RWMutex
	main                 *mygo.Window
	pet                  *petWindow
	petSettings          biz.PetSettings
	petPreference        biz.PetPreferences
	petTemporary         bool
	petEvents            chan petInput
	petPointer           chan petInput
	roles                map[*mygo.Window]string
	requests             chan desktopRequest
	stop                 chan struct{}
	done                 chan struct{}
	stopping             atomic.Bool
	tray                 *mygo.Tray
	menu                 *mygo.Menu
	renderedTray         traySnapshotView
	trayDisplay          menuBarDisplay
	trayIconState        uint8 // 0=unset, 1=disconnected, 2=connected
	trayIconSize         int
	trayRates            biz.RuntimeStats
	trayTooltip          string
	lastTrayClick        time.Time
	pendingTray          atomic.Pointer[trayRefresh]
	trayRefresh          chan struct{}
	autoConnectOnce      sync.Once
	importNodeViewOnce   sync.Once
	screenLocked         bool
	openedAtLogin        bool
	changingLogin        atomic.Bool
	loginEnabled         atomic.Bool
	initialLogin         <-chan struct{}
	loginReadMu          sync.Mutex
	loginRead            func() bool
	state                string
	drag                 *dragStart
	hit                  mygo.Rectangle
	ignoring             bool
	petVisible           bool
	petReady             bool
	petSyncMu            sync.Mutex
	petSyncWanted        bool
	petSyncDirty         bool
	petSyncRunning       bool
	openPetWindowFn      func(*Desktop) *petWindow
	fullscreen           fullscreenGuard
	petBounds            mygo.Rectangle
	petDisplay           mygo.Display
	steps                []stateStep
	dockSince, nextBlink time.Time
	dockSide             string
	drop                 *petDrop
	mainTheme            string
	mainMetrics          metrics
	advancedBounds       mygo.Rectangle
	lastMainBounds       mygo.Rectangle
	lastMainDisplay      desktopScreen
	mode                 string
	frame                *frameMotion
	mainReady            bool
	pendingSnapshot      *uint64
	mainShowPending      bool
	mainPassive          bool
	mainProbe            *time.Timer
	mainLoadExpired      bool
	lastMainRecovery     time.Time
	settingsPending      bool
	shortcutPending      string
	mainHibernateAt      time.Time
	mainCloseAt          atomic.Pointer[time.Time]
	freshWebViewProfile  bool
	mainGen              uint64
	hibernateArmed       atomic.Bool
}

func (d *Desktop) roleOf(w *mygo.Window) string {
	if w == nil {
		return ""
	}
	d.rolesMu.RLock()
	role := d.roles[w]
	d.rolesMu.RUnlock()
	return role
}

func (d *Desktop) isMainWindow(w *mygo.Window) bool {
	if w == nil {
		return false
	}
	d.rolesMu.RLock()
	ok := d.main != nil && w == d.main
	d.rolesMu.RUnlock()
	return ok
}

func (d *Desktop) mainWindow() *mygo.Window {
	d.rolesMu.RLock()
	w := d.main
	d.rolesMu.RUnlock()
	return w
}

func (d *Desktop) petWindow() *petWindow {
	d.rolesMu.RLock()
	w := d.pet
	d.rolesMu.RUnlock()
	return w
}

func (d *Desktop) setWindowRole(w *mygo.Window, role string) {
	d.rolesMu.Lock()
	if d.roles == nil {
		d.roles = make(map[*mygo.Window]string)
	}
	d.roles[w] = role
	if role == "main" {
		d.main = w
	}
	d.rolesMu.Unlock()
}

func (d *Desktop) clearWindowRole(w *mygo.Window, role string) {
	if w == nil {
		return
	}
	d.rolesMu.Lock()
	delete(d.roles, w)
	if role == "main" && d.main == w {
		d.main = nil
	}
	d.rolesMu.Unlock()
}

func (d *Desktop) lazyAuxiliaryAtStartup() bool {
	return !verifyWindow
}

func (d *Desktop) canHibernateWindows() bool {
	return d.lazyAuxiliaryAtStartup() || d.hibernateArmed.Load()
}

func (d *Desktop) hibernateGrace() time.Duration {
	if raw := os.Getenv("YOUYU_MAIN_HIBERNATE_MS"); d.hibernateArmed.Load() && raw != "" {
		if ms, err := strconv.Atoi(raw); err == nil && ms >= 50 && ms <= 300000 {
			return time.Duration(ms) * time.Millisecond
		}
	}
	return 1500 * time.Millisecond
}

func allowedDesktop(role, op string) bool {
	switch op {
	case "role", "mainReady", "hideMain":
		return role == "main"
	}
	return false
}

func (d *Desktop) Invoke(ctx context.Context, op string, input DesktopInput) (DesktopReply, error) {
	w := mygo.CallerWindow(ctx)
	role := d.roleOf(w)
	if w == nil || w.Page() == nil || mygo.CallerPage(ctx) != w.Page() || !allowedDesktop(role, op) {
		return DesktopReply{}, fmt.Errorf("desktop permission denied: %s for %s", op, role)
	}
	return d.perform(ctx, func() (DesktopReply, error) {
		if op == "mainReady" && d.main == w {
			d.rendererReady(input.Value)
		} else if op == "hideMain" && d.main == w {
			d.closeOrHideMainLocked()
		}
		reply := DesktopReply{Role: role}
		if role == "main" {
			reply.Mode, reply.ProfessionalScale = d.mode, d.mainMetrics.ZoomFactor
		}
		return reply, nil
	})
}

func (d *Desktop) perform(ctx context.Context, fn func() (DesktopReply, error)) (DesktopReply, error) {
	req := desktopRequest{ctx, fn, make(chan desktopResult, 1)}
	select {
	case d.requests <- req:
	case <-ctx.Done():
		return DesktopReply{}, ctx.Err()
	case <-d.stop:
		return DesktopReply{}, errors.New("desktop stopped")
	}
	select {
	case result := <-req.result:
		return result.reply, result.err
	case <-ctx.Done():
		return DesktopReply{}, ctx.Err()
	case <-d.stop:
		return DesktopReply{}, errors.New("desktop stopped")
	}
}
func (d *Desktop) action(fn func()) {
	if d.requests == nil || d.stopping.Load() {
		return
	}
	go func() {
		_, err := d.perform(context.Background(), func() (DesktopReply, error) { fn(); return DesktopReply{}, nil })
		if err != nil && !d.stopping.Load() {
			log.Printf("desktop action: %v", err)
		}
	}()
}

func (d *Desktop) shouldHandleTrayClick(now time.Time) bool {
	if !d.lastTrayClick.IsZero() && now.Sub(d.lastTrayClick) < trayClickDebounce {
		return false
	}
	d.lastTrayClick = now
	return true
}

func (d *Desktop) toggleMainFromTray() {
	if !d.shouldHandleTrayClick(time.Now()) {
		return
	}
	if d.main != nil && d.main.IsVisible() && !d.main.IsMinimized() {
		d.hideMainLocked()
		return
	}
	d.showMain()
}

var syncDesktopPetSettingFn = func(enabled bool) {
	if verifyWindow || service.closing.Load() {
		return
	}
	st, ok := service.currentSettings()
	if ok && st.DesktopPetEnabled == enabled {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := service.call(ctx, "saveSettings", map[string]any{"desktopPetEnabled": enabled}, "advanced-save"); err != nil {
		log.Printf("同步桌宠开关失败: %s", biz.RedactDiagnosticText(err.Error()))
	}
}

func (d *Desktop) queueDesktopPetSettingSync(enabled bool) {
	if verifyWindow {
		return
	}
	d.petSyncMu.Lock()
	d.petSyncWanted = enabled
	d.petSyncDirty = true
	if d.petSyncRunning {
		d.petSyncMu.Unlock()
		return
	}
	d.petSyncRunning = true
	d.petSyncMu.Unlock()
	go func() {
		for {
			d.petSyncMu.Lock()
			if !d.petSyncDirty || d.stopping.Load() {
				d.petSyncRunning = false
				d.petSyncMu.Unlock()
				return
			}
			target := d.petSyncWanted
			d.petSyncDirty = false
			d.petSyncMu.Unlock()
			syncDesktopPetSettingFn(target)
		}
	}()
}

func initialPetVisible(st biz.AppSettings, hasSettings bool, lazyStartup bool) bool {
	if !lazyStartup {
		return true
	}
	if hasSettings {
		return st.DesktopPetEnabled
	}
	return true
}

func (d *Desktop) applySettingsChangedLocked(st biz.AppSettings) {
	if d.main != nil && d.mainTheme != st.ThemePreference {
		d.mainTheme = st.ThemePreference
		applyNativeWindowAppearance(d.main, d.mainTheme)
	}
	if st.MenuBarDisplay != d.renderedTray.MenuBarDisplay {
		d.renderedTray.MenuBarDisplay = st.MenuBarDisplay
		d.syncTrayDisplayLocked()
	}
	if verifyWindow {
		return
	}
	d.petSyncMu.Lock()
	staleEcho := d.petSyncDirty || (d.petSyncRunning && d.petSyncWanted != st.DesktopPetEnabled)
	d.petSyncMu.Unlock()
	if staleEcho || st.DesktopPetEnabled == d.petVisible {
		return
	}
	d.setPetVisibleLocked(st.DesktopPetEnabled, true, false)
}

func shouldAutoConnectOnLaunch(st biz.AppSettings) bool {
	if !st.AutoConnectOnLaunch {
		return false
	}
	return st.HasActiveSource()
}

func (d *Desktop) autoConnectOnStartup() {
	if verifyWindow || acceptingInstallation || d.stopping.Load() || service.closing.Load() {
		return
	}
	st, ok := service.currentSettings()
	if !ok || !shouldAutoConnectOnLaunch(st) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine == nil {
		return
	}
	if err := engine.AutoConnect(ctx); err != nil && !d.stopping.Load() && !service.closing.Load() {
		log.Printf("auto-connect on launch: %s", biz.RedactDiagnosticText(err.Error()))
	}
}

// Publish the first login value before the menu is built. A user write
// waits on the same completion so a slow initial read cannot overwrite it.
func (d *Desktop) readInitialLogin(read func() bool) {
	done := make(chan struct{})
	d.initialLogin = done
	d.loginRead = read
	go func() {
		d.loginEnabled.Store(read())
		close(done)
	}()
}

func initDesktop(d *Desktop) error {
	screens := desktopDisplays()
	if len(screens) == 0 {
		return errors.New("当前没有可用的显示器")
	}
	primary := screens[0]
	for _, s := range screens {
		if s.Primary {
			primary = s
			break
		}
	}
	m, err := nativeMetrics(primary)
	if err != nil {
		return err
	}
	d.requests, d.stop, d.done = make(chan desktopRequest), make(chan struct{}), make(chan struct{})
	d.roles = make(map[*mygo.Window]string)
	initialSettings, hasInitialSettings := service.currentSettings()
	d.state, d.petVisible = "edgeRight", initialPetVisible(initialSettings, hasInitialSettings, d.lazyAuxiliaryAtStartup())
	d.petEvents = make(chan petInput, 32)
	d.petPointer = make(chan petInput, 1)
	d.mainMetrics = m
	initNativeAppearance(currentThemePreference())
	d.openedAtLogin = mygo.App.WasOpenedAtLogin() || backgroundRequest(os.Args[1:])
	if runtime.GOOS == "darwin" && nativeMainEnabled() && !d.openedAtLogin && !acceptingInstallation {
		if reader, ok := any(mygo.App).(interface{ ReadDesktopLoginItem() bool }); ok {
			d.readInitialLogin(reader.ReadDesktopLoginItem)
		}
	}
	// A login item can own just the tray. Creating even a hidden primary
	// window starts a full browser process tree.
	d.petDisplay = primary
	a := d.petDisplay.WorkArea
	if verifyWindow || acceptingInstallation || !d.openedAtLogin {
		d.createMainWindowLocked(primary)
		d.mainShowPending = !verifyWindow && !d.openedAtLogin
		// Let WebKit fetch and parse the page while the tray and pet are
		// being created. The role handshake still waits for d.run.
		if runtime.GOOS == "darwin" {
			if err := d.loadMain(); err != nil {
				return err
			}
		}
	}
	configureMacMenu()
	beforeQuit := func(e *mygo.QuitEvent) {
		if core.beforeQuit(e) {
			captureBrowserShutdown()
			d.shutdown()
		}
	}
	// The normal rendererReady notification waits for d.run. A new Mac
	// window can already have its first native frame, guards and menu.
	early := false
	if runtime.GOOS == "darwin" && d.mainShowPending && !acceptingInstallation {
		h := windowHome(d.main)
		early = h != nil && h.painted.Load()
	}
	if early {
		// A Cmd-Q or quit-on-close during startup must not race ownership of
		// the tray. Replay it once on return, even if tray creation failed.
		// Both callbacks run on the application thread.
		var ready, pending bool
		mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
			if !ready {
				e.PreventDefault()
				pending = true
				return
			}
			beforeQuit(e)
		})
		defer mygo.RunOnMain(func() {
			ready = true
			if pending {
				mygo.App.Quit()
			}
		})
		d.mainShowPending = false
		mygo.RunOnMain(d.presentMainLocked)
	}
	b := mygo.Rectangle{X: a.X + a.Width - 190, Y: a.Y + a.Height - 212, Width: 190, Height: 212}
	prefs, readErr := d.petSettings.Load(dataDir)
	d.petPreference = petPreference(identifyScreen(primary), b)
	if readErr != nil {
		d.petVisible = false
		log.Print("桌宠偏好读取失败，已保留原件并暂时关闭桌宠")
	} else if prefs != nil {
		d.petPreference = *prefs
		if available := availableScreens(screens); len(available) > 0 {
			screen, placed, temporary := locatePet(available, *prefs)
			d.petDisplay, b, d.petTemporary = screen.Display, placed, temporary
			if !temporary && (prefs.WorkWidth == 0 || prefs.WorkHeight == 0 || prefs.ScreenKey == "") {
				d.petPreference = petPreference(screen, b)
			}
		}
	}
	d.petBounds = b
	d.state = petHome(b, d.petDisplay.WorkArea)
	if readErr == nil && !verifyWindow && (prefs != nil || d.petVisible) {
		d.savePosition()
	}
	if d.petVisible || !d.lazyAuxiliaryAtStartup() {
		d.createPetWindowLocked()
	}
	d.trayRefresh = make(chan struct{}, 1)
	menuBarDisplay := ""
	if hasInitialSettings {
		menuBarDisplay = initialSettings.MenuBarDisplay
	}
	if d.initialLogin == nil {
		d.loginEnabled.Store(!verifyWindow && mygo.App.OpenAtLogin())
	} else {
		<-d.initialLogin
		if d.loginEnabled.Load() {
			d.notifySnapshot(0)
		}
	}
	d.renderedTray = traySnapshotView{
		Status:         "stopped",
		Mode:           "rule",
		Strategy:       "auto",
		MenuBarDisplay: menuBarDisplay,
		OpenAtLogin:    d.loginEnabled.Load(),
	}
	d.menu = mygo.NewMenu(buildProductTrayItems(d, d.renderedTray))
	initialIcon, initialIconSize := trayIconWithSize(false)
	d.tray, err = mygo.NewTray(mygo.TrayOptions{ID: "youyu", Icon: initialIcon, IconIsTemplate: runtime.GOOS == "darwin", ToolTip: "YouYu · 未连接", Menu: d.menu})
	if err != nil {
		return fmt.Errorf("create tray: %w", err)
	}
	d.trayIconState = 1
	d.trayIconSize = initialIconSize
	if runtime.GOOS == "windows" {
		syncSystemAppearance := func() {
			d.action(func() {
				if d.main != nil && currentThemePreference() == "system" {
					applyNativeWindowAppearance(d.main, "system")
				}
			})
		}
		d.tray.OnClick(func() { d.action(d.toggleMainFromTray) })
		d.tray.OnRightClick(func() { d.action(d.refreshLoginItem) })
		d.tray.OnAppearanceChange(syncSystemAppearance)
		mygo.Theme.OnUpdated(syncSystemAppearance)
	}
	go d.trayRefreshWorker()
	d.scheduleTrayRefresh()
	mygo.App.OnActivate(func(bool) {
		if !verifyWindow {
			d.action(func() {
				d.showMain()
				d.refreshLoginItem()
			})
		}
	})
	if !early {
		mygo.App.OnBeforeQuit(beforeQuit)
	}
	d.watchPower()
	mygo.Screen.OnDisplaysChanged(func() {
		d.action(func() {
			d.refreshMainDisplay()
			d.refreshPetDisplay()
			d.syncTrayDisplayLocked()
		})
	})
	go d.run()
	return nil
}

// A fully hidden WKWebView suspends animation frames. Let it paint at
// zero opacity without activation, then reveal the completed first frame.
func (d *Desktop) loadMain() error {
	if d.main.Page() == nil {
		return nil
	}
	if runtime.GOOS == "darwin" && d.mainShowPending {
		d.main.SetOpacity(0)
		d.main.ShowInactive()
	}
	return d.main.Page().LoadURL(desktopPageURL("native=1"))
}

func (d *Desktop) load() error {
	if d.main == nil && !verifyWindow {
		firstDesktop.Do(func() { go finishDesktopMount(true) })
	}
	if d.main != nil {
		if runtime.GOOS != "darwin" {
			if err := d.loadMain(); err != nil {
				return err
			}
		}
		if !verifyWindow && !d.mainReady {
			d.watchRenderer(false)
		}
	}
	if !verifyWindow && !acceptingInstallation {
		d.autoConnectOnce.Do(func() {
			go d.autoConnectOnStartup()
		})
	}
	return nil
}

func (d *Desktop) shutdown() {
	if d.stopping.Swap(true) {
		return
	}
	close(d.stop)
	if d.tray != nil {
		d.tray.Destroy()
	}
}
func (d *Desktop) notifySnapshot(revision uint64) {
	if d.main == nil {
		return
	}
	if d.mainReady {
		notifyMainSnapshot(d.main, revision)
		return
	}
	// A tray change (zero) requires a read even if the initial snapshot
	// already covers every numbered service change.
	if d.pendingSnapshot == nil || *d.pendingSnapshot != 0 {
		d.pendingSnapshot = new(revision)
	}
}

func (d *Desktop) run() {
	defer close(d.done)
	defer d.closePet()
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	var changes <-chan struct{}
	var samples <-chan biz.RuntimeStats
	if engine != nil {
		changes = engine.DesktopChanges()
		samples = engine.Samples()
	}
	var rates <-chan biz.RuntimeStats
	var stopRates context.CancelFunc
	defer func() {
		if stopRates != nil {
			stopRates()
		}
	}()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		active := engine != nil && runtime.GOOS == "darwin" && !d.screenLocked && d.renderedTray.Status == "running" && d.renderedTray.MenuBarDisplay == "speed"
		if active && rates == nil {
			ctx, cancel := context.WithCancel(context.Background())
			stopRates = cancel
			rates = engine.LiveRates(ctx)
		} else if !active && rates != nil {
			stopRates()
			rates, stopRates = nil, nil
			d.trayRates = biz.RuntimeStats{}
		}
		const idle = time.Duration(1<<63 - 1)
		interval := idle
		if !d.screenLocked && d.petVisible && d.petReady && d.pet != nil {
			// Layered Windows surfaces route input by pixel alpha, even if
			// the pointer crosses the entire sprite between two frames.
			if runtime.GOOS == "windows" {
				interval = time.Until(d.fullscreen.next)
				if d.drag != nil || d.fullscreen.next.IsZero() {
					interval = fullscreenInterval
				}
			} else if !d.pet.menuVisible.Load() {
				interval = d.nextDockTick(time.Now(), interval)
			}
		}
		paused := d.pet != nil && d.pet.menuVisible.Load()
		if d.frame != nil {
			// Match ProMotion 120Hz display refresh during active mode-switch spring.
			interval = 8 * time.Millisecond
			// SetWindowPos can synchronously draw on Windows. Charge that
			// work to the expanding frame. During contraction leave the
			// input queue a full turn before moving the left corner again.
			if runtime.GOOS == "windows" && d.frame.mode == "advanced" && d.main != nil && windowHome(d.main) != nil {
				interval = max(time.Millisecond, interval-time.Since(d.frame.last))
			}
		} else if !paused && (d.drag != nil || d.drop != nil) {
			interval = 16 * time.Millisecond
		}
		if !paused && !d.screenLocked && d.pet != nil && !d.fullscreen.suppressed {
			interval = d.pet.nextPaint(interval)
		}
		if !d.mainHibernateAt.IsZero() {
			interval = min(interval, time.Until(d.mainHibernateAt))
		}
		if !paused && len(d.steps) > 0 {
			interval = min(interval, time.Until(d.steps[0].until))
		}
		var alarm <-chan time.Time
		if interval != idle {
			timer.Reset(max(0, interval))
			alarm = timer.C
		} else {
			timer.Stop()
		}

		select {
		case <-d.stop:
			return
		case event := <-d.petPointer:
			d.handlePetInput(event)
		case event := <-d.petEvents:
			d.handlePetInput(event)
		case <-updateChanged:
			if d.main != nil && !d.stopping.Load() {
				if h := windowHome(d.main); h != nil {
					v := updateState()
					h.post(func() { h.setUpdate(v) })
				} else {
					_ = updateEvent.Emit(d.main, updateState())
				}
			}
		case rate := <-rates:
			d.trayRates = rate
			d.syncTrayDisplayLocked()
		case stats := <-samples:
			if runtime.GOOS == "windows" && !d.screenLocked && d.renderedTray.Status == "running" && d.renderedTray.MenuBarDisplay == "speed" && nativeMainEnabled() {
				d.trayRates = stats
				d.syncTrayDisplayLocked()
			}
			if !d.screenLocked && d.main != nil && d.mainReady && d.main.IsVisible() && !d.main.IsMinimized() {
				usage, scoped, id := engine.UsageBySubscription()
				d.updateTrayUsage(usage.TodayUpload, usage.TodayDownload)
				patch := usagePatch{Traffic: usage, SubscriptionTraffic: scoped, ActiveSubscriptionID: id, Runtime: stats}
				if h := windowHome(d.main); h != nil {
					h.post(func() { h.setUsage(patch) })
				} else {
					_ = UsageUpdated.Emit(d.main, patch)
				}
			} else {
				d.updateTrayUsage(engine.TodayUsage())
			}
		case <-changes:
			d.pendingTray.Store(nil)
			d.notifySnapshot(engine.ChangeRevision())
			d.scheduleTrayRefresh()
		case req := <-d.requests:
			if d.stopping.Load() {
				return
			}
			if err := req.ctx.Err(); err != nil {
				req.result <- desktopResult{err: err}
				continue
			}
			reply, err := req.fn()
			req.result <- desktopResult{reply, err}
		case now := <-alarm:
			if d.stopping.Load() {
				return
			}
			d.tick(now)
		}
	}
}
func (d *Desktop) tick(now time.Time) {
	d.tickMainFrame(now)
	d.updateFullscreen(now)
	if !d.mainHibernateAt.IsZero() && !now.Before(d.mainHibernateAt) {
		d.hibernateMainLocked()
	}
	if d.pet != nil && d.pet.menuVisible.Load() {
		return
	}
	d.resumePet(now)
	if !d.screenLocked && !d.fullscreen.suppressed {
		d.tickDock(now)
	}
	if len(d.steps) > 0 && !now.Before(d.steps[0].until) {
		d.setState(d.steps[0].state)
		d.steps = d.steps[1:]
	}
	if d.drag != nil && d.pet != nil {
		d.movePet(now, d.pet.surface.pointer())
	}
	d.drawPet(now)
}
func (d *Desktop) setIgnoring(ignore bool) {
	if d.pet == nil {
		d.ignoring = ignore
		return
	}
	if d.ignoring != ignore {
		d.ignoring = ignore
		d.pet.SetIgnoreMouseEvents(ignore)
	}
}
func (d *Desktop) setState(state string) {
	d.state = state
	d.playPet(state, time.Now())
}
func (d *Desktop) savePosition() {
	if verification.interaction != nil {
		return
	}
	prefs := d.petPreference
	prefs.Hidden = !d.petVisible
	if err := d.petSettings.Save(prefs); err != nil {
		log.Print("桌宠偏好保存失败，" + biz.RedactDiagnosticText(err.Error()))
	}
}

//go:embed assets/menubar-template-36.png
var menuBarIcon []byte

//go:embed assets/menubar-disconnected-36.png
var menuBarDisconnectedIcon []byte

//go:embed assets/tray-windows.png
var windowsTrayIcon []byte

//go:embed assets/tray-windows-disconnected.png
var windowsTrayDisconnectedIcon []byte

func trayIconWithSize(connected bool) ([]byte, int) {
	if runtime.GOOS == "windows" {
		raw := windowsTrayIcon
		if !connected {
			raw = windowsTrayDisconnectedIcon
		}
		return scaledWindowsTrayIcon(connected, raw)
	}
	if !connected {
		return menuBarDisconnectedIcon, 0
	}
	return menuBarIcon, 0
}
