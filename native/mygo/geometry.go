package main

import (
	"math"

	"github.com/egoist/mygo"
)

func clampPet(b, a mygo.Rectangle) mygo.Rectangle {
	b.X = min(max(b.X, a.X), max(a.X, a.X+a.Width-b.Width))
	b.Y = min(max(b.Y, a.Y), max(a.Y, a.Y+a.Height-b.Height))
	return b
}

// Map the available travel, not the full screen. A window against either
// edge stays there even if the new work area needs a different window size.
func projectPosition(b, old, area mygo.Rectangle, width, height int) mygo.Rectangle {
	axis := func(v, from, oldSize, extent, start, travel int) int {
		if oldSize <= 0 {
			return v
		}
		if oldSize <= extent {
			return start + max(0, travel)/2
		}
		f := (float64(v) - float64(from)) / float64(oldSize-extent)
		return start + int(math.Round(min(1., max(0., f))*float64(max(0, travel))))
	}
	x := axis(b.X, old.X, old.Width, b.Width, area.X, area.Width-width)
	y := axis(b.Y, old.Y, old.Height, b.Height, area.Y, area.Height-height)
	return clampPet(mygo.Rectangle{X: x, Y: y, Width: width, Height: height}, area)
}

// MyGo reports each Windows monitor in that monitor's own DIP scale.
// Two such rectangles may overlap. Prefer the live monitor ID, then the
// saved device label. Use geometry for old preferences or a missing screen.
func chooseDisplay(screens []mygo.Display, id int64, label string, b mygo.Rectangle) mygo.Display {
	if id != 0 {
		for _, s := range screens {
			if s.ID == id {
				return s
			}
		}
	}
	best, area := mygo.Display{}, -1
	for _, s := range screens {
		if label != "" && s.Label == label {
			return s
		}
		r := s.Bounds
		w := min(b.X+b.Width, r.X+r.Width) - max(b.X, r.X)
		h := min(b.Y+b.Height, r.Y+r.Height) - max(b.Y, r.Y)
		if n := max(w, 0) * max(h, 0); n > area {
			best, area = s, n
		}
	}
	return best
}

// Keep the point under the pointer fixed in logical units even where the
// physical-to-logical conversion changes across a monitor boundary.
func draggedPet(b mygo.Rectangle, start, end mygo.Point, from, to float64, work mygo.Rectangle) mygo.Rectangle {
	b.X += int(math.Round(float64(end.X)/to)) - int(math.Round(float64(start.X)/from))
	b.Y += int(math.Round(float64(end.Y)/to)) - int(math.Round(float64(start.Y)/from))
	return clampPet(b, work)
}

// Match the Windows 1.x release's 44 DIP snap and 18 DIP dock thresholds.
func settlePet(b, a mygo.Rectangle) (mygo.Rectangle, string) {
	b = clampPet(b, a)
	maxX, maxY := a.X+a.Width-b.Width, a.Y+a.Height-b.Height
	if b.X-a.X <= 44 {
		b.X = a.X
	} else if maxX-b.X <= 44 {
		b.X = maxX
	}
	if b.Y-a.Y <= 44 {
		b.Y = a.Y
	} else if maxY-b.Y <= 44 {
		b.Y = maxY
	}
	left, right := abs(b.X-a.X) <= 18, abs(maxX-b.X) <= 18
	if abs(b.Y-a.Y) <= 18 && !left && !right {
		return b, "topSleep"
	}
	if abs(maxY-b.Y) <= 18 && !left && !right {
		return b, "bottomSleep"
	}
	if left && (!right || abs(b.X-a.X) <= abs(maxX-b.X)) {
		return b, "edgeLeft"
	}
	if right {
		return b, "edgeRight"
	}
	return b, "fallRecover"
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
