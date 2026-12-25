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
	applyNativeWindowAppearance(w, currentThemePreference())
	if last.Width > 0 {
		target := centeredFrame(last, m.Width, m.Height, area)
		positionBeforeRestore(w, screen, target)
		if w.ContentBounds() != target {
			w.SetContentBounds(target)
		}
	}
	setMainMinimumContentSize(w, m.MinWidth, m.MinHeight)
	syncMainWindowDPI(w, m.MinWidth, m.MinHeight)
	d.setWindowRole(w, "main")
	d.attachWindowGuards(w, "main")
	d.modeBeforeExpand = ""
	d.modeFrameInterrupted = false
	d.viewportPending = watchMainViewport(w, func(normal mygo.Rectangle) {
		d.action(func() {
			if d.main == w {
				d.restoreWindowMode(w, normal)
				sendMainViewport(w)
			}
		})
	})
	w.OnRestore(func() { d.action(func() { d.restoreWindowMode(w, mygo.Rectangle{}) }) })
	w.OnFocus(func() { d.action(d.refreshLoginItem) })
	d.mainReady = false
	d.mainGen++
	return w
}

func (d *Desktop) createNoticeWindowLocked() *mygo.Window {
	w := mygo.NewWindow(mygo.WindowOptions{Title: "YouYu 通知", Width: 336, Height: 188, Hidden: true,
		UseContentSize: true, Frameless: true, Transparent: true, AlwaysOnTop: true, SkipTaskbar: true,
		Panel: runtime.GOOS == "windows", DisableShadow: true,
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
	if d.frame != nil || d.modeBeforeExpand != "" || d.main.IsMinimized() || d.main.IsFullScreen() || d.main.IsMaximized() {
		return
	}
	d.lastMainBounds = d.main.ContentBounds()
	d.lastMonitor = windowMonitor(d.main)
	if d.mode == "advanced" {
		d.advancedBounds = d.lastMainBounds
	}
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
	d.main.Hide()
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
	d.retireMain()
	go debug.FreeOSMemory()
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
			d.createPetWindowLocked()
		}
	} else if d.petReady {
		d.updateFullscreen(time.Now())
		if !d.screenLocked && !d.fullscreen.suppressed {
			d.pet.ShowInactive()
		}
	}
	d.layoutNotice()
	if persistPosition {
		d.savePosition()
	}
	if syncSetting && before != d.petVisible {
		d.queueDesktopPetSettingSync(true)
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

func (d *Desktop) presentMainLocked() {
	if d.main == nil {
		return
	}
	if verifyWindow {
		d.main.ShowInactive()
		return
	}
	if d.main.IsMinimized() {
		d.main.Restore()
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
