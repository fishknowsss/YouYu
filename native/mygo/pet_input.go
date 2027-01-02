package main

import (
	"log"
	"time"

	"github.com/egoist/mygo"
)

type dragStart struct {
	cursor        mygo.Point
	bounds        mygo.Rectangle
	last          mygo.Point
	screen        mygo.Display
	screens       []mygo.Display
	since         time.Time
	moved, lifted bool
}

func (d *Desktop) handlePetInput(event petInput) {
	w := d.pet
	if w == nil || event.owner != w || !d.petReady {
		return
	}
	if event.op == "pointer" {
		w.hover = event.cursor
		if d.drag == nil && !d.screenLocked {
			d.setIgnoring(!w.pointerHit(time.Now()))
		}
		return
	}
	if event.op == "display" {
		d.refreshPetDisplay()
		return
	}
	if d.screenLocked || d.fullscreen.suppressed {
		return
	}
	now := time.Now()
	if w.menuVisible.Load() && (event.op == "startDrag" || event.op == "showMain") {
		mygo.RunOnMain(w.closeMenu)
	}
	if event.op != "resume" {
		w.clickUntil = time.Time{}
	}
	d.resumePet(now)
	switch event.op {
	case "resume":
		return
	case "startDrag":
		d.resetDock()
		d.steps = nil
		d.drag = &dragStart{
			cursor: event.cursor, bounds: w.bounds, last: event.cursor, since: now,
			screen: d.petDisplay, screens: desktopDisplays(),
		}
		w.nextAmbient = time.Time{}
		w.focus = false
		w.nextFrame = now
		d.setIgnoring(false)
	case "stopDrag":
		if d.drag == nil {
			return
		}
		d.movePet(now, event.cursor)
		drag := d.drag
		d.drag = nil
		if drag.moved {
			b, state := settlePet(w.bounds, d.petDisplay.WorkArea)
			w.SetBounds(b)
			d.petBounds = b
			if state == "fallRecover" {
				d.landPet(now, false)
			} else {
				d.setState(state)
			}
			d.rememberPet()
		} else if drag.lifted {
			d.landPet(now, true)
		} else {
			d.petAction("wave", 220*time.Millisecond, now)
			if interval := petDoubleClickInterval(); interval > 0 {
				at := mygo.Point{X: drag.cursor.X - drag.bounds.X, Y: drag.cursor.Y - drag.bounds.Y}
				if w.art.Hit(at.X, at.Y) {
					w.clickPoint, w.clickUntil = at, drag.since.Add(interval)
				}
			}
			d.recordPet("wave")
		}
	case "cancel":
		d.cancelPetDrag()
	case "wave":
		d.petAction("wave", 220*time.Millisecond, now)
	case "showMain":
		d.cancelPetDrag()
		d.petAction("jump", 180*time.Millisecond, now)
		d.showMain()
	case "focus", "blur":
		w.focus = event.op == "focus"
		w.nextFrame = now
	case "petMenu":
		if d.menu != nil && d.drag == nil {
			if w.menuSince.IsZero() {
				w.menuSince = now
			}
			d.openPetMenu(event.cursor)
		}
	case "hide":
		d.hidePetLocked(true)
		return
	}
	d.recordPet(event.op)
}

func (d *Desktop) recordPet(op string) {
	if verification.interaction != nil {
		if err := verification.interaction(op); err != nil {
			log.Printf("记录桌宠测试失败: %v", err)
		}
	}
}

func petHome(b, work mygo.Rectangle) string {
	_, state := settlePet(b, work)
	if state == "fallRecover" {
		return "idle"
	}
	return state
}

func (d *Desktop) petAction(action string, extra time.Duration, now time.Time) {
	d.resetDock()
	w := d.pet
	home := d.state
	if home == "edgeRightBlink" || home == "edgeLeftBlink" || home == "wave" || home == "jump" || home == "fallRecover" || home == "bottomDizzy" || home == "bottomAngry" {
		home = petHome(w.bounds, d.petDisplay.WorkArea)
	}
	d.setState(action)
	d.steps = []stateStep{{home, now.Add(w.art.Duration(action) + extra)}}
}

func (d *Desktop) landPet(now time.Time, lifted bool) {
	hold, dizzy, angry := 100*time.Millisecond, 180*time.Millisecond, 320*time.Millisecond
	if lifted {
		hold, dizzy, angry = 80*time.Millisecond, 160*time.Millisecond, 260*time.Millisecond
	}
	art := d.pet.art
	first := now.Add(art.Duration("fallRecover") + hold)
	second := first.Add(art.Duration("bottomDizzy") + dizzy)
	third := second.Add(art.Duration("bottomAngry") + angry)
	d.setState("fallRecover")
	d.steps = []stateStep{{"bottomDizzy", first}, {"bottomAngry", second}, {"idle", third}}
}

func dragScreenPresent(screens []mygo.Display, want mygo.Display) bool {
	for _, s := range screens {
		if s.ID == want.ID && s.WorkArea == want.WorkArea && s.ScaleFactor == want.ScaleFactor {
			return true
		}
	}
	return false
}

func (d *Desktop) cancelPetDrag() {
	if d.drag == nil || d.pet == nil {
		return
	}
	start := d.drag.screen
	if len(d.drag.screens) > 0 {
		start = chooseDisplay(d.drag.screens, start.ID, start.Label, d.drag.bounds)
	}
	d.placePet(clampPet(d.drag.bounds, start.WorkArea), start, time.Now())
	d.drag = nil
	d.playPet(d.state, time.Now())
}

func (d *Desktop) movePet(now time.Time, p mygo.Point) {
	drag, w := d.drag, d.pet
	if drag == nil || w == nil {
		return
	}
	if drag.moved && p == drag.last {
		return
	}
	x, y := p.X-drag.cursor.X, p.Y-drag.cursor.Y
	delta := p.X - drag.last.X
	drag.last = p
	from := pointerScale(drag.screen)
	if !drag.moved && float64(max(abs(x), abs(y))) <= 7*from {
		if !drag.lifted && now.Sub(drag.since) >= 180*time.Millisecond {
			drag.lifted = true
			d.playPet("liftHold", now)
		}
		return
	}
	next := w.name
	if float64(abs(delta)) > 6*from || abs(x)*4 > abs(y)*5 {
		if delta == 0 {
			delta = x
		}
		if delta > 0 {
			next = "walkRight"
		} else {
			next = "walkLeft"
		}
	} else if !drag.moved {
		next = "drag"
	}
	drag.moved = true
	if next != w.name {
		d.playPet(next, now)
	}
	display := pointerScreen(p, drag.screens, d.petDisplay)
	b := draggedPet(drag.bounds, drag.cursor, p, from, pointerScale(display), display.WorkArea)
	d.placePet(b, display, now)
}

func (d *Desktop) placePet(b mygo.Rectangle, display mygo.Display, now time.Time) {
	w := d.pet
	changed := display.ID != d.petDisplay.ID || w.dpi != display.ScaleFactor
	d.petDisplay = display
	d.petBounds = b
	if changed {
		w.dpi = display.ScaleFactor
		w.nextFrame = now
		w.bounds = b
		mygo.RunOnMain(func() {
			w.surface.setDisplay(display)
			w.surface.move(b, w.dpi)
		})
	} else if w.bounds != b {
		w.SetBounds(b)
	}
}
