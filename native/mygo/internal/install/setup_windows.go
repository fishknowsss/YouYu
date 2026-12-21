package install

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
)

var (
	setupUser32         = windows.NewLazySystemDLL("user32.dll")
	procPostMessageW    = setupUser32.NewProc("PostMessageW")
	procPostThreadMsgW  = setupUser32.NewProc("PostThreadMessageW")
	procEnumThreadWnds  = setupUser32.NewProc("EnumThreadWindows")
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

func runningAppPIDs() (pids []uint32, elevated bool, err error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, false, err
	}
	defer windows.CloseHandle(snap)
	entry := windows.ProcessEntry32{}
	entry.Size = uint32(unsafe.Sizeof(entry))
	self := windows.GetCurrentProcessId()
	for err = windows.Process32First(snap, &entry); err == nil; err = windows.Process32Next(snap, &entry) {
		if entry.ProcessID == self || !strings.EqualFold(windows.UTF16ToString(entry.ExeFile[:]), "YouYu.exe") {
			continue
		}
		h, e := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, entry.ProcessID)
		if e != nil {
			if errors.Is(e, windows.ERROR_ACCESS_DENIED) {
				elevated = true
			}
			continue
		}
		buf := make([]uint16, 32768)
		n := uint32(len(buf))
		qerr := windows.QueryFullProcessImageName(h, 0, &buf[0], &n)
		windows.CloseHandle(h)
		if qerr != nil || strings.EqualFold(filepath.Base(windows.UTF16ToString(buf[:n])), "YouYu.exe") {
			pids = append(pids, entry.ProcessID)
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, false, err
	}
	return pids, elevated, nil
}

func (w windowsLocation) hasRunningApp() bool {
	pids, elevated, err := runningAppPIDs()
	return err == nil && (elevated || len(pids) > 0)
}

func (w windowsLocation) idle() error {
	pids, elevated, err := runningAppPIDs()
	if err != nil {
		return err
	}
	if elevated || len(pids) > 0 {
		return errors.New("请先从托盘退出 YouYu")
	}
	return CheckWebViewIdle()
}

var (
	threadHasWindowCb = windows.NewCallback(func(hwnd windows.HWND, found *bool) uintptr {
		*found = true
		return 0
	})
	closePidWindowCb = windows.NewCallback(func(hwnd windows.HWND, targetPID *uint32) uintptr {
		var owner uint32
		if _, err := windows.GetWindowThreadProcessId(hwnd, &owner); err == nil && owner == *targetPID && windows.IsWindowVisible(hwnd) {
			_, _, _ = procPostMessageW.Call(uintptr(hwnd), 0x0010, 0, 0) // WM_CLOSE
		}
		return 1
	})
)

func (w windowsLocation) closeRunning(ctx context.Context) error {
	pids, elevated, err := runningAppPIDs()
	if err != nil {
		return err
	}
	if elevated {
		return errors.New("当前运行的 YouYu 拥有管理员权限，请先从托盘退出后重试")
	}
	if len(pids) == 0 {
		return waitWebViewIdleBrief(ctx)
	}
	pidSet := make(map[uint32]bool, len(pids))
	for _, pid := range pids {
		pidSet[pid] = true
		p := pid
		_ = windows.EnumWindows(closePidWindowCb, unsafe.Pointer(&p))
	}
	time.Sleep(150 * time.Millisecond)

	// Send WM_QUIT to every GUI thread owned by running YouYu.exe processes so tray-only
	// instances also trigger clean beforeQuit shutdown (proxy restore + WebView2 flush).
	if snap, snapErr := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0); snapErr == nil {
		var te windows.ThreadEntry32
		te.Size = uint32(unsafe.Sizeof(te))
		for e := windows.Thread32First(snap, &te); e == nil; e = windows.Thread32Next(snap, &te) {
			if !pidSet[te.OwnerProcessID] {
				continue
			}
			var hasWnd bool
			_, _, _ = procEnumThreadWnds.Call(uintptr(te.ThreadID), threadHasWindowCb, uintptr(unsafe.Pointer(&hasWnd)))
			if hasWnd {
				_, _, _ = procPostThreadMsgW.Call(uintptr(te.ThreadID), 0x0012, 0, 0) // WM_QUIT
			}
		}
		windows.CloseHandle(snap)
	}

	deadline := time.Now().Add(10 * time.Second)
	for {
		if err := w.idle(); err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Now().After(deadline) {
			return errors.New("未能自动关闭正在运行的 YouYu，请先从托盘退出后重试")
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func waitWebViewIdleBrief(ctx context.Context) error {
	deadline := time.Now().Add(1500 * time.Millisecond)
	for {
		err := CheckWebViewIdle()
		if err == nil || !errors.Is(err, ErrWebViewBusy) {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func isIgnorableShellMeta(name string) bool {
	return strings.EqualFold(name, "desktop.ini") || strings.EqualFold(name, "thumbs.db")
}

// Prepare an existing destination directory before atomic replacement:
// - Empty or shell-metadata-only directories are removed directly.
// - Valid 2.x installations pass through to the standard in-place swap.
// - Legacy 1.x or incomplete/leftover trees are moved aside atomically (and restored on failure).
func (w windowsLocation) moveLegacyAside() (string, error) {
	dirInfo, err := os.Lstat(w.dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	if !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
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
		return "", errors.New("旧版安装目录仍被占用，请先退出 YouYu 后重试")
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

// WindowsSetup is called by the per-user, embedded-payload installer. No
// caller-provided destination or command can be passed to the helper.
func WindowsSetup(data string, version string) int {
	w, err := location()
	if err != nil {
		return 1
	}
	automatic := len(os.Args) == 2 && os.Args[1] == ApplyArgument
	if !automatic {
		if len(os.Args) != 1 {
			return 1
		}
		return runInstallDialog(w, data, version)
	}
	committed := false
	if err = w.applyWithProgress(strings.NewReader(data), version, true, &committed, nil); err != nil {
		if !committed {
			_, _ = io.WriteString(os.Stdout, "error "+strings.ReplaceAll(err.Error(), "\n", " ")+"\n")
		}
		if errors.Is(err, ErrWebViewBusy) {
			message(ErrWebViewBusy.Error(), windows.MB_OK|windows.MB_ICONWARNING)
		} else if committed {
			message("新版启动失败，请检查原版本或备份。", windows.MB_OK|windows.MB_ICONWARNING)
		}
		return 1
	}
	return 0
}

func (w windowsLocation) apply(archive io.Reader, version string, automatic bool, committed *bool) error {
	return w.applyWithProgress(archive, version, automatic, committed, nil)
}

func (w windowsLocation) applyWithProgress(archive io.Reader, version string, automatic bool, committed *bool, progress func(int, string)) error {
	plan := Plan{
		Target:      bundle.Windows,
		Destination: w.dir,
		Version:     version,
		Register:    w.register,
		Activate:    Launch,
		Progress:    progress,
	}
	if !automatic {
		plan.BeforeInspect = func() (func() error, error) {
			if err := w.idle(); err != nil {
				return nil, err
			}
			legacyArchive, err := w.moveLegacyAside()
			if err != nil || legacyArchive == "" {
				return nil, err
			}
			return func() error { return restoreLegacy(legacyArchive, w.dir) }, nil
		}
	}
	if automatic {
		parent, path, err := processHandle(uint32(os.Getppid()))
		if err != nil {
			return err
		}
		defer windows.CloseHandle(parent)
		if !samePath(path, w.exe()) {
			return errors.New("需要从已安装的应用进行更新")
		}
		plan.Prepared = func() error {
			if err := Confirm("staged " + version); err != nil {
				return err
			}
			status, err := windows.WaitForSingleObject(parent, 15000)
			if err != nil || status != windows.WAIT_OBJECT_0 {
				return errors.New("原版本未退出")
			}
			if err := CheckWebViewIdle(); err != nil {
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
