package main

import (
	"math"
	"unsafe"

	"github.com/egoist/mygo"
)

var (
	getClientRect  = desktopUser32.NewProc("GetClientRect")
	clientToScreen = desktopUser32.NewProc("ClientToScreen")
)

func monitorGeometry(id uintptr) (monitorInfo, bool) {
	var info monitorInfo
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := getMonitorInfo.Call(id, uintptr(unsafe.Pointer(&info)))
	return info, ok != 0
}

// MyGo v0.6.3 rounds negative coordinates towards zero on both read and
// write. Round signed origins and positive extents independently instead.
func logicalRect(r physicalRect, scale float64) mygo.Rectangle {
	dip := func(v int32) int { return int(math.Round(float64(v) / scale)) }
	return mygo.Rectangle{X: dip(r.Left), Y: dip(r.Top), Width: dip(r.Right - r.Left), Height: dip(r.Bottom - r.Top)}
}

func desktopDisplays() []mygo.Display {
	screens := mygo.Screen.Displays()
	for i := range screens {
		s := &screens[i]
		if info, ok := monitorGeometry(uintptr(s.ID)); ok && s.ScaleFactor > 0 {
			s.Bounds = logicalRect(info.Bounds, s.ScaleFactor)
			s.WorkArea = logicalRect(info.Work, s.ScaleFactor)
		}
	}
	return screens
}

func clientPixels(hwnd uintptr) (physicalRect, bool) {
	var r physicalRect
	if ok, _, _ := getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
		return physicalRect{}, false
	}
	var origin petPoint
	if ok, _, _ := clientToScreen.Call(hwnd, uintptr(unsafe.Pointer(&origin))); ok == 0 {
		return physicalRect{}, false
	}
	return physicalRect{origin.X, origin.Y, origin.X + r.Right, origin.Y + r.Bottom}, true
}

func mainContentBounds(w *mygo.Window) (b mygo.Rectangle) {
	mygo.RunOnMain(func() {
		hwnd := w.NativeHandle()
		if r, ok := clientPixels(hwnd); ok {
			b = logicalRect(r, float64(windowDPI(hwnd))/96)
		} else {
			b = w.ContentBounds()
		}
	})
	return b
}

func setMainContentBounds(w *mygo.Window, b mygo.Rectangle) {
	mygo.RunOnMain(func() {
		hwnd := w.NativeHandle()
		client, valid := clientPixels(hwnd)
		var frame physicalRect
		if ok, _, _ := getWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&frame))); ok == 0 || !valid {
			w.SetContentBounds(b)
			return
		}
		// Preserve the live non-client borders, including the Windows 11 top pixel.
		scale := float64(windowDPI(hwnd)) / 96
		px := func(v int) int32 { return int32(math.Round(float64(v) * scale)) }
		x, y := px(b.X)+frame.Left-client.Left, px(b.Y)+frame.Top-client.Top
		width := px(b.Width) + (frame.Right - frame.Left) - (client.Right - client.Left)
		height := px(b.Height) + (frame.Bottom - frame.Top) - (client.Bottom - client.Top)
		if px(b.Width) < client.Right-client.Left {
			if h := windowHome(w); h != nil && h.moving != nil && h.moving.Peek() >= 0 && !h.aim {
				rememberModeButton(hwnd, h, client, scale)
			}
		}
		setWindowPos.Call(hwnd, 0, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0x14)
	})
}
