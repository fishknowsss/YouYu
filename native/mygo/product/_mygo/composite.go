// SPDX-License-Identifier: GPL-3.0-only
package raster

// Flat areas of a fading layer often repeat both pixels. Reuse just the
// previous result within this span, where opacity and coverage are constant.
// Partial clips still go through imagePixelsClipped.
func compositeSpan(dst, src []byte, opacity float32) {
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
		blend(q, [4]float32{float32(p[0]) / 255, float32(p[1]) / 255, float32(p[2]) / 255, float32(p[3]) / 255}, opacity)
		result = [4]byte(q)
	}
}
