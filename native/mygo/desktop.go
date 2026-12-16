package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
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
type HitRegion struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}
type DesktopInput struct {
	Value    bool      `json:"value"`
	Revision int64     `json:"revision"`
	Region   HitRegion `json:"region"`
}
type DesktopReply struct {
	Mode              string         `json:"mode,omitempty"`
	ProfessionalScale float64        `json:"professionalScale,omitempty"`
	Suppressed        bool           `json:"suppressed,omitempty"`
	Role              string         `json:"role"`
	State             string         `json:"state"`
	Snapshot          NoticeSnapshot `json:"snapshot"`
}

type usagePatch struct {
	Traffic biz.PersistentTrafficStats `json:"traffic"`
	Runtime biz.RuntimeStats           `json:"runtime"`
}

var SnapshotChanged = mygo.NewEvent[bool]("youyu:changed")
var UsageUpdated = mygo.NewEvent[usagePatch]("youyu:usage")
var PetSuppressed = mygo.NewEvent[bool]("youyu:pet-suppressed")
var PetUpdated = mygo.NewEvent[string]("youyu:pet")
var NoticeUpdated = mygo.NewEvent[NoticeSnapshot]("youyu:notice")
var NoticeAcknowledged = mygo.NewEvent[int64]("youyu:acknowledged")

type desktopRequest struct {
	ctx    context.Context
	fn     func() (DesktopReply, error)
	result chan desktopResult
}
type desktopResult struct {
	reply DesktopReply
	err   error
}
type dragStart struct {
	cursor mygo.Point
	bounds mygo.Rectangle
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
	main, pet, notice    *mygo.Window
	roles                map[*mygo.Window]string
	requests             chan desktopRequest
	stop                 chan struct{}
	done                 chan struct{}
	stopping             atomic.Bool
	tray                 *mygo.Tray
	menu                 *mygo.Menu
	renderedTray         traySnapshotView
	pendingTray          atomic.Pointer[traySnapshotView]
	trayRefresh          chan struct{}
	state                string
	drag                 *dragStart
	hit                  mygo.Rectangle
	ignoring             bool
	petVisible           bool
	petReady             bool
	fullscreen           fullscreenGuard
	petBounds            mygo.Rectangle
	petBoundsChanged     atomic.Bool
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
	mode                 string
	frame                *frameMotion
	mainReady            bool
	mainShowPending      bool
	settingsPending      bool
	mainHibernateAt      time.Time
	mainGen              uint64
	hibernateArmed       atomic.Bool
}

type petPrefs struct {
	X      int  `json:"X"`
	Y      int  `json:"Y"`
	Hidden bool `json:"Hidden,omitempty"`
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

func (d *Desktop) petWindow() *mygo.Window {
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
	case "pet":
		d.pet = w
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
	case "pet":
		if d.pet == w {
			d.pet = nil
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
		return role == "main" || role == "pet" || role == "notice"
	case "wave", "startDrag", "stopDrag", "passthrough", "showMain", "hitRegion", "petMenu":
		return role == "pet"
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
		args, err := json.Marshal([]int64{input.Revision})
		if err != nil {
			return DesktopReply{}, err
		}
		value, err := service.call(ctx, "acknowledgeUserNotice", args)
		if err != nil {
			return DesktopReply{}, err
		}
		var snapshot NoticeSnapshot
		if err = json.Unmarshal(value, &snapshot); err != nil {
			return DesktopReply{}, err
		}
		return d.perform(ctx, func() (DesktopReply, error) {
			if current := d.noticeSnapshot.UserNotice; current != nil && current.Revision == input.Revision {
				d.noticeSnapshot = snapshot
				d.publishNotice()
				if d.main != nil {
					_ = NoticeAcknowledged.Emit(d.main, input.Revision)
				}
			}
			return DesktopReply{Role: role, Snapshot: d.noticeSnapshot}, nil
		})
	}
	return d.perform(ctx, func() (DesktopReply, error) {
		switch op {
		case "mainReady":
			if d.main == w && !d.mainReady {
				d.mainReady = true
				if d.mainShowPending {
					d.mainShowPending = false
					d.presentMainLocked()
				} else if !verifyWindow && !mygo.App.WasOpenedAtLogin() {
					d.main.Show()
				}
			}
			if d.main == w {
				if input.Value {
					d.deliverSettings()
				}
				desktopMounted(input.Value)
			}
		case "wave":
			d.resetDock()
			d.setState("wave")
			d.steps = []stateStep{{"edgeRight", time.Now().Add(1200 * time.Millisecond)}}
			petBounds := d.currentPetBounds()
			_, base := settlePet(petBounds, mygo.Screen.DisplayMatching(petBounds).WorkArea)
			if base == "fallRecover" {
				base = "idle"
			}
			d.steps[0].state = base
		case "startDrag":
			if d.pet == nil {
				break
			}
			d.resetDock()
			d.steps = nil
			d.drag = &dragStart{mygo.Screen.CursorScreenPoint(), d.pet.Bounds()}
			d.setIgnoring(false)
		case "stopDrag":
			d.drag = nil
			if input.Value && d.pet != nil {
				before := d.pet.Bounds()
				b, state := settlePet(before, mygo.Screen.DisplayMatching(before).WorkArea)
				d.pet.SetBounds(b)
				d.petBounds = b
				d.setState(state)
				d.layoutNotice()
				if err := d.savePosition(); err != nil {
					return DesktopReply{}, err
				}
				if state == "fallRecover" {
					now := time.Now()
					d.steps = []stateStep{{"bottomDizzy", now}, {"bottomAngry", now.Add(650 * time.Millisecond)}, {"idle", now.Add(1500 * time.Millisecond)}}
				}
			}
		case "passthrough":
			// Native polling also re-enables hit testing when the cursor re-enters.
			d.setIgnoring(input.Value && d.drag == nil)
		case "hitRegion":
			r := input.Region
			if r.X < 0 || r.Y < 0 || r.Width < 0 || r.Height < 0 || r.X+r.Width > 190 || r.Y+r.Height > 212 {
				return DesktopReply{}, errors.New("invalid pet hit region")
			}
			d.hit = mygo.Rectangle{X: r.X, Y: r.Y, Width: r.Width, Height: r.Height}
		case "showMain":
			d.showMain()
		case "petMenu":
			if d.pet != nil {
				go d.menu.Popup(d.pet)
			}
		}
		reply := DesktopReply{Role: role}
		if verification.interaction != nil {
			if err := verification.interaction(op); err != nil {
				return reply, err
			}
		}
		if role == "pet" {
			reply.State = d.state
			reply.Suppressed = d.fullscreen.suppressed
		} else if role == "main" {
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

func (d *Desktop) attachWindowGuards(w *mygo.Window, role string) {
	w.Page().OnPageTitleUpdated(func(e *mygo.TitleEvent) { e.PreventDefault() })
	w.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
		u, err := url.Parse(e.URL)
		valid := err == nil && u.User == nil && (u.Scheme == "mygo" && u.Host == "localhost" || runtime.GOOS == "windows" && u.Scheme == "http" && u.Host == "mygo.localhost")
		if !valid {
			e.PreventDefault()
		}
	})
	w.Page().SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
	w.OnClose(func(e *mygo.CloseEvent) {
		if !d.stopping.Load() {
			e.PreventDefault()
			d.action(func() {
				switch role {
				case "main":
					if d.main == w {
						d.hideMainLocked()
					}
				case "pet":
					if d.pet == w {
						d.hidePetLocked(true)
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

func (d *Desktop) createMainWindowLocked(area mygo.Rectangle) *mygo.Window {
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
		if w.ContentBounds() != target {
			w.SetContentBounds(target)
		}
	}
	setMainMinimumContentSize(w, m.MinWidth, m.MinHeight)
	d.setWindowRole(w, "main")
	d.attachWindowGuards(w, "main")
	d.mainReady = false
	d.mainGen++
	return w
}

func (d *Desktop) createPetWindowLocked() *mygo.Window {
	w := mygo.NewWindow(mygo.WindowOptions{Title: "YouYu 桌宠", Width: 190, Height: 212, Hidden: true,
		UseContentSize: true, Frameless: true, Transparent: true, AlwaysOnTop: true, SkipTaskbar: true, DisableShadow: true,
		DisableResize: true, DisableMaximize: true, DisableFullScreen: true, Page: mygo.PageOptions{PreloadScript: verification.probe}})
	d.setWindowRole(w, "pet")
	d.attachWindowGuards(w, "pet")
	// Screen / DPI changes and native moves invalidate bounds. Cursor samples
	// should not have to cross the UI thread twice for a stationary pet.
	invalidate := func() { d.petBoundsChanged.Store(true) }
	w.OnMove(invalidate)
	w.OnResize(invalidate)
	invalidate()
	w.SetBounds(d.petBounds)
	d.petReady = false
	w.OnReadyToShow(func() {
		d.action(func() {
			if d.pet != w {
				return
			}
			d.petReady = true
			d.updateFullscreen(time.Now())
			if !verifyWindow && d.petVisible && !d.fullscreen.suppressed {
				w.ShowInactive()
			}
		})
	})
	d.ignoring = false
	d.setIgnoring(true)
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
	if d.mode == "advanced" {
		d.advancedBounds = d.lastMainBounds
	}
}

func (d *Desktop) hideMainLocked() {
	if d.main == nil {
		return
	}
	d.rememberMainBounds()
	d.mainShowPending = false
	d.main.Hide()
	if d.canHibernateWindows() {
		d.mainHibernateAt = time.Now().Add(d.hibernateGrace())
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
	d.rememberMainBounds()
	old := d.main
	d.clearWindowRole(old, "main")
	d.mainReady = false
	d.mainShowPending = false
	d.mainGen++
	old.Destroy()
	go debug.FreeOSMemory()
}

func (d *Desktop) hidePetLocked(persist bool) {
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
		if d.canHibernateWindows() {
			old := d.pet
			d.clearWindowRole(old, "pet")
			d.petReady = false
			d.ignoring = false
			old.Destroy()
			go debug.FreeOSMemory()
		} else {
			d.pet.Hide()
		}
	}
	if d.notice != nil {
		d.layoutNotice()
	}
	if persist {
		if err := d.savePosition(); err != nil {
			log.Printf("桌宠偏好保存失败: %v", err)
		}
	}
}

func (d *Desktop) showPetLocked(persist bool) {
	d.petVisible = true
	if d.pet == nil {
		w := d.createPetWindowLocked()
		if err := w.Page().LoadURL("/?native=1&view=pet"); err != nil {
			log.Printf("加载桌宠失败: %v", err)
		}
	} else {
		d.updateFullscreen(time.Now())
		if !d.fullscreen.suppressed {
			d.pet.ShowInactive()
		}
	}
	d.layoutNotice()
	if persist {
		if err := d.savePosition(); err != nil {
			log.Printf("桌宠偏好保存失败: %v", err)
		}
	}
}

func (d *Desktop) hideNoticeLocked() {
	if d.notice == nil {
		return
	}
	if d.canHibernateWindows() && d.noticeSnapshot.UserNotice == nil {
		old := d.notice
		d.clearWindowRole(old, "notice")
		d.noticeReady = false
		old.Destroy()
		return
	}
	d.notice.Hide()
}

func initDesktop(d *Desktop, m metrics) error {
	d.requests, d.stop, d.done = make(chan desktopRequest), make(chan struct{}), make(chan struct{})
	d.roles = make(map[*mygo.Window]string)
	d.state, d.petVisible = "edgeRight", true
	d.mainMetrics = m
	// A login item can own just the tray. Creating even a hidden primary
	// window starts a full browser process tree.
	a := mygo.Screen.PrimaryDisplay().WorkArea
	if verifyWindow || acceptingInstallation || !mygo.App.WasOpenedAtLogin() {
		d.createMainWindowLocked(a)
	}
	configureMacMenu()
	b := mygo.Rectangle{X: a.X + a.Width - 190, Y: a.Y + a.Height - 212, Width: 190, Height: 212}
	{
		data, err := os.ReadFile(positionFile("pet-position.json"))
		if err == nil {
			var prefs petPrefs
			if err := json.Unmarshal(data, &prefs); err != nil {
				return fmt.Errorf("read pet position: %w", err)
			}
			b.X, b.Y = prefs.X, prefs.Y
			b = clampPet(b, mygo.Screen.DisplayMatching(b).WorkArea)
			if prefs.Hidden && d.lazyAuxiliaryAtStartup() {
				d.petVisible = false
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	d.petBounds = b
	_, d.state = settlePet(b, mygo.Screen.DisplayMatching(b).WorkArea)
	if d.state == "fallRecover" {
		d.state = "idle"
	}
	if d.petVisible || !d.lazyAuxiliaryAtStartup() {
		d.createPetWindowLocked()
	}
	if !d.lazyAuxiliaryAtStartup() {
		d.createNoticeWindowLocked()
	}
	d.trayRefresh = make(chan struct{}, 1)
	d.renderedTray = traySnapshotView{Status: "stopped", Mode: "rule", Strategy: "auto", OpenAtLogin: mygo.App.OpenAtLogin()}
	d.menu = mygo.NewMenu(buildProductTrayItems(d, d.renderedTray))
	var err error
	d.tray, err = mygo.NewTray(mygo.TrayOptions{ID: "youyu", Icon: trayIcon(), IconIsTemplate: runtime.GOOS == "darwin", ToolTip: "YouYu", Menu: d.menu})
	if err != nil {
		return fmt.Errorf("create tray: %w", err)
	}
	if runtime.GOOS == "windows" {
		d.tray.OnClick(func() { d.action(d.showMain) })
	}
	go d.trayRefreshWorker()
	d.scheduleTrayRefresh()
	mygo.App.OnActivate(func(bool) {
		if !verifyWindow {
			d.action(d.showMain)
		}
	})
	mygo.App.OnSecondInstance(func([]string, string) { d.action(d.showMain) })
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if core.beforeQuit(e) {
			d.shutdown()
		}
	})
	{
		mygo.Power.OnSuspend(func() {
			go func() {
				if d.stopping.Load() || service.closing.Load() {
					return
				}
				_, _ = service.call(context.Background(), "prepareSleep", json.RawMessage("[]"))
			}()
		})
		mygo.Power.OnResume(func() {
			go func() {
				if d.stopping.Load() || service.closing.Load() {
					return
				}
				// Full sleep or DarkWake can leave utun/DNS stale even without a network service change.
				_, _ = service.call(context.Background(), "resumeNetwork", json.RawMessage("[]"))
			}()
		})
	}
	go d.run()
	return nil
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
	mainURL := "/?native=1"
	if d.main != nil {
		if err := d.main.Page().LoadURL(mainURL); err != nil {
			return err
		}
		if !verifyWindow {
			go d.waitForRenderer(d.main, d.mainGen)
		}
	}
	if d.pet != nil {
		if err := d.pet.Page().LoadURL("/?native=1&view=pet"); err != nil {
			return err
		}
	}
	if d.notice != nil {
		if err := d.notice.Page().LoadURL("/?native=1&view=notice"); err != nil {
			return err
		}
	}
	return nil
}

func (d *Desktop) waitForRenderer(w *mygo.Window, gen uint64) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	ready := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-d.stop:
			return
		case <-ticker.C:
		}
		if d.mainWindow() != w {
			return
		}
		var readyAlready bool
		if _, err := d.perform(ctx, func() (DesktopReply, error) {
			readyAlready = d.mainReady || d.mainGen != gen
			return DesktopReply{}, nil
		}); err != nil || readyAlready {
			return
		}
		// Give a hidden WKWebView a chance to finish the layout after its
		// modules mount. This also covers a lost renderer-ready notification.
		mounted, err := w.Page().EvalContext(ctx, `document.querySelector('.app-shell') ? 'ready' : document.querySelector('.renderer-snapshot-actions,.renderer-snapshot-state[role="alert"]') ? 'error' : ''`)
		if err != nil || mounted != "ready" && mounted != "error" {
			ready = false
			continue
		}
		if ready {
			_, _ = d.perform(ctx, func() (DesktopReply, error) {
				if d.main == w && d.mainGen == gen && !d.mainReady {
					d.mainReady = true
					if d.mainShowPending {
						d.mainShowPending = false
						d.presentMainLocked()
					} else if !mygo.App.WasOpenedAtLogin() {
						d.main.ShowInactive()
					}
					if mounted == "ready" {
						d.deliverSettings()
					}
					desktopMounted(mounted == "ready")
				}
				return DesktopReply{}, nil
			})
			return
		}
		ready = true
	}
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
		if d.petVisible && d.pet != nil {
			if d.fullscreen.suppressed {
				interval = fullscreenInterval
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
		case <-updateChanged:
			if d.main != nil && !d.stopping.Load() {
				_ = updateEvent.Emit(d.main, updateState())
			}
		case stats := <-samples:
			if d.main != nil && d.mainReady && d.main.IsVisible() && !d.main.IsMinimized() {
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
	if !d.fullscreen.suppressed {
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
		p := mygo.Screen.CursorScreenPoint()
		b := d.drag.bounds
		b.X += p.X - d.drag.cursor.X
		b.Y += p.Y - d.drag.cursor.Y
		clamped := clampPet(b, mygo.Screen.DisplayNearestPoint(p).WorkArea)
		d.pet.SetBounds(clamped)
		d.petBounds = clamped
		d.layoutNotice()
	} else if d.petVisible && d.pet != nil && !d.fullscreen.suppressed {
		pollGap := 115 * time.Millisecond
		if d.petNearCursor {
			pollGap = 46 * time.Millisecond
		}
		if now.Sub(d.lastCursorCheck) >= pollGap {
			d.lastCursorCheck = now
			p := mygo.Screen.CursorScreenPoint()
			if d.petBoundsChanged.Swap(false) {
				d.petBounds = d.pet.Bounds()
			}
			b := d.petBounds
			const nearMargin = 160
			d.petNearCursor = p.X >= b.X-nearMargin && p.X <= b.X+b.Width+nearMargin && p.Y >= b.Y-nearMargin && p.Y <= b.Y+b.Height+nearMargin
			r := d.hit
			inside := r.Width > 0 && p.X >= b.X+r.X && p.X < b.X+r.X+r.Width && p.Y >= b.Y+r.Y && p.Y < b.Y+r.Y+r.Height
			d.setIgnoring(!inside)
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
	d.mainHibernateAt = time.Time{}
	if d.main == nil {
		if d.mainGen == 0 {
			if m, err := nativeMetrics(); err == nil {
				d.mainMetrics = m
			}
		}
		var area mygo.Rectangle
		if d.lastMainBounds.Width > 0 {
			area = mygo.Screen.DisplayMatching(d.lastMainBounds).WorkArea
		} else {
			area = mygo.Screen.PrimaryDisplay().WorkArea
		}
		w := d.createMainWindowLocked(area)
		d.mainShowPending = true
		if err := w.Page().LoadURL("/?native=1"); err != nil {
			log.Printf("重建主窗口失败: %v", err)
			return
		}
		go d.waitForRenderer(w, d.mainGen)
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
	if d.pet != nil {
		if err := PetUpdated.Emit(d.pet, state); err != nil && !d.stopping.Load() {
			log.Print(err)
		}
	}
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
	if d.noticeSnapshot.UserNotice != nil && d.notice == nil {
		w := d.createNoticeWindowLocked()
		if err := w.Page().LoadURL("/?native=1&view=notice"); err != nil {
			log.Printf("加载通知窗口失败: %v", err)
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
	if d.noticeSnapshot.UserNotice == nil || !d.noticeReady || d.notice == nil || d.fullscreen.suppressed {
		d.hideNoticeLocked()
		return
	}
	area := mygo.Screen.PrimaryDisplay().WorkArea
	bounds := macNoticeBounds(area)
	if runtime.GOOS == "windows" && d.petVisible && d.pet != nil {
		pet := d.currentPetBounds()
		bounds = noticeBounds(pet, mygo.Screen.DisplayMatching(pet).WorkArea)
	}
	d.notice.SetBounds(bounds)
	raiseNoticeAbovePet(d.notice)
	if !d.notice.IsVisible() {
		d.notice.ShowInactive()
	}
}
func (d *Desktop) savePosition() error {
	if verification.interaction != nil {
		return nil
	}
	b := d.currentPetBounds()
	data, err := json.Marshal(petPrefs{X: b.X, Y: b.Y, Hidden: !d.petVisible})
	if err != nil {
		return err
	}
	if err := os.WriteFile(positionFile("pet-position.tmp"), data, 0600); err != nil {
		return fmt.Errorf("save pet position: %w", err)
	}
	return os.Rename(positionFile("pet-position.tmp"), positionFile("pet-position.json"))
}

//go:embed assets/menubar-template-36.png
var menuBarIcon []byte

//go:embed assets/tray-windows.png
var windowsTrayIcon []byte

func trayIcon() []byte {
	if runtime.GOOS == "windows" {
		return windowsTrayIcon
	}
	return menuBarIcon
}

func (d *Desktop) runTrayOperation(method string) {
	d.runTrayCall(method, "[]")
}
