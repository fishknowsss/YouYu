package main

import (
	"log"
	"net/url"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"time"

	"github.com/egoist/mygo"
)

func desktopPageURL(query string) string {
	if runtime.GOOS != "windows" {
		return "/?" + query
	}
	index := filepath.Join(resourceDir, "web", "index.html")
	return (&url.URL{Scheme: "file", Path: "/" + filepath.ToSlash(index), RawQuery: query}).String()
}

func currentThemePreference() string {
	if st, ok := service.currentSettings(); ok && st.ThemePreference != "" {
		return st.ThemePreference
	}
	return "system"
}

var shouldQuitOnMainCloseFn = shouldQuitOnMainClose

func shouldQuitOnMainClose() bool {
	if verifyWindow {
		return false
	}
	st, ok := service.currentSettings()
	return ok && st.CloseBehavior == "quit"
}

func (d *Desktop) attachWindowGuards(w *mygo.Window, role string) {
	if w.Page() != nil {
		w.Page().OnRenderProcessGone(func(reason string) {
			if reason == "crashed" || reason == "terminated" || reason == "browser-exited" {
				d.action(func() { d.recoverWindow(w, reason == "browser-exited") })
			}
		})
		w.Page().OnPageTitleUpdated(func(e *mygo.TitleEvent) { e.PreventDefault() })
		w.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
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
	}
	w.OnClose(func(e *mygo.CloseEvent) {
		requested := time.Now()
		if verifyWindow && runtime.GOOS == "windows" && role == "main" {
			d.mainCloseAt.CompareAndSwap(nil, &requested)
		}
		if !d.stopping.Load() {
			e.PreventDefault()
			if role == "main" && shouldQuitOnMainClose() {
				mygo.App.Quit()
				return
			}
			d.action(func() {
				switch role {
				case "main":
					if d.main == w {
						d.hideMainAfterCloseLocked(requested)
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
	m := d.mainMetrics
	if d.mode != "advanced" {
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
	d.mainTheme = currentThemePreference()
	applyNativeWindowAppearance(w, d.mainTheme)
	if d.lastMainBounds.Width > 0 {
		d.restoreMainPosition(w, screen, m.Width, m.Height)
	}
	setMainMinimumContentSize(w, m.MinWidth, m.MinHeight)
	syncMainWindowDPI(w, m.MinWidth, m.MinHeight)
	d.setWindowRole(w, "main")
	d.attachWindowGuards(w, "main")
	initialFocus := d.mainGen == 0 && w.Page() == nil && d.initialLogin != nil
	w.OnFocus(func() {
		if initialFocus {
			initialFocus = false
			return
		}
		d.action(d.refreshLoginItem)
	})
	d.mainReady = false
	d.mainGen++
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
	if d.main.IsMinimized() || mainWindowSnapped(d.main) {
		return
	}
	b := mainContentBounds(d.main)
	if d.frame != nil {
		b = d.frame.target
	}
	screen := chooseDisplay(desktopDisplays(), windowMonitor(d.main), "", b)
	if b.Width <= 0 || b.Height <= 0 || screen.WorkArea.Width <= 0 || screen.WorkArea.Height <= 0 {
		return
	}
	d.lastMainBounds = b
	d.lastMainDisplay = identifyScreen(screen)
	if d.mode == "advanced" {
		d.rememberAdvancedSize(b)
	}
}

func (d *Desktop) restoreMainScreen() mygo.Display {
	if d.lastMainBounds.Width > 0 {
		if screens := availableScreens(desktopDisplays()); len(screens) > 0 {
			last := d.lastMainDisplay
			screen, _ := restoreScreen(screens, last.key, last.Label, d.lastMainBounds)
			return screen.Display
		}
	}
	return mygo.Screen.PrimaryDisplay()
}

func (d *Desktop) restoreMainPosition(w *mygo.Window, screen mygo.Display, width, height int) {
	area := screen.WorkArea
	target := projectPosition(d.lastMainBounds, d.lastMainDisplay.WorkArea, area, min(width, area.Width), min(height, area.Height))
	positionBeforeRestore(w, screen, target)
	if mainContentBounds(w) != target {
		setMainContentBounds(w, target)
	}
}

func (d *Desktop) updateMainMetrics(screen mygo.Display) bool {
	if screen.WorkArea.Width <= 0 || screen.WorkArea.Height <= 0 {
		return false
	}
	m, err := nativeMetrics(screen)
	if err != nil {
		return false
	}
	d.mainMetrics = m
	return true
}

func (d *Desktop) refreshMainDisplay() {
	w := d.main
	if w == nil || !w.IsVisible() || w.IsMinimized() || mainWindowSnapped(w) {
		return
	}
	current := mainContentBounds(w)
	screen := chooseDisplay(desktopDisplays(), windowMonitor(w), "", current)
	area := screen.WorkArea
	if !d.updateMainMetrics(screen) {
		return
	}
	target := current
	if f := d.frame; f != nil {
		// A Dock or menu-bar work-area change during launch must not
		// finish the live spring. A detached display still needs immediate placement.
		if runtime.GOOS == "darwin" && w.Page() == nil && f.retarget(current, area) {
			return
		}
		target = f.target
		d.frame = nil
		defer func() { f.done <- true }()
	}
	target = centeredFrame(target, target.Width, target.Height, area)
	if target != current {
		setMainContentBounds(w, target)
	}
	d.finishMode(d.mode, target)
}

func (d *Desktop) closeOrHideMainLocked() {
	if shouldQuitOnMainCloseFn() {
		quitAppFn()
		return
	}
	d.hideMainLocked()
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
	if runtime.GOOS == "windows" {
		// Explorer may have just rebuilt its button list. Remove this tab
		// while its HWND is still valid, before hibernation can destroy it.
		w := d.main
		mygo.RunOnMain(func() {
			if shell, ok := any(mygo.App).(interface{ ResetTaskbarConnection() }); ok {
				shell.ResetTaskbarConnection()
			}
			w.SetSkipTaskbar(true)
			w.Hide()
		})
	} else {
		d.main.Hide()
	}
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine != nil {
		go engine.ReleaseWindowDiagnostics()
	}
	d.scheduleMainHibernate(requested)
}

func (d *Desktop) scheduleMainHibernate(requested time.Time) {
	if d.canHibernateWindows() {
		if runtime.GOOS != "windows" {
			requested = time.Now()
		} else if !d.mainHibernateAt.IsZero() {
			return
		} else if d.mainGen == 1 && (acceptingInstallation || d.freshWebViewProfile) {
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
	afterUI := runtime.GOOS == "windows" && windowHome(d.main) != nil
	d.retireMain()
	go releaseMainMemory(afterUI)
}

func releaseMainMemory(afterUI bool) {
	if afterUI {
		// beta.20 posts the shared text atlas release during Destroy. Queue
		// behind it from this worker, without delaying the desktop or UI thread.
		mygo.RunOnMain(func() {})
	}
	debug.FreeOSMemory()
}

func (d *Desktop) hidePetLocked(persist bool) {
	d.setPetVisibleLocked(false, persist, persist)
}

func (d *Desktop) showPetLocked(persist bool) {
	d.setPetVisibleLocked(true, persist, persist)
}

func (d *Desktop) setPetVisibleLocked(visible, persistPosition, syncSetting bool) {
	before := d.petVisible
	defer func() {
		if d.tray != nil && before != d.petVisible {
			d.setTrayMenu(d.renderedTray)
		}
	}()
	if !visible {
		d.cancelPetDrag()
		d.petVisible = false
		d.fullscreen = fullscreenGuard{}
		d.steps = nil
		d.hit = mygo.Rectangle{}
		d.drag = nil
		d.resetDock()
		if d.pet != nil {
			d.petBounds = d.pet.Bounds()
			d.state = petHome(d.petBounds, d.petDisplay.WorkArea)
			d.closePet()
			go debug.FreeOSMemory()
		}
		if persistPosition {
			d.savePosition()
		}
		if syncSetting && before != d.petVisible {
			d.queueDesktopPetSettingSync(false)
		}
		return
	}
	d.petVisible = true
	if d.pet == nil {
		if d.openPetWindowFn != nil {
			d.openPetWindowFn(d)
		} else {
			d.refreshPetDisplay()
			d.createPetWindowLocked()
		}
	} else if d.petReady {
		d.updateFullscreen(time.Now())
		if !d.screenLocked && !d.fullscreen.suppressed {
			d.pet.ShowInactive()
		}
	}
	if persistPosition {
		d.savePosition()
	}
	if syncSetting && before != d.petVisible {
		d.queueDesktopPetSettingSync(true)
	}
}

func (d *Desktop) presentMainLocked() {
	if d.main == nil {
		return
	}
	presentMainWindow(d.main, verifyWindow)
}

func (d *Desktop) showMain() {
	d.mainPassive = false
	d.mainHibernateAt = time.Time{}
	if verifyWindow && runtime.GOOS == "windows" {
		d.mainCloseAt.Store(nil)
	}
	if d.mainLoadExpired {
		d.retireMain()
	}
	if d.main == nil {
		screen := d.restoreMainScreen()
		if !d.updateMainMetrics(screen) {
			return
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
	if !d.main.IsVisible() && d.lastMainBounds.Width > 0 && d.frame == nil && !d.main.IsMinimized() && !mainWindowSnapped(d.main) {
		screen := d.restoreMainScreen()
		if d.updateMainMetrics(screen) {
			width, height := d.mainModeSize(d.mode)
			if d.mode == "easy" {
				width, height = d.lastMainBounds.Width, d.lastMainBounds.Height
			}
			d.restoreMainPosition(d.main, screen, width, height)
			d.finishMode(d.mode, mainContentBounds(d.main))
		}
	}
	d.presentMainLocked()
	d.scheduleTrayRefresh()
}
