package install

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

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
	if err = checkWebViewOwners(dir, s.name(), time.Time{}); err != nil {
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
	return checkWebViewOwners(dir, "", time.Time{})
}

// waitWebViewIdleAfterExit checks WebView2 session ownership with a bounded
// drain window ONLY for sessions whose host process has already exited (or
// matches exitedPID). A session owned by a still-live foreign host fails
// immediately with ErrWebViewBusy.
func waitWebViewIdleAfterExit(ctx context.Context, exitedPID uint32, budget time.Duration) error {
	dir, err := webViewOwners()
	if err != nil {
		return err
	}
	deadline := time.Now().Add(budget)
	for {
		err = checkWebViewOwners(dir, "", time.Time{})
		if err == nil || !errors.Is(err, ErrWebViewBusy) {
			return err
		}
		if hasLiveWebViewHost(dir, exitedPID) {
			return ErrWebViewBusy
		}
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Now().After(deadline) {
			return ErrWebViewBusy
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func hasLiveWebViewHost(dir string, ignorePID uint32) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		var s WebViewSession
		if _, err := fmt.Sscanf(entry.Name(), "%d-%d", &s.pid, &s.born); err != nil || s.pid == 0 || s.born <= 0 || s.name() != entry.Name() {
			continue
		}
		if ignorePID != 0 && s.pid == ignorePID {
			continue
		}
		h, openErr := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, s.pid)
		if openErr != nil {
			continue
		}
		birth, birthErr := processBirth(h)
		live := birthErr == nil && birth == s.born && waitWebViewProcess(h, time.Time{}) != nil
		_ = windows.CloseHandle(h)
		if live {
			return true
		}
	}
	return false
}

func checkWebViewOwners(dir, own string, browserDeadline time.Time) error {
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
		if err := s.checkReleased(browserDeadline); err != nil {
			return err
		}
		// Remove only the empty ownership record, never the browser profile.
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s WebViewSession) checkReleased(browserDeadline time.Time) error {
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
	// The old host may be gone while its browser or grandchildren are still
	// flushing Preferences / crashpad state.
	return s.waitBrowsers(browserDeadline, reused)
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
	nodes, err := snapshotProcessNodes()
	if err != nil {
		return err
	}
	// Walk the full msedgewebview2.exe descendant tree (browser + GPU/renderer/crashpad grandchildren).
	for _, pid := range collectDescendantPIDs(s.pid, 0, nodes, isWebViewExeName) {
		if err := s.waitBrowserDescendant(pid, deadline, reused); err != nil {
			return err
		}
	}
	return nil
}

func (s WebViewSession) waitBrowserDescendant(pid uint32, deadline time.Time, reused int64) error {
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
