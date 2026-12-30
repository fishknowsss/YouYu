package main

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestWindowsInstanceLongTempPath(t *testing.T) {
	root, _ := instanceFixture(t)
	base := filepath.Join(root, "用户 A")
	long := filepath.Join(base, strings.Repeat("临时目录 ", 8)+"Temp")
	if err := os.MkdirAll(long, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_RUNTIME_DIR", long)
	t.Setenv("TMP", long)
	t.Setenv("TEMP", long)
	socket, err := instanceSocket(base)
	if err != nil || !filepath.IsAbs(socket) {
		t.Fatalf("invalid launch endpoint %q: %v", socket, err)
	}
	dir := filepath.Join(base, "YouYu")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cacheDir, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if parent, err := os.Stat(filepath.Dir(socket)); err != nil || !os.SameFile(cacheDir, parent) {
		t.Fatalf("launch endpoint outside isolated cache: %q", socket)
	}
	var calls atomic.Int32
	s, err := openInstance(dir, socket, nil, func([]string) bool { calls.Add(1); return true })
	if err != nil || s == nil {
		t.Fatal("long temp path blocked startup", err)
	}
	defer s.close()
	close(s.ready)
	// A shortcut and a terminal may have different per-process temp paths.
	t.Setenv("XDG_RUNTIME_DIR", "")
	standard := filepath.Join(base, "Temp")
	if err := os.Mkdir(standard, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEMP", standard)
	t.Setenv("TMP", standard)
	other, err := instanceSocket(base)
	if err != nil {
		t.Fatal(err)
	}
	next, err := openInstance(dir, other, []string{}, nil)
	if next != nil {
		next.close()
	}
	if next != nil || err != nil || calls.Load() != 1 {
		t.Fatal("second launch failed", err, calls.Load())
	}
}
