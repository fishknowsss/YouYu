// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"bytes"
	"embed"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"image"
	"image/color"
	"image/png"
	"math"
	"runtime"
	"time"
)

//go:embed assets/native-logo.png
var brand []byte

//go:embed assets/native-caption.png
var caption []byte

//go:embed assets/preview-*-1.png assets/idle-*-1.png assets/title-1.png
var previewFiles embed.FS

type markSize int

const (
	homeMark markSize = iota
	pickerMark
	quickMark
)

var markFilenames = [...]string{"idle-", "idle-picker-", "idle-quick-"}

type marks struct {
	idle, active, ink, small *ui.Bitmap
	restImages               [len(markFilenames)]*ui.Bitmap
	dark, titleAtOne         bool
}

func sampledMark(name string) *ui.Bitmap {
	file, err := previewFiles.Open("assets/" + name + "-1.png")
	if err != nil {
		panic(err)
	}
	defer file.Close()
	img, err := png.Decode(file)
	if err != nil {
		panic(err)
	}
	bitmap, err := desktopBitmap(img)
	if err != nil {
		panic(err)
	}
	return bitmap
}
func (m *marks) rest(dark bool, size markSize) *ui.Bitmap {
	if dark != m.dark {
		clear(m.restImages[:])
		m.dark = dark
	}
	slot := &m.restImages[size]
	if *slot == nil {
		theme := "light"
		if dark {
			theme = "dark"
		}
		*slot = sampledMark(markFilenames[size] + theme)
	}
	return *slot
}

func (m *marks) title(atOne bool) *ui.Bitmap {
	if m.small == nil || m.titleAtOne != atOne {
		if atOne {
			m.small = sampledMark("title")
		} else {
			picture, err := ui.DecodeBitmap(caption)
			if err != nil {
				panic(err)
			}
			m.small = picture
		}
		m.titleAtOne = atOne
	}
	return m.small
}

func (h *home) logos() *marks {
	m := &h.marks
	if m.active != nil {
		return m
	}
	img, err := png.Decode(bytes.NewReader(brand))
	if err != nil {
		panic(err)
	}
	b := img.(*image.NRGBA)
	a := image.NewNRGBA(b.Bounds())
	c := image.NewNRGBA(b.Bounds())
	for y := range b.Bounds().Dy() {
		for x := range b.Bounds().Dx() {
			pixel := b.NRGBAAt(x, y)
			v := uint8(min(255., (.2126*float64(pixel.R)+.7152*float64(pixel.G)+.0722*float64(pixel.B))*1.02))
			a.SetNRGBA(x, y, color.NRGBA{v, v, v, uint8(.62 * float64(pixel.A))})

			c.SetNRGBA(x, y, color.NRGBA{217, 173, 248, pixel.A})
		}
	}
	m.idle, m.active, m.ink = ui.NewBitmap(a), ui.NewBitmap(b), ui.NewBitmap(c)
	return m
}

const revealStartMS = gatherMS + openingStartMS
const modeMotionMS = revealStartMS + openingMS

func (h *home) initMotion() {
	h.moving = ui.NewSignal[float32](-1)
	h.loop = ui.OnFrame(func(f ui.Frame) bool {
		t := h.moving.Peek()
		if t < 0 {
			return false
		}
		// A frame already queued when the user reversed can predate the press.
		if f.Now.Before(h.begin) {
			return true
		}
		delta := float32(f.Now.Sub(h.begin)) / float32(time.Millisecond)
		h.begin = f.Now
		if h.returning {
			delta = -delta
		}
		t = max(0, min(modeMotionMS, t+delta))
		if (runtime.GOOS == "windows" || runtime.GOOS == "darwin") && h.entering && !h.returning && t < gatherMS && h.prepareCursor >= 0 {
			// Leave the first submission to the press and the animation.
			if h.gatherStarted {
				h.prepareDashboard()
			} else {
				h.gatherStarted = true
			}
		}
		if pro := (t >= gatherMS) == h.entering; pro != h.pro.Peek() {
			if h.returning {
				h.page.Set(h.fromPage)
			} else {
				h.page.Set(h.toPage)
			}
			h.pro.Set(pro)
			if h.spring != nil {
				h.spring(pro, true)
			}
		}
		if t == modeMotionMS || t == 0 && h.returning {
			h.moving.Set(-1)
			return false
		}
		h.moving.Set(t)
		return true
	})
	h.loop.Stop()
}
func (h *home) confirmInstant(epoch uint64, width, height int, viewportW, viewportH float32) {
	if epoch == h.resizeEpoch.Load() && h.instantFrom.Width > 0 && abs(width-int(viewportW+.5)) <= 1 && abs(height-int(viewportH+.5)) <= 1 {
		h.commitInstant()
	}
}
func (h *home) commitInstant() {
	h.instantFrom = ui.Size{}
	h.page.Set(h.toPage)
	h.pro.Set(h.aim)
}

func (h *home) toggle() {
	h.aim = !h.aim
	h.unlockClicks = 0
	c := ui.Current()
	if c.Preferences().ReduceMotion {
		h.loop.Stop()
		h.moving.Set(-1)
		h.returning = false
		h.toPage = 0
		if h.aim == h.pro.Peek() {
			h.toPage = h.page.Peek()
		}
		// Until the surface changes, the previous content is still on
		// screen. Never fit the next page to the previous viewport.
		h.instantFrom = c.Size().Get()
		if h.win.Load() == nil {
			h.commitInstant()
		}
		if h.spring != nil {
			h.spring(h.aim, false)
		} else {
			h.scheduleResize(h.aim, false, 0)
		}
		return
	}
	h.instantFrom = ui.Size{}
	if h.moving.Peek() < 0 {
		if runtime.GOOS == "darwin" && h.aim {
			if fonts, ok := any(c).(interface{ PrepareDesktopFonts() }); ok {
				fonts.PrepareDesktopFonts()
			}
		}
		h.fromPage, h.toPage = h.page.Peek(), 0
		h.glyphCursor = 0
		h.entering = h.aim
		h.returning = false
		h.moving.Set(0)
	} else {
		h.returning = !h.returning
	}
	if h.spring == nil {
		t := h.moving.Peek()
		until := float32(gatherMS) - t
		if h.returning {
			until = -until
		}
		h.scheduleResize(h.aim, true, time.Duration(until*float32(time.Millisecond)))
	}
	h.begin = c.Now()
	h.loop.Start()
}
func norm(t float32) float32       { return min(1, max(0, t)) }
func ease(t float32) float32       { t = norm(t); return t * t * (3 - 2*t) }
func lerp(a, b, t float32) float32 { return a + (b-a)*t }
func (h *home) fading(y float32) func() float32 {
	return func() float32 {
		t := h.moving.Get()
		if t < 0 {
			return 1
		}
		if t >= gatherMS && t < revealStartMS {
			return 0
		}
		if t < gatherMS {
			return 1 - .82*ui.EaseOut(t/gatherMS)
		}
		delay := revealDelayMS * norm(y/600)
		return .09 + .91*ui.CubicBezier(.38, 0, .34, 1)(norm((t-revealStartMS-delay)/(revealMS-delay)))
	}
}

type pose struct{ x, y, w, h, angle float32 }

func (h *home) mark(pro bool) pose {
	if pro {
		return pose{174.5, titleBarHeight / 2, 23, 23, 0}
	}
	d := h.data.Peek()
	if d.Status == "failed" && h.busy.Peek() != "start" {
		return pose{190, 170 - 43, 146 * .76, 146 * .76, 0}
	}
	if hasNativeSource(d) || d.Status == "failed" || d.Status == "running" {
		home := pose{190, 170, 146, 146, 0}
		if !h.pro.Peek() {
			return mixPose(home, pose{190, 170 - 106, 146 * .438356, 146 * .438356, 0}, h.picker.Peek())
		}
		return home
	}
	return pose{190, 147.5, 108, 108, 0}
}
func mixPose(a, b pose, k float32) pose {
	return pose{lerp(a.x, b.x, k), lerp(a.y, b.y, k), lerp(a.w, b.w, k), lerp(a.h, b.h, k), lerp(a.angle, b.angle, k)}
}
func (q pose) matrix() ui.Matrix {
	sin, cos := math.Sincos(float64(q.angle) * math.Pi / 180)
	return ui.Matrix{A: float32(cos) * q.w, B: float32(sin) * q.w, C: -float32(sin) * q.h, D: float32(cos) * q.h, X: q.x, Y: q.y}
}
func (q pose) logo(p *ui.Painter, bitmap *ui.Bitmap, opacity float32) {
	if opacity <= 0 {
		return
	}
	q.w /= 146
	q.h /= 146
	w, h := bitmap.Size()
	p.Transform(q.matrix(), func() {
		p.ImageRegion(bitmap, ui.Rect{W: float32(w), H: float32(h)}, ui.Rect{X: -73, Y: -73, W: 146, H: 146}, ui.ImageOptions{Tint: s.RGBA(255, 255, 255, norm(opacity))})
	})
}
func cover(p *ui.Painter, r ui.Rect, center pose, t float32) {
	if t >= 1 {
		return
	}
	if t <= 0 {
		p.Fill(r, paper, 0)
		return
	}
	var path ui.Path
	path.MoveTo(0, 0).LineTo(r.W, 0).LineTo(r.W, r.H).LineTo(0, r.H).Close().FillRule(ui.EvenOdd)
	dx, dy := max(center.x, r.W-center.x), max(center.y, r.H-center.y)
	knots := [...]float32{0, .106, .235, .38, .54, .68, .79, .9, 1}
	pos := t * 8
	i := min(7, int(pos))
	at := func(j int, tangent float64) (float32, float32) {
		u := rim[j]
		x, y := math.Cos(u[0]*math.Pi/180), math.Sin(u[0]*math.Pi/180)
		rad := func(v float32) float32 { return v * (float32(u[1]) + .89*v*v) }
		rr := lerp(rad(knots[i]), rad(knots[i+1]), pos-float32(i))
		return center.x + dx*rr*float32(x-y*tangent), center.y + dy*rr*float32(y+x*tangent)
	}
	// MyGo reserves a mask for the complete path before clipping. Keep
	// every visible cubic intact. Outside the same edge a straight segment
	// has identical winding, and consecutive outside segments can meet there.
	type segment struct {
		x, y, cx, cy, tx, ty float32
		outside              int
	}
	var segments [len(rim)]segment
	x0, y0 := at(0, 0)
	for j := range rim {
		next := (j + 1) % len(rim)
		handle := math.Mod(rim[next][0]-rim[j][0]+360, 360) * math.Pi / 180 * .44
		a, b := at(j, handle)
		c, d := at(next, -handle)
		x, y := at(next, 0)
		side := 0
		if max(x0, a, c, x) < -2 {
			side |= 1
		}
		if min(x0, a, c, x) > r.W+2 {
			side |= 2
		}
		if max(y0, b, d, y) < -2 {
			side |= 4
		}
		if min(y0, b, d, y) > r.H+2 {
			side |= 8
		}
		segments[j] = segment{x, y, a, b, c, d, side}
		x0, y0 = x, y
	}
	joint := func(i int) (float32, float32) {
		q := segments[i]
		edges := q.outside & segments[(i+1)%len(segments)].outside
		if edges&3 != 0 {
			q.x = min(r.W+2, max(-2, q.x))
		}
		if edges&12 != 0 {
			q.y = min(r.H+2, max(-2, q.y))
		}
		return q.x, q.y
	}
	path.MoveTo(joint(len(segments) - 1))
	for i, q := range segments {
		if q.outside == 0 {
			path.CubeTo(q.cx, q.cy, q.tx, q.ty, q.x, q.y)
		} else {
			path.LineTo(joint(i))
		}
	}
	path.Close()
	p.FillPath(&path, paper)
}
func (q pose) drop(p *ui.Painter, t, alpha float32) {
	if alpha <= 0 || q.w <= 0 {
		return
	}
	t = norm(t)
	i := 0
	for i < 4 && float32(offsets[i+1]) < t {
		i++
	}
	u := (t - float32(offsets[i])) / float32(offsets[i+1]-offsets[i])
	var pts [38]float32
	for j := range pts {
		pts[j] = lerp(float32(contours[i][j]), float32(contours[i+1][j]), u) - []float32{50, 26}[j%2]
	}
	var blob ui.Path
	blob.MoveTo(pts[0], pts[1])
	for j := 2; j < len(pts); j += 6 {
		blob.CubeTo(pts[j], pts[j+1], pts[j+2], pts[j+3], pts[j+4], pts[j+5])
	}
	blob.Close()
	hue := ease(min(t/.43, (1-t)/.57))
	p.Transform(q.matrix(), func() {
		p.FillPath(&blob, s.RGBA(uint8(217-24*hue), uint8(173-35*hue), uint8(248-7*hue), alpha))
		p.Fill(ui.Rect{X: -11, Y: -8, W: 8, H: 3}, s.RGBA(255, 246, 255, .38*alpha), 1.5)
	})
}
func flight(a, b pose, t float32, expanding bool) pose {
	frames := compactFlight[:]
	if expanding {
		frames = expandingFlight[:]
	}
	at := norm(t) * float32(len(frames)-1)
	i := min(int(at), len(frames)-2)
	anchor := func(frame pose) pose {
		u := frame.x
		frame.x = lerp(a.x, b.x, u)
		frame.y += lerp(a.y, b.y, u)
		return frame
	}
	return mixPose(anchor(frames[i]), anchor(frames[i+1]), at-float32(i))
}

func (h *home) paint(p *ui.Painter, r ui.Rect) {
	if r.W <= 0 {
		return
	}
	t := h.moving.Peek()
	if t < 0 && h.pro.Peek() {
		q := h.mark(true)
		if p.Scale() == 1 {
			p.ImageRegion(h.marks.title(true), ui.Rect{}, ui.Rect{X: q.x - q.w/2, Y: q.y - q.h/2, W: q.w, H: q.h})
		} else {
			q.logo(p, h.marks.title(false), 1)
		}
		return
	}
	brands := h.logos()
	logo := func(pro bool) *ui.Bitmap {
		if pro || h.data.Peek().Status == "running" {
			return brands.active
		}
		return brands.idle
	}
	if t < 0 {
		if page := h.page.Peek(); page != 0 && page != 1 {
			return
		}
		q := h.mark(false)
		k := h.press.Peek()
		q.w *= k
		q.h *= k
		a := h.colorMix.Peek()
		idle := brands.idle
		picker := h.picker.Peek() == 1 && h.page.Peek() == 1 && k == 1
		if p.Scale() == 1 && (q.w == 146 || picker) && a < 1 {
			size := homeMark
			if picker {
				size = pickerMark
			}
			idle = brands.rest(p.Theme().Dark, size)
		}
		q.logo(p, idle, 1-a)
		q.logo(p, brands.active, a)
		return
	}
	e := h.entering
	a, b := h.mark(!e), h.mark(e)
	launch := a
	launch.y -= 12
	launch.w = 146 * .245
	launch.angle = -22
	duration, lean := float32(expandSettleMS), float32(-6)
	if !e {
		launch.y = a.y + 8
		launch.w = 146 * .158
		launch.angle = 10
		duration, lean = compactSettleMS, 6
	}
	launch.h = launch.w * 1.1
	if t < gatherMS {
		u := t / gatherMS
		cover(p, r, a, 1-ui.CubicBezier(.46, 0, .56, 1)(u))
		dip := pose{a.x + 3*a.w/146, a.y + 8*a.w/146, a.w * 1.065, a.w * .84, -4}
		elbow := pose{a.x, a.y, a.w * .65, a.w * .82, -11}
		var q pose
		switch {
		case u < .31:
			q = mixPose(a, dip, ui.CubicBezier(.22, 0, .46, 1)(u/.31))
		case u < .62:
			q = mixPose(dip, elbow, ui.CubicBezier(.36, 0, .64, .52)((u-.31)/.31))
		default:
			q = mixPose(elbow, launch, ui.CubicBezier(.24, .45, .42, 1)((u-.62)/.38))
		}
		q.logo(p, logo(!e), 1-ease((t-61)/85))
		q.logo(p, brands.ink, ease(min((t-48)/44.4, (gatherMS-t)/31.2)))
		k := ease((t - 94) / 74)
		tmp := flight(launch, b, 0, e)
		tmp.w *= k
		tmp.h *= k
		tmp.y = lerp(a.y, launch.y, k)
		tmp.drop(p, 0, 1)
		return
	}
	// Work only on frames already requested by the opaque transition.
	if h.entering && !h.returning && h.page.Peek() == 0 && t > gatherMS+8 && t < revealStartMS-8 && h.glyphCursor >= 0 {
		if warm, ok := any(p).(interface{ PrepareDesktopText(int) int }); ok {
			h.glyphCursor = warm.PrepareDesktopText(h.glyphCursor)
		}
	}
	t -= gatherMS
	cover(p, r, b, ui.CubicBezier(.23, .12, .48, .98)(norm((t-openingStartMS)/openingMS)))
	u := norm(t / flightMS)
	flight(launch, b, u, e).drop(p, u, 1-ease((t-contactMS)/94))
	if t < contactMS {
		return
	}
	t -= contactMS
	k := ui.CubicBezier(.33, 0, .23, 1)(norm(t / duration))
	q := b
	q.w = min(q.w, 36.5)
	q.h = q.w * .92
	q.angle = lean
	hit := pose{b.x, b.y, b.w * 1.018, b.h * .985, 1}
	if k < .71 {
		q = mixPose(q, hit, k/.71)
	} else {
		q = mixPose(hit, b, (k-.71)/.29)
	}
	q.logo(p, brands.ink, ease(min(t/45.9, (170-t)/68)))
	q.logo(p, logo(e), ease((t-34)/124))
}
