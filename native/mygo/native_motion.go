// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"bytes"
	_ "embed"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
	"image"
	"image/color"
	"image/png"
	"math"
	"sync"
	"time"
)

//go:embed assets/native-logo.png
var brand []byte

type marks struct{ idle, active, ink, small *ui.Bitmap }

var logos = sync.OnceValue(func() marks {
	img, err := png.Decode(bytes.NewReader(brand))
	if err != nil {
		panic(err)
	}
	// Filter in premultiplied alpha so the transparent outline cannot
	// bleed into the ink. The title mark uses its own 2x sample.
	scale := func(side int) *image.NRGBA {
		dst := image.NewNRGBA(image.Rect(0, 0, side, side))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
		return dst
	}
	const side = 292
	b := scale(side)
	a := image.NewNRGBA(image.Rect(0, 0, side, side))

	c := image.NewNRGBA(a.Bounds())
	for y := range side {
		for x := range side {
			pixel := b.NRGBAAt(x, y)
			v := uint8(min(255., (.2126*float64(pixel.R)+.7152*float64(pixel.G)+.0722*float64(pixel.B))*1.02))
			a.SetNRGBA(x, y, color.NRGBA{v, v, v, uint8(.62 * float64(pixel.A))})

			c.SetNRGBA(x, y, color.NRGBA{217, 173, 248, pixel.A})
		}
	}
	return marks{ui.NewBitmap(a), ui.NewBitmap(b), ui.NewBitmap(c), ui.NewBitmap(scale(46))}
})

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
		t = max(0, min(772, t+delta))
		if pro := (t >= 168) == h.entering; pro != h.pro.Peek() {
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
		if t == 772 || t == 0 && h.returning {
			h.moving.Set(-1)
			return false
		}
		h.moving.Set(t)
		return true
	})
	h.loop.Stop()
}
func (h *home) toggle() {
	h.aim = !h.aim
	h.unlockClicks = 0
	c := ui.Current()
	if c.Preferences().ReduceMotion {
		h.loop.Stop()
		h.moving.Set(-1)
		h.page.Set(0)
		h.pro.Set(h.aim)
		if h.spring != nil {
			h.spring(h.aim, false)
		} else {
			h.scheduleResize(h.aim, false, 0)
		}
		return
	}
	if h.moving.Peek() < 0 {
		h.fromPage, h.toPage = h.page.Peek(), 0
		h.entering = h.aim
		h.returning = false
		h.moving.Set(0)
	} else {
		h.returning = !h.returning
	}
	if h.spring == nil {
		t := h.moving.Peek()
		until := float32(168) - t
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
		if t >= 168 && t < 348 {
			return 0
		}
		if t < 168 {
			return 1 - .82*ui.EaseOut(t/168)
		}
		delay := 142 * norm(y/600)
		return .09 + .91*ui.CubicBezier(.38, 0, .34, 1)(norm((t-348-delay)/(423-delay)))
	}
}

type pose struct{ x, y, w, h, angle float32 }

func (h *home) mark(pro bool) pose {
	if pro {
		return pose{174.5, titleBarHeight() / 2, 23, 23, 0}
	}
	if hasNativeSource(h.data.Peek()) || h.data.Peek().Status == "failed" || h.data.Peek().Status == "running" {
		return pose{190, 170, 146, 146, 0}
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
	speed, tilt, turn, size, loss := 6.3, float32(-22), float32(-55), float32(1), float32(.43)
	if !expanding {
		speed, tilt, turn, size, loss = 4.2, 102, 39, .57, .06
	}
	frame := func(v float32) pose {
		z := speed * float64(v)
		u := float32((1 - (1+z)*math.Exp(-z)) / (1 - (1+speed)*math.Exp(-speed)))
		k := 1 + (size-1)*(1-ease(v/.37)) - loss*ease((v-.54)/.46)
		stretch := float32(math.Sin(math.Pi * math.Pow(float64(v), .78)))
		return pose{lerp(a.x, b.x, u), lerp(a.y, b.y, u) - 128*u*(1-u), k * (1 - .13*stretch), k * (1 + .1*stretch), tilt + turn*u}
	}
	i := min(27, int(28*t))
	return mixPose(frame(float32(i)/28), frame(float32(i+1)/28), 28*t-float32(i))
}
func (h *home) paint(p *ui.Painter, r ui.Rect) {
	if r.W <= 0 {
		return
	}
	brands := logos()
	logo := func(pro bool) *ui.Bitmap {
		if pro || h.data.Peek().Status == "running" {
			return brands.active
		}
		return brands.idle
	}
	t := h.moving.Peek()
	if t < 0 {
		pro := h.pro.Peek()
		if !pro && h.page.Peek() != 0 {
			return
		}
		q := h.mark(pro)
		if !pro {
			k := h.press.Peek()
			q.w *= k
			q.h *= k
			a := h.colorMix.Peek()
			q.logo(p, brands.idle, 1-a)
			q.logo(p, brands.active, a)
		} else {
			q.logo(p, brands.small, 1)
		}
		return
	}
	e := h.entering
	a, b := h.mark(!e), h.mark(e)
	launch := a
	launch.y -= 12
	launch.w = 146 * .245
	launch.angle = -22
	duration, lean := float32(185), float32(-6)
	if !e {
		launch.y = a.y + 8
		launch.w = 146 * .158
		launch.angle = 10
		duration, lean = 242, 6
	}
	launch.h = launch.w * 1.1
	if t < 168 {
		u := t / 168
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
		q.logo(p, brands.ink, ease(min((t-48)/44.4, (168-t)/31.2)))
		k := ease((t - 94) / 74)
		tmp := flight(launch, b, 0, e)
		tmp.w *= k
		tmp.h *= k
		tmp.y = lerp(a.y, launch.y, k)
		tmp.drop(p, 0, 1)
		return
	}
	t -= 168
	cover(p, r, b, ui.CubicBezier(.23, .12, .48, .98)(norm((t-180)/424)))
	u := norm(t / 282)
	flight(launch, b, u, e).drop(p, u, 1-ease((t-238)/94))
	if t < 238 {
		return
	}
	t -= 238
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
