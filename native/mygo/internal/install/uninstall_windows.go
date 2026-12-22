package install

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	wmUninstallProgress = wmApp + 11
	wmUninstallDone     = wmApp + 12

	idUninstallBtn    = 1 // IDOK
	idUninstallCancel = 2 // IDCANCEL
	idClearDataChk    = 201
	idUninstallProg   = 202
	idUninstallStatus = 203
	idUninstallHint   = 204
	idUninstallTitle  = 205
)

type uninstallDialog struct {
	loc          windowsLocation
	version      string
	running      bool
	uninstalling bool
	done         bool
	committed    bool

	chrome        *dialogChrome
	hwnd          windows.HWND
	hTitle        windows.HWND
	hStatus       windows.HWND
	hHint         windows.HWND
	hProgress     windows.HWND
	hClearDataChk windows.HWND
	hUninstallBtn windows.HWND
	hCancelBtn    windows.HWND

	mu        sync.Mutex
	stageText string
	lastErr   error
}

var (
	activeUninstall *uninstallDialog
	uninstallProc   = windows.NewCallback(uninstallDialogWndProc)
)

func Uninstall() error {
	w, err := location()
	if err != nil || !IsInstalled() {
		return errors.New("请从系统设置卸载已安装的 YouYu")
	}
	return runUninstallDialog(w)
}

func runUninstallDialog(w windowsLocation) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	chrome := newDialogChrome()
	defer chrome.Close()

	var version string
	if meta, err := bundle.ReadProduct(w.dir, bundle.Windows); err == nil {
		version = meta.Version
	}

	dlg := &uninstallDialog{
		loc:     w,
		version: version,
		running: w.hasRunningApp(),
		chrome:  chrome,
	}
	activeUninstall = dlg
	defer func() { activeUninstall = nil }()

	hwnd := chrome.createWindow("YouYuUninstallWindow", "YouYu 卸载程序", uninstallProc)
	if hwnd == 0 {
		// Headless fallback if window creation fails; never delete user data.
		if !message("卸载 YouYu？\n\n保留订阅、设置和本机数据。", windows.MB_YESNO|windows.MB_ICONQUESTION|windows.MB_DEFBUTTON2) {
			return nil
		}
		_, err := executeUninstall(context.Background(), w, false, nil)
		return err
	}
	dlg.hwnd = hwnd
	chrome.addBrandIcon(hwnd)

	titleText := "卸载 YouYu"
	if version != "" {
		titleText = "卸载 YouYu " + version
	}
	statusText := "将移除 YouYu 应用文件、快捷方式与开机自启项。默认保留订阅与个人配置。"
	hintText := "安装位置：" + w.dir
	if dlg.running {
		hintText = "检测到 YouYu 正在运行，点击后将自动安全关闭并继续。"
	}

	dlg.hTitle = chrome.makeChild(hwnd, "STATIC", titleText, wsVisible, 88, 22, 356, 28, idUninstallTitle)
	setFont(dlg.hTitle, chrome.fontTitle)

	dlg.hStatus = chrome.makeChild(hwnd, "STATIC", statusText, wsVisible, 88, 54, 356, 40, idUninstallStatus)
	setFont(dlg.hStatus, chrome.fontBody)

	dlg.hHint = chrome.makeChild(hwnd, "STATIC", hintText, wsVisible|ssLeftNoWrap|ssPathEllipsis, 88, 100, 356, 22, idUninstallHint)
	setFont(dlg.hHint, chrome.fontSmall)

	dlg.hClearDataChk = chrome.makeChild(hwnd, "BUTTON", "同时清除本地订阅与配置数据", wsVisible|wsTabStop|bsAutoCheckBox, 88, 140, 320, 24, idClearDataChk)
	setFont(dlg.hClearDataChk, chrome.fontBody)
	setChecked(dlg.hClearDataChk, false)

	dlg.hProgress = chrome.makeChild(hwnd, "msctls_progress32", "", pbsSmooth, 24, 152, dialogClientW-48, 16, idUninstallProg)
	_, _, _ = procSendMessageW.Call(uintptr(dlg.hProgress), pbmSetRange, 0, uintptr(100<<16))

	dlg.hCancelBtn = chrome.makeChild(hwnd, "BUTTON", "取消", wsVisible|wsTabStop|bsDefPushButton, dialogClientW-224, dialogClientH-dialogFooterH+16, 94, 32, idUninstallCancel)
	setFont(dlg.hCancelBtn, chrome.fontBody)

	dlg.hUninstallBtn = chrome.makeChild(hwnd, "BUTTON", "立即卸载", wsVisible|wsTabStop, dialogClientW-118, dialogClientH-dialogFooterH+16, 94, 32, idUninstallBtn)
	setFont(dlg.hUninstallBtn, chrome.fontBody)

	runDialogLoop(hwnd)
	return nil
}

func (d *uninstallDialog) startUninstall() {
	if d.uninstalling || d.committed {
		return
	}
	d.uninstalling = true
	clearData := isChecked(d.hClearDataChk)

	setCloseEnabled(d.hwnd, false)
	showControl(d.hClearDataChk, false)
	showControl(d.hProgress, true)
	enableControl(d.hUninstallBtn, false)
	enableControl(d.hCancelBtn, false)
	setText(d.hTitle, "正在卸载 YouYu")
	setText(d.hStatus, "正在准备卸载环境，请稍候...")
	setText(d.hHint, "安装位置："+d.loc.dir)
	setProgress(d.hProgress, 8)

	postProgress := func(pct int, stage string) {
		d.mu.Lock()
		d.stageText = stage
		d.mu.Unlock()
		_, _, _ = procPostMessageW.Call(uintptr(d.hwnd), wmUninstallProgress, uintptr(pct), 0)
	}

	go func() {
		committed, err := executeUninstall(context.Background(), d.loc, clearData, postProgress)
		d.mu.Lock()
		d.lastErr = err
		d.committed = committed
		d.mu.Unlock()
		ok := uintptr(1)
		if err != nil {
			ok = 0
		}
		_, _, _ = procPostMessageW.Call(uintptr(d.hwnd), wmUninstallDone, ok, 0)
	}()
}

func uninstallDialogWndProc(hwnd windows.HWND, msg uint32, wParam, lParam uintptr) uintptr {
	d := activeUninstall
	switch msg {
	case wmEraseBkgnd:
		if d != nil {
			d.chrome.paintBackground(hwnd, wParam)
			return 1
		}
	case wmCtlColorStatic, wmCtlColorBtn:
		if d != nil {
			child := windows.HWND(lParam)
			return d.chrome.ctlColor(wParam, child == d.hUninstallBtn || child == d.hCancelBtn, child == d.hHint)
		}
	case wmCommand:
		if d != nil && (wParam>>16) == 0 {
			switch wParam & 0xFFFF {
			case idUninstallBtn:
				d.startUninstall()
				return 0
			case idUninstallCancel:
				if !d.uninstalling || d.done || d.committed {
					_, _, _ = procDestroyWindow.Call(uintptr(hwnd))
				}
				return 0
			}
		}
	case wmUninstallProgress:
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
	case wmUninstallDone:
		if d != nil {
			d.mu.Lock()
			err := d.lastErr
			committed := d.committed
			d.mu.Unlock()
			if err == nil {
				d.done = true
				setProgress(d.hProgress, 100)
				setText(d.hTitle, "YouYu 已卸载")
				setText(d.hStatus, "卸载已完成，本窗口即将自动关闭。")
				// PowerShell cleanup waits up to 15s for this process to exit before
				// deleting the staged executable, so close automatically right away.
				go func() {
					time.Sleep(400 * time.Millisecond)
					_, _, _ = procPostMessageW.Call(uintptr(hwnd), wmClose, 0, 0)
				}()
				return 0
			}
			d.uninstalling = false
			setCloseEnabled(hwnd, true)
			if committed {
				d.done = true
				setText(d.hTitle, "应用已卸载，部分清理未完成")
				setText(d.hStatus, err.Error())
				setText(d.hHint, "窗口即将关闭以完成程序清理。")
				setText(d.hCancelBtn, "关闭")
				enableControl(d.hCancelBtn, true)
				go func() {
					time.Sleep(6 * time.Second)
					_, _, _ = procPostMessageW.Call(uintptr(hwnd), wmClose, 0, 0)
				}()
				return 0
			}
			showControl(d.hProgress, false)
			showControl(d.hClearDataChk, true)
			setText(d.hTitle, "未能完成卸载")
			setText(d.hStatus, err.Error())
			setText(d.hHint, "解决问题后可点击“重试”，原有应用与数据已保留。")
			setText(d.hUninstallBtn, "重试")
			setText(d.hCancelBtn, "关闭")
			enableControl(d.hUninstallBtn, true)
			enableControl(d.hCancelBtn, true)
		}
		return 0
	case wmClose:
		if d != nil && d.uninstalling && !d.done {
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

func executeUninstall(ctx context.Context, w windowsLocation, clearUserData bool, progress func(int, string)) (committed bool, err error) {
	report := func(pct int, stage string) {
		if progress != nil {
			progress(pct, stage)
		}
	}
	if w.hasRunningApp() {
		report(15, "正在安全关闭运行中的 YouYu...")
		if err = w.closeRunning(ctx); err != nil {
			return false, err
		}
	}
	if err = os.Chdir(filepath.Dir(w.dir)); err != nil {
		return false, err
	}
	afterRetire := func() error {
		report(84, "正在清理开机自启项...")
		loginErr := removeLoginRunValue(w.exe())
		legacyErr := removeLegacyLoginEntries(w.exe())
		var dataErr error
		if clearUserData {
			report(92, "正在清理本地订阅与配置数据...")
			dataErr = removeCurrentUserData()
		}
		return errors.Join(loginErr, legacyErr, dataErr)
	}
	committed, err = w.removeWithProgress(progress, afterRetire)
	if err != nil {
		return committed, err
	}
	report(100, "卸载完成")
	return committed, nil
}

func removeLoginRunValue(exe string) error {
	const run = `Software\Microsoft\Windows\CurrentVersion\Run`
	k, err := registry.OpenKey(registry.CURRENT_USER, run, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	if value, _, err := k.GetStringValue(LoginValue); err == nil && strings.EqualFold(value, `"`+exe+`" --mygo-opened-at-login`) {
		return k.DeleteValue(LoginValue)
	}
	return nil
}

func removeLegacyLoginEntries(exe string) error {
	var errs []error
	if err := removeLegacyLoginTasks(); err != nil {
		errs = append(errs, err)
	}
	if err := removeLegacyRunValues(exe); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func removeLegacyLoginTasks() error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil
	}
	sysDir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil
	}
	sid := user.User.Sid.String()
	schtasks := filepath.Join(sysDir, "schtasks.exe")
	var errs []error
	for _, name := range []string{"YouYu-Startup-" + sid, "YouYu"} {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		query := exec.CommandContext(ctx, schtasks, "/Query", "/TN", name, "/XML")
		query.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
		data, qErr := query.Output()
		cancel()
		if qErr != nil || !isLegacyLoginTaskXML(data, sid) {
			continue
		}
		delCtx, delCancel := context.WithTimeout(context.Background(), 3*time.Second)
		delCmd := exec.CommandContext(delCtx, schtasks, "/Delete", "/TN", name, "/F")
		delCmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
		if dErr := delCmd.Run(); dErr != nil {
			errs = append(errs, errors.New("无法清理旧版开机启动任务"))
		}
		delCancel()
	}
	return errors.Join(errs...)
}

func removeLegacyRunValues(exe string) error {
	const run = `Software\Microsoft\Windows\CurrentVersion\Run`
	k, err := registry.OpenKey(registry.CURRENT_USER, run, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	var errs []error
	for _, name := range []string{LoginValue, "YouYu"} {
		value, _, err := k.GetStringValue(name)
		if err != nil {
			continue
		}
		if strings.EqualFold(value, `"`+exe+`" --mygo-opened-at-login`) {
			continue
		}
		args, err := windows.DecomposeCommandLine(value)
		if err != nil || len(args) != 2 || !strings.EqualFold(filepath.Base(args[0]), "YouYu.exe") || !isLegacyBackgroundArg(args[1]) {
			continue
		}
		if dErr := k.DeleteValue(name); dErr != nil && !errors.Is(dErr, registry.ErrNotExist) {
			errs = append(errs, dErr)
		}
	}
	return errors.Join(errs...)
}

func (w windowsLocation) remove() error {
	_, err := w.removeWithProgress(nil, nil)
	return err
}

func (w windowsLocation) removeWithProgress(progress func(int, string), afterRetire func() error) (committed bool, err error) {
	report := func(pct int, stage string) {
		if progress != nil {
			progress(pct, stage)
		}
	}
	report(24, "正在校验安装目录...")
	unlock, err := lock(filepath.Dir(w.dir))
	if err != nil {
		return false, err
	}
	defer unlock()
	if err = w.idle(); err != nil {
		return false, err
	}
	if ok, e := w.ownsRegistration(); e != nil || !ok {
		return false, errors.New("未找到本机安装记录")
	}
	installed, err := inspectIfPresent(w.dir, bundle.Windows)
	if err != nil || installed == nil {
		return false, errors.New("安装目录不完整或无效，已保留原件")
	}
	report(36, "正在准备安全卸载...")
	parent := filepath.Dir(w.dir)
	stage, err := os.MkdirTemp(parent, ".youyu-uninstall-")
	if err != nil {
		return false, err
	}
	defer os.Remove(stage)
	image := filepath.Join(stage, "YouYu.exe")
	pending, err := prepareCleanup(image)
	if errors.Is(err, context.DeadlineExceeded) {
		return false, errors.New("等待 Windows PowerShell 启动超时，已保留应用。请稍后再卸载")
	}
	if err != nil {
		return false, errors.New("无法启动卸载程序，已保留应用")
	}
	report(52, "正在移除快捷方式与系统注册...")
	if err = w.register(""); err != nil {
		pending.Abort()
		return false, err
	}
	report(66, "正在移除应用文件...")
	if err = renamePath(w.exe(), image); err != nil {
		pending.Abort()
		return false, errors.Join(err, w.register(installed.Version))
	}
	retired := filepath.Join(stage, "files")
	if err = renamePath(w.dir, retired); err != nil {
		pending.Abort()
		return false, errors.Join(err, renamePath(image, w.exe()), w.register(installed.Version))
	}
	committed = true
	// Complete retired-file removal, autostart cleanup, and optional user data
	// deletion before pending.Commit() starts PowerShell's 15 s exit countdown.
	report(74, "正在清理残余程序文件...")
	retiredErr := removeAllWithRetry(retired)
	var extraErr error
	if afterRetire != nil {
		extraErr = afterRetire()
	}
	commitErr := pending.Commit()
	return committed, errors.Join(retiredErr, extraErr, commitErr)
}

// An executing image remains locked until the uninstaller exits. This single
// Windows PowerShell 5.1 process holds the parent process handle, then removes
// that one file and its now-empty temporary directory. No recursive removal,
// shell interpolation, elevation, or persisted background task.
const cleanupCommand = `$ErrorActionPreference = 'Stop'
$owner = [Diagnostics.Process]::GetProcessById([int]$env:YOUYU_UNINSTALL_PID)
$handle = $owner.Handle
$image = [IO.Path]::GetFullPath($env:YOUYU_UNINSTALL_FILE)
$folder = [IO.Path]::GetDirectoryName($image)
if ([IO.Path]::GetFileName($image) -cne 'YouYu.exe' -or [IO.Path]::GetFileName($folder) -cnotmatch '^\.youyu-uninstall-[0-9]+$') { exit 1 }
[Console]::Out.WriteLine('ready')
if ([Console]::In.ReadLine() -cne 'apply') { exit 0 }
if (!$owner.WaitForExit(15000)) { exit 1 }
[IO.File]::Delete($image)
[IO.Directory]::Delete($folder)
`

func cleanupProcess(script string, image string) (*exec.Cmd, error) {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	ps := filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe")
	cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-NoLogo", "-Command", script)
	cmd.Dir = system
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	for _, v := range os.Environ() {
		key, _, _ := strings.Cut(v, "=")
		switch strings.ToLower(key) {
		case "psmodulepath", "psmoduleanalysiscachepath", "youyu_uninstall_pid", "youyu_uninstall_file":
			continue
		}
		cmd.Env = append(cmd.Env, v)
	}
	cmd.Env = append(cmd.Env, "YOUYU_UNINSTALL_PID="+strconv.Itoa(os.Getpid()), "YOUYU_UNINSTALL_FILE="+image)
	return cmd, nil
}

func prepareCleanup(image string) (*Pending, error) {
	cmd, err := cleanupProcess(cleanupCommand, image)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return Start(ctx, cmd, "ready")
}
