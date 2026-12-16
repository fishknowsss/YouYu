package main

import (
	"log"
	"time"

	"github.com/egoist/mygo"
)

type dragStart struct {
	cursor        mygo.Point
	bounds        mygo.Rectangle
	lastX         int
	since         time.Time
	moved, lifted bool
}

func (d *Desktop) handlePetInput(event petInput) {
	w := d.pet
	if w == nil || event.owner != w || !d.petReady {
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
	switch event.op {
	case "startDrag":
		d.resetDock()
		d.steps = nil
		d.drag = &dragStart{cursor: event.cursor, bounds: w.bounds, lastX: event.cursor.X, since: now}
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
			b, state := settlePet(w.bounds, mygo.Screen.DisplayMatching(w.bounds).WorkArea)
			w.SetBounds(b)
			d.petBounds = b
			if state == "fallRecover" {
				d.landPet(now, false)
			} else {
				d.setState(state)
			}
			d.layoutNotice()
			if err := d.savePosition(); err != nil {
				log.Printf("保存桌宠位置失败: %v", err)
			}
		} else if drag.lifted {
			d.landPet(now, true)
		} else {
			d.petAction("wave", 220*time.Millisecond, now)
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
		if d.menu != nil {
			go d.menu.Popup(nil)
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

func petHome(b mygo.Rectangle) string {
	_, state := settlePet(b, mygo.Screen.DisplayMatching(b).WorkArea)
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
		home = petHome(w.bounds)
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

func (d *Desktop) cancelPetDrag() {
	if d.drag == nil || d.pet == nil {
		return
	}
	d.pet.SetBounds(d.drag.bounds)
	d.petBounds = d.drag.bounds
	d.drag = nil
	d.playPet(d.state, time.Now())
	d.layoutNotice()
}

func (d *Desktop) movePet(now time.Time, p mygo.Point) {
	drag, w := d.drag, d.pet
	if drag == nil || w == nil {
		return
	}
	x, y := p.X-drag.cursor.X, p.Y-drag.cursor.Y
	delta := p.X - drag.lastX
	drag.lastX = p.X
	if !drag.moved && abs(x) <= 7 && abs(y) <= 7 {
		if !drag.lifted && now.Sub(drag.since) >= 180*time.Millisecond {
			drag.lifted = true
			d.playPet("liftHold", now)
		}
		return
	}
	next := w.name
	if abs(delta) > 6 || abs(x)*4 > abs(y)*5 {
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
	b := drag.bounds
	b.X += x
	b.Y += y
	if b == w.bounds {
		return
	}
	display := mygo.Screen.DisplayNearestPoint(p)
	b = clampPet(b, display.WorkArea)
	if w.dpi != display.ScaleFactor {
		w.dpi = display.ScaleFactor
		w.nextFrame = now
	}
	if b != w.bounds {
		w.SetBounds(b)
		d.petBounds = b
		d.layoutNotice()
	}
}
