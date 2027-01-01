// SPDX-License-Identifier: GPL-3.0-only
package raster

import "encoding/binary"

// CPU canvases store BGRA. Swap red and blue on two premultiplied pixels
// at once, keeping green and alpha unchanged, including a final odd pixel.
func canvasRGBA(dst, src []byte) {
	const blue uint64 = 0x000000ff000000ff
	const red = blue << 16
	for len(src) >= 8 {
		pair := binary.LittleEndian.Uint64(src)
		pair = (pair &^ (blue | red)) | (pair&red)>>16 | (pair&blue)<<16
		binary.LittleEndian.PutUint64(dst, pair)
		src, dst = src[8:], dst[8:]
	}
	if len(src) == 4 {
		dst[0], dst[1], dst[2], dst[3] = src[2], src[1], src[0], src[3]
	}
}
