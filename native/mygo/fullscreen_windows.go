package main

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

// Inspect only geometry and window attributes. Never read titles or process
// command lines. The backend is per-monitor DPI aware, so frame and monitor
// coordinates are both in physical pixels, including negative origins.
var desktopUser32 = windows.NewLazySystemDLL("user32.dll")
var (
	monitorFromWindow     = desktopUser32.NewProc("MonitorFromWindow")
	getMonitorInfo        = desktopUser32.NewProc("GetMonitorInfoW")
	getWindowRect         = desktopUser32.NewProc("GetWindowRect")
	getClassName          = desktopUser32.NewProc("GetClassNameW")
	getWindowLongPtr      = desktopUser32.NewProc("GetWindowLongPtrW")
	getShellWindow        = desktopUser32.NewProc("GetShellWindow")
	isIconic              = desktopUser32.NewProc("IsIconic")
	isZoomed              = desktopUser32.NewProc("IsZoomed")
	dwmGetWindowAttribute = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
)

type physicalRect struct{ Left, Top, Right, Bottom int32 }
type monitorInfo struct {
	Size         uint32
	Bounds, Work physicalRect
	Flags        uint32
}
type coveringWindow struct {
	pet, notice, shell, monitor uintptr
	bounds                      physicalRect
	covered                     bool
}

func coversDisplay(frame, screen physicalRect) bool {
	const tolerance = 3
	return abs(int(frame.Left)-int(screen.Left)) <= tolerance && abs(int(frame.Right)-int(screen.Right)) <= tolerance &&
		abs(int(frame.Top)-int(screen.Top)) <= tolerance && abs(int(frame.Bottom)-int(screen.Bottom)) <= tolerance
}

func fullscreenOnPetDisplay(pet uintptr) bool {
	if pet == 0 {
		return false
	}
	monitor, _, _ := monitorFromWindow.Call(pet, 2)
	if monitor == 0 {
		return false
	}
	var info monitorInfo
	info.Size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return false
	}
	shell, _, _ := getShellWindow.Call()
	var notice uintptr
	if nw := desktop.noticeWindow(); nw != nil {
		notice = nw.NativeHandle()
	}
	probe := coveringWindow{pet: pet, notice: notice, shell: shell, monitor: monitor, bounds: info.Bounds}
	// EnumWindows returns zero on our intentional early exit.
	_ = windows.EnumWindows(inspectCoveringWindow, unsafe.Pointer(&probe))
	return probe.covered
}

// Evaluate the topmost eligible window on the pet's monitor. A lower
// full-screen window behind a normal application does not count.
var inspectCoveringWindow = windows.NewCallback(func(hwnd windows.HWND, p *coveringWindow) uintptr {
	if p.consider(hwnd) {
		return 0
	}
	return 1
})

func (p *coveringWindow) consider(hwnd windows.HWND) bool {
	const (
		styleIndex          = ^uintptr(15) // GWL_STYLE
		extendedIndex       = ^uintptr(19)
		child               = 0x40000000
		caption             = 0xc00000
		tool                = 0x80
		transparent         = 0x20
		extendedFrameBounds = 9
		cloaked             = 14
	)
	h := uintptr(hwnd)
	if h == p.pet || h == p.notice || h == p.shell || !windows.IsWindowVisible(hwnd) {
		return false
	}
	if minimized, _, _ := isIconic.Call(h); minimized != 0 {
		return false
	}
	if monitor, _, _ := monitorFromWindow.Call(h, 0); monitor != p.monitor {
		return false
	}
	style, _, _ := getWindowLongPtr.Call(h, styleIndex)
	extended, _, _ := getWindowLongPtr.Call(h, extendedIndex)
	if style&child != 0 || extended&(tool|transparent) != 0 {
		return false
	}
	var hidden uint32
	if r, _, _ := dwmGetWindowAttribute.Call(h, cloaked, uintptr(unsafe.Pointer(&hidden)), unsafe.Sizeof(hidden)); r == 0 && hidden != 0 {
		return false
	}
	var class [64]uint16
	if n, _, _ := getClassName.Call(h, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class))); n > 0 {
		switch windows.UTF16ToString(class[:n]) {
		case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd":
			return false
		}
	}
	if zoomed, _, _ := isZoomed.Call(h); zoomed != 0 && style&caption != 0 {
		return true
	}
	var frame physicalRect
	if result, _, _ := dwmGetWindowAttribute.Call(h, extendedFrameBounds, uintptr(unsafe.Pointer(&frame)), unsafe.Sizeof(frame)); result != 0 {
		if ok, _, _ := getWindowRect.Call(h, uintptr(unsafe.Pointer(&frame))); ok == 0 {
			return true
		}
	}
	if frame.Right <= frame.Left || frame.Bottom <= frame.Top {
		return false
	}
	p.covered = coversDisplay(frame, p.bounds)
	return true
}
