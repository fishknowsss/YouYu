// SPDX-License-Identifier: GPL-3.0-only
package text

import (
	"bytes"
	"math"
)

// A fallback glyph cannot be reused in another font. Check the registered
// subset once per font, even if a system CJK font has identical metrics.
func (e *dwrite) desktopHanFace(f *Font) bool {
	if f.Size < 11 || f.Size > 16 || f.Ascent != 1160*(f.Size/1000) {
		return false
	}
	const nameTable = 'n'<<24 | 'a'<<16 | 'm'<<8 | 'e'
	return bytes.Contains(e.fontTable(f, nameTable), []byte("YouYuSansSC-Regular"))
}

func (f *dwriteFont) bundledHan() bool { return f.han }

// Use the next named weight only for the grayscale mask. Keep the original
// font, advances, glyph IDs and caret positions in the shaped run.
func (e *dwrite) hanBitmap(f *Font, id uint32, x float32, sh Shade) bitmap {
	family, custom := e.family("YouYuSansSC")
	if !custom {
		return bitmap{}
	}
	weight := 600
	if sh&hanHeavy != 0 {
		weight = 700
	}
	target := e.face(family, true, weight, false).face
	if target == 0 {
		return bitmap{}
	}
	gid := uint16(id)
	var advance float32
	run := dwGlyphRun{fontFace: target, fontEmSize: f.Size * 2, glyphCount: 1, glyphIndices: &gid, glyphAdvances: &advance}
	// DirectWrite's symmetric grid resolves quarter pixels. On the 2x grid
	// these are the nearest samples to the three optical phases (2x - 1/3).
	offsets := [3]float32{-.25, .25, 1}
	phase := int(3*x + .5)
	if phase < 0 || phase >= len(offsets) {
		return bitmap{}
	}
	off := offsets[phase]
	// At the 16px optical size the registered face starts one
	// additional DirectWrite sample (1/8 device pixel) to the right.
	if f.Size > 14 {
		off -= .25
	}
	b := e.rasterize(&run, off, 0, renderingModeNaturalSymmetric, gridFitModeDisabled, false)
	return resolveHan(b, f.Size, sh)
}

// Integrate the 2x samples at their actual origin. In 800ths of a pixel,
// 13px ink starts 3/32 lower, 12px and 14px start 3/16 lower. Only
// the 12px outline needs a 2% reduction in height.
func resolveHan(b bitmap, em float32, s Shade) bitmap {
	if b.h <= 0 || b.w <= 0 || b.w > 40 || b.h > 40 || b.w*b.h > len(b.pix) {
		return bitmap{}
	}
	const grid = 800
	step, offset := 400, 75
	switch {
	case em < 12:
		step, offset = 392, 150
	case em > 14:
		offset = 200
	case em > 13:
		offset = 150
	}
	y0 := b.top*step + offset
	top := int(math.Floor(float64(y0) / grid))
	y0 -= top * grid
	x0 := b.left & 1
	w, h := (x0+b.w+1)/2, (y0+b.h*step+grid-1)/grid
	var acc [20][20]uint32
	if w > len(acc[0]) || h > len(acc) || w*h > len(b.pix) {
		return bitmap{}
	}
	for y := range b.h {
		var row [20]uint32
		for x, m := range b.pix[y*b.w : (y+1)*b.w] {
			row[(x0+x)/2] += uint32(m)
		}
		k := y0 + y*step
		v, d := k/grid, min(step, grid-k%grid)
		for i := range w {
			acc[v][i] += row[i] * uint32(d)
		}
		if d < step {
			for i := range w {
				acc[v+1][i] += row[i] * uint32(step-d)
			}
		}
	}
	// The temporary DirectWrite coverage buffer now holds the resolved
	// mask. The regular atlas copies it on a miss, as for every other glyph.
	out := bitmap{left: b.left >> 1, top: top, w: w, h: h, pix: b.pix[:w*h]}
	// The five luminance bands approximate Core Text smoothing on
	// light glyphs. Keep transparent and fully covered samples fixed.
	gain := float32(s&7) * .24
	if s&hanHeavy == 0 {
		gain += .25
	}
	const threshold = 3. / 32
	for y := range h {
		for x := range w {
			a := float32(acc[y][x]) / (2 * grid * 255)
			m := min(1, max(0, (a-threshold)/(1-2*threshold)))
			m += m * (1 - m) * (gain + .375*(1-2*m))
			out.pix[y*w+x] = byte(min(255, max(0, m*255+.5)))
		}
	}
	return out
}
