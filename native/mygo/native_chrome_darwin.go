//go:build darwin

package main

import (
	"math"
	"strings"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

type cgSize struct{ Width, Height float64 }

const (
	macFullScreenNone = 1 << 9
	macDisallowTiling = 1 << 12
)

var (
	macObjcOnce        sync.Once
	macMsgSetSize      func(obj objc.ID, sel objc.SEL, s cgSize)
	macMsgGetSize      func(obj objc.ID, sel objc.SEL) cgSize
	selSetMinSize      objc.SEL
	selMinSize         objc.SEL
	selSetToolbarStyl  objc.SEL
	selSetAppearance   objc.SEL
	selAppearanceNamed objc.SEL
	selStringWithUTF8  objc.SEL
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
		purego.RegisterFunc(&macMsgGetSize, sym)
		selSetMinSize = objc.RegisterName("setMinSize:")
		selMinSize = objc.RegisterName("minSize")
		selSetToolbarStyl = objc.RegisterName("setToolbarStyle:")
		selSetAppearance = objc.RegisterName("setAppearance:")
		selAppearanceNamed = objc.RegisterName("appearanceNamed:")
		selStringWithUTF8 = objc.RegisterName("stringWithUTF8String:")
	})
}

// Give WebKit the keyboard while the window is still hidden. Otherwise
// AppKit walks the key view loop on activation and selects the first button.
func setWebResponder(win objc.ID) {
	sel := objc.RegisterName
	views := win.Send(sel("contentView")).Send(sel("subviews"))
	for i, n := uintptr(0), uintptr(views.Send(sel("count"))); i < n; i++ {
		v := views.Send(sel("objectAtIndex:"), i)
		if v.Send(sel("isKindOfClass:"), objc.GetClass("WKWebView")) != 0 {
			win.Send(sel("makeFirstResponder:"), v)
			return
		}
	}
}

func configureMainChrome(w *mygo.Window) {
	initMacObjc()
	mygo.RunOnMain(func() {
		bounds := w.ContentBounds()
		// NSWindowToolbarStyleUnified (macOS 11+). Keep AppKit's circular
		// controls in one row, with its larger, inset toolbar margins.
		win := objc.ID(w.NativeHandle())
		win.Send(selSetToolbarStyl, int64(3))
		// FullScreenNone alone still allows a window to be a secondary Split View tile.
		behavior := win.Send(objc.RegisterName("collectionBehavior"))
		win.Send(objc.RegisterName("setCollectionBehavior:"), uintptr(behavior)|macDisallowTiling)
		w.SetMaximizable(false)
		setWebResponder(win)
		// AppKit changes the frame/content conversion and can bump minSize when
		// the toolbar style changes. Restore content bounds and lock minSize to match.
		w.SetContentBounds(bounds)
		applyMainMinSizeLocked(w, bounds.Width, bounds.Height)
	})
}

// setMainMinimumContentSize sets NSWindow.minSize directly to the exact live frame
// size for (width, height). Never call setContentMinSize: on a toolbar window, because
// AppKit internally adds +34pt titlebar/toolbar height on top of contentMinSize and
// overwrites minSize, causing the window to jump taller on first user resize drag.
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
	targetW := float64(contentW + max(0, frame.Width-content.Width))
	targetH := float64(contentH + max(0, frame.Height-content.Height))
	macMsgSetSize(win, selSetMinSize, cgSize{Width: targetW, Height: targetH})
	// On macOS with FullSizeContentView + Unified NSToolbar, -[NSWindow setMinSize:]
	// internally adds toolbar height overhead (e.g. +34pt) to the stored minSize.
	// Read back the effective minSize and compensate for any AppKit-added overhead
	// so the effective minimum frame size matches targetW x targetH to the exact pixel.
	if macMsgGetSize != nil {
		actual := macMsgGetSize(win, selMinSize)
		overW := actual.Width - targetW
		overH := actual.Height - targetH
		if overW > 0.5 || overH > 0.5 {
			macMsgSetSize(win, selSetMinSize, cgSize{
				Width:  max(1.0, targetW-max(0.0, overW)),
				Height: max(1.0, targetH-max(0.0, overH)),
			})
		}
	}
}

func readMainMinSize(w *mygo.Window) (int, int) {
	if w == nil {
		return 0, 0
	}
	initMacObjc()
	var width, height int
	mygo.RunOnMain(func() {
		win := objc.ID(w.NativeHandle())
		if win == 0 || macMsgGetSize == nil {
			return
		}
		s := macMsgGetSize(win, selMinSize)
		width = int(math.Round(s.Width))
		height = int(math.Round(s.Height))
	})
	return width, height
}

func macAppearanceName(pref string) string {
	switch strings.ToLower(strings.TrimSpace(pref)) {
	case "light":
		return "NSAppearanceNameAqua"
	case "dark":
		return "NSAppearanceNameDarkAqua"
	default:
		return ""
	}
}

func applyNativeWindowAppearance(w *mygo.Window, pref string) {
	if w == nil {
		return
	}
	name := macAppearanceName(pref)
	initMacObjc()
	mygo.RunOnMain(func() {
		if w.IsDestroyed() {
			return
		}
		win := objc.ID(w.NativeHandle())
		if win == 0 {
			return
		}
		var appearance objc.ID
		if name != "" {
			if cls := objc.GetClass("NSAppearance"); cls != 0 {
				nsName := objc.ID(objc.GetClass("NSString")).Send(selStringWithUTF8, name)
				appearance = objc.ID(cls).Send(selAppearanceNamed, nsName)
			}
		}
		win.Send(selSetAppearance, appearance)
	})
}

func syncMainWindowDPI(_ *mygo.Window, _, _ int) {}

func configureProcessIdentity()     {}
func initNativeAppearance(_ string) {}
func scaledWindowsTrayIcon(_ bool, raw []byte) ([]byte, int) {
	return raw, 0
}
func windowsTrayIconTargetSize() int { return 0 }

func windowMonitor(*mygo.Window) int64                                 { return 0 }
func desktopDisplays() []mygo.Display                                  { return mygo.Screen.Displays() }
func mainContentBounds(w *mygo.Window) mygo.Rectangle                  { return w.ContentBounds() }
func setMainContentBounds(w *mygo.Window, b mygo.Rectangle)            { w.SetContentBounds(b) }
func positionBeforeRestore(*mygo.Window, mygo.Display, mygo.Rectangle) {}
func positionWindow(w *mygo.Window, b mygo.Rectangle, _ float64)       { w.SetBounds(b) }

func (m *frameMotion) trackButton(p mygo.Point, now time.Time) {
	x, y := m.frame.X+m.frame.Width-p.X, p.Y-m.frame.Y
	if x <= 0 || x > modeTargetWidth || y < 0 || y >= int(titleBarHeight) {
		m.arrival = time.Time{}
	} else if m.pointerSet && m.pointer != p && m.arrival.IsZero() {
		m.arrival = now.Add(60 * time.Millisecond)
	}
	m.pointer, m.pointerSet, m.approaching = p, true, now.Before(m.arrival)
}

func nativeInputPending(w *mygo.Window, m *frameMotion) bool {
	m.approaching = false
	sel := objc.RegisterName
	app := objc.ID(objc.GetClass("NSApplication")).Send(sel("sharedApplication"))
	key := app.Send(sel("keyWindow"))
	if key == 0 || key != objc.ID(w.NativeHandle()) {
		return false
	}
	m.trackButton(mygo.Screen.CursorScreenPoint(), time.Now())
	// The user may already have released a short click by the time
	// AppKit delivers the down event. Peek without consuming either event.
	past := objc.ID(objc.GetClass("NSDate")).Send(sel("distantPast"))
	mode := objc.ID(objc.GetClass("NSString")).Send(selStringWithUTF8, "kCFRunLoopDefaultMode")
	event := app.Send(sel("nextEventMatchingMask:untilDate:inMode:dequeue:"), uint64(1<<1), past, mode, uintptr(0))
	return event != 0 && event.Send(sel("window")) == key
}

func mainWindowSnapped(*mygo.Window) bool { return false }

func presentMainWindow(w *mygo.Window, inactive bool) {
	if inactive {
		w.ShowInactive()
		return
	}
	if w.IsMinimized() {
		w.Restore()
	}
	w.Show()
	w.Focus()
}
