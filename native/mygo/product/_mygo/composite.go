// SPDX-License-Identifier: GPL-3.0-only
package raster

import (
	"encoding/binary"
	"runtime"
)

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
	if runtime.GOOS == "windows" && css && len(src) >= 64 {
		flatComposite(dst, src, mask)
		return
	}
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

// Skip or replace full groups of eight. Return to MyGo for every
// antialiased sample, including edges under another clip.
func flatMask(row, masks []byte, ink uint64) int {
	n := 0
	for len(masks) >= 8 {
		switch binary.LittleEndian.Uint64(masks) {
		case 0:
		case ^uint64(0):
			binary.LittleEndian.PutUint64(row, ink)
			binary.LittleEndian.PutUint64(row[8:], ink)
			binary.LittleEndian.PutUint64(row[16:], ink)
			binary.LittleEndian.PutUint64(row[24:], ink)
		default:
			return n
		}
		masks, row = masks[8:], row[32:]
		n += 8
	}
	return n
}

// Quantize with the existing CSS implementation once for a flat run.
// Never reuse a result unless *both* premultiplied pixels match.
func flatComposite(dst, src []byte, mask uint32) {
	var key, back, out uint64
	for len(src) > 0 {
		if len(src) >= 16 && binary.LittleEndian.Uint64(src) == key && binary.LittleEndian.Uint64(src[8:]) == key {
			if key>>24&255 == 0 {
				src, dst = src[16:], dst[16:]
				continue
			}
			if binary.LittleEndian.Uint64(dst) == back && binary.LittleEndian.Uint64(dst[8:]) == back {
				binary.LittleEndian.PutUint64(dst, out)
				binary.LittleEndian.PutUint64(dst[8:], out)
				src, dst = src[16:], dst[16:]
				continue
			}
		}
		if src[3] != 0 {
			a, b := binary.LittleEndian.Uint32(src), binary.LittleEndian.Uint32(dst)
			if a == uint32(key) && b == uint32(back) {
				binary.LittleEndian.PutUint32(dst, uint32(out))
			} else {
				key, back = uint64(a)*0x100000001, uint64(b)*0x100000001
				compositePixel(dst, [4]byte(src[:4]), mask)
				out = uint64(binary.LittleEndian.Uint32(dst)) * 0x100000001
			}
		} else {
			key = 0
		}
		src, dst = src[4:], dst[4:]
	}
}
