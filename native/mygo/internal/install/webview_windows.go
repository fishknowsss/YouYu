package install

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

var ErrWebViewBusy = errors.New("上次运行的 YouYu 仍在使用窗口数据，请稍后重试。若持续出现，请保存工作后重启 Windows。")
var errWebViewRecord = errors.New("窗口记录中有无法识别的内容，已保留原文件。请退出 YouYu 后检查本地应用数据中 YouYu 的 .webview-sessions 文件夹。")

// Reserve the profile before creating any controller, while the app owns
// its single-instance lock. A crash or a stalled write must not require a
// successful disk write during shutdown to keep the next user out.
type WebViewSession struct {
	pid      uint32
	born     int64
	marker   string
	mu       sync.Mutex
	browsers map[uint32]browserProcess
	fallback *time.Timer
	drained  chan struct{}
}

func (s *WebViewSession) name() string {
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
	// An old host fails immediately. An orphaned browser finishing a write
	// after the host's deadline can release its handles during this launch.
	if err = checkWebViewOwners(dir, s.name(), time.Now().Add(500*time.Millisecond)); err != nil {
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

// A malformed directory blocks WebView reuse. Network recovery only
// needs to exclude a live host, including one we cannot inspect.
func WebViewHostsReleased() bool {
	dir, err := webViewOwners()
	return err == nil && !hasLiveWebViewHost(dir, 0)
}

func hasLiveWebViewHost(dir string, ignorePID uint32) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	for _, entry := range entries {
		var s WebViewSession
		if _, err := fmt.Sscanf(entry.Name(), "%d-%d", &s.pid, &s.born); err != nil || s.pid == 0 || s.born <= 0 || s.name() != entry.Name() {
			if name := entry.Name(); name[0] >= '0' && name[0] <= '9' {
				return true
			}
			continue
		}
		if ignorePID != 0 && s.pid == ignorePID {
			continue
		}
		h, openErr := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, s.pid)
		if openErr != nil {
			if !errors.Is(openErr, windows.ERROR_INVALID_PARAMETER) {
				return true
			}
			continue
		}
		birth, birthErr := processBirth(h)
		live := birthErr != nil || birth == s.born && waitWebViewProcess(h, time.Time{}) != nil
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
		name := entry.Name()
		if name == own {
			continue
		}
		if !entry.IsDir() {
			if isIgnorableShellMeta(name) {
				continue
			}
			// Only a launch with its own reservation can leave an unrelated
			// file in place. Host and child records are PID-prefixed directories.
			if own == "" || !entry.Type().IsRegular() || name[0] >= '0' && name[0] <= '9' {
				return errWebViewRecord
			}
			f, err := openCleanupFile(filepath.Join(dir, name), windows.GENERIC_READ, 0)
			if err != nil {
				return errWebViewRecord
			}
			f.Close()
			continue
		}
		var s WebViewSession
		if _, err := fmt.Sscanf(name, "%d-%d", &s.pid, &s.born); err != nil || s.pid == 0 || s.born <= 0 || s.name() != name {
			return errWebViewRecord
		}
		s.marker = filepath.Join(dir, name)
		if err := s.checkReleased(browserDeadline); err != nil {
			return err
		}
		// Remove only the empty ownership record, never the browser profile.
		if err := os.Remove(s.marker); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (s *WebViewSession) checkReleased(browserDeadline time.Time) error {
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
	defer s.closeBrowsers()
	if err := s.capture(reused); err != nil {
		return err
	}
	if err := s.checkSavedBrowsers(browserDeadline); err != nil {
		return err
	}
	return s.waitBrowsers(browserDeadline)
}

type browserProcess struct {
	handle windows.Handle
	born   int64
}

// Capture before closing the last controller. A surviving grandchild no
// longer appears in a walk from the host once its parent has exited.
func (s *WebViewSession) CaptureBrowsers() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drained != nil {
		return nil
	}
	s.reap()
	err := s.capture(0)
	s.scheduleReap(5 * time.Second)
	return err
}

func (s *WebViewSession) capture(reused int64) error {
	nodes, err := snapshotProcessNodes()
	if err != nil {
		return err
	}
	var first error
	for _, pid := range collectDescendantPIDs(s.pid, 0, nodes, isWebViewExeName) {
		if _, held := s.browsers[pid]; held {
			continue
		}
		h, path, e := processHandle(pid)
		if errors.Is(e, windows.ERROR_INVALID_PARAMETER) {
			continue
		}
		if e != nil {
			if first == nil {
				first = e
			}
			continue
		}
		born, e := processBirth(h)
		if e != nil || !isWebViewExeName(filepath.Base(path)) || born < s.born || (reused != 0 && born >= reused) {
			windows.CloseHandle(h)
			if first == nil {
				first = e
			}
			continue
		}
		if s.browsers == nil {
			s.browsers = make(map[uint32]browserProcess)
		}
		s.browsers[pid] = browserProcess{h, born}
	}
	return first
}

func (s *WebViewSession) scheduleReap(delay time.Duration) {
	if s.drained != nil || len(s.browsers) == 0 {
		return
	}
	if s.fallback == nil {
		s.fallback = time.AfterFunc(delay, s.reapRemaining)
	} else {
		s.fallback.Reset(delay)
	}
}

func (s *WebViewSession) reapRemaining() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drained != nil {
		return
	}
	s.reap()
	// A delayed child may exit after the deadline without another COM event.
	s.scheduleReap(30 * time.Second)
}

func (s *WebViewSession) BrowsersReleased() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.browsers) == 0
}

func (s *WebViewSession) BrowserExited(pid uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, held := s.browsers[pid]; !held || s.drained != nil {
		return
	}
	s.reap()
	// Crash reporting can outlive its parent. Only a signalled handle is retired.
	s.scheduleReap(100 * time.Millisecond)
}

func (s *WebViewSession) reap() {
	for pid, p := range s.browsers {
		if waitWebViewProcess(p.handle, time.Time{}) == nil {
			windows.CloseHandle(p.handle)
			delete(s.browsers, pid)
		}
	}
	if len(s.browsers) == 0 && s.fallback != nil {
		s.fallback.Stop()
		s.fallback = nil
	}
}

func (s *WebViewSession) closeBrowsers() {
	for pid, p := range s.browsers {
		windows.CloseHandle(p.handle)
		delete(s.browsers, pid)
	}
}

func (s *WebViewSession) waitBrowsers(deadline time.Time) error {
	for _, p := range s.browsers {
		if err := waitWebViewProcess(p.handle, deadline); err != nil {
			return err
		}
	}
	return nil
}

// Drain freezes the handles pinned before controller close. Wait off the
// UI thread so the STA can still dispatch WebView2 messages. A queued timer
// or browser-exit callback must never close a handle underneath this wait.
func (s *WebViewSession) Drain(deadline time.Time) <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.drained != nil {
		return s.drained
	}
	s.drained = make(chan struct{})
	if s.fallback != nil {
		s.fallback.Stop()
		s.fallback = nil
	}
	s.reap()
	if len(s.browsers) == 0 {
		close(s.drained)
		return s.drained
	}
	go func() {
		defer close(s.drained)
		start := time.Now()
		if warn := start.Add(5 * time.Second); warn.Before(deadline) {
			if err := s.waitBrowsers(warn); err == nil {
				return
			}
			log.Printf("WebView2 drain pending elapsed=%s active=%v", time.Since(start), s.pendingPIDs())
		}
		err := s.waitBrowsers(deadline)
		if time.Since(start) >= 5*time.Second || err != nil {
			log.Printf("WebView2 drain finished elapsed=%s active=%v err=%v", time.Since(start), s.pendingPIDs(), err)
		}
	}()
	return s.drained
}

func (s *WebViewSession) pendingPIDs() []uint32 {
	var pending []uint32
	for pid, p := range s.browsers {
		if waitWebViewProcess(p.handle, time.Time{}) != nil {
			pending = append(pending, pid)
		}
	}
	return pending
}

// Finalize while still holding the single-instance lock. WM_QUIT can bypass
// OnWillQuit, or interrupt a drain. Never give a second shutdown budget.
func (s *WebViewSession) Finish(deadline time.Time) error {
	<-s.Drain(deadline)
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.closeBrowsers()
	s.reap()
	err := s.capture(0)
	if waitErr := s.waitBrowsers(deadline); waitErr != nil {
		s.reap()
		if len(s.browsers) > 0 {
			return errors.Join(waitErr, err, s.saveBrowsers())
		}
	}
	if err != nil || s.marker == "" {
		return err
	}
	return os.Remove(s.marker)
}

// Preserve every identity we can, even if one child record fails.
func (s *WebViewSession) saveBrowsers() error {
	if s.marker == "" {
		return nil
	}
	var err error
	for pid, p := range s.browsers {
		name := fmt.Sprintf("%d-%d", pid, p.born)
		if e := os.Mkdir(filepath.Join(s.marker, name), 0700); e != nil {
			err = errors.Join(err, e)
		}
	}
	return err
}

// Only a timed-out shutdown leaves child identities on disk.
func (s *WebViewSession) checkSavedBrowsers(deadline time.Time) error {
	entries, err := os.ReadDir(s.marker)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		var pid uint32
		var born int64
		if _, err := fmt.Sscanf(entry.Name(), "%d-%d", &pid, &born); err != nil || !entry.IsDir() || pid == 0 || born < s.born || entry.Name() != fmt.Sprintf("%d-%d", pid, born) {
			return errWebViewRecord
		}
		h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err == nil {
			birth, e := processBirth(h)
			if e == nil && birth == born {
				e = waitWebViewProcess(h, deadline)
			}
			windows.CloseHandle(h)
			if e != nil {
				return e
			}
		} else if !errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
			return err
		}
		if err := os.Remove(filepath.Join(s.marker, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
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
