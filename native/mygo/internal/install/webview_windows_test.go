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
	stale := *s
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
	unknown := filepath.Join(dir, "unknown")
	if err = os.WriteFile(unknown, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = BeginWebViewSession(false); err == nil {
		t.Fatal("accepted an invalid owner")
	}
	if err = CheckWebViewIdle(); err == nil {
		t.Fatal("update allowed with an unknown owner")
	}
	if got, e := os.ReadFile(unknown); e != nil || string(got) != "keep" {
		t.Fatal("unexpected data changed", e)
	}
	if list, e := os.ReadDir(dir); e != nil || len(list) != 1 {
		t.Fatal("failed startup left its own reservation", e)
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
