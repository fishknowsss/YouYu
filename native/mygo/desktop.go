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
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

type UserNotice = biz.UserNotice
type NoticeSnapshot struct {
	UserNotice *UserNotice `json:"userNotice,omitempty"`
}
type DesktopInput struct {
	Value    bool  `json:"value"`
	Revision int64 `json:"revision"`
}
type DesktopReply struct {
	Mode              string         `json:"mode,omitempty"`
	ProfessionalScale float64        `json:"professionalScale,omitempty"`
	Role              string         `json:"role"`
	Snapshot          NoticeSnapshot `json:"snapshot"`
}

type usagePatch struct {
	Traffic biz.PersistentTrafficStats `json:"traffic"`
	Runtime biz.RuntimeStats           `json:"runtime"`
}

var SnapshotChanged = mygo.NewEvent[bool]("youyu:changed")
var UsageUpdated = mygo.NewEvent[usagePatch]("youyu:usage")
var NoticeUpdated = mygo.NewEvent[NoticeSnapshot]("youyu:notice")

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
	main, notice         *mygo.Window
	pet                  *petWindow
	petSettings          biz.PetSettings
	petEvents            chan petInput
	roles                map[*mygo.Window]string
	requests             chan desktopRequest
	stop                 chan struct{}
	done                 chan struct{}
	stopping             atomic.Bool
	tray                 *mygo.Tray
	menu                 *mygo.Menu
	renderedTray         traySnapshotView
	pendingTray          atomic.Pointer[trayRefresh]
	trayRefresh          chan struct{}
	screenLocked         bool
	openedAtLogin        bool
	changingLogin        atomic.Bool
	state                string
	drag                 *dragStart
	hit                  mygo.Rectangle
	ignoring             bool
	petVisible           bool
	petReady             bool
	fullscreen           fullscreenGuard
	petBounds            mygo.Rectangle
	petDisplay           mygo.Display
	petNearCursor        bool
	noticeReady          bool
	noticeSnapshot       NoticeSnapshot
	noticeExpiry         time.Time
	steps                []stateStep
	lastCursorCheck      time.Time
	dockSince, nextBlink time.Time
	dockSide             string
	drop                 *petDrop
	mainMetrics          metrics
	advancedBounds       mygo.Rectangle
	lastMainBounds       mygo.Rectangle
	lastMonitor          int64
	mode                 string
	modeBeforeExpand     string
	frame                *frameMotion
	mainReady            bool
	mainShowPending      bool
	mainPassive          bool
	mainProbe            *time.Timer
	mainLoadExpired      bool
	lastMainRecovery     time.Time
	lastNoticeRecovery   time.Time
	settingsPending      bool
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

func (d *Desktop) noticeWindow() *mygo.Window {
	d.rolesMu.RLock()
	w := d.notice
	d.rolesMu.RUnlock()
	return w
}

func (d *Desktop) setWindowRole(w *mygo.Window, role string) {
	d.rolesMu.Lock()
	if d.roles == nil {
		d.roles = make(map[*mygo.Window]string)
	}
	d.roles[w] = role
	switch role {
	case "main":
		d.main = w
	case "notice":
		d.notice = w
	}
	d.rolesMu.Unlock()
}

func (d *Desktop) clearWindowRole(w *mygo.Window, role string) {
	if w == nil {
		return
	}
	d.rolesMu.Lock()
	delete(d.roles, w)
	switch role {
	case "main":
		if d.main == w {
			d.main = nil
		}
	case "notice":
		if d.notice == w {
			d.notice = nil
		}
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
	case "role":
		return role == "main" || role == "notice"
	case "notice", "acknowledge":
		return role == "main" || role == "notice"
	case "mainReady":
		return role == "main"
	}
	return false
}

func (d *Desktop) Invoke(ctx context.Context, op string, input DesktopInput) (DesktopReply, error) {
	w := mygo.CallerWindow(ctx)
	role := d.roleOf(w)
	if w == nil || mygo.CallerPage(ctx) != w.Page() || !allowedDesktop(role, op) {
		return DesktopReply{}, fmt.Errorf("desktop permission denied: %s for %s", op, role)
	}
	if op == "acknowledge" {
		if input.Revision < 1 {
			return DesktopReply{}, errors.New("通知版本无效")
		}
		value, err := service.call(ctx, "acknowledgeUserNotice", input.Revision)
		if err != nil {
			return DesktopReply{}, err
		}
		snapshot, ok := value.(biz.AppSnapshot)
		if !ok {
			return DesktopReply{}, errors.New("无法读取通知")
		}
		return d.perform(ctx, func() (DesktopReply, error) {
			if current := d.noticeSnapshot.UserNotice; current != nil && current.Revision == input.Revision {
				// The cloud operation already notified the main window.
				d.setNativeNotice(snapshot.UserNotice)
			}
			return DesktopReply{Role: role, Snapshot: d.noticeSnapshot}, nil
		})
	}
	return d.perform(ctx, func() (DesktopReply, error) {
		if op == "mainReady" && d.main == w {
			d.rendererReady(input.Value)
		}
		reply := DesktopReply{Role: role}
		if role == "main" {
			reply.Mode, reply.ProfessionalScale = d.mode, d.mainMetrics.ZoomFactor
		} else {
			reply.Snapshot = d.noticeSnapshot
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
	go func() {
		_, err := d.perform(context.Background(), func() (DesktopReply, error) { fn(); return DesktopReply{}, nil })
		if err != nil && !d.stopping.Load() {
			log.Printf("desktop action: %v", err)
		}
	}()
}

// A first navigation to MyGo's virtual HTTP host can keep WebView2 alive
// after its last controller closes. Open the bundled document directly so
// WebView2 can finish its own shutdown, including profile writes.
func desktopPageURL(query string) string {
	if runtime.GOOS != "windows" {
		return "/?" + query
	}
	index := filepath.Join(resourceDir, "web", "index.html")
	return (&url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(index), RawQuery: query}).String()
}

func (d *Desktop) attachWindowGuards(w *mygo.Window, role string) {
	w.Page().OnRenderProcessGone(func(reason string) {
		if reason == "crashed" || reason == "terminated" || reason == "browser-exited" {
			d.action(func() { d.recoverWindow(w, reason == "browser-exited") })
		}
	})
	w.Page().OnPageTitleUpdated(func(e *mygo.TitleEvent) { e.PreventDefault() })
	w.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
		// MyGo handles native LoadURL and reload separately. A renderer must
		// never transfer its native bridge to another file or website.
		if runtime.GOOS == "windows" {
			e.PreventDefault()
			return
		}
		u, err := url.Parse(e.URL)
		if err != nil || u.User != nil || u.Scheme != "mygo" || u.Host != "localhost" {
			e.PreventDefault()
		}
	})
	w.Page().SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	w.OnClose(func(e *mygo.CloseEvent) {
		requested := time.Now()
		if verifyWindow && runtime.GOOS == "windows" && role == "main" {
			d.mainCloseAt.CompareAndSwap(nil, &requested)
		}
		if !d.stopping.Load() {
			e.PreventDefault()
			d.action(func() {
				switch role {
				case "main":
					if d.main == w {
						d.hideMainAfterCloseLocked(requested)
					}
				case "notice":
					if d.notice == w {
						d.hideNoticeLocked()
					}
				default:
					w.Hide()
				}
			})
		}
	})
}

func (d *Desktop) createMainWindowLocked(screen mygo.Display) *mygo.Window {
	area := screen.WorkArea
	// Allocate the WebView at the intended size. The role reply tells React
	// which layout to mount, including on reload after a mode change.
	m := d.mainMetrics
	last := d.lastMainBounds
	if d.mode == "advanced" {
		last = d.advancedBounds
	} else {
		d.mode = "easy"
	}
	width, height := d.mainModeSize(d.mode)
	m.Width, m.Height = min(area.Width, width), min(area.Height, height)
	if d.mode == "easy" {
		m.MinWidth, m.MinHeight = m.Width, m.Height
	} else {
		m.MinWidth, m.MinHeight = min(m.Width, m.MinWidth), min(m.Height, m.MinHeight)
	}
	w := newMainWindow(m)
	if last.Width > 0 {
		target := centeredFrame(last, m.Width, m.Height, area)
		positionBeforeRestore(w, screen, target)
		if w.ContentBounds() != target {
			w.SetContentBounds(target)
		}
	}
	setMainMinimumContentSize(w, m.MinWidth, m.MinHeight)
	d.setWindowRole(w, "main")
	d.attachWindowGuards(w, "main")
	d.modeBeforeExpand = ""
	onMainWindowUnexpanded(w, func(normal mygo.Rectangle) {
		d.action(func() { d.restoreWindowMode(w, normal) })
	})
	w.OnRestore(func() { d.action(func() { d.restoreWindowMode(w, mygo.Rectangle{}) }) })
	d.mainReady = false
	d.mainGen++
	return w
}

func (d *Desktop) createNoticeWindowLocked() *mygo.Window {
	w := mygo.NewWindow(mygo.WindowOptions{Title: "YouYu 通知", Width: 336, Height: 188, Hidden: true,
		UseContentSize: true, Frameless: true, Transparent: true, AlwaysOnTop: true, SkipTaskbar: true, DisableShadow: true,
		DisableResize: true, DisableMaximize: true, DisableFullScreen: true, Page: mygo.PageOptions{PreloadScript: verification.probe}})
	d.setWindowRole(w, "notice")
	d.attachWindowGuards(w, "notice")
	raiseNoticeAbovePet(w)
	d.noticeReady = false
	w.Page().OnDOMReady(func() {
		d.action(func() {
			if d.notice == w {
				d.noticeReady = true
				d.publishNotice()
			}
		})
	})
	return w
}

func (d *Desktop) currentPetBounds() mygo.Rectangle {
	if d.pet != nil {
		b := d.pet.Bounds()
		d.petBounds = b
		return b
	}
	return d.petBounds
}

func (d *Desktop) rememberMainBounds() {
	if d.frame != nil || d.main.IsMinimized() || d.main.IsFullScreen() || d.main.IsMaximized() {
		return
	}
	d.lastMainBounds = d.main.ContentBounds()
	d.lastMonitor = windowMonitor(d.main)
	if d.mode == "advanced" {
		d.advancedBounds = d.lastMainBounds
	}
}

func (d *Desktop) hideMainLocked() {
	d.hideMainAfterCloseLocked(time.Now())
}

func (d *Desktop) hideMainAfterCloseLocked(requested time.Time) {
	if d.main == nil {
		return
	}
	d.rememberMainBounds()
	d.mainShowPending = false
	d.main.Hide()
	d.scheduleMainHibernate(requested)
}

func (d *Desktop) scheduleMainHibernate(requested time.Time) {
	if d.canHibernateWindows() {
		// On Windows, dispatching and hiding can already consume the
		// reopen grace. A second close must not extend a pending one.
		if runtime.GOOS != "windows" {
			requested = time.Now()
		} else if !d.mainHibernateAt.IsZero() {
			return
		} else if d.mainGen == 1 && (acceptingInstallation || d.freshWebViewProfile) {
			// Creating a profile outside setup has the same first write.
			// Existing profiles and later windows keep the reopen grace.
			d.mainHibernateAt = requested
			return
		}
		d.mainHibernateAt = requested.Add(d.hibernateGrace())
	}
}

func (d *Desktop) hibernateMainLocked() {
	d.mainHibernateAt = time.Time{}
	if d.main == nil || d.main.IsVisible() {
		return
	}
	if d.frame != nil {
		d.mainHibernateAt = time.Now().Add(100 * time.Millisecond)
		return
	}
	d.retireMain()
	go debug.FreeOSMemory()
}

func (d *Desktop) hidePetLocked(persist bool) {
	before := d.petVisible
	defer func() {
		if d.tray != nil && before != d.petVisible {
			d.setTrayMenu(d.renderedTray)
		}
	}()
	d.petVisible = false
	d.fullscreen = fullscreenGuard{}
	d.steps = nil
	d.hit = mygo.Rectangle{}
	d.petNearCursor = false
	d.lastCursorCheck = time.Time{}
	d.drag = nil
	d.resetDock()
	if d.pet != nil {
		d.petBounds = d.pet.Bounds()
		d.state = petHome(d.petBounds, d.petDisplay.WorkArea)
		d.closePet()
		go debug.FreeOSMemory()
	}
	if d.notice != nil {
		d.layoutNotice()
	}
	if persist {
		d.savePosition()
	}
}

func (d *Desktop) showPetLocked(persist bool) {
	before := d.petVisible
	defer func() {
		if d.tray != nil && before != d.petVisible {
			d.setTrayMenu(d.renderedTray)
		}
	}()
	d.petVisible = true
	if d.pet == nil {
		d.createPetWindowLocked()
	} else if d.petReady {
		d.updateFullscreen(time.Now())
		if !d.screenLocked && !d.fullscreen.suppressed {
			d.pet.ShowInactive()
		}
	}
	d.layoutNotice()
	if persist {
		d.savePosition()
	}
}

func (d *Desktop) hideNoticeLocked() {
	if d.notice == nil {
		return
	}
	if d.canHibernateWindows() && d.noticeSnapshot.UserNotice == nil {
		d.retireNotice()
		return
	}
	d.notice.Hide()
}

func initDesktop(d *Desktop) error {
	screens := mygo.Screen.Displays()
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
	d.state, d.petVisible = "edgeRight", true
	d.petEvents = make(chan petInput, 32)
	d.mainMetrics = m
	d.openedAtLogin = mygo.App.WasOpenedAtLogin() || backgroundRequest(os.Args[1:])
	// A login item can own just the tray. Creating even a hidden primary
	// window starts a full browser process tree.
	d.petDisplay = primary
	a := d.petDisplay.WorkArea
	if verifyWindow || acceptingInstallation || !d.openedAtLogin {
		d.createMainWindowLocked(primary)
		d.mainShowPending = !verifyWindow && !d.openedAtLogin
	}
	configureMacMenu()
	b := mygo.Rectangle{X: a.X + a.Width - 190, Y: a.Y + a.Height - 212, Width: 190, Height: 212}
	if prefs, readErr := d.petSettings.Load(dataDir); readErr != nil {
		d.petVisible = false
		log.Print("桌宠偏好读取失败，已保留原件并暂时关闭桌宠")
	} else if prefs != nil {
		b.X, b.Y = prefs.X, prefs.Y
		d.petDisplay = chooseDisplay(screens, 0, prefs.Display, b)
		b = clampPet(b, d.petDisplay.WorkArea)
		if prefs.Hidden && d.lazyAuxiliaryAtStartup() {
			d.petVisible = false
		}
	}
	d.petBounds = b
	d.state = petHome(b, d.petDisplay.WorkArea)
	if d.petVisible || !d.lazyAuxiliaryAtStartup() {
		d.createPetWindowLocked()
	}
	if !d.lazyAuxiliaryAtStartup() {
		d.createNoticeWindowLocked()
	}
	d.trayRefresh = make(chan struct{}, 1)
	d.renderedTray = traySnapshotView{Status: "stopped", Mode: "rule", Strategy: "auto", OpenAtLogin: mygo.App.OpenAtLogin()}
	d.menu = mygo.NewMenu(buildProductTrayItems(d, d.renderedTray))
	d.tray, err = mygo.NewTray(mygo.TrayOptions{ID: "youyu", Icon: trayIcon(false), IconIsTemplate: runtime.GOOS == "darwin", ToolTip: "YouYu · 未连接", Menu: d.menu})
	if err != nil {
		return fmt.Errorf("create tray: %w", err)
	}
	if runtime.GOOS == "windows" {
		d.tray.OnClick(func() { d.action(d.showMain) })
		d.tray.OnRightClick(func() { d.action(d.refreshLoginItem) })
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
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		if !backgroundRequest(args) {
			d.action(d.showMain)
		}
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if core.beforeQuit(e) {
			d.shutdown()
		}
	})
	d.watchPower()
	mygo.Screen.OnDisplaysChanged(func() { d.action(d.refreshPetDisplay) })
	go d.run()
	return nil
}

// A fully hidden WKWebView suspends animation frames. Let it paint at
// zero opacity without activation, then reveal the completed first frame.
func (d *Desktop) loadMain() error {
	if runtime.GOOS == "darwin" && d.mainShowPending {
		d.main.SetOpacity(0)
		d.main.ShowInactive()
	}
	return d.main.Page().LoadURL(desktopPageURL("native=1"))
}

func (d *Desktop) load() error {
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine != nil {
		defer func() { d.setNativeNotice(engine.ActiveNotice()) }()
	}
	if d.main == nil && !verifyWindow {
		startUpdateScheduler()
	}
	if d.main != nil {
		if err := d.loadMain(); err != nil {
			return err
		}
		if !verifyWindow {
			d.watchRenderer(false)
		}
	}
	if d.notice != nil {
		if err := d.notice.Page().LoadURL(desktopPageURL("native=1&view=notice")); err != nil {
			return err
		}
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
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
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
			} else if d.petNearCursor {
				interval = 48 * time.Millisecond
			} else {
				interval = 120 * time.Millisecond
			}
		}
		if d.frame != nil {
			// Match ProMotion 120Hz display refresh during active mode-switch spring.
			interval = 8 * time.Millisecond
		} else if d.drag != nil || d.drop != nil {
			interval = 16 * time.Millisecond
		}
		if !d.screenLocked && d.pet != nil && !d.fullscreen.suppressed {
			interval = d.pet.nextPaint(interval)
		}
		if !d.mainHibernateAt.IsZero() {
			interval = min(interval, time.Until(d.mainHibernateAt))
		}
		if len(d.steps) > 0 {
			interval = min(interval, time.Until(d.steps[0].until))
		}
		if d.noticeSnapshot.UserNotice != nil {
			interval = min(interval, time.Until(d.noticeExpiry))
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
		case event := <-d.petEvents:
			d.handlePetInput(event)
		case <-updateChanged:
			if d.main != nil && !d.stopping.Load() {
				_ = updateEvent.Emit(d.main, updateState())
			}
		case stats := <-samples:
			if !d.screenLocked && d.main != nil && d.mainReady && d.main.IsVisible() && !d.main.IsMinimized() {
				_, usage := engine.Usage()
				d.updateTrayUsage(usage.TodayUpload, usage.TodayDownload)
				_ = UsageUpdated.Emit(d.main, usagePatch{Traffic: usage, Runtime: stats})
			} else {
				d.updateTrayUsage(engine.TodayUsage())
			}
		case <-changes:
			d.pendingTray.Store(nil)
			if d.main != nil && d.mainReady {
				_ = SnapshotChanged.Emit(d.main, true)
			}
			d.setNativeNotice(engine.ActiveNotice())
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
	if !d.screenLocked && !d.fullscreen.suppressed {
		d.tickDock(now)
	}
	if !d.mainHibernateAt.IsZero() && !now.Before(d.mainHibernateAt) {
		d.hibernateMainLocked()
	}
	if len(d.steps) > 0 && !now.Before(d.steps[0].until) {
		d.setState(d.steps[0].state)
		d.steps = d.steps[1:]
	}
	if d.noticeSnapshot.UserNotice != nil && !now.Before(d.noticeExpiry) {
		d.noticeSnapshot = NoticeSnapshot{}
		d.publishNotice()
	}
	if d.drag != nil && d.pet != nil {
		d.movePet(now, d.pet.surface.pointer())
	}
	if !d.drawPet(now) {
		return
	}
	if runtime.GOOS == "darwin" && d.drag == nil && d.petVisible {
		pollGap := 115 * time.Millisecond
		if d.petNearCursor {
			pollGap = 46 * time.Millisecond
		}
		if now.Sub(d.lastCursorCheck) >= pollGap {
			d.lastCursorCheck = now
			p := mygo.Screen.CursorScreenPoint()
			b := d.pet.Bounds()
			const nearMargin = 160
			d.petNearCursor = p.X >= b.X-nearMargin && p.X <= b.X+b.Width+nearMargin && p.Y >= b.Y-nearMargin && p.Y <= b.Y+b.Height+nearMargin
			d.setIgnoring(!d.pet.art.Hit(p.X-b.X, p.Y-b.Y))
		}
	}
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
func (d *Desktop) presentMainLocked() {
	if d.main == nil {
		return
	}
	if verifyWindow {
		d.main.ShowInactive()
		return
	}
	d.main.Show()
	d.main.Focus()
}
func (d *Desktop) showMain() {
	d.mainPassive = false
	d.mainHibernateAt = time.Time{}
	if verifyWindow && runtime.GOOS == "windows" {
		d.mainCloseAt.Store(nil)
	}
	// An explicit request can retry a load that never reached the bridge.
	if d.mainLoadExpired {
		d.retireMain()
	}
	if d.main == nil {
		var screen mygo.Display
		if d.lastMainBounds.Width > 0 {
			screen = chooseDisplay(mygo.Screen.Displays(), d.lastMonitor, "", d.lastMainBounds)
		} else {
			screen = mygo.Screen.PrimaryDisplay()
		}
		if d.mainGen == 0 {
			if m, err := nativeMetrics(screen); err == nil {
				d.mainMetrics = m
			}
		}
		d.createMainWindowLocked(screen)
		d.mainShowPending = true
		if err := d.loadMain(); err != nil {
			d.retireMain()
			log.Print("重建主窗口失败")
			return
		}
		d.watchRenderer(false)
		return
	}
	if !d.mainReady {
		d.mainShowPending = true
		return
	}
	d.presentMainLocked()
	d.scheduleTrayRefresh()
}
func (d *Desktop) setState(state string) {
	d.state = state
	d.playPet(state, time.Now())
}
func (d *Desktop) setNativeNotice(n *UserNotice) {
	if n != nil {
		expiry, err := time.Parse(time.RFC3339Nano, n.ExpiresAt)
		if err != nil || !expiry.After(time.Now()) || n.Revision <= 0 || n.Message == "" || len(n.Message) > 4096 || (n.Tone != "info" && n.Tone != "warning") {
			n = nil
		} else {
			d.noticeExpiry = expiry
		}
	}
	if current := d.noticeSnapshot.UserNotice; current == n || current != nil && n != nil && *current == *n {
		return
	}
	d.noticeSnapshot = NoticeSnapshot{n}
	d.publishNotice()
}
func (d *Desktop) publishNotice() {
	if d.screenLocked && d.noticeSnapshot.UserNotice != nil {
		return
	}
	if d.noticeSnapshot.UserNotice != nil && d.notice == nil {
		w := d.createNoticeWindowLocked()
		if err := w.Page().LoadURL(desktopPageURL("native=1&view=notice")); err != nil {
			d.retireNotice()
			log.Print("加载通知窗口失败")
		}
		return
	}
	if d.notice != nil {
		if err := NoticeUpdated.Emit(d.notice, d.noticeSnapshot); err != nil && !d.stopping.Load() {
			log.Print(err)
		}
	}
	d.layoutNotice()
}
func (d *Desktop) layoutNotice() {
	if d.screenLocked || d.noticeSnapshot.UserNotice == nil || !d.noticeReady || d.notice == nil || d.fullscreen.suppressed {
		d.hideNoticeLocked()
		return
	}
	if runtime.GOOS == "windows" && d.petVisible && d.pet != nil {
		positionWindow(d.notice, noticeBounds(d.currentPetBounds(), d.petDisplay.WorkArea), d.petDisplay.ScaleFactor)
	} else {
		primary := mygo.Screen.PrimaryDisplay()
		positionWindow(d.notice, macNoticeBounds(primary.WorkArea), primary.ScaleFactor)
	}
	raiseNoticeAbovePet(d.notice)
	if !d.notice.IsVisible() {
		d.notice.ShowInactive()
	}
}
func (d *Desktop) savePosition() {
	if verification.interaction != nil {
		return
	}
	b := d.currentPetBounds()
	prefs := biz.PetPreferences{X: b.X, Y: b.Y, Hidden: !d.petVisible}
	if runtime.GOOS == "windows" {
		prefs.Display = d.petDisplay.Label
	}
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

func trayIcon(connected bool) []byte {
	if runtime.GOOS == "windows" {
		if !connected {
			return windowsTrayDisconnectedIcon
		}
		return windowsTrayIcon
	}
	if !connected {
		return menuBarDisconnectedIcon
	}
	return menuBarIcon
}

func (d *Desktop) runTrayOperation(method string) {
	d.runTrayCall(method)
}
