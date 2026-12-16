package pet

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"time"

	"golang.org/x/image/math/f64"
	"golang.org/x/image/vector"
)

type pose struct{ x, y, sx, sy, angle float64 }

// Each pose is in points relative to the centered Mac sprite, using the
// same transform origins, durations and stops as styles/pet.css. The short
// gestures need finer updates than the slow, three-point breathing motion.
func placement(name string, t time.Duration, reduced bool) (pose, time.Duration) {
	v := pose{sx: 1, sy: 1}
	var next time.Duration
	action := func(d time.Duration) float64 {
		if reduced || t >= d {
			return 1
		}
		next = min(time.Second/48, d-t)
		return float64(t) / float64(d)
	}
	switch name {
	case "walkRight":
		v.x, v.y, v.angle = 4, -7, 2
	case "walkLeft":
		v.x, v.y, v.angle = -4, -7, -2
	case "drag":
		v.y, v.sx, v.sy, v.angle = -9, 1.02, 1.02, 1
	case "liftHold":
		v.y, v.sx, v.sy = -12, 1.03, 1.03
	case "jump":
		f := liftEase(action(300 * time.Millisecond))
		v.y, v.sx, v.sy = -12*f, 1+.03*f, 1+.03*f
	case "fallRecover":
		f := action(520 * time.Millisecond)
		if f < .58 {
			v.y, v.sx, v.sy = -10, 1.02, 1.02
			f = liftEase(f / .58)
			v.y += 15 * f
			v.sx += .01 * f
			v.sy -= .06 * f
		} else {
			f = 1 - liftEase((f-.58)/.42)
			v.y, v.sx, v.sy = 5*f, 1+.03*f, 1-.04*f
		}
	case "edgeLeft", "edgeLeftBlink", "edgeLeftSleep":
		v.x = -21
	case "edgeRight", "edgeRightBlink", "edgeRightSleep":
		v.x, v.sx = 21, -1
	case "topSleep", "bottomSleep":
		f := .5 - .5*math.Cos(2*math.Pi*float64(t%(2400*time.Millisecond))/float64(2400*time.Millisecond))
		v.sx, v.sy = 1.18+.02*f, .94-.03*f
		if name == "topSleep" {
			v.y, v.angle = -33-3*f, 180
		} else {
			v.y = 26 + 3*f
		}
	case "bottomDizzy":
		f := action(360 * time.Millisecond)
		v.x = shake(f, .42, .76, -2, 2)
		v.angle = shake(f, .42, .76, -1.5, 1.2)
	case "bottomAngry":
		v.x = shake(action(340*time.Millisecond), .35, .70, -2, 2)
	}
	if !reduced {
		switch name {
		case "edgeLeftSleep", "edgeRightSleep", "topSleep", "bottomSleep":
			next = time.Second / 15
		}
	}
	return v, next
}

// CSS cubic-bezier(.16,1,.3,1)
func liftEase(x float64) float64 {
	if x <= 0 || x >= 1 {
		return x
	}
	t := x
	for range 4 {
		t -= (t*(.48+t*(-.06+.58*t)) - x) / (.48 + t*(-.12+1.74*t))
	}
	return 1 - (1-t)*(1-t)*(1-t)
}
func shake(f, a, b, left, right float64) float64 {
	if f < a {
		return left * easeOut(f/a)
	}
	if f < b {
		return left + (right-left)*easeOut((f-a)/(b-a))
	}
	return right * (1 - easeOut((f-b)/(1-b)))
}
func easeOut(f float64) float64 { return f * (2 - f) }
func smooth(f float64) float64  { return f * f * (3 - 2*f) }

// Reuse one rasterizer and mask across all three glyphs. They disappear
// along with the rest of the player when the companion is closed.
type sleepGlyph struct {
	path        vector.Rasterizer
	mask        image.Alpha
	ink, shadow color.NRGBA
	front, back image.Uniform
}

func (g *sleepGlyph) paint(dst *image.RGBA, name string, m f64.Aff3, dpi float64, t time.Duration, reduced bool) {
	edge := name == "edgeRightSleep" || name == "edgeLeftSleep"
	// The edge pose mirrors its anchor, never the glyph.
	for i := 0; i < 3; i++ {
		var x, y, size, opacity float64
		if edge {
			start := time.Duration(i) * 280 * time.Millisecond
			if !reduced && t < start {
				continue
			}
			f := float64((t-start)%(2200*time.Millisecond)) / float64(2200*time.Millisecond)
			x, y, size = 82+[...]float64{0, 15, 35}[i], 124-[...]float64{0, 14, 31}[i], [...]float64{18, 21, 23}[i]
			x += size * .32
			y -= size * .5
			switch {
			case reduced:
				opacity = .76
			case f < .18:
				continue
			case f < .38:
				k := smooth((f - .18) / .20)
				x += 4 * k
				y += 6 - 10*k
				size *= .78 + .22*k
				opacity = .92 * k
			case f < .68:
				x += 4
				y -= 4
				opacity = .92
			default:
				k := smooth((f - .68) / .32)
				x += 4 + 6*k
				y -= 4 + 9*k
				size *= 1 + .08*k
				opacity = .92 * (1 - k)
			}
			size *= scale
		} else {
			if i > 0 {
				break
			}
			size = 18
			x, y = 192-44/scale, 71/scale
			if name == "topSleep" {
				x, y = 192-42/scale, 208-65/scale
			}
			f := float64(t%(1800*time.Millisecond)) / float64(1800*time.Millisecond)
			if reduced {
				opacity = .76
			} else if f < .48 {
				k := smooth(f / .48)
				x += 8 * k / scale
				y += (6 - 10*k) / scale
				size *= .74 + .26*k
				opacity = .95 * k
			} else {
				k := smooth((f - .48) / .52)
				x += (8 + 7*k) / scale
				y += (-4 - 11*k) / scale
				size *= 1 + .16*k
				opacity = .95 * (1 - k)
			}
		}
		if opacity > 0 {
			g.drawZ(dst, m[0]*x+m[1]*y+m[2], m[3]*x+m[4]*y+m[5], size*dpi, opacity)
		}
	}
}

// Drawing this one glyph avoids loading a system font stack for a pet.
func (g *sleepGlyph) drawZ(dst *image.RGBA, x, y, size, opacity float64) {
	w, h := float32(size*.61), float32(size*.72)
	ox, oy := int(math.Floor(x-float64(w)/2)), int(math.Floor(y-float64(h)/2))
	r := image.Rect(ox, oy, ox+int(math.Ceil(float64(w)))+1, oy+int(math.Ceil(float64(h)))+1)
	z := &g.path
	z.Reset(r.Dx(), r.Dy())
	z.MoveTo(0, 0)
	z.LineTo(w, 0)
	z.LineTo(w, h*.21)
	z.LineTo(w*.34, h*.8)
	z.LineTo(w, h*.8)
	z.LineTo(w, h)
	z.LineTo(0, h)
	z.LineTo(0, h*.79)
	z.LineTo(w*.66, h*.2)
	z.LineTo(0, h*.2)
	z.ClosePath()
	a := uint8(255 * opacity)
	mask := &g.mask
	mask.Rect = image.Rect(0, 0, r.Dx(), r.Dy())
	mask.Stride = r.Dx()
	if n := r.Dx() * r.Dy(); cap(mask.Pix) < n {
		mask.Pix = make([]byte, n)
	} else {
		mask.Pix = mask.Pix[:n]
		clear(mask.Pix)
	}
	z.Draw(mask, mask.Bounds(), image.Opaque, image.Point{})
	g.shadow = color.NRGBA{255, 255, 255, a}
	g.ink.A = a
	g.front.C, g.back.C = &g.ink, &g.shadow
	draw.DrawMask(dst, r.Add(image.Pt(0, max(1, int(size/16)))), &g.back, image.Point{}, mask, image.Point{}, draw.Over)
	draw.DrawMask(dst, r, &g.front, image.Point{}, mask, image.Point{}, draw.Over)
}

// Focus follows the rectangular keyboard target, with a contrasting inset
// that stays visible on light or dark desktops.
func (a *Art) Focus(dst *image.RGBA, hit image.Rectangle, dpi float64) {
	ink := color.RGBA{98, 57, 181, 255}
	if a.order == BGRA {
		ink.R, ink.B = ink.B, ink.R
	}
	x, y := float64(hit.Min.X)*dpi, float64(hit.Min.Y)*dpi
	w, h := float64(hit.Dx())*dpi, float64(hit.Dy())*dpi
	radius := 18 * dpi
	for j := int(y); j < int(y+h); j++ {
		for i := int(x); i < int(x+w); i++ {
			dx := math.Max(0, math.Abs(float64(i)+.5-x-w*.5)-w*.5+radius)
			dy := math.Max(0, math.Abs(float64(j)+.5-y-h*.5)-h*.5+radius)
			d2 := dx*dx + dy*dy
			switch {
			case d2 > radius*radius || d2 < 196*dpi*dpi:
				continue
			case d2 < 225*dpi*dpi:
				dst.SetRGBA(i, j, color.RGBA{255, 255, 255, 255})
			default:
				dst.SetRGBA(i, j, ink)
			}
		}
	}
}
