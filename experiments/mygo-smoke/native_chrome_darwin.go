//go:build darwin

package main

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

type cgSize struct{ Width, Height float64 }

var (
	macObjcOnce       sync.Once
	macMsgSetSize     func(obj objc.ID, sel objc.SEL, s cgSize)
	selSetMinSize     objc.SEL
	selSetContentMin  objc.SEL
	selSetToolbarStyl objc.SEL
	selSetLevel       objc.SEL
)

func initMacObjc() {
	macObjcOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		sym, err := purego.Dlsym(lib, "objc_msgSend")
		if err != nil {
			return
		}
		purego.RegisterFunc(&macMsgSetSize, sym)
		selSetMinSize = objc.RegisterName("setMinSize:")
		selSetContentMin = objc.RegisterName("setContentMinSize:")
		selSetToolbarStyl = objc.RegisterName("setToolbarStyle:")
		selSetLevel = objc.RegisterName("setLevel:")
	})
}

func configureMainChrome(w *mygo.Window) {
	initMacObjc()
	mygo.RunOnMain(func() {
		bounds := w.ContentBounds()
		// NSWindowToolbarStyleUnified (macOS 11+). Keep AppKit's circular
		// controls in one row, with its larger, inset toolbar margins.
		objc.ID(w.NativeHandle()).Send(selSetToolbarStyl, int64(3))
		// AppKit changes the frame/content conversion and can bump minSize when
		// the toolbar style changes. Restore content bounds and lock minSize to match.
		w.SetContentBounds(bounds)
		applyMainMinSizeLocked(w, bounds.Width, bounds.Height)
	})
}

// setMainMinimumContentSize aligns both NSWindow.contentMinSize and NSWindow.minSize
// to the exact default content/frame dimensions so interactive dragging never snaps
// the window larger on first touch and cannot shrink below the canonical default.
func setMainMinimumContentSize(w *mygo.Window, width, height int) {
	if w == nil || width <= 0 || height <= 0 {
		return
	}
	initMacObjc()
	mygo.RunOnMain(func() {
		applyMainMinSizeLocked(w, width, height)
	})
}

func applyMainMinSizeLocked(w *mygo.Window, contentW, contentH int) {
	win := objc.ID(w.NativeHandle())
	if win == 0 || macMsgSetSize == nil {
		w.SetMinimumSize(contentW, contentH)
		return
	}
	frame := w.Bounds()
	content := w.ContentBounds()
	deltaW := max(0, frame.Width-content.Width)
	deltaH := max(0, frame.Height-content.Height)
	macMsgSetSize(win, selSetMinSize, cgSize{Width: float64(contentW + deltaW), Height: float64(contentH + deltaH)})
	macMsgSetSize(win, selSetContentMin, cgSize{Width: float64(contentW), Height: float64(contentH)})
}

// raiseNoticeAbovePet places the notice window slightly above standard floating
// windows (NSFloatingWindowLevel = 3) so bottom-right notices always stay legible
// even when the desktop pet is parked in the same corner.
func raiseNoticeAbovePet(w *mygo.Window) {
	if w == nil {
		return
	}
	initMacObjc()
	mygo.RunOnMain(func() {
		objc.ID(w.NativeHandle()).Send(selSetLevel, int64(5))
	})
}
