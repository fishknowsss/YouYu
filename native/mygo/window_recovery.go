package main

import (
	"context"
	"log"
	"runtime"
	"time"

	"github.com/egoist/mygo"
)

func (d *Desktop) cancelProbe() {
	d.mainLoadExpired = false
	if d.mainProbe != nil {
		d.mainProbe.Stop()
		d.mainProbe = nil
	}
}

// React normally signals readiness itself. Probe only a slow or lost
// notification, off the desktop thread, never polling a healthy renderer.
func (d *Desktop) watchRenderer(last bool) {
	d.cancelProbe()
	w, gen := d.main, d.mainGen
	delay := 1500 * time.Millisecond
	if last {
		delay = 6 * time.Second
	}
	d.mainProbe = time.AfterFunc(delay, func() {
		if d.stopping.Load() || d.mainWindow() != w {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		state, err := w.Page().EvalContext(ctx, `document.querySelector('.app-shell[data-youyu-painted="true"]') ? 'ready' : document.querySelector('.renderer-snapshot-actions,.renderer-snapshot-state[role="alert"],.renderer-error-state') ? 'error' : document.querySelector('.app-shell') ? 'painting' : document.querySelector('.renderer-snapshot-state') ? 'snapshot' : 'loading'`)
		d.action(func() {
			if d.main != w || d.mainGen != gen || d.mainReady {
				return
			}
			d.mainProbe = nil
			if (acceptingInstallation || verifyWindow) && runtime.GOOS == "windows" {
				// Emit only fixed milestones, never page content or a raw error.
				phase := "unreachable"
				if err == nil {
					switch state {
					case "loading", "snapshot", "painting", "ready", "error":
						phase = state.(string)
					}
				}
				if acceptingInstallation {
					log.Print("youyu-install-phase=" + phase)
				} else {
					log.Printf("window generation %d slow renderer phase=%s", gen, phase)
				}
			}
			if err == nil && (state == "ready" || state == "error") {
				d.rendererReady(state == "ready")
			} else if !last {
				d.watchRenderer(true)
			} else {
				// A slow page can still report readiness. Only an explicit
				// activation should discard it and try again.
				d.mainLoadExpired = true
				log.Print("窗口尚未就绪，可从托盘重新打开")
			}
		})
	})
}

func (d *Desktop) rendererReady(mounted bool) {
	d.cancelProbe()
	if !d.mainReady {
		d.mainReady = true
		if runtime.GOOS == "darwin" {
			d.main.SetOpacity(1)
		}
		if d.mainShowPending {
			d.mainShowPending = false
			if d.mainPassive {
				d.main.ShowInactive()
			} else {
				d.presentMainLocked()
			}
		}
	}
	if mounted {
		if pending := d.pendingSnapshot; pending != nil {
			d.pendingSnapshot = nil
			d.notifySnapshot(*pending)
		}
		d.deliverSettings()
	}
	desktopMounted(mounted)
}

func (d *Desktop) retireMain() {
	d.cancelProbe()
	d.rememberMainBounds()
	old := d.main
	d.clearWindowRole(old, "main")
	d.mainReady, d.mainShowPending, d.mainPassive = false, false, false
	d.pendingSnapshot = nil
	d.mainHibernateAt = time.Time{}
	d.mainGen++
	if d.notice == nil {
		captureBrowserShutdown()
	}
	old.Destroy()
}

func (d *Desktop) retireNotice() {
	old := d.notice
	d.clearWindowRole(old, "notice")
	d.noticeReady = false
	if d.main == nil {
		captureBrowserShutdown()
	}
	old.Destroy()
}

// Keep the business service, tray and native pet alive. A lost browser
// invalidates both WebViews. An individual lost renderer can reload in place.
func (d *Desktop) recoverWindow(source *mygo.Window, browser bool) {
	if d.stopping.Load() || source == nil || (source != d.main && source != d.notice) {
		return
	}
	now := time.Now()
	if d.notice != nil && (source == d.notice || browser) {
		d.retireNotice()
		if d.noticeSnapshot.UserNotice != nil && now.Before(d.noticeExpiry) && now.Sub(d.lastNoticeRecovery) > 10*time.Second {
			d.lastNoticeRecovery = now
			// Release both invalid controls before creating a replacement.
			defer d.publishNotice()
		}
	}
	w := d.main
	if w == nil || source != w && !browser {
		return
	}
	if f := d.frame; f != nil {
		w.SetContentBounds(f.target)
		d.finishMode(f.mode, f.target)
		d.frame = nil
		f.done <- false
	}
	pending := d.mainShowPending
	if !pending && (!w.IsVisible() || browser && w.IsMinimized()) {
		d.retireMain()
		return
	}
	// A persistently failing document must not spin up a new WebView in a loop.
	if now.Sub(d.lastMainRecovery) <= 10*time.Second {
		d.retireMain()
		log.Print("窗口连续退出，可从托盘重新打开")
		return
	}
	d.lastMainRecovery = now
	if browser || !d.mainReady {
		passive := !pending && !w.IsFocused()
		d.retireMain()
		d.showMain()
		d.mainPassive = passive
		return
	}
	d.mainReady = false
	d.pendingSnapshot = nil
	d.mainGen++
	w.Page().Reload()
	d.watchRenderer(false)
}
