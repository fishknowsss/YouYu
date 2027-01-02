package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/pet"
)

// The desktop worker owns the player and all timers. Only MyGo's UI thread
// touches the native surface and forwards its low-frequency input events.
type petWindow struct {
	surface                       petSurface
	hover, clickPoint             mygo.Point
	clickUntil                    time.Time
	quick                         *mygo.Window // UI thread only
	menuVisible                   atomic.Bool
	menuSince                     time.Time
	bounds                        mygo.Rectangle
	dpi                           float64
	art                           *pet.Art
	cancel                        context.CancelFunc
	name                          string
	since, nextFrame, nextAmbient time.Time
	turn                          int
	reduced, focus                bool
}

type petInput struct {
	owner  *petWindow
	op     string
	cursor mygo.Point
}

// UI-thread only. A surface cannot call any business or renderer API.
var shownPet *petWindow

func petEvent(op string) {
	w := shownPet
	if w == nil {
		return
	}
	event := petInput{owner: w, op: op}
	if op == "startDrag" || op == "stopDrag" {
		event.cursor = w.surface.pointer()
	}
	queuePetInput(event)
}

func queuePetInput(event petInput) {
	if desktop.stopping.Load() {
		return
	}
	select {
	case desktop.petEvents <- event:
	default:
		// A native delegate must never block the UI on a synchronous repaint.
		desktop.action(func() {
			if desktop.pet == event.owner {
				desktop.cancelPetDrag()
			}
		})
	}
}

func (d *Desktop) createPetWindowLocked() *petWindow {
	ctx, cancel := context.WithCancel(context.Background())
	w := &petWindow{bounds: d.petBounds, cancel: cancel, hover: mygo.Point{X: -1, Y: -1}}
	w.dpi = d.petDisplay.ScaleFactor
	var err error
	mygo.RunOnMain(func() {
		if shownPet != nil {
			err = errors.New("桌宠已打开")
			return
		}
		w.surface.setDisplay(d.petDisplay)
		if err = w.surface.open(w.bounds, w.dpi); err == nil {
			shownPet = w
			w.reduced = w.surface.reducedMotion()
		}
	})
	if err != nil {
		cancel()
		d.petVisible = false
		log.Printf("打开桌宠失败: %v", err)
		return nil
	}
	d.rolesMu.Lock()
	d.pet = w
	d.rolesMu.Unlock()
	d.petReady = false
	d.ignoring = runtime.GOOS == "darwin" // NSPanel starts click-through
	// WebP decoding never delays the main window or tray. A late result
	// belongs only to this surface, not a subsequent re-open.
	go func() {
		open := pet.Open
		if runtime.GOOS == "darwin" && nativeMainEnabled() {
			open = pet.OpenNative
		}
		art, loadErr := open(ctx, os.DirFS(filepath.Join(resourceDir, "web")), surfaceOrder)
		if ctx.Err() != nil {
			return
		}
		_, _ = d.perform(ctx, func() (DesktopReply, error) {
			if d.pet != w {
				return DesktopReply{}, nil
			}
			if loadErr != nil {
				log.Printf("加载桌宠失败: %v", loadErr)
				d.hidePetLocked(false)
				return DesktopReply{}, nil
			}
			w.art = art
			d.petReady = true
			now := time.Now()
			d.playPet(d.state, now)
			if d.drawPet(now) {
				d.updateFullscreen(now)
				if !verifyWindow && d.petVisible && !d.fullscreen.suppressed {
					w.ShowInactive()
				}
			}
			return DesktopReply{}, nil
		})
	}()
	return w
}

func (w *petWindow) NativeHandle() uintptr  { return w.surface.handle }
func (w *petWindow) Bounds() mygo.Rectangle { return w.bounds }
func (w *petWindow) SetPosition(x, y int) {
	b := w.bounds
	b.X, b.Y = x, y
	w.SetBounds(b)
}
func (w *petWindow) SetBounds(b mygo.Rectangle) {
	if b == w.bounds {
		return
	}
	w.bounds = b
	mygo.RunOnMain(func() { w.surface.move(b, w.dpi) })
}
func (w *petWindow) ShowInactive() { mygo.RunOnMain(func() { w.surface.show(true) }) }
func (w *petWindow) Hide()         { mygo.RunOnMain(func() { w.closeMenu(); w.surface.show(false) }) }
func (w *petWindow) SetIgnoreMouseEvents(ignore bool) {
	mygo.RunOnMain(func() { w.surface.ignore(ignore) })
}

func (d *Desktop) closePet() {
	w := d.pet
	if w == nil {
		return
	}
	w.cancel()
	d.rolesMu.Lock()
	d.pet = nil
	d.rolesMu.Unlock()
	mygo.RunOnMain(func() {
		if shownPet == w {
			shownPet = nil
			w.closeMenu()
			w.surface.close()
		}
	})
	w.art = nil
	w.nextFrame, w.nextAmbient = time.Time{}, time.Time{}
	d.petReady = false
	d.ignoring = false
}

func (d *Desktop) refreshPetDisplay() {
	screens := desktopDisplays()
	available := availableScreens(screens)
	if len(available) == 0 {
		return
	}
	dragInterrupted := d.drag != nil
	if d.drag != nil {
		d.drag.screens = screens
		if dragScreenPresent(screens, d.drag.screen) && dragScreenPresent(screens, d.petDisplay) {
			return
		}
		d.drag = nil
	}
	screen, b, temporary := locatePet(available, d.petPreference)
	changed := dragInterrupted || screen.ID != d.petDisplay.ID || screen.WorkArea != d.petDisplay.WorkArea || screen.ScaleFactor != d.petDisplay.ScaleFactor || temporary != d.petTemporary
	d.petDisplay, d.petTemporary = screen.Display, temporary
	w := d.pet
	if changed {
		d.petBounds = b
		d.resetDock()
		d.steps = nil
		d.state = petHome(b, screen.WorkArea)
	}
	if w == nil {
		return
	}
	before := w.reduced
	mygo.RunOnMain(func() {
		if dragInterrupted {
			w.surface.cancelCapture()
		}
		w.surface.setDisplay(screen.Display)
		if changed {
			w.closeMenu()
			w.dpi, w.bounds = screen.ScaleFactor, b
			w.surface.move(b, w.dpi)
		}
		w.reduced = w.surface.reducedMotion()
	})
	if changed || before != w.reduced {
		d.playPet(d.state, time.Now())
	}
}

func (d *Desktop) playPet(name string, now time.Time) {
	w := d.pet
	if d.screenLocked || w == nil || w.art == nil {
		return
	}
	w.turn = 0
	w.nextAmbient = time.Time{}
	d.paintPose(name, now)
	if !w.reduced && !w.art.Docked(name) && d.drag == nil {
		if _, after := w.art.Ambient(name, 0); after > 0 {
			w.nextAmbient = now.Add(after)
		}
	}
}
func (d *Desktop) paintPose(name string, now time.Time) {
	w := d.pet
	w.name, w.since = name, now
	hit := pet.HitBox(name)
	d.hit = mygo.Rectangle{X: hit.Min.X, Y: hit.Min.Y, Width: hit.Dx(), Height: hit.Dy()}
	w.nextFrame = now
}

// Waving can uncover the exact pixel that received the first press.
// Preserve just that gesture while AppKit determines the click count.
func (w *petWindow) pointerHit(now time.Time) bool {
	if !w.clickUntil.IsZero() {
		if now.Before(w.clickUntil) && max(abs(w.hover.X-w.clickPoint.X), abs(w.hover.Y-w.clickPoint.Y)) <= 2 {
			return true
		}
		w.clickUntil = time.Time{}
	}
	return w.art.Hit(w.hover.X, w.hover.Y)
}

func (d *Desktop) drawPet(now time.Time) bool {
	w := d.pet
	if d.screenLocked || w == nil || w.art == nil || d.fullscreen.suppressed {
		return false
	}
	if !w.nextAmbient.IsZero() && !now.Before(w.nextAmbient) && d.drag == nil {
		name, _ := w.art.Ambient(d.state, w.turn)
		w.turn++
		_, after := w.art.Ambient(d.state, w.turn)
		w.nextAmbient = now.Add(after)
		if name != w.name {
			d.paintPose(name, now)
		}
	}
	if w.nextFrame.IsZero() || now.Before(w.nextFrame) {
		if !w.clickUntil.IsZero() && !now.Before(w.clickUntil) && d.drag == nil {
			d.setIgnoring(!w.pointerHit(now))
		}
		return true
	}
	frame, delay := w.art.Paint(w.name, now.Sub(w.since), w.dpi, w.reduced, w.focus)
	var err error
	mygo.RunOnMain(func() {
		err = w.surface.present(frame, delay > 0)
	})
	if err != nil {
		log.Printf("绘制桌宠失败: %v", err)
		d.hidePetLocked(false)
		return false
	}
	if runtime.GOOS == "darwin" && d.drag == nil {
		d.setIgnoring(!w.pointerHit(now))
	}
	w.nextFrame = time.Time{}
	if delay > 0 {
		w.nextFrame = now.Add(delay)
	}
	return true
}

func (w *petWindow) nextPaint(interval time.Duration) time.Duration {
	if !w.clickUntil.IsZero() {
		interval = min(interval, time.Until(w.clickUntil))
	}
	if !w.nextFrame.IsZero() {
		interval = min(interval, time.Until(w.nextFrame))
	}
	if !w.nextAmbient.IsZero() {
		interval = min(interval, time.Until(w.nextAmbient))
	}
	return interval
}
