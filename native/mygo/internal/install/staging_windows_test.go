package install

import (
	"bytes"
	"context"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCleanupUpdateOwnership(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TEMP", root)
	t.Setenv("TMP", root)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	data := []byte("identical non-release fixture")
	store := func(dir, file string) string {
		d := filepath.Join(root, dir)
		must(os.MkdirAll(d, 0700))
		ownCleanupFixture(t, d)
		path := filepath.Join(d, file)
		must(os.WriteFile(path, data, 0600))
		ownCleanupFixture(t, path)
		return path
	}
	absent := func(path string) {
		t.Helper()
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatal("leftover", path, err)
		}
	}
	retained := func(path string) {
		t.Helper()
		b, e := os.ReadFile(path)
		must(e)
		if !bytes.Equal(b, data) {
			t.Fatal("changed", path)
		}
	}
	file := "YouYu-2.4.12-x64.exe"
	updater := store("live", "YouYu.exe")
	valid := store(updateStagePrefix+strings.Repeat("b", 32), file)
	unknown := []string{store("YouYu-update-personal", "notes"), store("YouYu-update-36", file), store("YouYu-update-35", "notes"), store("YouYu-update-"+strings.Repeat("e", 32), "YouYu-2.4.8-x64.exe")}
	alt := store("YouYu-update-"+strings.Repeat("c", 32), file)
	must(os.WriteFile(alt+":memo", data, 0600))
	unknown = append(unknown, alt, alt+":memo")
	cleanStaleDownloads("", updater, abandonedDownloadAge)
	retained(valid)
	cleanStaleDownloads(valid, updater, 0)
	retained(valid)
	cleanStaleDownloads("", updater, 0)
	absent(filepath.Dir(valid))
	for _, f := range unknown {
		retained(f)
	}
	busy := store("YouYu-update-77", file)
	free := completedDownload(busy, "2.4.12")
	if free == nil {
		t.Fatal("expected completion guard")
	}
	reader, err := openCleanupFile(busy, windows.GENERIC_READ, windows.FILE_SHARE_READ)
	must(err)
	released := make(chan error, 1)
	time.AfterFunc(120*time.Millisecond, func() { released <- reader.Close() })
	free()
	must(<-released)
	absent(filepath.Dir(busy))

	old := store("YouYu-update-123", file)
	remove := completedDownload(old, "2.4.12")
	if remove == nil {
		t.Fatal("not armed")
	}
	must(os.Rename(old, old+".old"))
	must(os.WriteFile(old, data, 0600))
	ownCleanupFixture(t, old)
	remove()
	retained(old)
	retained(old + ".old")
	dir := filepath.Dir(old)
	if completedDownload(filepath.Join(dir, "other"), "2.4.12") != nil {
		t.Fatal("accepted wrong parent")
	}
}

func TestCleanupStartupRefusesBusyAndUnregistered(t *testing.T) {
	w := tempLocation(t)
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	// Keep both discovery roots inside this fixture.
	root := filepath.Dir(w.dir)
	tmp := t.TempDir()
	t.Setenv("TEMP", tmp)
	t.Setenv("TMP", tmp)
	dir, e := newCleanupStage(root)
	must(e)
	ownCleanupFixture(t, dir)
	must(os.Mkdir(w.dir, 0700))
	must(os.WriteFile(w.exe(), []byte("known app"), 0600))
	file := filepath.Join(dir, "cleanup.exe")
	must(os.WriteFile(file, []byte("known app"), 0600))
	ownCleanupFixture(t, file)
	intact := func() {
		t.Helper()
		if _, e := os.Stat(file); e != nil {
			t.Fatal(e)
		}
	}
	ctx := t.Context()
	startupSweep(ctx, w)
	intact()
	must(w.writeRegistration("2.4.12", false))
	release, e := lock(root)
	must(e)
	busy := startupSweep(ctx, w)
	release()
	if !busy {
		t.Fatal("busy setup should retry")
	}
	intact()
	canceled, stop := context.WithCancel(ctx)
	stop()
	startupSweep(canceled, w)
	intact()
	held, e := openCleanupFile(file, windows.GENERIC_READ, windows.FILE_SHARE_READ)
	must(e)
	if !startupSweep(ctx, w) {
		t.Error("locked helper should retry")
	}
	intact()
	must(held.Close())
	started := time.Now()
	startupSweep(ctx, w)
	if _, e := os.Stat(dir); !os.IsNotExist(e) {
		t.Fatalf("did not recover: %v after %v", e, time.Since(started))
	}
}
