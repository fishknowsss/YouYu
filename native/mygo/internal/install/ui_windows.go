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

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
)

const (
	wmInstallProgress = wmApp + 1
	wmInstallDone     = wmApp + 2

	idInstallBtn  = 1 // IDOK
	idCancelBtn   = 2 // IDCANCEL
	idDesktopChk  = 101
	idProgressBar = 102
	idStatusLabel = 103
	idHintLabel   = 104
	idTitleLabel  = 105
)

type installDialog struct {
	loc        windowsLocation
	data       string
	version    string
	updating   bool
	running    bool
	installing bool
	done       bool
	exitCode   int

	chrome      *dialogChrome
	hwnd        windows.HWND
	hTitle      windows.HWND
	hStatus     windows.HWND
	hHint       windows.HWND
	hProgress   windows.HWND
	hDesktopChk windows.HWND
	hInstallBtn windows.HWND
	hCancelBtn  windows.HWND

	mu        sync.Mutex
	stageText string
	lastErr   error
	committed bool
}

var (
	activeDialog *installDialog
	dialogProc   = windows.NewCallback(installDialogWndProc)
)

func runInstallDialog(w windowsLocation, data, version string) int {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	chrome := newDialogChrome()
	defer chrome.Close()

	_, existingErr := bundle.ReadProduct(w.dir, bundle.Windows)
	dlg := &installDialog{
		loc:      w,
		data:     data,
		version:  version,
		updating: existingErr == nil,
		running:  w.hasRunningApp(),
		chrome:   chrome,
	}
	activeDialog = dlg
	defer func() { activeDialog = nil }()

	hwnd := chrome.createWindow("YouYuSetupWindow", "YouYu 安装程序", dialogProc)
	if hwnd == 0 {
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
	dlg.hwnd = hwnd
	chrome.addBrandIcon(hwnd)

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

	dlg.hTitle = chrome.makeChild(hwnd, "STATIC", titleText, wsVisible, 88, 22, 356, 28, idTitleLabel)
	setFont(dlg.hTitle, chrome.fontTitle)

	dlg.hStatus = chrome.makeChild(hwnd, "STATIC", statusText, wsVisible, 88, 54, 356, 40, idStatusLabel)
	setFont(dlg.hStatus, chrome.fontBody)

	dlg.hHint = chrome.makeChild(hwnd, "STATIC", hintText, wsVisible|ssLeftNoWrap|ssPathEllipsis, 88, 100, 356, 22, idHintLabel)
	setFont(dlg.hHint, chrome.fontSmall)

	dlg.hDesktopChk = chrome.makeChild(hwnd, "BUTTON", "创建桌面快捷方式", wsVisible|wsTabStop|bsAutoCheckBox, 88, 140, 220, 24, idDesktopChk)
	setFont(dlg.hDesktopChk, chrome.fontBody)
	if w.desktopLink == "" {
		showControl(dlg.hDesktopChk, false)
	} else if _, err := os.Stat(w.desktopLink); err == nil || !dlg.updating {
		setChecked(dlg.hDesktopChk, true)
	}

	dlg.hProgress = chrome.makeChild(hwnd, "msctls_progress32", "", pbsSmooth, 24, 152, dialogClientW-48, 16, idProgressBar)
	_, _, _ = procSendMessageW.Call(uintptr(dlg.hProgress), pbmSetRange, 0, uintptr(100<<16))

	dlg.hCancelBtn = chrome.makeChild(hwnd, "BUTTON", "取消", wsVisible|wsTabStop, dialogClientW-224, dialogClientH-dialogFooterH+16, 94, 32, idCancelBtn)
	setFont(dlg.hCancelBtn, chrome.fontBody)

	dlg.hInstallBtn = chrome.makeChild(hwnd, "BUTTON", actionText, wsVisible|wsTabStop|bsDefPushButton, dialogClientW-118, dialogClientH-dialogFooterH+16, 94, 32, idInstallBtn)
	setFont(dlg.hInstallBtn, chrome.fontBody)

	runDialogLoop(hwnd)
	return dlg.exitCode
}

func (d *installDialog) startInstall() {
	if d.installing {
		return
	}
	d.installing = true
	loc := d.loc
	loc.wantDesktop = isChecked(d.hDesktopChk)

	setCloseEnabled(d.hwnd, false)
	showControl(d.hDesktopChk, false)
	showControl(d.hProgress, true)
	enableControl(d.hInstallBtn, false)
	enableControl(d.hCancelBtn, false)
	setText(d.hTitle, "正在安装 YouYu "+d.version)
	setText(d.hStatus, "正在准备安装环境，请稍候...")
	setText(d.hHint, "安装位置："+loc.dir)
	setProgress(d.hProgress, 6)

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
			d.chrome.paintBackground(hwnd, wParam)
			return 1
		}
	case wmCtlColorStatic, wmCtlColorBtn:
		if d != nil {
			child := windows.HWND(lParam)
			return d.chrome.ctlColor(wParam, child == d.hInstallBtn || child == d.hCancelBtn, child == d.hHint)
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
			setProgress(d.hProgress, int(wParam))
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
				setProgress(d.hProgress, 100)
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
				text = formatCommittedUpdateError(err)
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
