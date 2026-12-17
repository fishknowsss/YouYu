//go:build windows

package main

import (
	"math"

	"github.com/egoist/mygo"
)

var setWindowPos = desktopUser32.NewProc("SetWindowPos")

func configureMainChrome(_ *mygo.Window) {}
func onMainWindowUnexpanded(w *mygo.Window, restore func(mygo.Rectangle)) {
	usePlacement := func() { restore(mygo.Rectangle{}) }
	w.OnLeaveFullScreen(usePlacement)
	w.OnUnmaximize(usePlacement)
}

func setMainMinimumContentSize(w *mygo.Window, width, height int) {
	if w != nil && width > 0 && height > 0 {
		// MyGo passes this size directly to Win32's minimum tracking frame.
		// Include the invisible resize borders around the WebView client.
		frame, content := w.Bounds(), w.ContentBounds()
		w.SetMinimumSize(width+max(0, frame.Width-content.Width), height+max(0, frame.Height-content.Height))
	}
}
func setMainTrafficLightsAlpha(_ *mygo.Window, _ float64, _ bool) {}
func raiseNoticeAbovePet(_ *mygo.Window)                          {}

func windowMonitor(w *mygo.Window) int64 {
	monitor, _, _ := monitorFromWindow.Call(w.NativeHandle(), 2)
	return int64(monitor)
}

// SetContentBounds uses the window's current DPI. Place a newly created
// hidden window on the target monitor before sizing its client area.
func positionBeforeRestore(w *mygo.Window, screen mygo.Display, target mygo.Rectangle) {
	if screen.ID != windowMonitor(w) {
		positionWindow(w, target, screen.ScaleFactor)
	}
}

func positionWindow(w *mygo.Window, b mygo.Rectangle, scale float64) {
	px := func(v int) uintptr { return uintptr(int(math.Round(float64(v) * scale))) }
	mygo.RunOnMain(func() {
		setWindowPos.Call(w.NativeHandle(), 0, px(b.X), px(b.Y), px(b.Width), px(b.Height), 0x14) // keep z order and focus
	})
}
