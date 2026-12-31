package main

import (
	"net"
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

func TestWindowsInstanceRedirectedTemp(t *testing.T) {
	root, _ := instanceFixture(t)
	base := filepath.Join(root, strings.Repeat("segment"+string(os.PathSeparator), 14), "profile")
	dir := filepath.Join(base, "YouYu")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	temp := func(name string) string {
		d := filepath.Join(root, name)
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TEMP", d)
		t.Setenv("TMP", d)
		path, err := instanceSocket(base)
		if err != nil {
			t.Fatal(err)
		}
		return path
	}
	a := temp("a")
	var calls atomic.Int32
	s, err := openInstance(dir, a, []string{}, func([]string) bool { calls.Add(1); return true })
	if err != nil || s == nil {
		t.Fatal(err)
	}
	defer s.close()
	close(s.ready)
	b := temp("b")
	if registeredSocket(s.lock, b) != a {
		t.Fatal("owner did not publish a verifiable user socket")
	}
	if a == b {
		t.Fatal("fixture needs distinct socket paths")
	}
	other, err := openInstance(dir, b, []string{}, nil)
	if other != nil {
		other.close()
	}
	if err != nil || other != nil || calls.Load() != 1 {
		t.Fatal("second launch missed owner", err, calls.Load())
	}
	long := filepath.Join(root, strings.Repeat("long", 26))
	if err = os.Mkdir(long, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEMP", long)
	t.Setenv("TMP", long)
	name, err := instanceSocket(base)
	if err != nil || name != a {
		t.Fatal("lost live socket when second launcher has no short TEMP", name, err)
	}
	other, err = openInstance(dir, name, []string{}, nil)
	if other != nil {
		other.close()
	}
	if err != nil || other != nil || calls.Load() != 2 {
		t.Fatal("long TEMP launch missed owner", err, calls.Load())
	}
}

func TestWindowsSocketOwnershipIsPinned(t *testing.T) {
	dir, socket := instanceFixture(t)
	s, err := openInstance(dir, socket, []string{}, func([]string) bool { return true })
	if err != nil || s == nil {
		t.Fatal(err)
	}
	defer s.close()
	raw := filepath.Join(dir, "other.sock")
	other, err := net.ListenUnix("unix", &net.UnixAddr{Name: raw, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	info, err := os.Lstat(raw)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("new socket owned by individual user before registration: %t", instanceSocketOwnedByUser(raw))
	if err := setInstanceSocketOwner(raw, s.socket); err == nil {
		t.Fatal("accepted another socket identity")
	}
	if err := setInstanceSocketOwner(raw, info); err != nil {
		t.Fatal(err)
	}
	if !instanceSocketOwnedByUser(raw) {
		t.Fatal("failed to bind owner to user")
	}
	if got := registeredSocket(s.lock, filepath.Join(dir, "alternate", filepath.Base(socket))); got != socket {
		t.Fatal("verification failed for owned socket")
	}
}
