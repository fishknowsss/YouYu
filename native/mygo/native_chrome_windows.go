//go:build windows

package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"golang.org/x/image/draw"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	dwmwaUseImmersiveDarkModeBefore20H1 = 19
	dwmwaUseImmersiveDarkMode           = 20
	dwmwaWindowCornerPreference         = 33
	dwmwcpRound                         = 2

	wmSetIcon  = 0x0080
	iconSmall  = 0
	iconBig    = 1
	imageIcon  = 1
	lrShared   = 0x8000
	smCxIcon   = 11
	smCxSmIcon = 49

	defaultWindowDPI uint32 = 96
	maxWindowDPI     uint32 = 480
)

var (
	desktopKernel32        = windows.NewLazySystemDLL("kernel32.dll")
	getModuleHandleW       = desktopKernel32.NewProc("GetModuleHandleW")
	desktopShell32         = windows.NewLazySystemDLL("shell32.dll")
	setCurrentProcessAUMID = desktopShell32.NewProc("SetCurrentProcessExplicitAppUserModelID")
	setWindowPos           = desktopUser32.NewProc("SetWindowPos")
	getDpiForWindow        = desktopUser32.NewProc("GetDpiForWindow")
	getDpiForSystem        = desktopUser32.NewProc("GetDpiForSystem")
	getSystemMetricsForDpi = desktopUser32.NewProc("GetSystemMetricsForDpi")
	loadImageW             = desktopUser32.NewProc("LoadImageW")
	sendMessageW           = desktopUser32.NewProc("SendMessageW")
	desktopDwmapi          = windows.NewLazySystemDLL("dwmapi.dll")
	dwmSetWindowAttribute  = desktopDwmapi.NewProc("DwmSetWindowAttribute")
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

func systemWindowDPI() uint32 {
	if getDpiForSystem.Find() == nil {
		if d, _, _ := getDpiForSystem.Call(); d != 0 {
			return normalizeWindowDPI(uint32(d))
		}
	}
	return defaultWindowDPI
}

func fallbackWindowIconSizes(dpi uint32) (big, small int) {
	d := int(normalizeWindowDPI(dpi))
	return (32*d + 48) / 96, (16*d + 48) / 96
}

func windowIconSizes(dpi uint32) (big, small int) {
	big, small = fallbackWindowIconSizes(dpi)
	d := uintptr(normalizeWindowDPI(dpi))
	if getSystemMetricsForDpi.Find() == nil {
		if n, _, _ := getSystemMetricsForDpi.Call(smCxIcon, d); n > 0 {
			big = int(n)
		}
		if n, _, _ := getSystemMetricsForDpi.Call(smCxSmIcon, d); n > 0 {
			small = int(n)
		}
	}
	return big, small
}

func applyMainWindowIcons(hwnd uintptr, dpi uint32) {
	if hwnd == 0 || getModuleHandleW.Find() != nil || loadImageW.Find() != nil || sendMessageW.Find() != nil {
		return
	}
	hInst, _, _ := getModuleHandleW.Call(0)
	if hInst == 0 {
		return
	}
	big, small := windowIconSizes(dpi)
	if hBig, _, _ := loadImageW.Call(hInst, 1, imageIcon, uintptr(big), uintptr(big), lrShared); hBig != 0 {
		_, _, _ = sendMessageW.Call(hwnd, wmSetIcon, iconBig, hBig)
	}
	if hSmall, _, _ := loadImageW.Call(hInst, 1, imageIcon, uintptr(small), uintptr(small), lrShared); hSmall != 0 {
		_, _, _ = sendMessageW.Call(hwnd, wmSetIcon, iconSmall, hSmall)
	}
}

func configureProcessIdentity() {
	if setCurrentProcessAUMID.Find() != nil {
		return
	}
	appID := install.LoginValue
	if verifyWindow && !liveNetworkCheck {
		appID += ".check"
	}
	if ptr, err := windows.UTF16PtrFromString(appID); err == nil {
		_, _, _ = setCurrentProcessAUMID.Call(uintptr(unsafe.Pointer(ptr)))
	}
}

func themeSourceForPreference(pref string) mygo.ThemeSource {
	switch strings.ToLower(strings.TrimSpace(pref)) {
	case "dark":
		return mygo.ThemeDark
	case "light":
		return mygo.ThemeLight
	default:
		return mygo.ThemeSystem
	}
}

type trayIconCacheKey struct {
	connected bool
	size      int
}

var (
	trayIconCacheMu sync.Mutex
	trayIconCache   = map[trayIconCacheKey][]byte{}
)

func windowsTrayIconTargetSize() int {
	_, small := windowIconSizes(systemWindowDPI())
	if small < 16 {
		return 16
	}
	if small > 64 {
		return 64
	}
	return small
}

func scalePNGToSquare(raw []byte, size int) []byte {
	if len(raw) == 0 || size <= 0 {
		return raw
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return raw
	}
	b := src.Bounds()
	if b.Dx() == size && b.Dy() == size {
		return raw
	}
	premul := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			premul.SetRGBA(x-b.Min.X, y-b.Min.Y, color.RGBAModel.Convert(src.At(x, y)).(color.RGBA))
		}
	}
	scaled := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(scaled, scaled.Bounds(), premul, premul.Bounds(), draw.Src, nil)
	out := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			c := scaled.RGBAAt(x, y)
			if c.A == 0 {
				continue
			}
			a := uint32(c.A)
			out.SetNRGBA(x, y, color.NRGBA{
				R: uint8(min(255, (uint32(c.R)*255+a/2)/a)),
				G: uint8(min(255, (uint32(c.G)*255+a/2)/a)),
				B: uint8(min(255, (uint32(c.B)*255+a/2)/a)),
				A: c.A,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return raw
	}
	return buf.Bytes()
}

func scaledWindowsTrayIcon(connected bool, raw []byte) ([]byte, int) {
	size := windowsTrayIconTargetSize()
	key := trayIconCacheKey{connected: connected, size: size}
	trayIconCacheMu.Lock()
	if cached := trayIconCache[key]; len(cached) > 0 {
		trayIconCacheMu.Unlock()
		return cached, size
	}
	trayIconCacheMu.Unlock()

	scaled := scalePNGToSquare(raw, size)
	trayIconCacheMu.Lock()
	trayIconCache[key] = scaled
	trayIconCacheMu.Unlock()
	return scaled, size
}

func initNativeAppearance(pref string) {
	if verifyWindow {
		return
	}
	mygo.Theme.SetSource(themeSourceForPreference(pref))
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
	// SetSource repaints every WebView even when the source is unchanged.
	if source := themeSourceForPreference(pref); !verifyWindow && mygo.Theme.Source() != source {
		mygo.Theme.SetSource(source)
	}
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

var (
	getMessageTime       = desktopUser32.NewProc("GetMessageTime")
	getPointerPosition   = desktopUser32.NewProc("GetCursorPos")
	getQueueStatus       = desktopUser32.NewProc("GetQueueStatus")
	isWindowArranged     = desktopUser32.NewProc("IsWindowArranged")
	mainComctl           = windows.NewLazySystemDLL("comctl32.dll")
	setWindowSubclass    = mainComctl.NewProc("SetWindowSubclass")
	defSubclassProc      = mainComctl.NewProc("DefSubclassProc")
	removeWindowSubclass = mainComctl.NewProc("RemoveWindowSubclass")
	mainSubclass         = windows.NewCallback(mainWindowProc)
)

// Windows can hit-test a queued title-bar press against a newer, smaller
// frame. Only recover a press over the button at its original timestamp.
type modeButtonFrame struct {
	until uint32
	box   physicalRect
}

// Main window thread only, cleared on WM_NCDESTROY.
var modeTrail struct {
	hwnd    uintptr
	home    *home
	frames  [8]modeButtonFrame
	arrival buttonArrival
}

func movingButtonBounds(client physicalRect, scale float64) physicalRect {
	// During motion the whole ButtonBase accepts a press, including its padding.
	return physicalRect{
		client.Left, client.Top,
		client.Left + int32(math.Round(modeTargetWidth*scale)),
		client.Top + int32(math.Round(float64(titleBarHeight)*scale)),
	}
}

func rememberModeButton(hwnd uintptr, h *home, client physicalRect, scale float64) {
	if modeTrail.hwnd != hwnd {
		modeTrail.frames = [8]modeButtonFrame{}
	}
	modeTrail.hwnd, modeTrail.home = hwnd, h
	frames := modeTrail.frames[:]
	copy(frames[1:], frames)
	frames[0] = modeButtonFrame{
		until: uint32(windows.DurationSinceBoot().Milliseconds()),
		box:   movingButtonBounds(client, scale),
	}
}

func hitMovingButton(frames []modeButtonFrame, when, now uint32, lp uintptr) bool {
	if now-when > 80 {
		return false
	}
	x, y := int32(int16(lp)), int32(int16(lp>>16))
	for _, f := range frames {
		if f.box.Right <= f.box.Left || now-f.until > 80 || int32(f.until-when) < 0 {
			break
		}
		if x >= f.box.Left && x < f.box.Right && y >= f.box.Top && y < f.box.Bottom {
			return true
		}
	}
	return false
}

// A fast shrink can move more than half a button while Windows is still
// dispatching the mouse move ahead of the press. Keep moving during the
// delivery window, with smaller steps. Never capture input outside the app.
type buttonArrival struct {
	last   petPoint
	motion *frameMotion
	until  time.Time
}

func (a *buttonArrival) approach(m *frameMotion, point petPoint, box physicalRect, now time.Time) bool {
	inside := point.X >= box.Left && point.X < box.Right && point.Y >= box.Top && point.Y < box.Bottom
	if a.motion != m || !inside {
		a.until = time.Time{}
	} else if point != a.last && a.until.IsZero() {
		// A pointer can move between two points inside a travelling target.
		// Do not extend the interval on every subsequent mouse move.
		a.until = now.Add(60 * time.Millisecond)
	}
	a.last, a.motion = point, m
	return now.Before(a.until)
}

func nativeInputPending(w *mygo.Window, m *frameMotion) bool {
	m.approaching = false
	const mouseButton = 0x0004
	hwnd := w.NativeHandle()
	if hwnd == 0 || uintptr(windows.GetForegroundWindow()) != hwnd {
		return false
	}
	pending, _, _ := getQueueStatus.Call(mouseButton)
	if pending>>16&mouseButton != 0 {
		return true
	}
	client, ok := clientPixels(hwnd)
	if !ok {
		return false
	}
	var point petPoint
	if read, _, _ := getPointerPosition.Call(uintptr(unsafe.Pointer(&point))); read == 0 {
		return false
	}
	m.approaching = modeTrail.arrival.approach(m, point, movingButtonBounds(client, float64(windowDPI(hwnd))/96), time.Now())
	return false
}

func mainWindowSnapped(w *mygo.Window) bool {
	if isWindowArranged.Find() != nil {
		return false
	}
	arranged, _, _ := isWindowArranged.Call(w.NativeHandle())
	return arranged != 0
}

// Removing WS_MAXIMIZEBOX disables the caption button and Win+Up, but
// DefWindowProc still honors a direct SC_MAXIMIZE. Keep the sizing frame.
func mainWindowProc(hwnd uintptr, msg uint32, wp, lp, id, data uintptr) uintptr {
	const (
		wmSysCommand      = 0x0112
		scMaximize        = 0xf030
		wmNCLButtonDown   = 0x00a1
		htTopLeft         = 13
		wmNCLButtonDblClk = 0x00a3
		htCaption         = 2
		wmSettingChange   = 0x001a
		spiSetWorkArea    = 0x002f
	)
	if (msg == wmSysCommand && wp&0xfff0 == scMaximize) || (msg == wmNCLButtonDblClk && wp == htCaption) {
		return 0
	}
	if msg == wmNCLButtonDown && wp == htTopLeft && modeTrail.hwnd == hwnd {
		when, _, _ := getMessageTime.Call()
		h := modeTrail.home
		now := uint32(windows.DurationSinceBoot().Milliseconds())
		if h != nil && h.moving.Peek() >= 0 && !h.aim && hitMovingButton(modeTrail.frames[:], uint32(when), now, lp) {
			h.post(func() {
				if h.moving.Peek() >= 0 && !h.aim {
					h.toggle()
				}
			})
			return 0
		}
	}
	// Taskbar changes need not produce WM_DISPLAYCHANGE.
	if msg == wmSettingChange && wp == spiSetWorkArea {
		desktop.action(func() {
			if desktop.main != nil && desktop.main.NativeHandle() == hwnd {
				desktop.refreshMainDisplay()
			}
		})
	}
	if msg == 0x0082 {
		if modeTrail.hwnd == hwnd {
			modeTrail.hwnd, modeTrail.home = 0, nil
			modeTrail.arrival = buttonArrival{}
		}
		removeWindowSubclass.Call(hwnd, data, id)
	} // WM_NCDESTROY
	result, _, _ := defSubclassProc.Call(hwnd, uintptr(msg), wp, lp)
	return result
}

func configureMainChrome(w *mygo.Window) {
	if w == nil {
		return
	}
	pref := currentThemePreference()
	mygo.RunOnMain(func() {
		if w.IsDestroyed() {
			return
		}
		hwnd := w.NativeHandle()
		if ok, _, err := setWindowSubclass.Call(hwnd, mainSubclass, 1, mainSubclass); ok == 0 {
			log.Printf("main window command filter: %v", err)
		}
		dpi := windowDPI(hwnd)
		applyWindowCornerPreference(hwnd)
		applyMainWindowIcons(hwnd, dpi)
		applyImmersiveDarkMode(hwnd, resolveNativeDarkMode(pref, readWindowsAppsUseLightTheme))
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
	st := mainChromeStates[w]
	if st == nil {
		mainChromeMu.Unlock()
		return
	}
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

		if minW > 0 && minH > 0 {
			w.SetMinimumSize(minW, minH)
		}

		if prevDPI == 0 || prevDPI == dpi {
			return
		}
		applyMainWindowIcons(w.NativeHandle(), dpi)
		if !w.IsVisible() || w.IsMinimized() || mainWindowSnapped(w) {
			return
		}
		content := mainContentBounds(w)
		screen := chooseDisplay(desktopDisplays(), windowMonitor(w), "", content)
		corrected := calcDPICorrectedContentBounds(content, minW, minH, screen.WorkArea)
		if corrected != content {
			setMainContentBounds(w, corrected)
		}
	})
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
		// With UseContentSize MyGo adds the live non-client borders at the window's DPI.
		w.SetMinimumSize(width, height)
		dpi := windowDPI(w.NativeHandle())
		mainChromeMu.Lock()
		if s := mainChromeStates[w]; s != nil && s.lastDPI == 0 {
			s.lastDPI = dpi
		}
		mainChromeMu.Unlock()
	})
}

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
		flags := uintptr(0x14) // SWP_NOZORDER | SWP_NOACTIVATE
		if !w.IsMovable() {
			// MyGo's WM_WINDOWPOSCHANGING blocks programmatic moves of
			// the fixed pet menu too. Bypass it only for explicit placement.
			flags |= 0x0400 // SWP_NOSENDCHANGING
		}
		setWindowPos.Call(w.NativeHandle(), 0, px(b.X), px(b.Y), px(b.Width), px(b.Height), flags)
	})
}

func menuBarSpeedIcon(down, up string) []byte { return nil }

// Show and the first focus must not be separate messages. TrackPopupMenu
// pumps the same queue and a late activation dismisses the user's menu.
func presentMainWindow(w *mygo.Window, inactive bool) {
	mygo.RunOnMain(func() {
		// Restore a reused tab in this dispatch. Do not queue work behind
		// a tray callback that may have entered the native menu loop.
		defer w.SetSkipTaskbar(false)
		if inactive {
			w.ShowInactive()
			return
		}
		var ui windows.GUIThreadInfo
		ui.Size = uint32(unsafe.Sizeof(ui))
		if windows.GetGUIThreadInfo(windows.GetCurrentThreadId(), &ui) == nil && ui.MenuOwner != 0 {
			if !w.IsVisible() {
				w.ShowInactive()
			}
			return
		}
		if w.IsMinimized() {
			w.Restore()
		}
		// Windows Show already activates the HWND and WM_SETFOCUS forwards
		// keyboard focus to WebView2. Re-focus an already visible window only.
		if w.IsVisible() {
			w.Focus()
		} else {
			w.Show()
		}
	})
}
