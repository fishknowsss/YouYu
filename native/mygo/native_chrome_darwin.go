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

// AppKit can write the saved frame again after reporting the end of zoom.
// Coalesce the trailing resize notifications before applying a mode change.
// All callback state lives on the UI thread, with no timer during normal use.
func watchMainViewport(w *mygo.Window, restore func(mygo.Rectangle)) func() bool {
	var normal mygo.Rectangle
	var pending *time.Timer
	var stopWatching func()
	var generation uint64
	var changingSpace bool
	cancel := func() {
		generation++
		if pending != nil {
			pending.Stop()
			pending = nil
		}
		if stopWatching != nil {
			stopWatching()
			stopWatching = nil
		}
		changingSpace = false
	}
	finish := func() {
		cancel()
		if w.IsFullScreen() || w.IsMaximized() {
			sendMainViewport(w)
		} else {
			restore(normal)
			normal = mygo.Rectangle{}
		}
	}
	schedule := func(delay time.Duration) {
		if pending != nil {
			pending.Stop()
		}
		generation++
		current := generation
		pending = time.AfterFunc(delay, func() {
			mygo.RunOnMain(func() {
				if current == generation {
					finish()
				}
			})
		})
	}
	settle := func() { schedule(50 * time.Millisecond) }
	begin := func() {
		if changingSpace {
			return
		}
		if w.IsFullScreen() || w.IsMaximized() {
			finish()
			return
		}
		if stopWatching == nil {
			_ = viewportChanged.Emit(w, nil)
			stopWatching = w.OnResize(settle)
		}
		settle()
	}
	mygo.RunOnMain(func() {
		sel := objc.RegisterName
		center := objc.ID(objc.GetClass("NSNotificationCenter")).Send(sel("defaultCenter"))
		observe := func(event string, entering bool) objc.ID {
			name := objc.ID(objc.GetClass("NSString")).Send(sel("stringWithUTF8String:"), event)
			capture := objc.NewBlock(func(objc.Block, objc.ID) {
				cancel()
				if entering && !w.IsMaximized() {
					normal = w.ContentBounds()
				}
				// The style mask can still describe the old Space. Reserve
				// the frame now, with a fallback if AppKit cancels the move.
				changingSpace = true
				schedule(1200 * time.Millisecond)
				_ = viewportChanged.Emit(w, nil)
			})
			defer capture.Release()
			return center.Send(sel("addObserverForName:object:queue:usingBlock:"), name, w.NativeHandle(), uintptr(0), capture)
		}
		enter := observe("NSWindowWillEnterFullScreenNotification", true)
		exit := observe("NSWindowWillExitFullScreenNotification", false)
		w.OnClosed(func() {
			cancel()
			center.Send(sel("removeObserver:"), enter)
			center.Send(sel("removeObserver:"), exit)
		})
	})
	w.OnEnterFullScreen(finish)
	w.OnLeaveFullScreen(func() { changingSpace = false; begin() })
	w.OnMaximize(func() {
		if !changingSpace {
			finish()
		}
	})
	w.OnUnmaximize(begin)
	return func() bool { return pending != nil }
}

var (
	macObjcOnce              sync.Once
	macMsgSetSize            func(obj objc.ID, sel objc.SEL, s cgSize)
	macMsgGetSize            func(obj objc.ID, sel objc.SEL) cgSize
	macMsgSetFloat           func(obj objc.ID, sel objc.SEL, v float64)
	macMsgGetFloat           func(obj objc.ID, sel objc.SEL) float64
	macMsgMonoDigitFont      func(obj objc.ID, sel objc.SEL, size, weight float64) objc.ID
	selSetMinSize            objc.SEL
	selMinSize               objc.SEL
	selSetToolbarStyl        objc.SEL
	selSetLevel              objc.SEL
	selStandardWinBtn        objc.SEL
	selAnimator              objc.SEL
	selSetAlphaValue         objc.SEL
	selSetAppearance         objc.SEL
	selAppearanceNamed       objc.SEL
	selStringWithUTF8        objc.SEL
	selSharedApplication     objc.SEL
	selWindows               objc.SEL
	selContentView           objc.SEL
	selSubviews              objc.SEL
	selCount                 objc.SEL
	selObjectAtIndex         objc.SEL
	selIsKindOfClass         objc.SEL
	selFont                  objc.SEL
	selSetFont               objc.SEL
	selPointSize             objc.SEL
	selMonospacedDigitFont   objc.SEL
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
		purego.RegisterFunc(&macMsgSetFloat, sym)
		purego.RegisterFunc(&macMsgGetFloat, sym)
		purego.RegisterFunc(&macMsgMonoDigitFont, sym)
		selSetMinSize = objc.RegisterName("setMinSize:")
		selMinSize = objc.RegisterName("minSize")
		selSetToolbarStyl = objc.RegisterName("setToolbarStyle:")
		selSetLevel = objc.RegisterName("setLevel:")
		selStandardWinBtn = objc.RegisterName("standardWindowButton:")
		selAnimator = objc.RegisterName("animator")
		selSetAlphaValue = objc.RegisterName("setAlphaValue:")
		selSetAppearance = objc.RegisterName("setAppearance:")
		selAppearanceNamed = objc.RegisterName("appearanceNamed:")
		selStringWithUTF8 = objc.RegisterName("stringWithUTF8String:")
		selSharedApplication = objc.RegisterName("sharedApplication")
		selWindows = objc.RegisterName("windows")
		selContentView = objc.RegisterName("contentView")
		selSubviews = objc.RegisterName("subviews")
		selCount = objc.RegisterName("count")
		selObjectAtIndex = objc.RegisterName("objectAtIndex:")
		selIsKindOfClass = objc.RegisterName("isKindOfClass:")
		selFont = objc.RegisterName("font")
		selSetFont = objc.RegisterName("setFont:")
		selPointSize = objc.RegisterName("pointSize")
		selMonospacedDigitFont = objc.RegisterName("monospacedDigitSystemFontOfSize:weight:")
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

// setMainTrafficLightsAlpha fades macOS standard window buttons (close/min/zoom)
// in lockstep with the web titlebar during Easy <-> Professional mode transitions.
func setMainTrafficLightsAlpha(w *mygo.Window, alpha float64, animated bool) {
	if w == nil {
		return
	}
	initMacObjc()
	mygo.RunOnMain(func() {
		win := objc.ID(w.NativeHandle())
		if win == 0 || macMsgSetFloat == nil {
			return
		}
		for i := int64(0); i < 3; i++ {
			btn := win.Send(selStandardWinBtn, i)
			if btn == 0 {
				continue
			}
			target := btn
			if animated {
				if anim := btn.Send(selAnimator); anim != 0 {
					target = anim
				}
			}
			macMsgSetFloat(target, selSetAlphaValue, alpha)
		}
	})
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
		win := objc.ID(w.NativeHandle())
		setWebResponder(win)
		win.Send(selSetLevel, int64(5))
	})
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

func applyMonospacedDigitFontToStatusView(view objc.ID, btnCls objc.Class, fontCls objc.Class) {
	if view == 0 {
		return
	}
	if objc.Send[bool](view, selIsKindOfClass, btnCls) {
		size := 13.0
		if cur := view.Send(selFont); cur != 0 && macMsgGetFloat != nil {
			if pt := macMsgGetFloat(cur, selPointSize); pt > 0 {
				size = pt
			}
		}
		if mono := macMsgMonoDigitFont(objc.ID(fontCls), selMonospacedDigitFont, size, 0); mono != 0 {
			view.Send(selSetFont, mono)
		}
		return
	}
	subs := view.Send(selSubviews)
	if subs == 0 {
		return
	}
	for i, n := uintptr(0), uintptr(subs.Send(selCount)); i < n; i++ {
		applyMonospacedDigitFontToStatusView(subs.Send(selObjectAtIndex, i), btnCls, fontCls)
	}
}

func configureTrayMonospacedDigits() {
	initMacObjc()
	if macMsgMonoDigitFont == nil {
		return
	}
	mygo.RunOnMain(func() {
		appCls := objc.GetClass("NSApplication")
		btnCls := objc.GetClass("NSStatusBarButton")
		fontCls := objc.GetClass("NSFont")
		if appCls == 0 || btnCls == 0 || fontCls == 0 {
			return
		}
		app := objc.ID(appCls).Send(selSharedApplication)
		if app == 0 {
			return
		}
		windows := app.Send(selWindows)
		if windows == 0 {
			return
		}
		for i, n := uintptr(0), uintptr(windows.Send(selCount)); i < n; i++ {
			win := windows.Send(selObjectAtIndex, i)
			if win == 0 {
				continue
			}
			applyMonospacedDigitFontToStatusView(win.Send(selContentView), btnCls, fontCls)
		}
	})
}

func syncMainWindowDPI(_ *mygo.Window, _, _ int) {}

func configureProcessIdentity()             {}
func initNativeAppearance(_ string)         {}
func scaledWindowsTrayIcon(_ bool, raw []byte) ([]byte, int) {
	return raw, 0
}
func windowsTrayIconTargetSize() int { return 0 }

func windowMonitor(*mygo.Window) int64                                 { return 0 }
func positionBeforeRestore(*mygo.Window, mygo.Display, mygo.Rectangle) {}
func positionWindow(w *mygo.Window, b mygo.Rectangle, _ float64)       { w.SetBounds(b) }
