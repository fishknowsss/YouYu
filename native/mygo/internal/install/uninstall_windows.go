package install

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
)

type uninstallDialog struct {
	loc          windowsLocation
	version      string
	running      bool
	uninstalling bool
	done         bool
	committed    bool

	host *dialogHost

	mu        sync.Mutex
	stageText string
	lastErr   error
	retired   bool
}

var activeUninstall *uninstallDialog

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

	var version string
	if meta, err := bundle.ReadProduct(w.dir, bundle.Windows); err == nil {
		version = meta.Version
	}

	dlg := &uninstallDialog{
		loc:     w,
		version: version,
		running: w.hasRunningApp(),
	}

	pill := ""
	if version != "" {
		pill = "v" + version
	}
	notice := "默认保留个人订阅链接与配置文件"
	noticeActive := false
	if dlg.running {
		notice = "检测到 YouYu 正在运行，卸载前将自动安全关闭"
		noticeActive = true
	}

	initial := dialogContent{
		Title:            "卸载 YouYu",
		VersionPill:      pill,
		Subtitle:         "将彻底移除应用文件、桌面/开始菜单快捷方式、开机自启与更新临时残留。",
		Path:             w.dir,
		Notice:           notice,
		NoticeActive:     noticeActive,
		CheckVisible:     true,
		Checked:          false,
		CheckLabel:       "同时清除本地订阅、配置与窗口缓存数据",
		CheckSub:         "不勾选时，重新安装后可自动恢复所有订阅与偏好设置",
		FooterNote:       "默认保留订阅与个人设置",
		SecondaryLabel:   "取消",
		SecondaryEnabled: true,
		PrimaryLabel:     "立即卸载",
		PrimaryEnabled:   true,
		PrimaryDanger:    true,
		DefaultAction:    hitSecondary, // Keep Enter safely bound to Cancel
		Phase:            phaseReady,
	}
	initial.OnPrimary = dlg.startUninstall
	initial.OnSecondary = dlg.cancelDialog
	initial.OnToggleCheck = func(checked bool) {
		if checked {
			dlg.host.state.CheckSub = "将永久删除本机订阅、设置与 WebView2 缓存，无法恢复"
			dlg.host.state.CheckSubDanger = true
			dlg.host.state.FooterNote = "将连同本地配置一并彻底清除"
		} else {
			dlg.host.state.CheckSub = "不勾选时，重新安装后可自动恢复所有订阅与偏好设置"
			dlg.host.state.CheckSubDanger = false
			dlg.host.state.FooterNote = "默认保留订阅与个人设置"
		}
	}

	host := newDialogHost("YouYuUninstallWindow", "YouYu 卸载程序", initial)
	if host == nil {
		// Headless fallback if window creation fails; never delete user data.
		if !message("卸载 YouYu？\n\n保留订阅、设置和本机数据。", windows.MB_YESNO|windows.MB_ICONQUESTION|windows.MB_DEFBUTTON2) {
			return nil
		}
		_, err := executeUninstall(context.Background(), w, false, nil)
		return err
	}
	defer host.Close()

	dlg.host = host
	activeUninstall = dlg
	defer func() { activeUninstall = nil }()

	host.run()
	return nil
}

func (d *uninstallDialog) cancelDialog() {
	if d.uninstalling && !d.done && !d.committed {
		return
	}
	_, _, _ = procDestroyWindow.Call(uintptr(d.host.hwnd))
}

func (d *uninstallDialog) startUninstall() {
	if d.uninstalling || d.committed {
		return
	}
	d.uninstalling = true
	clearData := d.host.state.Checked

	d.host.setCloseLocked(true)
	d.host.state.Phase = phaseRunning
	d.host.state.Title = "正在卸载 YouYu"
	d.host.state.Subtitle = "正在移除应用文件与系统注册，请稍候。"
	d.host.state.StageText = "正在准备卸载环境..."
	d.host.state.ProgressNote = "安装位置：" + d.loc.dir + "\n卸载完成后将自动清理自身临时文件。"
	d.host.state.TargetPct = 8
	d.host.state.PrimaryEnabled = false
	d.host.state.SecondaryEnabled = false
	d.host.state.FooterNote = "正在安全卸载，请稍候..."
	d.host.displayPct = 4
	d.host.ensureAnimationTimer()
	d.host.invalidate()

	postProgress := func(pct int, stage string) {
		d.mu.Lock()
		d.stageText = stage
		d.mu.Unlock()
		_, _, _ = procPostMessageW.Call(uintptr(d.host.hwnd), wmUninstallProgress, uintptr(pct), 0)
	}

	go func() {
		committed, err := executeUninstall(context.Background(), d.loc, clearData, postProgress)
		d.mu.Lock()
		d.lastErr = err
		d.retired = committed
		d.mu.Unlock()
		_, _, _ = procPostMessageW.Call(uintptr(d.host.hwnd), wmUninstallDone, 0, 0)
	}()
}

func (d *uninstallDialog) onProgressMessage(pct int) {
	d.mu.Lock()
	stage := d.stageText
	d.mu.Unlock()
	if float64(pct) > d.host.state.TargetPct {
		d.host.state.TargetPct = float64(pct)
	}
	if stage != "" {
		d.host.state.StageText = stage
	}
	d.host.ensureAnimationTimer()
	d.host.invalidate()
}

func (d *uninstallDialog) onDoneMessage() {
	d.mu.Lock()
	err := d.lastErr
	committed := d.retired
	d.committed = committed
	d.mu.Unlock()

	if err == nil {
		d.done = true
		d.host.setCloseLocked(false)
		d.host.state.Phase = phaseDone
		d.host.state.Title = "YouYu 已卸载"
		d.host.state.Subtitle = "全部程序文件与系统残留已移除，本窗口即将自动关闭。"
		d.host.state.StageText = "卸载已干净完成"
		d.host.state.ProgressNote = "程序退出后将自动清除最后一枚卸载临时文件。"
		d.host.state.TargetPct = 100
		d.host.displayPct = 100
		d.host.ensureAnimationTimer()
		d.host.invalidate()
		// The cleanup helper waits up to 15s for this process to exit before
		// deleting the staged executable, so close automatically right away.
		hwnd := d.host.hwnd
		go func() {
			time.Sleep(450 * time.Millisecond)
			_, _, _ = procPostMessageW.Call(uintptr(hwnd), wmClose, 0, 0)
		}()
		return
	}

	d.uninstalling = false
	d.host.setCloseLocked(false)
	if committed {
		d.done = true
		d.host.state.Phase = phaseError
		d.host.state.Title = "应用已卸载，部分清理未完成"
		d.host.state.Subtitle = "主程序已移除，窗口即将关闭以完成自身清理。"
		d.host.state.ErrorText = err.Error()
		d.host.state.CheckVisible = false
		d.host.state.ErrorFooterHint = "窗口将在数秒后自动关闭以完成卸载收尾。"
		d.host.state.PrimaryLabel = ""
		d.host.state.PrimaryEnabled = false
		d.host.state.SecondaryLabel = "关闭"
		d.host.state.SecondaryEnabled = true
		d.host.ensureAnimationTimer()
		d.host.invalidate()
		hwnd := d.host.hwnd
		go func() {
			time.Sleep(6 * time.Second)
			_, _, _ = procPostMessageW.Call(uintptr(hwnd), wmClose, 0, 0)
		}()
		return
	}

	d.host.state.Phase = phaseError
	d.host.state.Title = "未能完成卸载"
	d.host.state.Subtitle = "原有应用与个人数据已完整保留，解决问题后可点击“重试”。"
	d.host.state.ErrorText = err.Error()
	d.host.state.PrimaryLabel = "重试"
	d.host.state.SecondaryLabel = "关闭"
	d.host.state.PrimaryEnabled = true
	d.host.state.SecondaryEnabled = true
	d.host.state.DefaultAction = hitSecondary
	if errors.Is(err, errRollbackIncomplete) {
		d.host.state.Subtitle = "个人数据已保留。请重新安装 YouYu 后再卸载。"
		d.host.state.PrimaryEnabled = false
		d.host.state.PrimaryLabel = ""
	}
	d.host.ensureAnimationTimer()
	d.host.invalidate()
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
	afterRetire := func(activeStage string) error {
		report(82, "正在清理开机自启与临时残留...")
		loginErr := removeLoginRunValue(w.exe())
		approvedErr := removeStartupApprovedValues()
		legacyErr := removeLegacyLoginEntries(w.exe())
		cleanStaleStagingDirs(filepath.Dir(w.dir), activeStage)
		cleanStaleDownloads("", filepath.Join(filepath.Dir(w.dir), activeStage, "YouYu.exe"), 0)
		var dataErr error
		if clearUserData {
			report(92, "正在清理本地订阅与配置数据...")
			_ = waitWebViewIdleAfterExit(ctx, 0, 4*time.Second)
			dataErr = errors.Join(removeCurrentUserData(), removeLegacyDeviceKey())
		}
		return errors.Join(loginErr, approvedErr, legacyErr, dataErr)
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

func removeStartupApprovedValues() error {
	const approved = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	k, err := registry.OpenKey(registry.CURRENT_USER, approved, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	for _, name := range []string{LoginValue, "YouYu"} {
		if _, _, err := k.GetBinaryValue(name); err == nil {
			_ = k.DeleteValue(name)
		}
	}
	return nil
}

func removeLegacyDeviceKey() error {
	if err := registry.DeleteKey(registry.CURRENT_USER, `Software\118 Studio\YouYu`); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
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
		if qErr != nil || !IsLegacyLoginTaskXML(data, sid) {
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

var errRollbackIncomplete = errors.New("未能完整恢复安装")

func (w windowsLocation) remove() error {
	_, err := w.removeWithProgress(nil, nil)
	return err
}

func (w windowsLocation) removeWithProgress(progress func(int, string), afterRetire func(activeStage string) error) (committed bool, err error) {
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
	if errors.Is(err, errKeepInstallation) {
		return false, err
	}
	if err != nil || installed == nil {
		return false, errors.New("安装目录不完整或无效，已保留原件")
	}
	report(36, "正在准备安全卸载...")
	parent := filepath.Dir(w.dir)
	original, err := openCleanupFile(w.exe(), windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_DELETE)
	if err != nil {
		return false, errCleanupIdentity
	}
	defer original.Close()
	stage, err := newCleanupStage(parent)
	if err != nil {
		return false, errors.New("无法创建安全的卸载目录，请检查文件权限后重试")
	}
	image := filepath.Join(stage, "YouYu.exe")
	defer func() {
		if !committed {
			_ = os.Remove(stage)
		}
	}()
	pending, err := prepareCleanup(stage)
	if err != nil {
		return false, err
	}
	defer func() {
		if !committed {
			pending.abort()
		}
	}()

	report(52, "正在移除快捷方式与系统注册...")
	links := w.ownedLinks()
	if err = w.register(""); err != nil {
		return false, errors.Join(err, restoreLinks(links))
	}
	report(66, "正在移除应用文件...")
	retired := filepath.Join(stage, "files")
	moved, retiredDir := false, false
	rollback := func(reason error) (bool, error) {
		if retiredDir {
			if e := moveUninstallPath(retired, w.dir); e != nil {
				return false, errors.Join(reason, errRollbackIncomplete)
			}
		}
		if moved {
			checked, e := checkStagedImage(original, image, 0)
			if e != nil {
				return false, errors.Join(reason, errRollbackIncomplete)
			}
			defer checked.Close()
			if e := moveUninstallPath(image, w.exe()); e != nil {
				return false, errors.Join(reason, errRollbackIncomplete)
			}
		}
		if e := errors.Join(w.writeRegistration(installed.Version, true), restoreLinks(links)); e != nil {
			return false, errors.Join(reason, errRollbackIncomplete)
		}
		return false, reason
	}
	if err = moveUninstallPath(w.exe(), image); err != nil {
		return rollback(describeDirLockError(w.dir, "安装目录被占用，请退出 YouYu 后重试"))
	}
	moved = true
	if err = moveUninstallPath(w.dir, retired); err != nil {
		return rollback(describeDirLockError(w.dir, "安装目录被占用，请退出 YouYu 后重试"))
	}
	retiredDir = true
	if err = pending.send("check", "verified"); err != nil {
		return rollback(err)
	}
	if err = inspectRetiredApp(retired, installed); err != nil {
		return rollback(err)
	}
	committed = true
	report(74, "正在清理残余程序文件...")
	retiredErr := removeRetiredApp(retired, installed)
	var extraErr error
	if afterRetire != nil {
		extraErr = afterRetire(filepath.Base(stage))
	}
	// Start the bounded owner wait only after potentially slow profile cleanup.
	commitErr := pending.send("apply", "accepted")
	pending.pipe.Close()
	if commitErr != nil {
		commitErr = errors.New("卸载收尾未确认，可能还留有临时文件")
	}
	return committed, errors.Join(retiredErr, extraErr, commitErr)
}

// Keep the original optional desktop and legacy links for pre-commit rollback.
// Never replace a shortcut that appeared in the meantime.
func (w windowsLocation) ownedLinks() map[string][]byte {
	links := make(map[string][]byte)
	for _, p := range []string{w.link, w.legacyLink, w.desktopLink} {
		if p == "" {
			continue
		}
		if info, e := os.Lstat(p); e != nil || !info.Mode().IsRegular() || isReparsePoint(p, info) || info.Size() > 1<<20 {
			continue
		}
		if target, e := shortcut(p, ""); e == nil && w.ownsShortcut(target) {
			if data, e := os.ReadFile(p); e == nil {
				links[p] = data
			}
		}
	}
	return links
}

func restoreLinks(links map[string][]byte) error {
	var failures []error
	for path, data := range links {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err == nil {
			_, err = f.Write(data)
			err = errors.Join(err, f.Close())
		}
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
