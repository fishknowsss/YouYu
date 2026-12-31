package install

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestWebViewSessionGuardsProfile(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	w := tempLocation(t)
	s, err := BeginWebViewSession(false)
	if err != nil {
		t.Fatal(err)
	}
	if WebViewHostsReleased() {
		t.Fatal("live host ignored")
	}
	for _, check := range []func() error{CheckWebViewIdle, w.idle, w.remove} {
		if err := check(); !errors.Is(err, ErrWebViewBusy) {
			t.Fatalf("profile in use: %v", err)
		}
	}
	if _, err := os.Stat(s.marker); err != nil {
		t.Fatal("live owner lost", err)
	}
	if err = s.Finish(time.Now()); err != nil {
		t.Fatal(err)
	}
	if err = w.idle(); err != nil {
		t.Fatal(err)
	}

	// A stale record can refer to an unrelated process after PID reuse.
	stale := WebViewSession{pid: s.pid, born: s.born}
	stale.born -= int64(time.Second)
	name := filepath.Join(filepath.Dir(s.marker), stale.name())
	if err = os.Mkdir(name, 0700); err != nil {
		t.Fatal(err)
	}
	next, err := BeginWebViewSession(false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(name); !os.IsNotExist(err) {
		t.Fatal("stale owner retained", err)
	}
	if err = next.Finish(time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestWebViewUnknownOwnerPreserved(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	dir, err := webViewOwners()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ambiguous := filepath.Join(dir, "ambiguous")
	if err = os.Mkdir(ambiguous, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err = BeginWebViewSession(false); !errors.Is(err, errWebViewRecord) || !WebViewHostsReleased() {
		t.Fatal("unexpected network recovery gate", err)
	}
	if err = os.Remove(ambiguous); err != nil {
		t.Fatal(err)
	}
	unknown := filepath.Join(dir, "unknown")
	if err = os.WriteFile(unknown, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := BeginWebViewSession(false)
	if err != nil {
		t.Fatal("unrelated file blocked launch", err)
	}
	if err = s.Finish(time.Now()); err != nil {
		t.Fatal(err)
	}
	if err = CheckWebViewIdle(); !errors.Is(err, errWebViewRecord) {
		t.Fatal("invalid owner not diagnosed during update", err)
	}
	session := WebViewSession{marker: dir}
	if err = session.checkSavedBrowsers(time.Time{}); !errors.Is(err, errWebViewRecord) {
		t.Fatal("unrecognized browser record reported as a running browser", err)
	}
	held, err := os.Open(unknown)
	if err != nil {
		t.Fatal(err)
	}
	_, err = BeginWebViewSession(false)
	held.Close()
	if !errors.Is(err, errWebViewRecord) {
		t.Fatal("locked file not diagnosed", err)
	}
	if got, e := os.ReadFile(unknown); e != nil || string(got) != "keep" {
		t.Fatal("unexpected data changed", e)
	}
	if list, e := os.ReadDir(dir); e != nil || len(list) != 1 {
		t.Fatal("failed startup left its own reservation", e)
	}
}

func TestWebViewLaunchRejectsAmbiguousRecords(t *testing.T) {
	for _, kind := range []string{"numeric", "directory", "linked", "live browser"} {
		t.Run(kind, func(t *testing.T) {
			t.Setenv("LOCALAPPDATA", t.TempDir())
			dir, err := webViewOwners()
			if err != nil {
				t.Fatal(err)
			}
			if err = os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
			note := filepath.Join(dir, ".note")
			if err = os.WriteFile(note, []byte("keep"), 0600); err != nil {
				t.Fatal(err)
			}
			want := errWebViewRecord
			var record string
			switch kind {
			case "numeric":
				record = filepath.Join(dir, "123-456")
				err = os.WriteFile(record, []byte("keep"), 0600)
			case "directory":
				record = filepath.Join(dir, "unknown")
				err = os.Mkdir(record, 0700)
			case "linked":
				record = filepath.Join(dir, "linked")
				err = os.Link(note, record)
			case "live browser":
				born, e := processBirth(windows.CurrentProcess())
				if e != nil {
					t.Fatal(e)
				}
				browser := WebViewSession{pid: windows.GetCurrentProcessId(), born: born}
				stale := WebViewSession{pid: browser.pid, born: born - 1}
				record = filepath.Join(dir, stale.name(), browser.name())
				err = os.MkdirAll(record, 0700)
				want = ErrWebViewBusy
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = BeginWebViewSession(false); !errors.Is(err, want) {
				t.Fatalf("launch returned %v, want %v", err, want)
			}
			if _, err = os.Lstat(record); err != nil {
				t.Fatal("lost owner record", err)
			}
			if got, e := os.ReadFile(note); e != nil || string(got) != "keep" {
				t.Fatal("unexpected data changed", e)
			}
		})
	}
}

func TestWebViewIgnoresShellMetadataFiles(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	dir, err := webViewOwners()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, meta := range []string{"desktop.ini", "Thumbs.db"} {
		if err = os.WriteFile(filepath.Join(dir, meta), []byte("meta"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = CheckWebViewIdle(); err != nil {
		t.Fatalf("shell metadata blocked CheckWebViewIdle: %v", err)
	}
	s, err := BeginWebViewSession(false)
	if err != nil {
		t.Fatalf("shell metadata blocked BeginWebViewSession: %v", err)
	}
	if err = s.Finish(time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestWebViewWaitIsBounded(t *testing.T) {
	// The test process cannot signal during this wait. A live owner at the
	// deadline must be reported as busy without terminating it or retrying.
	h := windows.CurrentProcess()
	start := time.Now()
	if err := waitWebViewProcess(h, start.Add(30*time.Millisecond)); !errors.Is(err, ErrWebViewBusy) {
		t.Fatal(err)
	}
	if elapsed := time.Since(start); elapsed < 15*time.Millisecond || elapsed > time.Second {
		t.Fatalf("shutdown wait: %v", elapsed)
	}
	if err := waitWebViewProcess(h, time.Time{}); !errors.Is(err, ErrWebViewBusy) {
		t.Fatal(err)
	}
}

func TestBrowserExitDoesNotRetireLiveDescendants(t *testing.T) {
	s := &WebViewSession{browsers: make(map[uint32]browserProcess)}
	defer func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.fallback != nil {
			s.fallback.Stop()
		}
		s.closeBrowsers()
	}()
	for _, pid := range []uint32{1, 2, 3} {
		h, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		s.browsers[pid] = browserProcess{handle: h}
	}
	signal := func(pid uint32) {
		t.Helper()
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := windows.SetEvent(s.browsers[pid].handle); err != nil {
			t.Fatal(err)
		}
	}
	signal(1)
	s.BrowserExited(1)
	if s.BrowsersReleased() {
		t.Fatal("live child and replacement incorrectly retired")
	}
	signal(2)
	s.reapRemaining()
	s.BrowserExited(1)
	if s.BrowsersReleased() {
		t.Fatal("late event released new browser")
	}
	signal(3)
	s.BrowserExited(3)
	if !s.BrowsersReleased() || s.fallback != nil {
		t.Fatal("leaked handle or timer after exit")
	}
}

func TestWebViewTimeoutPreservesChildIdentity(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	s, err := BeginWebViewSession(false)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, s.pid)
	if err != nil {
		t.Fatal(err)
	}
	s.browsers = map[uint32]browserProcess{s.pid: {handle: h, born: s.born}}
	if err = s.Finish(time.Now()); !errors.Is(err, ErrWebViewBusy) {
		t.Fatal("live child was released", err)
	}
	if err = s.checkSavedBrowsers(time.Time{}); !errors.Is(err, ErrWebViewBusy) {
		t.Fatal("lost live child after timeout", err)
	}
	// A later process can reuse the ID, but not its creation stamp.
	old := filepath.Join(s.marker, s.name())
	stale := WebViewSession{pid: s.pid, born: s.born + 1}
	if err = os.Rename(old, filepath.Join(s.marker, stale.name())); err != nil {
		t.Fatal(err)
	}
	if err = s.checkSavedBrowsers(time.Time{}); err != nil {
		t.Fatal("unrelated process blocked recovery", err)
	}
}

func TestWebViewDrainRetainsHandlesUntilEveryChildExits(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	s, err := BeginWebViewSession(false)
	if err != nil {
		t.Fatal(err)
	}
	s.browsers = make(map[uint32]browserProcess)
	var events [2]windows.Handle
	for i := range events {
		events[i], err = windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		s.browsers[uint32(i+1)] = browserProcess{handle: events[i]}
	}
	s.scheduleReap(time.Minute)
	end := time.Now().Add(2 * time.Second)
	done := s.Drain(end)
	if s.Drain(time.Now()) != done || s.fallback != nil {
		t.Fatal("duplicate drain or active timer")
	}
	if err := windows.SetEvent(events[0]); err != nil {
		t.Fatal(err)
	}
	// Either callback may already be queued when shutdown takes ownership.
	s.BrowserExited(1)
	s.reapRemaining()
	if err := s.CaptureBrowsers(); err != nil {
		t.Fatal(err)
	}
	if len(s.browsers) != 2 {
		t.Fatal("callback retired pinned handles")
	}
	select {
	case <-done:
		t.Fatal("live child did not hold the drain")
	default:
	}
	if err := CheckWebViewIdle(); !errors.Is(err, ErrWebViewBusy) {
		t.Fatal("released reservation during drain", err)
	}
	if err := windows.SetEvent(events[1]); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("failed to resume after final exit")
	}
	if err := s.Finish(end); err != nil {
		t.Fatal(err)
	}
	if !s.BrowsersReleased() {
		t.Fatal("retained handles after finish")
	}
	if _, e := os.Stat(s.marker); !os.IsNotExist(e) {
		t.Fatal("successful shutdown left an owner", e)
	}
}

func TestWebViewTimeoutContinuesAfterRecordError(t *testing.T) {
	marker := t.TempDir()
	s := WebViewSession{marker: marker, browsers: map[uint32]browserProcess{}}
	for _, pid := range []uint32{1, 2} {
		h, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			t.Fatal(err)
		}
		s.browsers[pid] = browserProcess{handle: h, born: 47}
	}
	if err := os.WriteFile(filepath.Join(marker, "1-47"), []byte("unowned"), 0600); err != nil {
		t.Fatal(err)
	}
	until := time.Now().Add(20 * time.Millisecond)
	done := s.Drain(until)
	if err := s.Finish(until); !errors.Is(err, ErrWebViewBusy) || !errors.Is(err, os.ErrExist) {
		t.Fatal(err)
	}
	select {
	case <-done:
	default:
		t.Fatal("finish returned before drain")
	}
	if b, e := os.ReadFile(filepath.Join(marker, "1-47")); e != nil || string(b) != "unowned" {
		t.Fatal("unknown data replaced", e)
	}
	if st, e := os.Stat(filepath.Join(marker, "2-47")); e != nil || !st.IsDir() {
		t.Fatal("lost second child", e)
	}
}
