package main

import (
	"math"
	"time"

	"github.com/egoist/mygo"
)

const (
	edgeSleepAfter = 28 * time.Second
	edgeFallAfter  = 65 * time.Second
	topFallAfter   = 52 * time.Second
)

type petDrop struct {
	from, to mygo.Rectangle
	start    time.Time
}

// Keep the sprite in place while the pointer is in its menu. Resume the
// rest of a fall or a pose instead of catching up in a single frame.
func (d *Desktop) resumePet(now time.Time) {
	w := d.pet
	if w == nil || w.menuSince.IsZero() || w.menuVisible.Load() {
		return
	}
	delta := now.Sub(w.menuSince)
	shift := func(t *time.Time) {
		if !t.IsZero() {
			*t = t.Add(delta)
		}
	}
	if d.drop != nil {
		shift(&d.drop.start)
	}
	for i := range d.steps {
		shift(&d.steps[i].until)
	}
	shift(&w.nextAmbient)
	shift(&w.since)
	d.dockSide = ""
	w.menuSince = time.Time{}
	w.nextFrame = now
}

// Without the old cursor poll a completely still pose needs its own deadline.
// Blinking is a timed step; sleeping must not keep an expired blink timer alive.
func (d *Desktop) nextDockTick(now time.Time, idle time.Duration) time.Duration {
	if d.drag != nil || d.drop != nil || len(d.steps) > 0 {
		return idle
	}
	switch d.state {
	case "edgeLeft", "edgeRight", "edgeLeftBlink", "edgeRightBlink", "edgeLeftSleep", "edgeRightSleep", "topSleep":
	default:
		return idle
	}
	if d.dockSide == "" {
		return 0
	}
	switch d.state {
	case "topSleep":
		return d.dockSince.Add(topFallAfter).Sub(now)
	case "edgeLeftSleep", "edgeRightSleep":
		return d.dockSince.Add(edgeFallAfter).Sub(now)
	default:
		return min(d.nextBlink.Sub(now), d.dockSince.Add(edgeSleepAfter).Sub(now))
	}
}

func (d *Desktop) tickDock(now time.Time) {
	if !d.petVisible || d.pet == nil || d.drag != nil {
		d.resetDock()
		return
	}
	if fall := d.drop; fall != nil {
		progress := min(1., float64(now.Sub(fall.start))/float64(620*time.Millisecond))
		eased := 1 - math.Pow(1-progress, 3)
		r := fall.from
		r.X += int(math.Round(float64(fall.to.X-r.X) * eased))
		r.Y += int(math.Round(float64(fall.to.Y-r.Y) * eased))
		d.pet.SetBounds(r)
		if progress >= 1 {
			d.drop = nil
			d.setState("bottomDizzy")
			d.steps = []stateStep{{"bottomAngry", now.Add(650 * time.Millisecond)}, {"idle", now.Add(1500 * time.Millisecond)}, {"bottomSleep", now.Add(2600 * time.Millisecond)}}
			if !d.petTemporary {
				d.rememberPet()
			}
		}
		return
	}
	if len(d.steps) > 0 {
		return
	}
	side := ""
	switch d.state {
	case "edgeLeft", "edgeLeftBlink", "edgeLeftSleep":
		side = "edgeLeft"
	case "edgeRight", "edgeRightBlink", "edgeRightSleep":
		side = "edgeRight"
	case "topSleep":
		side = "topSleep"
	default:
		d.resetDock()
		return
	}
	if d.dockSide != side {
		d.dockSide = side
		d.dockSince = now
		d.nextBlink = now.Add(7 * time.Second)
	}
	elapsed := now.Sub(d.dockSince)
	if (side == "topSleep" && elapsed >= topFallAfter) || (side != "topSleep" && elapsed >= edgeFallAfter) {
		from := d.pet.Bounds()
		a := d.petDisplay.WorkArea
		to := from
		inset := int(math.Round(float64(to.Width) * .45))
		lo, hi := a.X+inset, a.X+a.Width-to.Width-inset
		if hi > lo {
			to.X = min(max(from.X, lo), hi)
		} else {
			to.X = a.X + (a.Width-to.Width)/2
		}
		to.Y = a.Y + a.Height - to.Height
		d.setState("fallRecover")
		d.drop = &petDrop{from, to, now}
		d.dockSide = ""
		return
	}
	if side == "topSleep" {
		return
	}
	if elapsed >= edgeSleepAfter {
		if d.state != side+"Sleep" {
			d.setState(side + "Sleep")
		}
	} else if !now.Before(d.nextBlink) {
		d.setState(side + "Blink")
		d.steps = []stateStep{{side, now.Add(900 * time.Millisecond)}}
		d.nextBlink = now.Add(7 * time.Second)
	}
}
func (d *Desktop) resetDock() { d.dockSide = ""; d.drop = nil }
