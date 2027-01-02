// SPDX-License-Identifier: GPL-3.0-only
package raster

func compositeSpan(dst, src []byte, opacity float32) {
	compositeLayer(dst, src, opacity, false)
}

// CSS transparency layers quantize the mask, then composite premultiplied
// channels. Quantizing only after the blend shifts whole flat surfaces.
func compositePixel(dst []byte, src [4]byte, mask uint32) {
	a := over(0, src[3], mask)
	inv := 255 - uint32(a)
	dst[0] = over(over(0, src[2], mask), dst[0], inv)
	dst[1] = over(over(0, src[1], mask), dst[1], inv)
	dst[2] = over(over(0, src[0], mask), dst[2], inv)
	dst[3] = over(a, dst[3], inv)
}

// Flat areas of a fading layer often repeat both pixels. Reuse just the
// previous result within this span, where opacity and coverage are constant.
// Partial clips still go through imagePixelsClipped.
func compositeLayer(dst, src []byte, opacity float32, css bool) {
	mask := uint32(to8(opacity))
	var prev, under, result [4]byte
	for i := 0; i < len(src); i += 4 {
		p := [4]byte(src[i : i+4])
		if p[3] == 0 {
			continue
		}
		q := dst[i : i+4 : i+4]
		if p == prev && [4]byte(q) == under {
			copy(q, result[:])
			continue
		}
		prev, under = p, [4]byte(q)
		if css {
			compositePixel(q, p, mask)
		} else {
			blend(q, [4]float32{float32(p[0]) / 255, float32(p[1]) / 255, float32(p[2]) / 255, float32(p[3]) / 255}, opacity)
		}
		result = [4]byte(q)
	}
}
