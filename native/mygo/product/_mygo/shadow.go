// SPDX-License-Identifier: GPL-3.0-only
package raster

import (
	"math"

	"github.com/egoist/mygo/internal/scene"
)

// A blurred straight edge is separable. Build its 8-bit step response from
// three box filters once, instead of convolving each rounded rectangle.
const shadowExtent = 48

type shadowStep [2 * shadowExtent]byte

var desktopSteps = func() (steps [28]shadowStep) {
	for d := 2; d < len(steps); d++ {
		var src, dst shadowStep
		for i := 0; i < shadowExtent; i++ {
			src[i] = 255
		}
		for pass := 0; pass < 3; pass++ {
			n := d
			if d%2 == 0 && pass == 2 {
				n++
			}
			left := n / 2
			if pass == 1 {
				left = (n - 1) / 2
			}
			for x := range dst {
				sum := 0
				for k := range n {
					sum += int(src[max(0, min(x-left+k, len(src)-1))])
				}
				dst[x] = byte(sum * ((32768 + n - 1) / n) >> 15)
			}
			src = dst
		}
		steps[d] = src
	}
	return
}()

func (r *renderer) desktopShadow(op *scene.Op) bool {
	if op.Continuous || op.Blur < 1 || op.Blur > 32 || op.Cast.Empty() || op.Rect.W != op.Cast.W || op.Rect.H != op.Cast.H {
		return false
	}
	if op.Radii != scene.Uniform(op.Radii[0]) || op.CastRadii != op.Radii {
		return false
	}
	radius := min(op.Radii[0], op.Rect.W/2, op.Rect.H/2)
	spread := max(2, float32(math.Ceil(float64(op.Blur))))
	bounds := op.Cast
	if !op.Inset {
		// WKWebView clips the outer mask one device row earlier at the
		// bottom, independently of the shadow offset. Insets keep this row.
		bounds = scene.Rect{X: op.Rect.X - spread, Y: op.Rect.Y - spread, W: op.Rect.W + spread*2, H: op.Rect.H + spread*2 - 1}
	}
	x0, y0, x1, y1 := r.pixelBounds(bounds)
	if x0 >= x1 || y0 >= y1 {
		return true
	}
	// The CSS blur radius is twice sigma. Match the WebKit box widths
	// for these small shadows (WebCore/platform/graphics/ShadowBlur.cpp).
	diameter := 0.5 * 0.88 * 0.75 * math.Sqrt(2*math.Pi)
	d := max(2, int(diameter*float64(op.Blur)+.5))
	step := &desktopSteps[d]
	opacity := op.Opacity
	if opacity == 0 {
		opacity = 1
	}
	c := op.Color.Premul(opacity)
	src := [4]byte{to8(c[2]), to8(c[1]), to8(c[0]), to8(c[3])}
	var table [2 * shadowExtent][4]byte
	for i, m := range step {
		for k, v := range src {
			table[i][k] = over(0, v, uint32(m))
		}
	}
	cast := newShape(op.Cast, scene.Corners(op.Cast, op.CastRadii, false))
	left, top, right, bottom := int(op.Rect.X), int(op.Rect.Y), int(op.Rect.X+op.Rect.W), int(op.Rect.Y+op.Rect.H)
	margin := int(math.Ceil(float64(radius))) + int(spread)
	mid0 := max(x0, left+margin, int(op.Cast.X)+margin)
	mid1 := min(x1, right-margin, int(op.Cast.X+op.Cast.W)-margin)
	for y := y0; y < y1; y++ {
		dy := max(top-y-1, y-bottom)
		lo, hi := r.clipSpan(y, false)
		row := r.dst.Pix[y*r.dst.Stride:]
		hideL, hideR := 0, 0
		if op.Inset {
			if dy < -int(spread) {
				hideL, hideR = left+margin, right-margin
			}
		} else {
			hideL, hideR = solidSpan(&cast, float32(y), float32(y+1))
		}
		for x := x0; x < x1; x++ {
			if x >= hideL && x < hideR {
				x = hideR - 1
				continue
			}
			dx := max(left-x-1, x-right)
			k := max(dx, dy)
			fx, fy := float32(dx)+.5+radius, float32(dy)+.5+radius
			if fx > 0 && fy > 0 {
				k = int(math.Floor(math.Sqrt(float64(fx*fx+fy*fy)) - float64(radius)))
			}
			if op.Inset {
				k = -1 - k
			}
			if k >= int(spread) {
				continue
			}
			col := table[max(0, k+shadowExtent)]
			if col[3] == 0 {
				continue
			}
			if x >= mid0 && x < mid1 && x >= lo && x < hi {
				end := min(hi, mid1)
				if x < hideL {
					end = min(end, hideL)
				}
				if end > x {
					putDesktopShadow(row[4*x:4*end], col)
					x = end - 1
					continue
				}
			}
			cov := coverage(&cast, float32(x)+.5, float32(y)+.5)
			if !op.Inset {
				cov = 1 - cov
			}
			if x < lo || x >= hi {
				cov *= r.clipCoverage(x, y)
			}
			if cov <= 0 {
				continue
			}
			if cov < 1 {
				for k, v := range col {
					col[k] = over(0, v, uint32(255*cov))
				}
			}
			putDesktopShadow(row[4*x:4*x+4], col)
		}
	}
	return true
}

func putDesktopShadow(row []byte, c [4]byte) {
	inv := 255 - uint32(c[3])
	for i := 0; i < len(row); i += 4 {
		p := row[i : i+4 : i+4]
		p[0] = over(c[0], p[0], inv)
		p[1] = over(c[1], p[1], inv)
		p[2] = over(c[2], p[2], inv)
		p[3] = over(c[3], p[3], inv)
	}
}
