//go:build windows

package install

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	wmApp = 0x8000

	dialogClientW int32 = 468
	dialogClientH int32 = 264
	dialogFooterH int32 = 64

	wsOverlapped  = 0x00000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000
	wsChild       = 0x40000000
	wsVisible     = 0x10000000
	wsTabStop     = 0x00010000
	wsDisabled    = 0x08000000

	bsDefPushButton = 0x0001
	bsAutoCheckBox  = 0x0003
	ssIcon          = 0x00000003
	ssRealSizeCtrl  = 0x00000040
	ssLeftNoWrap    = 0x0000000C
	ssPathEllipsis  = 0x00004000
	pbsSmooth       = 0x0001

	bmGetCheck  = 0x00F0
	bmSetCheck  = 0x00F1
	bstChecked  = 1
	pbmSetRange = 0x0401
	pbmSetPos   = 0x0402
	stmSetIcon  = 0x0170

	wmDestroy        = 0x0002
	wmClose          = 0x0010
	wmEraseBkgnd     = 0x0014
	wmSetFont        = 0x0030
	wmSetIcon        = 0x0080
	wmCommand        = 0x0111
	wmCtlColorBtn    = 0x0135
	wmCtlColorStatic = 0x0138

	swHide    = 0
	swShow    = 5
	imageIcon = 1
	lrShared  = 0x8000
	spiGetWA  = 0x0030
	scClose   = 0xF060
	mfByCmd   = 0x0000
	mfEnabled = 0x0000
	mfGrayed  = 0x0001
)

var (
	uiKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	uiUser32   = windows.NewLazySystemDLL("user32.dll")
	uiGdi32    = windows.NewLazySystemDLL("gdi32.dll")
	uiComctl32 = windows.NewLazySystemDLL("comctl32.dll")

	procGetModuleHandleW      = uiKernel32.NewProc("GetModuleHandleW")
	procInitCommonControlsEx  = uiComctl32.NewProc("InitCommonControlsEx")
	procRegisterClassExW      = uiUser32.NewProc("RegisterClassExW")
	procCreateWindowExW       = uiUser32.NewProc("CreateWindowExW")
	procDefWindowProcW        = uiUser32.NewProc("DefWindowProcW")
	procShowWindow            = uiUser32.NewProc("ShowWindow")
	procUpdateWindow          = uiUser32.NewProc("UpdateWindow")
	procGetMessageW           = uiUser32.NewProc("GetMessageW")
	procIsDialogMessageW      = uiUser32.NewProc("IsDialogMessageW")
	procTranslateMessage      = uiUser32.NewProc("TranslateMessage")
	procDispatchMessageW      = uiUser32.NewProc("DispatchMessageW")
	procPostQuitMessage       = uiUser32.NewProc("PostQuitMessage")
	procPostMessageW          = uiUser32.NewProc("PostMessageW")
	procSendMessageW          = uiUser32.NewProc("SendMessageW")
	procSetWindowTextW        = uiUser32.NewProc("SetWindowTextW")
	procEnableWindow          = uiUser32.NewProc("EnableWindow")
	procDestroyWindow         = uiUser32.NewProc("DestroyWindow")
	procLoadImageW            = uiUser32.NewProc("LoadImageW")
	procLoadCursorW           = uiUser32.NewProc("LoadCursorW")
	procGetDpiForSystem       = uiUser32.NewProc("GetDpiForSystem")
	procSystemParametersInfoW = uiUser32.NewProc("SystemParametersInfoW")
	procAdjustWindowRectEx    = uiUser32.NewProc("AdjustWindowRectEx")
	procGetSystemMenu         = uiUser32.NewProc("GetSystemMenu")
	procEnableMenuItem        = uiUser32.NewProc("EnableMenuItem")
	procGetClientRect         = uiUser32.NewProc("GetClientRect")
	procFillRect              = uiUser32.NewProc("FillRect")
	procCreateFontW           = uiGdi32.NewProc("CreateFontW")
	procCreateSolidBrush      = uiGdi32.NewProc("CreateSolidBrush")
	procSetTextColor          = uiGdi32.NewProc("SetTextColor")
	procSetBkColor            = uiGdi32.NewProc("SetBkColor")
	procSetBkMode             = uiGdi32.NewProc("SetBkMode")
	procDeleteObject          = uiGdi32.NewProc("DeleteObject")
)

type initCommonControlsEx struct {
	Size uint32
	ICC  uint32
}

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   windows.Handle
	Icon       windows.Handle
	Cursor     windows.Handle
	Background windows.Handle
	MenuName   *uint16
	ClassName  *uint16
	IconSm     windows.Handle
}

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winPoint struct {
	X, Y int32
}

type winMsg struct {
	Hwnd    windows.HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type dialogChrome struct {
	hInst        windows.Handle
	dpi          uint32
	iconBig      windows.Handle
	iconSmall    windows.Handle
	footerHeight int32
	fontTitle    windows.Handle
	fontBody     windows.Handle
	fontSmall    windows.Handle
	brushBg      windows.Handle
	brushFooter  windows.Handle
	brushDivider windows.Handle
}

func newDialogChrome() *dialogChrome {
	icc := initCommonControlsEx{Size: uint32(unsafe.Sizeof(initCommonControlsEx{})), ICC: 0x00004020}
	_, _, _ = procInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))

	hInstRaw, _, _ := procGetModuleHandleW.Call(0)
	hInst := windows.Handle(hInstRaw)
	dpi := systemDPI()
	c := &dialogChrome{
		hInst:        hInst,
		dpi:          dpi,
		footerHeight: scalePx(dialogFooterH, dpi),
		fontTitle:    createUIFont(14, 600, dpi),
		fontBody:     createUIFont(9, 400, dpi),
		fontSmall:    createUIFont(8, 400, dpi),
		brushBg:      windows.Handle(mustBrush(rgb(255, 255, 255))),
		brushFooter:  windows.Handle(mustBrush(rgb(245, 246, 250))),
		brushDivider: windows.Handle(mustBrush(rgb(228, 231, 239))),
	}
	iconBig, _, _ := procLoadImageW.Call(uintptr(hInst), 1, imageIcon, uintptr(c.scale(48)), uintptr(c.scale(48)), lrShared)
	iconSmall, _, _ := procLoadImageW.Call(uintptr(hInst), 1, imageIcon, uintptr(c.scale(16)), uintptr(c.scale(16)), lrShared)
	c.iconBig = windows.Handle(iconBig)
	c.iconSmall = windows.Handle(iconSmall)
	return c
}

func (c *dialogChrome) Close() {
	for _, obj := range []windows.Handle{c.fontTitle, c.fontBody, c.fontSmall, c.brushBg, c.brushFooter, c.brushDivider} {
		if obj != 0 {
			_, _, _ = procDeleteObject.Call(uintptr(obj))
		}
	}
}

func (c *dialogChrome) scale(v int32) int32 {
	return scalePx(v, c.dpi)
}

func (c *dialogChrome) createWindow(classNameStr, title string, wndProc uintptr) windows.HWND {
	className, _ := windows.UTF16PtrFromString(classNameStr)
	cursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
	wc := wndClassExW{
		Size:       uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:    wndProc,
		Instance:   c.hInst,
		Icon:       c.iconBig,
		IconSm:     c.iconSmall,
		Cursor:     windows.Handle(cursor),
		Background: c.brushBg,
		ClassName:  className,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	style := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox)
	rc := winRect{Right: c.scale(dialogClientW), Bottom: c.scale(dialogClientH)}
	_, _, _ = procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), uintptr(style), 0, 0)
	winW, winH := rc.Right-rc.Left, rc.Bottom-rc.Top

	var wa winRect
	_, _, _ = procSystemParametersInfoW.Call(spiGetWA, 0, uintptr(unsafe.Pointer(&wa)), 0)
	posX := wa.Left + (wa.Right-wa.Left-winW)/2
	posY := wa.Top + (wa.Bottom-wa.Top-winH)/2

	winTitle, _ := windows.UTF16PtrFromString(title)
	hwndRaw, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(winTitle)),
		uintptr(style), uintptr(posX), uintptr(posY), uintptr(winW), uintptr(winH),
		0, 0, uintptr(c.hInst), 0,
	)
	if hwndRaw == 0 {
		return 0
	}
	if c.iconBig != 0 {
		_, _, _ = procSendMessageW.Call(hwndRaw, wmSetIcon, 1, uintptr(c.iconBig))
	}
	if c.iconSmall != 0 {
		_, _, _ = procSendMessageW.Call(hwndRaw, wmSetIcon, 0, uintptr(c.iconSmall))
	}
	return windows.HWND(hwndRaw)
}

func (c *dialogChrome) makeChild(parent windows.HWND, cls, text string, style uint32, x, y, width, height int32, id uintptr) windows.HWND {
	clsPtr, _ := windows.UTF16PtrFromString(cls)
	txtPtr, _ := windows.UTF16PtrFromString(text)
	h, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(clsPtr)), uintptr(unsafe.Pointer(txtPtr)),
		uintptr(wsChild|style),
		uintptr(c.scale(x)), uintptr(c.scale(y)), uintptr(c.scale(width)), uintptr(c.scale(height)),
		uintptr(parent), id, uintptr(c.hInst), 0,
	)
	return windows.HWND(h)
}

func (c *dialogChrome) addBrandIcon(parent windows.HWND) {
	hIcon := c.makeChild(parent, "STATIC", "", wsVisible|ssIcon|ssRealSizeCtrl, 24, 24, 48, 48, 0)
	if c.iconBig != 0 && hIcon != 0 {
		_, _, _ = procSendMessageW.Call(uintptr(hIcon), stmSetIcon, uintptr(c.iconBig), 0)
	}
}

func (c *dialogChrome) paintBackground(hwnd windows.HWND, hdc uintptr) {
	var rc winRect
	_, _, _ = procGetClientRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&rc)))
	divY := rc.Bottom - c.footerHeight
	top := winRect{Left: rc.Left, Top: rc.Top, Right: rc.Right, Bottom: divY}
	div := winRect{Left: rc.Left, Top: divY, Right: rc.Right, Bottom: divY + 1}
	bot := winRect{Left: rc.Left, Top: divY + 1, Right: rc.Right, Bottom: rc.Bottom}
	_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&top)), uintptr(c.brushBg))
	_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&div)), uintptr(c.brushDivider))
	_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&bot)), uintptr(c.brushFooter))
}

func (c *dialogChrome) ctlColor(hdc uintptr, isFooterBtn, isHint bool) uintptr {
	if isFooterBtn {
		_, _, _ = procSetBkColor.Call(hdc, rgb(245, 246, 250))
		return uintptr(c.brushFooter)
	}
	if isHint {
		_, _, _ = procSetTextColor.Call(hdc, rgb(104, 110, 126))
	} else {
		_, _, _ = procSetTextColor.Call(hdc, rgb(26, 28, 36))
	}
	_, _, _ = procSetBkColor.Call(hdc, rgb(255, 255, 255))
	_, _, _ = procSetBkMode.Call(hdc, 2) // OPAQUE
	return uintptr(c.brushBg)
}

func runDialogLoop(hwnd windows.HWND) {
	_, _, _ = procShowWindow.Call(uintptr(hwnd), swShow)
	_, _, _ = procUpdateWindow.Call(uintptr(hwnd))

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		handled, _, _ := procIsDialogMessageW.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&msg)))
		if handled == 0 {
			_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
}

func rgb(r, g, b uint32) uintptr {
	return uintptr(r | (g << 8) | (b << 16))
}

func scalePx(v int32, dpi uint32) int32 {
	return int32((int64(v)*int64(dpi) + 48) / 96)
}

func systemDPI() uint32 {
	if procGetDpiForSystem.Find() == nil {
		if d, _, _ := procGetDpiForSystem.Call(); d >= 96 && d <= 480 {
			return uint32(d)
		}
	}
	return 96
}

func createUIFont(pt int32, weight int32, dpi uint32) windows.Handle {
	height := -int32((int64(pt)*int64(dpi) + 36) / 72)
	face, _ := windows.UTF16PtrFromString("Microsoft YaHei UI")
	h, _, _ := procCreateFontW.Call(
		uintptr(height), 0, 0, 0, uintptr(weight),
		0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)),
	)
	return windows.Handle(h)
}

func mustBrush(color uintptr) uintptr {
	b, _, _ := procCreateSolidBrush.Call(color)
	return b
}

func setText(hwnd windows.HWND, text string) {
	ptr, _ := windows.UTF16PtrFromString(text)
	_, _, _ = procSetWindowTextW.Call(uintptr(hwnd), uintptr(unsafe.Pointer(ptr)))
}

func setFont(hwnd windows.HWND, font windows.Handle) {
	_, _, _ = procSendMessageW.Call(uintptr(hwnd), wmSetFont, uintptr(font), 1)
}

func showControl(hwnd windows.HWND, show bool) {
	cmd := uintptr(swHide)
	if show {
		cmd = uintptr(swShow)
	}
	_, _, _ = procShowWindow.Call(uintptr(hwnd), cmd)
}

func enableControl(hwnd windows.HWND, enabled bool) {
	flag := uintptr(0)
	if enabled {
		flag = 1
	}
	_, _, _ = procEnableWindow.Call(uintptr(hwnd), flag)
}

func setCloseEnabled(hwnd windows.HWND, enabled bool) {
	menu, _, _ := procGetSystemMenu.Call(uintptr(hwnd), 0)
	if menu == 0 {
		return
	}
	flags := uintptr(mfByCmd | mfGrayed)
	if enabled {
		flags = uintptr(mfByCmd | mfEnabled)
	}
	_, _, _ = procEnableMenuItem.Call(menu, scClose, flags)
}

func isChecked(hwnd windows.HWND) bool {
	checked, _, _ := procSendMessageW.Call(uintptr(hwnd), bmGetCheck, 0, 0)
	return checked == bstChecked
}

func setChecked(hwnd windows.HWND, checked bool) {
	val := uintptr(0)
	if checked {
		val = bstChecked
	}
	_, _, _ = procSendMessageW.Call(uintptr(hwnd), bmSetCheck, val, 0)
}

func setProgress(hwnd windows.HWND, pos int) {
	if pos < 0 {
		pos = 0
	} else if pos > 100 {
		pos = 100
	}
	_, _, _ = procSendMessageW.Call(uintptr(hwnd), pbmSetPos, uintptr(pos), 0)
}
