//go:build youyucheck

package main

import (
	"unsafe"

	"github.com/egoist/mygo"
)

// Query the frame limit Windows will actually use for an interactive resize.
func readMainMinSize(w *mygo.Window) (int, int) {
	const wmGetMinMaxInfo = 0x0024
	var limits struct{ reserved, maxSize, maxPos, minTrack, maxTrack struct{ x, y int32 } }
	hwnd := w.NativeHandle()
	desktopUser32.NewProc("SendMessageW").Call(hwnd, wmGetMinMaxInfo, 0, uintptr(unsafe.Pointer(&limits)))
	dpi, _, _ := desktopUser32.NewProc("GetDpiForWindow").Call(hwnd)
	if dpi == 0 {
		return 0, 0
	}
	dip := func(px int32) int { return (int(px)*96 + int(dpi)/2) / int(dpi) }
	return dip(limits.minTrack.x), dip(limits.minTrack.y)
}
