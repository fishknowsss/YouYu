package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var ErrWebViewBusy = errors.New("上次运行的 YouYu 仍在使用窗口数据，请稍后重试。若持续出现，请保存工作后重启 Windows。")

// Reserve the profile before creating any controller, while the app owns
// its single-instance lock. A crash or a stalled write must not require a
// successful disk write during shutdown to keep the next user out.
type WebViewSession struct {
	pid    uint32
	born   int64
	marker string
}

func (s WebViewSession) name() string {
	return fmt.Sprintf("%d-%d", s.pid, s.born)
}

func webViewOwners() (string, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "YouYu", ".webview-sessions"), nil
}

func processBirth(h windows.Handle) (int64, error) {
	var created, exit, kernel, user windows.Filetime
	err := windows.GetProcessTimes(h, &created, &exit, &kernel, &user)
	return created.Nanoseconds(), err
}

func BeginWebViewSession(disposable bool) (*WebViewSession, error) {
	born, err := processBirth(windows.CurrentProcess())
	if err != nil {
		return nil, err
	}
	s := &WebViewSession{pid: windows.GetCurrentProcessId(), born: born}
	if disposable {
		return s, nil
	}
	dir, err := webViewOwners()
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	s.marker = filepath.Join(dir, s.name())
	if err = os.Mkdir(s.marker, 0700); err != nil {
		return nil, err
	}
	if err = checkWebViewOwners(dir, s.name()); err != nil {
		_ = os.Remove(s.marker)
		return nil, err
	}
	return s, nil
}

// CheckWebViewIdle verifies that a previous host and its browsers have
// released this user's profile before handing it off or cleaning up a test.
func CheckWebViewIdle() error {
	dir, err := webViewOwners()
	if err != nil {
		return err
	}
	return checkWebViewOwners(dir, "")
}

func checkWebViewOwners(dir, own string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == own {
			continue
		}
		if !entry.IsDir() && isIgnorableShellMeta(entry.Name()) {
			continue
		}
		var s WebViewSession
		if _, err := fmt.Sscanf(entry.Name(), "%d-%d", &s.pid, &s.born); err != nil || s.pid == 0 || s.born <= 0 || s.name() != entry.Name() || !entry.IsDir() {
			return errors.New("无法确认窗口数据的使用状态")
		}
		if err := s.checkReleased(); err != nil {
			return err
		}
		// Remove only the empty ownership record, never the browser profile.
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s WebViewSession) checkReleased() error {
	var reused int64
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, s.pid)
	if err == nil {
		defer windows.CloseHandle(h)
		birth, err := processBirth(h)
		if err != nil {
			return err
		}
		if birth == s.born {
			if err := waitWebViewProcess(h, time.Time{}); err != nil {
				return err
			}
		} else {
			reused = birth
		}
	} else if !errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return err
	}
	// The old host may be gone while its browser is still saving Preferences.
	// Never wait in a new launch, update, install or uninstall.
	return s.waitBrowsers(time.Time{}, reused)
}

// Finish has one deadline across all browsers. Leave ownership in place on
// timeout or lookup failure. A later attempt rechecks actual process liveness.
func (s WebViewSession) Finish(deadline time.Time) error {
	if err := s.waitBrowsers(deadline, 0); err != nil {
		return err
	}
	if s.marker == "" {
		return nil
	}
	return os.Remove(s.marker)
}

func (s WebViewSession) waitBrowsers(deadline time.Time, reused int64) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	var item windows.ProcessEntry32
	item.Size = uint32(unsafe.Sizeof(item))
	for err = windows.Process32First(snap, &item); err == nil; err = windows.Process32Next(snap, &item) {
		if item.ParentProcessID != s.pid || !strings.EqualFold(windows.UTF16ToString(item.ExeFile[:]), "msedgewebview2.exe") {
			continue
		}
		if err := s.waitBrowserChild(item.ProcessID, deadline, reused); err != nil {
			return err
		}
	}
	if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil
	}
	return err
}

func (s WebViewSession) waitBrowserChild(pid uint32, deadline time.Time, reused int64) error {
	h, path, err := processHandle(pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil
	}
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if !strings.EqualFold(filepath.Base(path), "msedgewebview2.exe") {
		return nil
	}
	var info windows.PROCESS_BASIC_INFORMATION
	if err = windows.NtQueryInformationProcess(h, windows.ProcessBasicInformation, unsafe.Pointer(&info), uint32(unsafe.Sizeof(info)), nil); err != nil {
		return err
	}
	if info.InheritedFromUniqueProcessId != uintptr(s.pid) {
		return nil
	}
	born, err := processBirth(h)
	if err != nil {
		return err
	}
	if born < s.born || (reused != 0 && born >= reused) {
		return nil
	}
	return waitWebViewProcess(h, deadline)
}

func waitWebViewProcess(h windows.Handle, deadline time.Time) error {
	status, err := windows.WaitForSingleObject(h, uint32(max(0, time.Until(deadline).Milliseconds())))
	if err != nil {
		return err
	}
	if status != windows.WAIT_OBJECT_0 {
		return ErrWebViewBusy
	}
	return nil
}
