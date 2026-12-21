//go:build windows

package main

import (
	"math"
	"strings"
	"sync"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	dwmwaUseImmersiveDarkModeBefore20H1 = 19
	dwmwaUseImmersiveDarkMode           = 20
	dwmwaWindowCornerPreference         = 33
	dwmwcpRound                         = 2

	defaultWindowDPI uint32 = 96
	maxWindowDPI     uint32 = 480
)

var (
	setWindowPos          = desktopUser32.NewProc("SetWindowPos")
	getDpiForWindow       = desktopUser32.NewProc("GetDpiForWindow")
	desktopDwmapi         = windows.NewLazySystemDLL("dwmapi.dll")
	dwmSetWindowAttribute = desktopDwmapi.NewProc("DwmSetWindowAttribute")
)

type mainChromeState struct {
	lastDPI     uint32
	minContentW int
	minContentH int
	syncing     bool
}

var (
	mainChromeMu     sync.Mutex
	mainChromeStates = map[*mygo.Window]*mainChromeState{}
)

func getOrCreateMainChromeState(w *mygo.Window) *mainChromeState {
	st := mainChromeStates[w]
	if st == nil {
		st = &mainChromeState{}
		mainChromeStates[w] = st
	}
	return st
}

func clearMainChromeState(w *mygo.Window) {
	mainChromeMu.Lock()
	delete(mainChromeStates, w)
	mainChromeMu.Unlock()
}

func normalizeWindowDPI(dpi uint32) uint32 {
	if dpi < defaultWindowDPI || dpi > maxWindowDPI {
		return defaultWindowDPI
	}
	return dpi
}

func windowDPI(hwnd uintptr) uint32 {
	if hwnd != 0 && getDpiForWindow.Find() == nil {
		if d, _, _ := getDpiForWindow.Call(hwnd); d != 0 {
			return normalizeWindowDPI(uint32(d))
		}
	}
	return defaultWindowDPI
}

func scaleForDPIChange(value int, oldDPI, newDPI uint32) int {
	oldDPI = normalizeWindowDPI(oldDPI)
	newDPI = normalizeWindowDPI(newDPI)
	if oldDPI == newDPI {
		return value
	}
	return int(math.Round(float64(value) * float64(newDPI) / float64(oldDPI)))
}

func calcMinFrameSize(minContentW, minContentH int, frame, content mygo.Rectangle) (int, int) {
	if minContentW <= 0 || minContentH <= 0 {
		return 0, 0
	}
	return minContentW + max(0, frame.Width-content.Width), minContentH + max(0, frame.Height-content.Height)
}

// Adjust only dimensions on a DPI transition so cross-monitor dragging never
// yanks the window out from under the cursor while straddling a screen edge.
func calcDPICorrectedContentBounds(content mygo.Rectangle, minContentW, minContentH int, workArea mygo.Rectangle) mygo.Rectangle {
	out := content
	if minContentW > 0 && out.Width < minContentW {
		out.Width = minContentW
	}
	if minContentH > 0 && out.Height < minContentH {
		out.Height = minContentH
	}
	if workArea.Width > 0 && out.Width > workArea.Width {
		out.Width = workArea.Width
	}
	if workArea.Height > 0 && out.Height > workArea.Height {
		out.Height = workArea.Height
	}
	return out
}

func resolveNativeDarkMode(pref string, readAppsUseLightTheme func() (uint32, bool)) bool {
	switch strings.ToLower(strings.TrimSpace(pref)) {
	case "dark":
		return true
	case "light":
		return false
	default:
		if readAppsUseLightTheme != nil {
			if val, ok := readAppsUseLightTheme(); ok {
				return val == 0
			}
		}
		return false
	}
}

func readWindowsAppsUseLightTheme() (uint32, bool) {
	const personalizeKey = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`
	k, err := registry.OpenKey(registry.CURRENT_USER, personalizeKey, registry.QUERY_VALUE)
	if err != nil {
		return 0, false
	}
	defer k.Close()
	val, _, err := k.GetIntegerValue("AppsUseLightTheme")
	if err != nil {
		return 0, false
	}
	return uint32(val), true
}

func applyWindowCornerPreference(hwnd uintptr) {
	if hwnd == 0 || dwmSetWindowAttribute.Find() != nil {
		return
	}
	pref := uint32(dwmwcpRound)
	_, _, _ = dwmSetWindowAttribute.Call(hwnd, dwmwaWindowCornerPreference, uintptr(unsafe.Pointer(&pref)), unsafe.Sizeof(pref))
}

func applyImmersiveDarkMode(hwnd uintptr, dark bool) {
	if hwnd == 0 || dwmSetWindowAttribute.Find() != nil {
		return
	}
	var value uint32
	if dark {
		value = 1
	}
	hr, _, _ := dwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkMode, uintptr(unsafe.Pointer(&value)), unsafe.Sizeof(value))
	if hr != 0 {
		_, _, _ = dwmSetWindowAttribute.Call(hwnd, dwmwaUseImmersiveDarkModeBefore20H1, uintptr(unsafe.Pointer(&value)), unsafe.Sizeof(value))
	}
}

func applyNativeWindowAppearance(w *mygo.Window, pref string) {
	if w == nil {
		return
	}
	dark := resolveNativeDarkMode(pref, readWindowsAppsUseLightTheme)
	mygo.RunOnMain(func() {
		if w.IsDestroyed() {
			return
		}
		applyImmersiveDarkMode(w.NativeHandle(), dark)
	})
}

func configureMainChrome(w *mygo.Window) {
	if w == nil {
		return
	}
	mygo.RunOnMain(func() {
		if w.IsDestroyed() {
			return
		}
		hwnd := w.NativeHandle()
		applyWindowCornerPreference(hwnd)
		applyImmersiveDarkMode(hwnd, resolveNativeDarkMode("system", readWindowsAppsUseLightTheme))
		dpi := windowDPI(hwnd)
		mainChromeMu.Lock()
		getOrCreateMainChromeState(w).lastDPI = dpi
		mainChromeMu.Unlock()
	})
	watchDPI := func() {
		hwnd := w.NativeHandle()
		if hwnd == 0 {
			return
		}
		dpi := windowDPI(hwnd)
		mainChromeMu.Lock()
		st := mainChromeStates[w]
		if st == nil || st.syncing {
			mainChromeMu.Unlock()
			return
		}
		if st.lastDPI == 0 {
			st.lastDPI = dpi
			mainChromeMu.Unlock()
			return
		}
		changed := st.lastDPI != dpi
		mainChromeMu.Unlock()
		if changed {
			go syncMainWindowDPI(w, 0, 0)
		}
	}
	offMove := w.OnMove(watchDPI)
	offResize := w.OnResize(watchDPI)
	w.OnClosed(func() {
		offMove()
		offResize()
		clearMainChromeState(w)
	})
}

func syncMainWindowDPI(w *mygo.Window, minContentW, minContentH int) {
	if w == nil {
		return
	}
	mainChromeMu.Lock()
	st := getOrCreateMainChromeState(w)
	if minContentW > 0 && minContentH > 0 {
		st.minContentW, st.minContentH = minContentW, minContentH
	}
	if st.syncing {
		mainChromeMu.Unlock()
		return
	}
	st.syncing = true
	minW, minH := st.minContentW, st.minContentH
	prevDPI := st.lastDPI
	mainChromeMu.Unlock()

	defer func() {
		mainChromeMu.Lock()
		if s := mainChromeStates[w]; s != nil {
			s.syncing = false
		}
		mainChromeMu.Unlock()
	}()

	mygo.RunOnMain(func() {
		if w.IsDestroyed() {
			return
		}
		dpi := windowDPI(w.NativeHandle())
		mainChromeMu.Lock()
		if s := mainChromeStates[w]; s != nil {
			s.lastDPI = dpi
			if s.minContentW > 0 && s.minContentH > 0 {
				minW, minH = s.minContentW, s.minContentH
			}
		}
		mainChromeMu.Unlock()

		applyMin := func() {
			if minW > 0 && minH > 0 {
				minFrameW, minFrameH := calcMinFrameSize(minW, minH, w.Bounds(), w.ContentBounds())
				if minFrameW > 0 && minFrameH > 0 {
					w.SetMinimumSize(minFrameW, minFrameH)
				}
			}
		}
		applyMin()

		if prevDPI == 0 || prevDPI == dpi {
			return
		}
		if !w.IsVisible() || w.IsMinimized() || w.IsMaximized() || w.IsFullScreen() {
			return
		}
		content := w.ContentBounds()
		screen := chooseDisplay(mygo.Screen.Displays(), windowMonitor(w), "", content)
		corrected := calcDPICorrectedContentBounds(content, minW, minH, screen.WorkArea)
		if corrected != content {
			w.SetContentBounds(corrected)
			applyMin()
		}
	})
}

func onMainWindowUnexpanded(w *mygo.Window, restore func(mygo.Rectangle)) {
	usePlacement := func() { restore(mygo.Rectangle{}) }
	w.OnLeaveFullScreen(usePlacement)
	w.OnUnmaximize(usePlacement)
}

func setMainMinimumContentSize(w *mygo.Window, width, height int) {
	if w == nil || width <= 0 || height <= 0 {
		return
	}
	mainChromeMu.Lock()
	st := getOrCreateMainChromeState(w)
	st.minContentW, st.minContentH = width, height
	mainChromeMu.Unlock()

	mygo.RunOnMain(func() {
		if w.IsDestroyed() {
			return
		}
		// MyGo passes this size directly to Win32's minimum tracking frame.
		// Include the invisible resize borders around the WebView client.
		minFrameW, minFrameH := calcMinFrameSize(width, height, w.Bounds(), w.ContentBounds())
		if minFrameW > 0 && minFrameH > 0 {
			w.SetMinimumSize(minFrameW, minFrameH)
		}
		dpi := windowDPI(w.NativeHandle())
		mainChromeMu.Lock()
		if s := mainChromeStates[w]; s != nil && s.lastDPI == 0 {
			s.lastDPI = dpi
		}
		mainChromeMu.Unlock()
	})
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
