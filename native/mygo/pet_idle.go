package main

import (
	"log"
	"math"
	"time"

	"github.com/egoist/mygo"
)

type petDrop struct {
	from, to mygo.Rectangle
	start    time.Time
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
		d.layoutNotice()
		if progress >= 1 {
			d.drop = nil
			d.setState("bottomDizzy")
			d.steps = []stateStep{{"bottomAngry", now.Add(650 * time.Millisecond)}, {"idle", now.Add(1500 * time.Millisecond)}, {"bottomSleep", now.Add(2600 * time.Millisecond)}}
			if err := d.savePosition(); err != nil {
				log.Printf("桌宠位置保存失败: %v", err)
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
	if (side == "topSleep" && elapsed >= 52*time.Second) || (side != "topSleep" && elapsed >= 65*time.Second) {
		from := d.pet.Bounds()
		a := mygo.Screen.DisplayMatching(from).WorkArea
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
	if elapsed >= 28*time.Second {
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
