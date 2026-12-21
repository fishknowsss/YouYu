//go:build windows

package install

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
)

const (
	wmApp             = 0x8000
	wmInstallProgress = wmApp + 1
	wmInstallDone     = wmApp + 2

	idInstallBtn  = 1 // IDOK
	idCancelBtn   = 2 // IDCANCEL
	idDesktopChk  = 101
	idProgressBar = 102
	idStatusLabel = 103
	idHintLabel   = 104
	idTitleLabel  = 105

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

	wmDestroy        = 0x0002
	wmClose          = 0x0010
	wmEraseBkgnd     = 0x0014
	wmSetFont        = 0x0030
	wmSetIcon        = 0x0080
	wmCommand        = 0x0111
	wmCtlColorStatic = 0x0138
	wmCtlColorBtn    = 0x0135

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

	procGetModuleHandleW       = uiKernel32.NewProc("GetModuleHandleW")
	procInitCommonControlsEx   = uiComctl32.NewProc("InitCommonControlsEx")
	procRegisterClassExW       = uiUser32.NewProc("RegisterClassExW")
	procCreateWindowExW        = uiUser32.NewProc("CreateWindowExW")
	procDefWindowProcW         = uiUser32.NewProc("DefWindowProcW")
	procShowWindow             = uiUser32.NewProc("ShowWindow")
	procUpdateWindow           = uiUser32.NewProc("UpdateWindow")
	procGetMessageW            = uiUser32.NewProc("GetMessageW")
	procIsDialogMessageW       = uiUser32.NewProc("IsDialogMessageW")
	procTranslateMessage       = uiUser32.NewProc("TranslateMessage")
	procDispatchMessageW       = uiUser32.NewProc("DispatchMessageW")
	procPostQuitMessage        = uiUser32.NewProc("PostQuitMessage")
	procSendMessageW           = uiUser32.NewProc("SendMessageW")
	procSetWindowTextW         = uiUser32.NewProc("SetWindowTextW")
	procEnableWindow           = uiUser32.NewProc("EnableWindow")
	procDestroyWindow          = uiUser32.NewProc("DestroyWindow")
	procLoadImageW             = uiUser32.NewProc("LoadImageW")
	procLoadCursorW            = uiUser32.NewProc("LoadCursorW")
	procGetDpiForSystem        = uiUser32.NewProc("GetDpiForSystem")
	procSystemParametersInfoW  = uiUser32.NewProc("SystemParametersInfoW")
	procAdjustWindowRectEx     = uiUser32.NewProc("AdjustWindowRectEx")
	procGetSystemMenu          = uiUser32.NewProc("GetSystemMenu")
	procEnableMenuItem         = uiUser32.NewProc("EnableMenuItem")
	procGetClientRect          = uiUser32.NewProc("GetClientRect")
	procFillRect               = uiUser32.NewProc("FillRect")
	procCreateFontW            = uiGdi32.NewProc("CreateFontW")
	procCreateSolidBrush       = uiGdi32.NewProc("CreateSolidBrush")
	procSetTextColor           = uiGdi32.NewProc("SetTextColor")
	procSetBkColor             = uiGdi32.NewProc("SetBkColor")
	procSetBkMode              = uiGdi32.NewProc("SetBkMode")
	procDeleteObject           = uiGdi32.NewProc("DeleteObject")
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

type installDialog struct {
	loc        windowsLocation
	data       string
	version    string
	updating   bool
	running    bool
	installing bool
	done       bool
	exitCode   int

	hwnd         windows.HWND
	hTitle       windows.HWND
	hStatus      windows.HWND
	hHint        windows.HWND
	hProgress    windows.HWND
	hDesktopChk  windows.HWND
	hInstallBtn  windows.HWND
	hCancelBtn   windows.HWND
	footerHeight int32
	fontTitle    windows.Handle
	fontBody     windows.Handle
	fontSmall    windows.Handle
	brushBg      windows.Handle
	brushFooter  windows.Handle
	brushDivider windows.Handle

	mu        sync.Mutex
	stageText string
	lastErr   error
	committed bool
}

var (
	activeDialog *installDialog
	dialogProc   = windows.NewCallback(installDialogWndProc)
)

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

func runInstallDialog(w windowsLocation, data, version string) int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	icc := initCommonControlsEx{Size: uint32(unsafe.Sizeof(initCommonControlsEx{})), ICC: 0x00004020}
	_, _, _ = procInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))

	hInstRaw, _, _ := procGetModuleHandleW.Call(0)
	hInst := windows.Handle(hInstRaw)
	dpi := systemDPI()
	s := func(v int32) int32 { return scalePx(v, dpi) }

	_, existingErr := bundle.ReadProduct(w.dir, bundle.Windows)
	dlg := &installDialog{
		loc:          w,
		data:         data,
		version:      version,
		updating:     existingErr == nil,
		running:      w.hasRunningApp(),
		exitCode:     0,
		fontTitle:    createUIFont(14, 600, dpi),
		fontBody:     createUIFont(9, 400, dpi),
		fontSmall:    createUIFont(8, 400, dpi),
		brushBg:      windows.Handle(mustBrush(rgb(255, 255, 255))),
		brushFooter:  windows.Handle(mustBrush(rgb(245, 246, 250))),
		brushDivider: windows.Handle(mustBrush(rgb(228, 231, 239))),
	}
	defer func() {
		for _, obj := range []windows.Handle{dlg.fontTitle, dlg.fontBody, dlg.fontSmall, dlg.brushBg, dlg.brushFooter, dlg.brushDivider} {
			if obj != 0 {
				_, _, _ = procDeleteObject.Call(uintptr(obj))
			}
		}
		activeDialog = nil
	}()
	activeDialog = dlg

	className, _ := windows.UTF16PtrFromString("YouYuSetupWindow")
	iconBig, _, _ := procLoadImageW.Call(uintptr(hInst), 1, imageIcon, uintptr(s(48)), uintptr(s(48)), lrShared)
	iconSmall, _, _ := procLoadImageW.Call(uintptr(hInst), 1, imageIcon, uintptr(s(16)), uintptr(s(16)), lrShared)
	cursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW

	wc := wndClassExW{
		Size:       uint32(unsafe.Sizeof(wndClassExW{})),
		WndProc:    dialogProc,
		Instance:   hInst,
		Icon:       windows.Handle(iconBig),
		IconSm:     windows.Handle(iconSmall),
		Cursor:     windows.Handle(cursor),
		Background: dlg.brushBg,
		ClassName:  className,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	const (
		clientW = 468
		clientH = 264
		footerH = 64
	)
	style := uint32(wsOverlapped | wsCaption | wsSysMenu | wsMinimizeBox)
	rc := winRect{Right: s(clientW), Bottom: s(clientH)}
	_, _, _ = procAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), uintptr(style), 0, 0)
	winW, winH := rc.Right-rc.Left, rc.Bottom-rc.Top

	var wa winRect
	_, _, _ = procSystemParametersInfoW.Call(spiGetWA, 0, uintptr(unsafe.Pointer(&wa)), 0)
	posX := wa.Left + (wa.Right-wa.Left-winW)/2
	posY := wa.Top + (wa.Bottom-wa.Top-winH)/2

	winTitle, _ := windows.UTF16PtrFromString("YouYu 安装程序")
	hwndRaw, _, _ := procCreateWindowExW.Call(
		0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(winTitle)),
		uintptr(style), uintptr(posX), uintptr(posY), uintptr(winW), uintptr(winH),
		0, 0, uintptr(hInst), 0,
	)
	if hwndRaw == 0 {
		// Headless fallback if window creation fails.
		if !message("为当前用户安装 YouYu "+version+" 并打开应用？\n\n个人数据会完整保留。", windows.MB_YESNO|windows.MB_ICONQUESTION) {
			return 0
		}
		if err := w.applyWithProgress(strings.NewReader(data), version, false, new(bool), nil); err != nil {
			message("未能完成安装。\n\n"+err.Error(), windows.MB_OK|windows.MB_ICONWARNING)
			return 1
		}
		return 0
	}
	dlg.hwnd = windows.HWND(hwndRaw)
	if iconBig != 0 {
		_, _, _ = procSendMessageW.Call(hwndRaw, wmSetIcon, 1, iconBig)
	}
	if iconSmall != 0 {
		_, _, _ = procSendMessageW.Call(hwndRaw, wmSetIcon, 0, iconSmall)
	}

	makeChild := func(cls, text string, style uint32, x, y, width, height int32, id uintptr) windows.HWND {
		clsPtr, _ := windows.UTF16PtrFromString(cls)
		txtPtr, _ := windows.UTF16PtrFromString(text)
		h, _, _ := procCreateWindowExW.Call(
			0, uintptr(unsafe.Pointer(clsPtr)), uintptr(unsafe.Pointer(txtPtr)),
			uintptr(wsChild|style),
			uintptr(s(x)), uintptr(s(y)), uintptr(s(width)), uintptr(s(height)),
			hwndRaw, id, uintptr(hInst), 0,
		)
		return windows.HWND(h)
	}

	hIcon := makeChild("STATIC", "", wsVisible|ssIcon|ssRealSizeCtrl, 24, 24, 48, 48, 0)
	if iconBig != 0 {
		_, _, _ = procSendMessageW.Call(uintptr(hIcon), 0x0170 /* STM_SETICON */, iconBig, 0)
	}

	titleText := "安装 YouYu " + version
	actionText := "立即安装"
	statusText := "将为当前用户安装并自动启动 YouYu，个人订阅与设置会完整保留。"
	if dlg.updating {
		titleText = "更新 YouYu 到 " + version
		actionText = "立即更新"
		statusText = "将保留全部个人订阅、设置与本机数据，替换完成后自动启动新版。"
	}
	hintText := "安装位置：" + w.dir
	if dlg.running {
		hintText = "检测到 YouYu 正在运行，点击后将自动安全关闭并继续。"
	}

	dlg.hTitle = makeChild("STATIC", titleText, wsVisible, 88, 22, 356, 28, idTitleLabel)
	setFont(dlg.hTitle, dlg.fontTitle)

	dlg.hStatus = makeChild("STATIC", statusText, wsVisible, 88, 54, 356, 40, idStatusLabel)
	setFont(dlg.hStatus, dlg.fontBody)

	dlg.hHint = makeChild("STATIC", hintText, wsVisible|ssLeftNoWrap|ssPathEllipsis, 88, 100, 356, 22, idHintLabel)
	setFont(dlg.hHint, dlg.fontSmall)

	dlg.hDesktopChk = makeChild("BUTTON", "创建桌面快捷方式", wsVisible|wsTabStop|bsAutoCheckBox, 88, 140, 220, 24, idDesktopChk)
	setFont(dlg.hDesktopChk, dlg.fontBody)
	if w.desktopLink == "" {
		showControl(dlg.hDesktopChk, false)
	} else if _, err := os.Stat(w.desktopLink); err == nil || !dlg.updating {
		_, _, _ = procSendMessageW.Call(uintptr(dlg.hDesktopChk), bmSetCheck, bstChecked, 0)
	}

	dlg.hProgress = makeChild("msctls_progress32", "", pbsSmooth, 24, 152, clientW-48, 16, idProgressBar)
	_, _, _ = procSendMessageW.Call(uintptr(dlg.hProgress), pbmSetRange, 0, uintptr(100<<16))
	dlg.footerHeight = s(footerH)

	dlg.hCancelBtn = makeChild("BUTTON", "取消", wsVisible|wsTabStop, clientW-224, clientH-footerH+16, 94, 32, idCancelBtn)
	setFont(dlg.hCancelBtn, dlg.fontBody)

	dlg.hInstallBtn = makeChild("BUTTON", actionText, wsVisible|wsTabStop|bsDefPushButton, clientW-118, clientH-footerH+16, 94, 32, idInstallBtn)
	setFont(dlg.hInstallBtn, dlg.fontBody)

	_, _, _ = procShowWindow.Call(hwndRaw, swShow)
	_, _, _ = procUpdateWindow.Call(hwndRaw)

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		handled, _, _ := procIsDialogMessageW.Call(hwndRaw, uintptr(unsafe.Pointer(&msg)))
		if handled == 0 {
			_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
			_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
	}
	return dlg.exitCode
}

func mustBrush(color uintptr) uintptr {
	b, _, _ := procCreateSolidBrush.Call(color)
	return b
}

func (d *installDialog) startInstall() {
	if d.installing {
		return
	}
	d.installing = true
	checked, _, _ := procSendMessageW.Call(uintptr(d.hDesktopChk), bmGetCheck, 0, 0)
	loc := d.loc
	loc.wantDesktop = checked == bstChecked

	setCloseEnabled(d.hwnd, false)
	showControl(d.hDesktopChk, false)
	showControl(d.hProgress, true)
	enableControl(d.hInstallBtn, false)
	enableControl(d.hCancelBtn, false)
	setText(d.hTitle, "正在安装 YouYu "+d.version)
	setText(d.hStatus, "正在准备安装环境，请稍候...")
	setText(d.hHint, "安装位置："+loc.dir)
	_, _, _ = procSendMessageW.Call(uintptr(d.hProgress), pbmSetPos, 6, 0)

	postProgress := func(pct int, stage string) {
		d.mu.Lock()
		d.stageText = stage
		d.mu.Unlock()
		_, _, _ = procPostMessageW.Call(uintptr(d.hwnd), wmInstallProgress, uintptr(pct), 0)
	}

	go func() {
		ctx := context.Background()
		if loc.hasRunningApp() {
			postProgress(10, "正在安全关闭运行中的 YouYu...")
			if err := loc.closeRunning(ctx); err != nil {
				d.finishAsync(err, false)
				return
			}
		}
		committed := false
		err := loc.applyWithProgress(strings.NewReader(d.data), d.version, false, &committed, postProgress)
		d.finishAsync(err, committed)
	}()
}

func (d *installDialog) finishAsync(err error, committed bool) {
	d.mu.Lock()
	d.lastErr = err
	d.committed = committed
	d.mu.Unlock()
	ok := uintptr(1)
	if err != nil {
		ok = 0
	}
	_, _, _ = procPostMessageW.Call(uintptr(d.hwnd), wmInstallDone, ok, 0)
}

func installDialogWndProc(hwnd windows.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	d := activeDialog
	switch msg {
	case wmEraseBkgnd:
		if d != nil {
			var rc winRect
			_, _, _ = procGetClientRect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&rc)))
			divY := rc.Bottom - d.footerHeight
			top := winRect{Left: rc.Left, Top: rc.Top, Right: rc.Right, Bottom: divY}
			div := winRect{Left: rc.Left, Top: divY, Right: rc.Right, Bottom: divY + 1}
			bot := winRect{Left: rc.Left, Top: divY + 1, Right: rc.Right, Bottom: rc.Bottom}
			_, _, _ = procFillRect.Call(wParam, uintptr(unsafe.Pointer(&top)), uintptr(d.brushBg))
			_, _, _ = procFillRect.Call(wParam, uintptr(unsafe.Pointer(&div)), uintptr(d.brushDivider))
			_, _, _ = procFillRect.Call(wParam, uintptr(unsafe.Pointer(&bot)), uintptr(d.brushFooter))
			return 1
		}
	case wmCtlColorStatic, wmCtlColorBtn:
		if d != nil {
			child := windows.HWND(lParam)
			hdc := wParam
			switch child {
			case d.hInstallBtn, d.hCancelBtn:
				_, _, _ = procSetBkColor.Call(hdc, rgb(245, 246, 250))
				return uintptr(d.brushFooter)
			case d.hHint:
				_, _, _ = procSetTextColor.Call(hdc, rgb(104, 110, 126))
				_, _, _ = procSetBkColor.Call(hdc, rgb(255, 255, 255))
				_, _, _ = procSetBkMode.Call(hdc, 2) // OPAQUE
				return uintptr(d.brushBg)
			default:
				_, _, _ = procSetTextColor.Call(hdc, rgb(26, 28, 36))
				_, _, _ = procSetBkColor.Call(hdc, rgb(255, 255, 255))
				_, _, _ = procSetBkMode.Call(hdc, 2)
				return uintptr(d.brushBg)
			}
		}
	case wmCommand:
		if d != nil && (wParam>>16) == 0 {
			switch wParam & 0xFFFF {
			case idInstallBtn:
				d.startInstall()
				return 0
			case idCancelBtn:
				if !d.installing {
					_, _, _ = procDestroyWindow.Call(uintptr(hwnd))
				}
				return 0
			}
		}
	case wmInstallProgress:
		if d != nil {
			d.mu.Lock()
			stage := d.stageText
			d.mu.Unlock()
			_, _, _ = procSendMessageW.Call(uintptr(d.hProgress), pbmSetPos, wParam, 0)
			if stage != "" {
				setText(d.hStatus, stage)
			}
		}
		return 0
	case wmInstallDone:
		if d != nil {
			d.mu.Lock()
			err := d.lastErr
			committed := d.committed
			d.mu.Unlock()
			if err == nil {
				d.done = true
				d.exitCode = 0
				_, _, _ = procSendMessageW.Call(uintptr(d.hProgress), pbmSetPos, 100, 0)
				setText(d.hTitle, "YouYu "+d.version+" 安装完成")
				setText(d.hStatus, "应用已启动，本窗口即将自动关闭。")
				go func() {
					time.Sleep(350 * time.Millisecond)
					_, _, _ = procPostMessageW.Call(uintptr(hwnd), wmClose, 0, 0)
				}()
				return 0
			}
			d.installing = false
			setCloseEnabled(hwnd, true)
			d.exitCode = 1
			text := err.Error()
			if errors.Is(err, ErrWebViewBusy) {
				text = ErrWebViewBusy.Error()
			} else if committed {
				text = "新版启动失败，请检查原版本或备份。"
			}
			setText(d.hTitle, "未能完成安装")
			setText(d.hStatus, text)
			setText(d.hHint, "解决问题后可点击“重试”，原有个人数据未受影响。")
			setText(d.hInstallBtn, "重试")
			setText(d.hCancelBtn, "关闭")
			enableControl(d.hInstallBtn, true)
			enableControl(d.hCancelBtn, true)
		}
		return 0
	case wmClose:
		if d != nil && d.installing && !d.done {
			return 0
		}
		_, _, _ = procDestroyWindow.Call(uintptr(hwnd))
		return 0
	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(uintptr(hwnd), uintptr(msg), wParam, lParam)
	return ret
}
