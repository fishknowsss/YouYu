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

// Keep the notice next to the pet inside the same work area.
func noticeBounds(p, a mygo.Rectangle) mygo.Rectangle {
	left, right := p.X-a.X, a.X+a.Width-p.X-p.Width
	anchors := []string{"above", "left", "below"}
	if a.Y+a.Height-p.Y-p.Height <= 18 {
		if right < left {
			anchors[1] = "right"
		}
	} else if left <= 18 {
		anchors = []string{"right", "above", "below"}
	} else if right <= 18 {
		anchors = []string{"left", "above", "below"}
	} else if p.Y-a.Y <= 18 {
		anchors = []string{"below", "left", "above"}
		if right < left {
			anchors[1] = "right"
		}
	} else {
		anchors = []string{"above", "right", "below"}
		if right < left {
			anchors[1] = "left"
		}
	}
	candidate := func(anchor string) mygo.Rectangle {
		b := mygo.Rectangle{Width: 336, Height: 188}
		x := int(math.Floor(float64(p.X) + float64(p.Width-b.Width)/2 + 0.5))
		y := int(math.Floor(float64(p.Y) + float64(p.Height-b.Height)/2 + 0.5))
		switch anchor {
		case "above":
			b.X, b.Y = x, p.Y-b.Height-12
		case "below":
			b.X, b.Y = x, p.Y+p.Height+12
		case "left":
			b.X, b.Y = p.X-b.Width-12, y
		case "right":
			b.X, b.Y = p.X+p.Width+12, y
		}
		return b
	}
	for _, anchor := range anchors {
		b := candidate(anchor)
		if b.X >= a.X+12 && b.Y >= a.Y+12 && b.X+b.Width <= a.X+a.Width-12 && b.Y+b.Height <= a.Y+a.Height-12 {
			return b
		}
	}
	b := candidate(anchors[0])
	b.X = min(max(b.X, a.X+12), max(a.X+12, a.X+a.Width-12-b.Width))
	b.Y = min(max(b.Y, a.Y+12), max(a.Y+12, a.Y+a.Height-12-b.Height))
	return b
}

// macNoticeBounds pins desktop notices consistently to the bottom-right corner
// of the primary screen work area on macOS, independent of desktop pet placement.
func macNoticeBounds(a mygo.Rectangle) mygo.Rectangle {
	const (
		width  = 336
		height = 188
		margin = 16
	)
	x := a.X + a.Width - width - margin
	y := a.Y + a.Height - height - margin
	minX, minY := a.X+12, a.Y+12
	if x < minX {
		x = minX
	}
	if y < minY {
		y = minY
	}
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}
