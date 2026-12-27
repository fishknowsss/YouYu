package install

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
)

func processHandle(pid uint32) (windows.Handle, string, error) {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return 0, "", err
	}
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if err = windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		windows.CloseHandle(h)
		return 0, "", err
	}
	return h, windows.UTF16ToString(buf[:n]), nil
}

func (w windowsLocation) inspectRunningApp() (runningAppSummary, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return runningAppSummary{}, err
	}
	defer windows.CloseHandle(snap)
	self := windows.GetCurrentProcessId()
	var mySession uint32
	if err := windows.ProcessIdToSessionId(self, &mySession); err != nil {
		return runningAppSummary{}, err
	}
	var records []processRecord
	entry := windows.ProcessEntry32{}
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		if entry.ProcessID == self || !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "YouYu.exe") {
			continue
		}
		rec := processRecord{PID: entry.ProcessID, ParentPID: entry.ParentProcessID}
		var procSession uint32
		if windows.ProcessIdToSessionId(entry.ProcessID, &procSession) == nil {
			rec.SessionID = procSession
			rec.HasSession = true
			if procSession != mySession {
				continue
			}
		}
		h, openErr := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, entry.ProcessID)
		if openErr != nil {
			if errors.Is(openErr, windows.ERROR_ACCESS_DENIED) {
				rec.AccessDenied = true
				records = append(records, rec)
			}
			continue
		}
		buf := make([]uint16, 32768)
		n := uint32(len(buf))
		qerr := windows.QueryFullProcessImageName(h, 0, &buf[0], &n)
		if qerr == nil {
			rec.ImagePath = windows.UTF16ToString(buf[:n])
		}
		var tok windows.Token
		if windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok) == nil {
			rec.Elevated = tok.IsElevated()
			_ = tok.Close()
		}
		_ = windows.CloseHandle(h)
		if qerr != nil {
			continue
		}
		records = append(records, rec)
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return runningAppSummary{}, err
	}
	targetExe := w.exe()
	if _, statErr := os.Lstat(targetExe); errors.Is(statErr, os.ErrNotExist) {
		targetExe = ""
	}
	return classifyRunningApp(self, mySession, targetExe, records, samePath), nil
}

func (w windowsLocation) hasRunningApp() bool {
	summary, err := w.inspectRunningApp()
	return err == nil && summary.any()
}

func (w windowsLocation) idle() error {
	summary, err := w.inspectRunningApp()
	if err != nil {
		return err
	}
	if summary.any() {
		return errors.New("请先从托盘退出 YouYu")
	}
	return CheckWebViewIdle()
}

var (
	setupUser32             = windows.NewLazySystemDLL("user32.dll")
	procPostThreadMsgW      = setupUser32.NewProc("PostThreadMessageW")
	procEnumThreadWnds      = setupUser32.NewProc("EnumThreadWindows")
	legacyThreadHasWindowCb = windows.NewCallback(func(hwnd windows.HWND, found *bool) uintptr {
		*found = true
		return 0
	})
	legacyClosePidWindowCb = windows.NewCallback(func(hwnd windows.HWND, targetPID *uint32) uintptr {
		var owner uint32
		if _, err := windows.GetWindowThreadProcessId(hwnd, &owner); err == nil && owner == *targetPID && windows.IsWindowVisible(hwnd) {
			_, _, _ = procPostMessageW.Call(uintptr(hwnd), 0x0010, 0, 0) // WM_CLOSE
		}
		return 1
	})
)

// postLegacyQuit is only used after the v2.1.1+ single-instance graceful quit
// grace period expires while non-elevated legacy (<= v2.1.0) main processes are
// still alive. Never invoke it with elevated TUN helper PIDs.
func postLegacyQuit(normalPIDs []uint32) {
	if len(normalPIDs) == 0 {
		return
	}
	pidSet := make(map[uint32]bool, len(normalPIDs))
	for _, pid := range normalPIDs {
		pidSet[pid] = true
		p := pid
		_ = windows.EnumWindows(legacyClosePidWindowCb, unsafe.Pointer(&p))
	}
	time.Sleep(150 * time.Millisecond)

	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(snap)
	var te windows.ThreadEntry32
	te.Size = uint32(unsafe.Sizeof(te))
	for e := windows.Thread32First(snap, &te); e == nil; e = windows.Thread32Next(snap, &te) {
		if !pidSet[te.OwnerProcessID] {
			continue
		}
		var hasWnd bool
		_, _, _ = procEnumThreadWnds.Call(uintptr(te.ThreadID), legacyThreadHasWindowCb, uintptr(unsafe.Pointer(&hasWnd)))
		if hasWnd {
			_, _, _ = procPostThreadMsgW.Call(uintptr(te.ThreadID), 0x0012, 0, 0) // WM_QUIT
		}
	}
}

// closeRunning triggers the running non-elevated instance's normal App.Quit()
// via the single-instance handoff first (v2.1.1+). If non-elevated legacy
// (<= v2.1.0) main processes remain alive after the grace window, it falls back
// to WM_CLOSE + GUI-thread WM_QUIT solely for those NormalPIDs, then waits for
// main processes, elevated TUN helpers, and the full WebView2/Mihomo descendant
// tree to exit cleanly.
func (w windowsLocation) closeRunning(ctx context.Context) error {
	self := windows.GetCurrentProcessId()
	var descendants []trackedProcess
	if summary, err := w.inspectRunningApp(); err == nil && len(summary.NormalPIDs) > 0 {
		descendants = captureDescendantTree(summary.NormalPIDs, self)
	}
	defer closeTrackedProcesses(descendants)

	tracker := newExitDeadlockTracker()
	product, _ := bundle.ReadProduct(w.dir, bundle.Windows)
	err := closeRunningWithHooks(ctx, closeRunningHooks{
		installedVersion: product.Version,
		inspect:          w.inspectRunningApp,
		checkIdle:        w.idle,
		waitWebView:      waitWebViewIdleBrief,
		reapDeadlocked: func(pids []uint32, initial bool) int {
			if initial {
				return tracker.reapWithConfirm(w.exe(), pids)
			}
			reaped, _ := tracker.observeAndReap(w.exe(), pids, time.Now())
			return reaped
		},
		sendQuitSignal: func(ctx context.Context) error {
			exe := w.exe()
			info, statErr := os.Lstat(exe)
			if statErr != nil || !info.Mode().IsRegular() || isReparsePoint(exe, info) {
				return errors.New("无法定位正在运行的 YouYu，请先从托盘退出后重试")
			}
			sigCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			cmd := exec.CommandContext(sigCtx, exe, QuitArgument)
			cmd.Dir = filepath.Dir(w.dir)
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
			_ = cmd.Run()
			return nil
		},
		legacyFallback: postLegacyQuit,
	})
	if err != nil {
		return err
	}
	drainDeadline := time.Now().Add(6 * time.Second)
	waitTrackedProcesses(descendants, drainDeadline)
	descendants = nil
	waitDirectoryProcessesExit(w.dir, self, drainDeadline)
	return waitWebViewIdleAfterExit(ctx, 0, 3*time.Second)
}

func waitWebViewIdleBrief(ctx context.Context) error {
	return waitWebViewIdleAfterExit(ctx, 0, 5*time.Second)
}

func (w windowsLocation) drainRemainingApps(ctx context.Context) {
	summary, err := w.inspectRunningApp()
	if err != nil || len(summary.NormalPIDs) == 0 {
		return
	}
	closeCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_ = w.closeRunning(closeCtx)
}

func (w windowsLocation) moveLegacyAside() (string, error) {
	dirInfo, err := os.Lstat(w.dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	if !dirInfo.IsDir() || isReparsePoint(w.dir, dirInfo) {
		return "", errors.New("安装路径不是有效文件夹，已保留原件")
	}
	if _, err := bundle.ReadProduct(w.dir, bundle.Windows); err == nil {
		return "", nil
	}
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return "", err
	}
	ignorableOnly := true
	for _, entry := range entries {
		if entry.IsDir() || !isIgnorableShellMeta(entry.Name()) {
			ignorableOnly = false
			break
		}
	}
	if ignorableOnly {
		for _, entry := range entries {
			_ = os.Remove(filepath.Join(w.dir, entry.Name()))
		}
		if err := os.Remove(w.dir); err == nil || errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
	}
	archive := filepath.Join(filepath.Dir(w.dir), ".YouYu-legacy-"+strconv.FormatInt(time.Now().UnixNano(), 10))
	if err := renamePath(w.dir, archive); err != nil {
		return "", describeDirLockError(w.dir, "旧版安装目录仍被占用，请先退出 YouYu 后重试")
	}
	return archive, nil
}

func restoreLegacy(archive, destination string) error {
	if archive == "" {
		return nil
	}
	if _, err := os.Lstat(destination); err == nil {
		failed := destination + ".failed-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		if err := renamePath(destination, failed); err != nil {
			return errors.New("新版安装失败，旧版目录无法恢复")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := renamePath(archive, destination); err != nil {
		return errors.New("新版安装失败，旧版目录无法恢复")
	}
	return nil
}

func sameOrWithinDir(path, dir string) bool {
	if samePath(path, dir) {
		return true
	}
	cur := filepath.Clean(path)
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return false
		}
		if samePath(parent, dir) {
			return true
		}
		cur = parent
	}
}

func (w windowsLocation) leaveInstallDir() error {
	if wd, err := os.Getwd(); err == nil && !sameOrWithinDir(wd, w.dir) {
		return nil
	}
	parent := filepath.Dir(w.dir)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	return os.Chdir(parent)
}

// LeaveInstallDir moves the current process's working directory out of the
// per-user installation tree when launched from a legacy shortcut or Explorer
// inside Programs\YouYu, preventing child/grandchild WebView2 handles from
// locking the directory during updates or uninstalls.
func LeaveInstallDir() {
	if w, err := location(); err == nil {
		_ = w.leaveInstallDir()
	}
}

// WindowsSetup is called by the per-user, embedded-payload installer. No
// caller-provided destination or command can be passed to the helper.
func WindowsSetup(data string, version string) int {
	w, err := location()
	if err != nil {
		return 1
	}
	// Release any working-directory handle inherited from a shortcut-launched
	// YouYu.exe before inspecting or renaming the installation directory.
	_ = w.leaveInstallDir()
	automatic := len(os.Args) == 2 && os.Args[1] == ApplyArgument
	if !automatic {
		if len(os.Args) != 1 {
			return 1
		}
		return runInstallDialog(w, data, version)
	}
	return w.automaticSetup(strings.NewReader(data), version, nil)
}

func (w windowsLocation) automaticSetup(archive io.Reader, version string, content *Content) int {
	committed := false
	if err := w.applyPackage(archive, version, true, &committed, nil, content); err != nil {
		if !committed {
			_, _ = io.WriteString(os.Stdout, "error "+strings.ReplaceAll(err.Error(), "\n", " ")+"\n")
		}
		if errors.Is(err, ErrWebViewBusy) {
			message(ErrWebViewBusy.Error(), windows.MB_OK|windows.MB_ICONWARNING)
		} else if committed {
			message(formatCommittedUpdateError(err), windows.MB_OK|windows.MB_ICONWARNING)
		}
		return 1
	}
	return 0
}

func (w windowsLocation) apply(archive io.Reader, version string, automatic bool, committed *bool) error {
	return w.applyWithProgress(archive, version, automatic, committed, nil)
}

func (w windowsLocation) applyWithProgress(archive io.Reader, version string, automatic bool, committed *bool, progress func(int, string)) error {
	return w.applyPackage(archive, version, automatic, committed, progress, nil)
}

func (w windowsLocation) applyPackage(archive io.Reader, version string, automatic bool, committed *bool, progress func(int, string), content *Content) error {
	if err := w.leaveInstallDir(); err != nil {
		return err
	}
	var legacyArchive string
	plan := Plan{
		Target:      bundle.Windows,
		Destination: w.dir,
		Version:     version,
		Content:     content,
		Register:    w.register,
		Activate:    Launch,
		AfterSuccess: func() {
			if legacyArchive != "" {
				_ = removeAllWithRetry(legacyArchive)
			}
			cleanStaleStagingDirs(filepath.Dir(w.dir), "")
			selfExe, _ := os.Executable()
			CleanStaleDownloads(selfExe, 10*time.Minute)
		},
		Progress: progress,
	}
	if !automatic {
		plan.BeforeInspect = func() (func() error, error) {
			if err := w.idle(); err != nil {
				return nil, err
			}
			archiveDir, err := w.moveLegacyAside()
			if err != nil || archiveDir == "" {
				return nil, err
			}
			legacyArchive = archiveDir
			return func() error { return restoreLegacy(archiveDir, w.dir) }, nil
		}
	}
	if automatic {
		parentPID := uint32(os.Getppid())
		selfPID := windows.GetCurrentProcessId()
		parent, err := w.updateOwner(parentPID, content != nil)
		if err != nil {
			return err
		}
		defer func() {
			if parent != 0 {
				_ = windows.CloseHandle(parent)
			}
		}()
		plan.Prepared = func() error {
			if content != nil {
				if f, ok := archive.(io.Closer); ok {
					_ = f.Close()
				}
			}
			// Capture the old version's entire descendant tree (msedgewebview2.exe
			// browser/GPU/crashpad grandchildren, mihomo.exe, TUN helpers) BEFORE
			// signaling it to quit so orphaned grandchildren cannot lock w.dir.
			descendants := captureDescendantTree([]uint32{parentPID}, selfPID)
			defer closeTrackedProcesses(descendants)

			if err := Confirm("staged " + version); err != nil {
				return err
			}
			waitErr := waitParentExit(parent, parentPID, w.exe(), 15*time.Second)
			// Release our handle to the exited parent image immediately before rename.
			_ = windows.CloseHandle(parent)
			parent = 0
			if waitErr != nil {
				return waitErr
			}
			drainDeadline := time.Now().Add(8 * time.Second)
			waitTrackedProcesses(descendants, drainDeadline)
			descendants = nil
			w.drainRemainingApps(context.Background())
			waitDirectoryProcessesExit(w.dir, selfPID, drainDeadline)
			if err := waitWebViewIdleAfterExit(context.Background(), parentPID, 4*time.Second); err != nil {
				return err
			}
			*committed = true
			return nil
		}
		plan.Restore = Relaunch
	} else {
		plan.Prepared = w.idle
	}
	return plan.Apply(context.Background(), archive)
}

// Keep the handle across the acknowledgement. The installer can exit
// immediately after committing, before a second lookup by PID would run.
func ConfirmWindows(version string) error {
	parent, path, lookupErr := processHandle(uint32(os.Getppid()))
	err := Confirm("ready " + version)
	if lookupErr != nil {
		return err
	}
	if err != nil || filepath.Base(path) != "YouYu-"+version+"-x64.exe" {
		windows.CloseHandle(parent)
		return err
	}
	go func() {
		defer windows.CloseHandle(parent)
		status, err := windows.WaitForSingleObject(parent, 30000)
		if err == nil && status == windows.WAIT_OBJECT_0 {
			CleanDownload(path, version)
		}
	}()
	return nil
}
