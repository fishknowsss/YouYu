//go:build windows

package install

import (
	"fmt"
	"math"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	wmApp = 0x8000

	wsOverlapped  = 0x00000000
	wsCaption     = 0x00C00000
	wsSysMenu     = 0x00080000
	wsMinimizeBox = 0x00020000

	wmDestroy        = 0x0002
	wmPaint          = 0x000F
	wmClose          = 0x0010
	wmEraseBkgnd     = 0x0014
	wmSettingChange  = 0x001A
	wmSetCursor      = 0x0020
	wmSetIcon        = 0x0080
	wmKeyDown        = 0x0100
	wmTimer          = 0x0113
	wmMouseMove      = 0x0200
	wmLButtonDown    = 0x0201
	wmLButtonUp      = 0x0202
	wmCaptureChanged = 0x0215
	wmMouseLeave     = 0x02A3
	wmDPIChanged     = 0x02E0

	dtLeft         = 0x0000
	dtCenter       = 0x0001
	dtRight        = 0x0002
	dtVCenter      = 0x0004
	dtWordBreak    = 0x0010
	dtSingleLine   = 0x0020
	dtNoPrefix     = 0x0800
	dtPathEllipsis = 0x4000
	dtEndEllipsis  = 0x8000

	swShow        = 5
	imageIcon     = 1
	lrShared      = 0x8000
	spiGetWA      = 0x0030
	scClose       = 0xF060
	mfByCmd       = 0x0000
	mfEnabled     = 0x0000
	mfGrayed      = 0x0001
	htClient      = 1
	idcArrow      = 32512
	idcHand       = 32649
	tmeLeave      = 0x00000002
	srccopy       = 0x00CC0020
	vkTab         = 0x09
	vkReturn      = 0x0D
	vkShift       = 0x10
	vkEscape      = 0x1B
	vkSpace       = 0x20
	animTimerID   = 1
	animInterval  = 16
	swpNoZOrder   = 0x0004
	swpNoActivate = 0x0010

	dwmwaDarkBefore20H1 = 19
	dwmwaDarkMode       = 20
	dwmwaCornerPref     = 33
	dwmwaBorderColor    = 34
	dwmwaCaptionColor   = 35
	dwmwaTextColor      = 36
	dwmwcpRound         = 2
)

var (
	uiKernel32 = windows.NewLazySystemDLL("kernel32.dll")
	uiUser32   = windows.NewLazySystemDLL("user32.dll")
	uiGdi32    = windows.NewLazySystemDLL("gdi32.dll")
	uiDwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	procGetModuleHandleW      = uiKernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW      = uiUser32.NewProc("RegisterClassExW")
	procCreateWindowExW       = uiUser32.NewProc("CreateWindowExW")
	procDefWindowProcW        = uiUser32.NewProc("DefWindowProcW")
	procShowWindow            = uiUser32.NewProc("ShowWindow")
	procUpdateWindow          = uiUser32.NewProc("UpdateWindow")
	procInvalidateRect        = uiUser32.NewProc("InvalidateRect")
	procBeginPaint            = uiUser32.NewProc("BeginPaint")
	procEndPaint              = uiUser32.NewProc("EndPaint")
	procGetMessageW           = uiUser32.NewProc("GetMessageW")
	procTranslateMessage      = uiUser32.NewProc("TranslateMessage")
	procDispatchMessageW      = uiUser32.NewProc("DispatchMessageW")
	procPostQuitMessage       = uiUser32.NewProc("PostQuitMessage")
	procPostMessageW          = uiUser32.NewProc("PostMessageW")
	procSendMessageW          = uiUser32.NewProc("SendMessageW")
	procDestroyWindow         = uiUser32.NewProc("DestroyWindow")
	procIsWindow              = uiUser32.NewProc("IsWindow")
	procSetWindowLongPtrW     = uiUser32.NewProc("SetWindowLongPtrW")
	procLoadImageW            = uiUser32.NewProc("LoadImageW")
	procLoadCursorW           = uiUser32.NewProc("LoadCursorW")
	procSetCursor             = uiUser32.NewProc("SetCursor")
	procSetCapture            = uiUser32.NewProc("SetCapture")
	procReleaseCapture        = uiUser32.NewProc("ReleaseCapture")
	procTrackMouseEvent       = uiUser32.NewProc("TrackMouseEvent")
	procSetTimer              = uiUser32.NewProc("SetTimer")
	procKillTimer             = uiUser32.NewProc("KillTimer")
	procGetKeyState           = uiUser32.NewProc("GetKeyState")
	procGetDpiForSystem       = uiUser32.NewProc("GetDpiForSystem")
	procGetDpiForWindow       = uiUser32.NewProc("GetDpiForWindow")
	procSystemParametersInfoW = uiUser32.NewProc("SystemParametersInfoW")
	procAdjustWindowRectEx    = uiUser32.NewProc("AdjustWindowRectEx")
	procAdjustWindowRectExDpi = uiUser32.NewProc("AdjustWindowRectExForDpi")
	procSetWindowPos          = uiUser32.NewProc("SetWindowPos")
	procGetSystemMenu         = uiUser32.NewProc("GetSystemMenu")
	procEnableMenuItem        = uiUser32.NewProc("EnableMenuItem")
	procGetClientRect         = uiUser32.NewProc("GetClientRect")
	procGetWindowRect         = uiUser32.NewProc("GetWindowRect")
	procFillRect              = uiUser32.NewProc("FillRect")
	procDrawTextW             = uiUser32.NewProc("DrawTextW")
	procDrawIconEx            = uiUser32.NewProc("DrawIconEx")

	procCreateCompatibleDC     = uiGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = uiGdi32.NewProc("CreateCompatibleBitmap")
	procDeleteDC               = uiGdi32.NewProc("DeleteDC")
	procSelectObject           = uiGdi32.NewProc("SelectObject")
	procBitBlt                 = uiGdi32.NewProc("BitBlt")
	procCreateFontW            = uiGdi32.NewProc("CreateFontW")
	procCreateSolidBrush       = uiGdi32.NewProc("CreateSolidBrush")
	procCreatePen              = uiGdi32.NewProc("CreatePen")
	procRoundRect              = uiGdi32.NewProc("RoundRect")
	procSetTextColor           = uiGdi32.NewProc("SetTextColor")
	procSetBkMode              = uiGdi32.NewProc("SetBkMode")
	procGetTextExtentPoint32W  = uiGdi32.NewProc("GetTextExtentPoint32W")
	procDeleteObject           = uiGdi32.NewProc("DeleteObject")

	procDwmSetWindowAttribute = uiDwmapi.NewProc("DwmSetWindowAttribute")
)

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

type winSize struct {
	CX, CY int32
}

type winMsg struct {
	Hwnd    windows.HWND
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
}

type paintStruct struct {
	HDC         uintptr
	Erase       int32
	Paint       winRect
	Restore     int32
	IncUpdate   int32
	RGBReserved [32]byte
}

type trackMouseEvent struct {
	Size      uint32
	Flags     uint32
	HwndTrack windows.HWND
	HoverTime uint32
}

type dialogContent struct {
	Title            string
	VersionPill      string
	Subtitle         string
	Path             string
	Notice           string
	NoticeActive     bool
	CheckVisible     bool
	Checked          bool
	CheckLabel       string
	CheckSub         string
	CheckSubDanger   bool
	FooterNote       string
	SecondaryLabel   string
	SecondaryEnabled bool
	PrimaryLabel     string
	PrimaryEnabled   bool
	PrimaryDanger    bool
	DefaultAction    dialogHit
	StageText        string
	ProgressNote     string
	ErrorText        string
	ErrorFooterHint  string
	Phase            dialogPhase
	TargetPct        float64
	CloseLocked      bool
	OnPrimary        func()
	OnSecondary      func()
	OnToggleCheck    func(checked bool)
}

type dialogHost struct {
	hInst      windows.Handle
	hwnd       windows.HWND
	dpi        uint32
	gp         *gdiPlusRuntime
	palette    dialogPalette
	layout     dialogLayout
	iconBig    windows.Handle
	iconSmall  windows.Handle
	cursorArr  windows.Handle
	cursorHand windows.Handle

	fontTitle    windows.Handle
	fontPill     windows.Handle
	fontSubtitle windows.Handle
	fontBody     windows.Handle
	fontBodyBold windows.Handle
	fontSmall    windows.Handle
	fontButton   windows.Handle

	state       dialogContent
	hover       dialogHit
	pressed     dialogHit
	focus       dialogHit
	showFocus   bool
	tracking    bool
	displayPct  float64
	shimmer     float64
	timerActive bool
}

var (
	dialogHostsMu sync.Mutex
	dialogHosts   = map[windows.HWND]*dialogHost{}
	dialogHostCB  = windows.NewCallback(dialogHostWndProc)
)

func newDialogHost(className, windowTitle string, initial dialogContent) *dialogHost {
	hInstRaw, _, _ := procGetModuleHandleW.Call(0)
	hInst := windows.Handle(hInstRaw)
	dpi := systemDPI()
	h := &dialogHost{
		hInst:   hInst,
		dpi:     dpi,
		gp:      startGdiPlus(),
		palette: paletteForMode(readWindowsDarkMode()),
		layout:  computeDialogLayout(dpi),
		state:   initial,
		shimmer: -0.35,
	}
	arr, _, _ := procLoadCursorW.Call(0, idcArrow)
	hand, _, _ := procLoadCursorW.Call(0, idcHand)
	h.cursorArr = windows.Handle(arr)
	h.cursorHand = windows.Handle(hand)
	h.rebuildResources(dpi)

	clsPtr, _ := windows.UTF16PtrFromString(className)
	wc := wndClassExW{
		Size:      uint32(unsafe.Sizeof(wndClassExW{})),
		Style:     0x0003, // CS_HREDRAW | CS_VREDRAW
		WndProc:   dialogHostCB,
		Instance:  hInst,
		Icon:      h.iconBig,
		IconSm:    h.iconSmall,
		Cursor:    h.cursorArr,
		ClassName: clsPtr,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	style := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox)
	rc := winRect{Right: scalePx(dialogLogicalW, dpi), Bottom: scalePx(dialogLogicalH, dpi)}
	adjustRectForDPI(&rc, style, dpi)
	winW, winH := rc.Right-rc.Left, rc.Bottom-rc.Top

	var wa winRect
	_, _, _ = procSystemParametersInfoW.Call(spiGetWA, 0, uintptr(unsafe.Pointer(&wa)), 0)
	posX := wa.Left + (wa.Right-wa.Left-winW)/2
	posY := wa.Top + (wa.Bottom-wa.Top-winH)/2

	titlePtr, _ := windows.UTF16PtrFromString(windowTitle)
	hwndRaw, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(clsPtr)), uintptr(unsafe.Pointer(titlePtr)),
		uintptr(style), uintptr(posX), uintptr(posY), uintptr(winW), uintptr(winH),
		0, 0, uintptr(hInst), 0,
	)
	if hwndRaw == 0 {
		h.Close()
		return nil
	}
	h.hwnd = windows.HWND(hwndRaw)

	dialogHostsMu.Lock()
	dialogHosts[h.hwnd] = h
	dialogHostsMu.Unlock()

	if actualDPI := windowDPIFor(h.hwnd); actualDPI != dpi {
		h.dpi = actualDPI
		h.layout = computeDialogLayout(actualDPI)
		h.rebuildResources(actualDPI)
		rc2 := winRect{Right: scalePx(dialogLogicalW, actualDPI), Bottom: scalePx(dialogLogicalH, actualDPI)}
		adjustRectForDPI(&rc2, style, actualDPI)
		w2, h2 := rc2.Right-rc2.Left, rc2.Bottom-rc2.Top
		px2 := wa.Left + (wa.Right-wa.Left-w2)/2
		py2 := wa.Top + (wa.Bottom-wa.Top-h2)/2
		_, _, _ = procSetWindowPos.Call(uintptr(h.hwnd), 0, uintptr(px2), uintptr(py2), uintptr(w2), uintptr(h2), swpNoZOrder|swpNoActivate)
	}
	if h.iconBig != 0 {
		_, _, _ = procSendMessageW.Call(uintptr(h.hwnd), wmSetIcon, 1, uintptr(h.iconBig))
	}
	if h.iconSmall != 0 {
		_, _, _ = procSendMessageW.Call(uintptr(h.hwnd), wmSetIcon, 0, uintptr(h.iconSmall))
	}
	h.applyDWM()
	return h
}

func (h *dialogHost) Close() {
	if h == nil {
		return
	}
	if h.hwnd != 0 {
		dialogHostsMu.Lock()
		delete(dialogHosts, h.hwnd)
		dialogHostsMu.Unlock()
		if alive, _, _ := procIsWindow.Call(uintptr(h.hwnd)); alive != 0 {
			if procDefWindowProcW.Find() == nil {
				_, _, _ = procSetWindowLongPtrW.Call(uintptr(h.hwnd), ^uintptr(3), procDefWindowProcW.Addr())
			}
			_, _, _ = procDestroyWindow.Call(uintptr(h.hwnd))
		}
		h.hwnd = 0
	}
	h.freeFonts()
	if h.gp != nil {
		h.gp.Close()
		h.gp = nil
	}
}

func (h *dialogHost) freeFonts() {
	for _, f := range []*windows.Handle{
		&h.fontTitle, &h.fontPill, &h.fontSubtitle,
		&h.fontBody, &h.fontBodyBold, &h.fontSmall, &h.fontButton,
	} {
		if *f != 0 {
			_, _, _ = procDeleteObject.Call(uintptr(*f))
			*f = 0
		}
	}
}

func (h *dialogHost) rebuildResources(dpi uint32) {
	h.freeFonts()
	h.fontTitle = createUIFontPx(16, 600, dpi)
	h.fontPill = createUIFontPx(11, 600, dpi)
	h.fontSubtitle = createUIFontPx(12, 400, dpi)
	h.fontBody = createUIFontPx(13, 400, dpi)
	h.fontBodyBold = createUIFontPx(13, 600, dpi)
	h.fontSmall = createUIFontPx(11, 400, dpi)
	h.fontButton = createUIFontPx(13, 600, dpi)

	iconSize := scalePx(48, dpi)
	smallSize := scalePx(16, dpi)
	ib, _, _ := procLoadImageW.Call(uintptr(h.hInst), 1, imageIcon, uintptr(iconSize), uintptr(iconSize), lrShared)
	is, _, _ := procLoadImageW.Call(uintptr(h.hInst), 1, imageIcon, uintptr(smallSize), uintptr(smallSize), lrShared)
	h.iconBig = windows.Handle(ib)
	h.iconSmall = windows.Handle(is)
}

func (h *dialogHost) applyDWM() {
	if h.hwnd == 0 || procDwmSetWindowAttribute.Find() != nil {
		return
	}
	pref := uint32(dwmwcpRound)
	_, _, _ = procDwmSetWindowAttribute.Call(uintptr(h.hwnd), dwmwaCornerPref, uintptr(unsafe.Pointer(&pref)), unsafe.Sizeof(pref))

	var darkVal uint32
	if h.palette.Dark {
		darkVal = 1
	}
	hr, _, _ := procDwmSetWindowAttribute.Call(uintptr(h.hwnd), dwmwaDarkMode, uintptr(unsafe.Pointer(&darkVal)), unsafe.Sizeof(darkVal))
	if hr != 0 {
		_, _, _ = procDwmSetWindowAttribute.Call(uintptr(h.hwnd), dwmwaDarkBefore20H1, uintptr(unsafe.Pointer(&darkVal)), unsafe.Sizeof(darkVal))
	}

	capCol := uint32(h.palette.Surface.colorref())
	_, _, _ = procDwmSetWindowAttribute.Call(uintptr(h.hwnd), dwmwaCaptionColor, uintptr(unsafe.Pointer(&capCol)), unsafe.Sizeof(capCol))
	txtCol := uint32(h.palette.Ink.colorref())
	_, _, _ = procDwmSetWindowAttribute.Call(uintptr(h.hwnd), dwmwaTextColor, uintptr(unsafe.Pointer(&txtCol)), unsafe.Sizeof(txtCol))
	brdCol := uint32(h.palette.Border.colorref())
	_, _, _ = procDwmSetWindowAttribute.Call(uintptr(h.hwnd), dwmwaBorderColor, uintptr(unsafe.Pointer(&brdCol)), unsafe.Sizeof(brdCol))
}

func (h *dialogHost) run() {
	_, _, _ = procShowWindow.Call(uintptr(h.hwnd), swShow)
	_, _, _ = procUpdateWindow.Call(uintptr(h.hwnd))

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func (h *dialogHost) invalidate() {
	if h.hwnd != 0 {
		_, _, _ = procInvalidateRect.Call(uintptr(h.hwnd), 0, 0)
	}
}

func (h *dialogHost) setCloseLocked(locked bool) {
	h.state.CloseLocked = locked
	setCloseEnabled(h.hwnd, !locked)
}

func (h *dialogHost) ensureAnimationTimer() {
	need := h.state.Phase == phaseRunning || math.Abs(h.state.TargetPct-h.displayPct) >= 0.25
	if need && !h.timerActive {
		_, _, _ = procSetTimer.Call(uintptr(h.hwnd), animTimerID, animInterval, 0)
		h.timerActive = true
	} else if !need && h.timerActive {
		_, _, _ = procKillTimer.Call(uintptr(h.hwnd), animTimerID)
		h.timerActive = false
	}
}

func (h *dialogHost) hitState() dialogHitState {
	return dialogHitState{
		Phase:            h.state.Phase,
		ShowCheck:        h.state.CheckVisible,
		SecondaryEnabled: h.state.SecondaryEnabled,
		PrimaryEnabled:   h.state.PrimaryEnabled,
	}
}

func (h *dialogHost) triggerHit(hit dialogHit) {
	switch hit {
	case hitCheck:
		if h.state.CheckVisible && (h.state.Phase == phaseReady || h.state.Phase == phaseError) {
			h.state.Checked = !h.state.Checked
			if h.state.OnToggleCheck != nil {
				h.state.OnToggleCheck(h.state.Checked)
			}
			h.invalidate()
		}
	case hitPrimary:
		if h.state.PrimaryEnabled && h.state.OnPrimary != nil {
			h.state.OnPrimary()
		}
	case hitSecondary:
		if h.state.SecondaryEnabled && h.state.OnSecondary != nil {
			h.state.OnSecondary()
		}
	}
}

func (h *dialogHost) paint(hdc uintptr) {
	var rc winRect
	_, _, _ = procGetClientRect.Call(uintptr(h.hwnd), uintptr(unsafe.Pointer(&rc)))
	w := rc.Right - rc.Left
	height := rc.Bottom - rc.Top
	if w <= 0 || height <= 0 {
		return
	}

	memDC, _, _ := procCreateCompatibleDC.Call(hdc)
	if memDC == 0 {
		h.paintToDC(hdc)
		return
	}
	defer procDeleteDC.Call(memDC)
	bmp, _, _ := procCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(height))
	if bmp == 0 {
		h.paintToDC(hdc)
		return
	}
	defer procDeleteObject.Call(bmp)
	oldBmp, _, _ := procSelectObject.Call(memDC, bmp)
	defer procSelectObject.Call(memDC, oldBmp)

	h.paintToDC(memDC)
	_, _, _ = procBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(height), memDC, 0, 0, srccopy)
}

func (h *dialogHost) paintToDC(hdc uintptr) {
	p := h.palette
	l := h.layout
	s := h.state
	dpi := h.dpi

	c := h.gp.beginCanvas(hdc)
	defer c.Close()

	// 1. Base surface + footer strip
	c.fillRect(l.Client, p.Surface)
	c.fillRect(l.Footer, p.Footer)
	c.fillRect(l.FooterDiv, p.Divider)

	// 2. Brand icon badge (uniform 1px border, ceramic highlight)
	rim := p.RimHighlight
	c.drawRoundedBox(l.IconCard, scalePx(14, dpi), p.IconBg, p.Border, &rim)
	c.drawIcon(h.iconBig, l.IconInner)

	// 3. Header title + inline brand-purple version capsule + subtitle
	titleW := measureTextWidth(hdc, h.fontTitle, s.Title)
	titleRect := l.TitleArea
	if s.VersionPill != "" {
		pillPadX := scalePx(9, dpi)
		pillH := scalePx(20, dpi)
		pillTextW := measureTextWidth(hdc, h.fontPill, s.VersionPill)
		pillW := pillTextW + pillPadX*2
		gap := scalePx(8, dpi)
		maxTitleW := l.TitleArea.W - pillW - gap
		if titleW > maxTitleW {
			titleW = max(0, maxTitleW)
		}
		titleRect.W = titleW
		pillRect := uiRect{
			X: l.TitleArea.X + titleW + gap,
			Y: l.TitleArea.Y + (l.TitleArea.H-pillH)/2,
			W: pillW,
			H: pillH,
		}
		c.drawRoundedBox(pillRect, pillH/2, p.PillBg, p.PillBorder, nil)
		drawTextRect(hdc, h.fontPill, s.VersionPill, pillRect, p.PillText, dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
	}
	drawTextRect(hdc, h.fontTitle, s.Title, titleRect, p.Ink, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
	drawTextRect(hdc, h.fontSubtitle, s.Subtitle, l.Subtitle, p.InkSoft, dtLeft|dtWordBreak|dtEndEllipsis|dtNoPrefix)

	// 4. Main uniform 1px-bordered rounded content card (no nested cards)
	c.drawRoundedBox(l.Card, scalePx(12, dpi), p.Card, p.Border, &rim)

	switch s.Phase {
	case phaseReady:
		drawTextRect(hdc, h.fontSmall, "安装位置", l.PathLabel, p.Muted, dtLeft|dtVCenter|dtSingleLine|dtNoPrefix)
		drawTextRect(hdc, h.fontSmall, s.Path, l.PathValue, p.InkSoft, dtLeft|dtVCenter|dtSingleLine|dtPathEllipsis|dtNoPrefix)

		if s.Notice != "" {
			dotSize := scalePx(7, dpi)
			dotColor := p.Muted
			if s.NoticeActive {
				dotColor = p.NoticeDot
			}
			c.fillCircle(l.NoticeRow.X+dotSize/2, l.NoticeRow.Y+l.NoticeRow.H/2, dotSize, dotColor)
			noticeText := uiRect{
				X: l.NoticeRow.X + dotSize + scalePx(8, dpi),
				Y: l.NoticeRow.Y,
				W: l.NoticeRow.W - dotSize - scalePx(8, dpi),
				H: l.NoticeRow.H,
			}
			textCol := p.Muted
			if s.NoticeActive {
				textCol = p.InkSoft
			}
			drawTextRect(hdc, h.fontSmall, s.Notice, noticeText, textCol, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
		}

		if s.CheckVisible {
			c.fillRect(l.CardDivider, p.Divider)
			h.drawCheckbox(&c, hdc, l.CheckBox, l.CheckLabel, l.CheckSub, s.Checked, s.CheckLabel, s.CheckSub, s.CheckSubDanger)
		}

	case phaseRunning, phaseDone:
		stage := s.StageText
		if stage == "" {
			stage = "正在处理..."
		}
		pctInt := int(math.Round(h.displayPct))
		if s.Phase == phaseDone {
			pctInt = 100
		}
		if pctInt < 0 {
			pctInt = 0
		} else if pctInt > 100 {
			pctInt = 100
		}

		if s.Phase == phaseDone {
			badge := scalePx(18, dpi)
			badgeRect := uiRect{X: l.StageLabel.X, Y: l.StageLabel.Y + (l.StageLabel.H-badge)/2, W: badge, H: badge}
			c.fillRoundedRect(badgeRect, badge/2, p.Success)
			c.drawCheckmark(badgeRect, p.PrimaryText)
			lbl := uiRect{X: l.StageLabel.X + badge + scalePx(8, dpi), Y: l.StageLabel.Y, W: l.StageLabel.W - badge - scalePx(8, dpi), H: l.StageLabel.H}
			drawTextRect(hdc, h.fontBodyBold, stage, lbl, p.Ink, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
		} else {
			drawTextRect(hdc, h.fontBodyBold, stage, l.StageLabel, p.Ink, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
		}
		drawTextRect(hdc, h.fontBodyBold, fmt.Sprintf("%d%%", pctInt), l.PctLabel, p.PillText, dtRight|dtVCenter|dtSingleLine|dtNoPrefix)

		barPct := h.displayPct
		if s.Phase == phaseDone {
			barPct = 100
		}
		c.drawProgressPill(l.ProgressBar, barPct, h.shimmer, p, s.Phase)

		note := s.ProgressNote
		if note == "" {
			note = "安装位置：" + s.Path
		}
		drawTextRect(hdc, h.fontSmall, note, l.ProgressNote, p.Muted, dtLeft|dtWordBreak|dtEndEllipsis|dtNoPrefix)

	case phaseError:
		c.drawProgressPill(l.ErrorBar, max(12.0, h.displayPct), -0.35, p, phaseError)
		errBody := strings.TrimSpace(s.ErrorText)
		if errBody == "" {
			errBody = "操作未能完成，请重试。"
		}
		drawTextRect(hdc, h.fontSubtitle, errBody, l.ErrorText, p.Ink, dtLeft|dtWordBreak|dtEndEllipsis|dtNoPrefix)
		c.fillRect(l.ErrorDivider, p.Divider)
		if s.CheckVisible {
			h.drawCheckbox(&c, hdc, l.ErrorChkBox, l.ErrorChkLbl, uiRect{}, s.Checked, s.CheckLabel, "", false)
		} else if s.ErrorFooterHint != "" {
			drawTextRect(hdc, h.fontSmall, s.ErrorFooterHint, l.ErrorCheck, p.Muted, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
		}
	}

	// 5. Footer metadata + custom-drawn rounded buttons
	if s.FooterNote != "" {
		drawTextRect(hdc, h.fontSmall, s.FooterNote, l.FooterNote, p.Muted, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
	}
	if s.SecondaryLabel != "" {
		h.drawButton(&c, hdc, l.SecondaryBtn, s.SecondaryLabel, hitSecondary, false, false, s.SecondaryEnabled)
	}
	if s.PrimaryLabel != "" {
		h.drawButton(&c, hdc, l.PrimaryBtn, s.PrimaryLabel, hitPrimary, true, s.PrimaryDanger, s.PrimaryEnabled)
	}
}

func (h *dialogHost) drawCheckbox(c *canvas2D, hdc uintptr, box, lbl, sub uiRect, checked bool, label, subText string, subDanger bool) {
	p := h.palette
	r := scalePx(5, h.dpi)
	hovered := h.hover == hitCheck
	pressed := h.pressed == hitCheck

	if checked {
		fill, border := p.Primary, p.PrimaryBorder
		if pressed {
			fill = p.PrimaryPress
		} else if hovered {
			fill = p.PrimaryHover
		}
		c.drawRoundedBox(box, r, fill, border, nil)
		c.drawCheckmark(box, p.PrimaryText)
	} else {
		fill, border := p.SecondaryBg, p.BorderStrong
		if pressed {
			fill = p.SecondaryPress
		} else if hovered {
			fill = p.SecondaryHover
			border = p.Primary
		}
		c.drawRoundedBox(box, r, fill, border, nil)
	}
	if h.showFocus && h.focus == hitCheck {
		c.drawFocusOutline(box, r, p.FocusRing)
	}
	drawTextRect(hdc, h.fontBody, label, lbl, p.Ink, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
	if subText != "" && sub.H > 0 {
		col := p.Muted
		if subDanger {
			col = p.DangerNote
		}
		drawTextRect(hdc, h.fontSmall, subText, sub, col, dtLeft|dtVCenter|dtSingleLine|dtEndEllipsis|dtNoPrefix)
	}
}

func (h *dialogHost) drawButton(c *canvas2D, hdc uintptr, r uiRect, label string, id dialogHit, primary, danger, enabled bool) {
	p := h.palette
	radius := scalePx(9, h.dpi)
	hovered := enabled && h.hover == id
	pressed := enabled && h.pressed == id

	var fill, border, text uiColor
	var rim *uiColor
	if !enabled {
		fill, border, text = p.DisabledBg, p.DisabledBorder, p.DisabledText
	} else if primary && danger {
		fill, border, text = p.Danger, p.DangerBorder, p.DangerText
		if pressed {
			fill = p.DangerPress
		} else if hovered {
			fill = p.DangerHover
		}
		rm := alphaColor(255, 255, 255, 52)
		rim = &rm
	} else if primary {
		fill, border, text = p.Primary, p.PrimaryBorder, p.PrimaryText
		if pressed {
			fill = p.PrimaryPress
		} else if hovered {
			fill = p.PrimaryHover
		}
		rm := alphaColor(255, 255, 255, 56)
		rim = &rm
	} else {
		fill, border, text = p.SecondaryBg, p.SecondaryBorder, p.SecondaryText
		if pressed {
			fill = p.SecondaryPress
		} else if hovered {
			fill = p.SecondaryHover
			border = p.BorderStrong
		}
		rm := p.RimHighlight
		rim = &rm
	}

	c.drawRoundedBox(r, radius, fill, border, rim)
	if enabled && h.showFocus && h.focus == id {
		c.drawFocusOutline(r, radius, p.FocusRing)
	}
	drawTextRect(hdc, h.fontButton, label, r, text, dtCenter|dtVCenter|dtSingleLine|dtNoPrefix)
}

func dialogHostWndProc(hwnd windows.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	dialogHostsMu.Lock()
	h := dialogHosts[hwnd]
	dialogHostsMu.Unlock()
	if h == nil {
		ret, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
		return ret
	}

	switch msg {
	case wmEraseBkgnd:
		return 1

	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			h.paint(hdc)
			_, _, _ = procEndPaint.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&ps)))
		}
		return 0

	case wmTimer:
		if wParam == animTimerID {
			nextDisp, nextShim, active := stepProgressAnimation(h.displayPct, h.state.TargetPct, h.shimmer, h.state.Phase == phaseRunning)
			h.displayPct = nextDisp
			h.shimmer = nextShim
			if !active && h.timerActive {
				_, _, _ = procKillTimer.Call(uintptr(hwnd), animTimerID)
				h.timerActive = false
			}
			h.invalidate()
			return 0
		}

	case wmMouseMove:
		if !h.tracking {
			tme := trackMouseEvent{Size: uint32(unsafe.Sizeof(trackMouseEvent{})), Flags: tmeLeave, HwndTrack: hwnd}
			_, _, _ = procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			h.tracking = true
		}
		x := int32(int16(uint16(lParam & 0xFFFF)))
		y := int32(int16(uint16((lParam >> 16) & 0xFFFF)))
		hit := hitTestDialog(h.layout, h.hitState(), x, y)
		if hit != h.hover {
			h.hover = hit
			h.invalidate()
		}
		return 0

	case wmMouseLeave:
		h.tracking = false
		if h.hover != hitNone {
			h.hover = hitNone
			h.invalidate()
		}
		return 0

	case wmSetCursor:
		if (lParam & 0xFFFF) == htClient {
			cur := h.cursorArr
			if h.hover != hitNone {
				cur = h.cursorHand
			}
			if cur != 0 {
				_, _, _ = procSetCursor.Call(uintptr(cur))
				return 1
			}
		}

	case wmLButtonDown:
		x := int32(int16(uint16(lParam & 0xFFFF)))
		y := int32(int16(uint16((lParam >> 16) & 0xFFFF)))
		hit := hitTestDialog(h.layout, h.hitState(), x, y)
		h.showFocus = false
		if hit != hitNone {
			h.pressed = hit
			_, _, _ = procSetCapture.Call(uintptr(hwnd))
			h.invalidate()
		}
		return 0

	case wmLButtonUp:
		if h.pressed != hitNone {
			wasPressed := h.pressed
			h.pressed = hitNone
			_, _, _ = procReleaseCapture.Call()
			x := int32(int16(uint16(lParam & 0xFFFF)))
			y := int32(int16(uint16((lParam >> 16) & 0xFFFF)))
			hit := hitTestDialog(h.layout, h.hitState(), x, y)
			h.hover = hit
			h.invalidate()
			if hit == wasPressed {
				h.triggerHit(hit)
			}
			return 0
		}

	case wmCaptureChanged:
		if h.pressed != hitNone {
			h.pressed = hitNone
			h.invalidate()
		}
		return 0

	case wmKeyDown:
		switch wParam {
		case vkTab:
			shiftState, _, _ := procGetKeyState.Call(vkShift)
			reverse := (shiftState & 0x8000) != 0
			h.focus = nextFocusTarget(h.focus, h.hitState(), reverse)
			h.showFocus = h.focus != hitNone
			h.invalidate()
			return 0
		case vkSpace:
			if h.showFocus && h.focus != hitNone {
				h.triggerHit(h.focus)
				return 0
			}
		case vkReturn:
			if h.showFocus && h.focus != hitNone {
				h.triggerHit(h.focus)
				return 0
			}
			if h.state.DefaultAction != hitNone {
				h.triggerHit(h.state.DefaultAction)
				return 0
			}
		case vkEscape:
			if h.state.SecondaryEnabled && !h.state.CloseLocked {
				h.triggerHit(hitSecondary)
				return 0
			}
		}

	case wmDPIChanged:
		newDPI := uint32(wParam & 0xFFFF)
		if newDPI >= 96 && newDPI <= 480 {
			h.dpi = newDPI
			h.layout = computeDialogLayout(newDPI)
			h.rebuildResources(newDPI)
			if h.iconBig != 0 {
				_, _, _ = procSendMessageW.Call(uintptr(hwnd), wmSetIcon, 1, uintptr(h.iconBig))
			}
			if h.iconSmall != 0 {
				_, _, _ = procSendMessageW.Call(uintptr(hwnd), wmSetIcon, 0, uintptr(h.iconSmall))
			}
			style := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox)
			rc := winRect{Right: scalePx(dialogLogicalW, newDPI), Bottom: scalePx(dialogLogicalH, newDPI)}
			adjustRectForDPI(&rc, style, newDPI)
			var posX, posY int32
			if lParam != 0 {
				suggested := (*winRect)(nativeAddr(lParam))
				posX, posY = suggested.Left, suggested.Top
			} else {
				var cur winRect
				_, _, _ = procGetWindowRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&cur)))
				posX, posY = cur.Left, cur.Top
			}
			_, _, _ = procSetWindowPos.Call(
				uintptr(hwnd), 0,
				uintptr(posX), uintptr(posY),
				uintptr(rc.Right-rc.Left), uintptr(rc.Bottom-rc.Top),
				swpNoZOrder|swpNoActivate,
			)
			h.invalidate()
		}
		return 0

	case wmSettingChange:
		dark := readWindowsDarkMode()
		if dark != h.palette.Dark {
			h.palette = paletteForMode(dark)
			h.applyDWM()
			h.invalidate()
		}
		return 0

	case wmInstallProgress:
		if activeDialog != nil && activeDialog.host == h {
			activeDialog.onProgressMessage(int(wParam))
			return 0
		}

	case wmInstallDone:
		if activeDialog != nil && activeDialog.host == h {
			activeDialog.onDoneMessage()
			return 0
		}

	case wmUninstallProgress:
		if activeUninstall != nil && activeUninstall.host == h {
			activeUninstall.onProgressMessage(int(wParam))
			return 0
		}

	case wmUninstallDone:
		if activeUninstall != nil && activeUninstall.host == h {
			activeUninstall.onDoneMessage()
			return 0
		}

	case wmClose:
		if h.state.CloseLocked {
			return 0
		}
		if h.timerActive {
			_, _, _ = procKillTimer.Call(uintptr(hwnd), animTimerID)
			h.timerActive = false
		}
		_, _, _ = procDestroyWindow.Call(uintptr(hwnd))
		return 0

	case wmDestroy:
		if h.timerActive {
			_, _, _ = procKillTimer.Call(uintptr(hwnd), animTimerID)
			h.timerActive = false
		}
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}

	ret, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return ret
}

func readWindowsDarkMode() bool {
	const keyPath = `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`
	k, err := registry.OpenKey(registry.CURRENT_USER, keyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err == nil && val == 0
}

func systemDPI() uint32 {
	if procGetDpiForSystem.Find() == nil {
		if d, _, _ := procGetDpiForSystem.Call(); d >= 96 && d <= 480 {
			return uint32(d)
		}
	}
	return 96
}

func windowDPIFor(hwnd windows.HWND) uint32 {
	if hwnd != 0 && procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(uintptr(hwnd)); d >= 96 && d <= 480 {
			return uint32(d)
		}
	}
	return systemDPI()
}

func adjustRectForDPI(rc *winRect, style, dpi uint32) {
	if procAdjustWindowRectExDpi.Find() == nil {
		_, _, _ = procAdjustWindowRectExDpi.Call(uintptr(unsafe.Pointer(rc)), uintptr(style), 0, 0, uintptr(dpi))
		return
	}
	_, _, _ = procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(rc)), uintptr(style), 0, 0)
}

func createUIFontPx(px int32, weight int32, dpi uint32) windows.Handle {
	height := -scalePx(px, dpi)
	face, _ := windows.UTF16PtrFromString("Microsoft YaHei UI")
	h, _, _ := procCreateFontW.Call(
		uintptr(height), 0, 0, 0, uintptr(weight),
		0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)),
	)
	return windows.Handle(h)
}

func drawTextRect(hdc uintptr, font windows.Handle, text string, r uiRect, col uiColor, flags uint32) {
	if text == "" || r.W <= 0 || r.H <= 0 {
		return
	}
	utf16, err := windows.UTF16FromString(text)
	if err != nil || len(utf16) <= 1 {
		return
	}
	oldFont, _, _ := procSelectObject.Call(hdc, uintptr(font))
	_, _, _ = procSetBkMode.Call(hdc, 1) // TRANSPARENT
	_, _, _ = procSetTextColor.Call(hdc, col.colorref())
	rc := winRect{Left: r.X, Top: r.Y, Right: r.X + r.W, Bottom: r.Y + r.H}
	_, _, _ = procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&utf16[0])), uintptr(len(utf16)-1), uintptr(unsafe.Pointer(&rc)), uintptr(flags))
	_, _, _ = procSelectObject.Call(hdc, oldFont)
}

func measureTextWidth(hdc uintptr, font windows.Handle, text string) int32 {
	if text == "" {
		return 0
	}
	utf16, err := windows.UTF16FromString(text)
	if err != nil || len(utf16) <= 1 {
		return 0
	}
	oldFont, _, _ := procSelectObject.Call(hdc, uintptr(font))
	var sz winSize
	_, _, _ = procGetTextExtentPoint32W.Call(hdc, uintptr(unsafe.Pointer(&utf16[0])), uintptr(len(utf16)-1), uintptr(unsafe.Pointer(&sz)))
	_, _, _ = procSelectObject.Call(hdc, oldFont)
	return sz.CX
}

func mustBrush(color uintptr) uintptr {
	b, _, _ := procCreateSolidBrush.Call(color)
	return b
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
