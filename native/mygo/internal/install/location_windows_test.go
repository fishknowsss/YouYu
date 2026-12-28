package install

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func tempLocation(t *testing.T) windowsLocation {
	t.Helper()
	base := t.TempDir()
	w := windowsLocation{dir: filepath.Join(base, "YouYu"), link: filepath.Join(base, "快捷方式.lnk"), key: fmt.Sprintf("Software\\YouYu-Install-Test-%d-%s", os.Getpid(), filepath.Base(base))}
	t.Cleanup(func() { _ = registry.DeleteKey(registry.CURRENT_USER, w.key) })
	return w
}
func TestWindowsShellRegistration(t *testing.T) {
	w := tempLocation(t)
	if err := os.Mkdir(w.dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.exe(), []byte("placeholder"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := w.register("2.0.0"); err != nil {
		t.Fatal(err)
	}
	target, err := shortcut(w.link, "")
	if err != nil || !w.ownsShortcut(target) {
		t.Fatalf("shell target mismatch (read=%v, absolute=%t, same filename=%t, variables=%t, short input=%t)", err,
			filepath.IsAbs(target), strings.EqualFold(filepath.Base(target), "YouYu.exe"), strings.Contains(target, "%"), strings.Contains(w.dir, "~"))
	}
	workDir, err := shortcutWorkingDir(w.link)
	if err != nil || !samePath(workDir, filepath.Dir(w.dir)) {
		t.Fatalf("shortcut working directory = %q (err=%v), want parent %q (must never hold w.dir)", workDir, err, filepath.Dir(w.dir))
	}
	aumid, err := shortcutAppUserModelID(w.link)
	if err != nil || aumid != LoginValue {
		t.Fatalf("shortcut AppUserModelID = %q (err=%v), want %q", aumid, err, LoginValue)
	}
	if err := w.register("2.0.1"); err != nil {
		t.Fatal(err)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, w.key, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	path, _, err := k.GetStringValue("UninstallString")
	v, _, _ := k.GetStringValue("DisplayVersion")
	k.Close()
	if err != nil || path != "\""+w.exe()+"\" --uninstall" || v != "2.0.1" {
		t.Fatal(path, v, err)
	}
	if err = w.register(""); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(w.link); !os.IsNotExist(err) {
		t.Fatal("left shortcut")
	}
	if ok, err := w.ownsRegistration(); ok || err != nil {
		t.Fatal("left uninstall entry")
	}
	if _, err = shortcut(w.link, os.Args[0]); err != nil {
		t.Fatal(err)
	}
	if w.register("2.0.0") == nil || w.register("") == nil {
		t.Fatal("unrelated shortcut overwritten")
	}
}

func TestLegacyInstallDirectoryCanBeRestored(t *testing.T) {
	w := tempLocation(t)
	if err := os.MkdirAll(filepath.Join(w.dir, "resources"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.exe(), []byte("legacy"), 0600); err != nil {
		t.Fatal(err)
	}
	archive, err := w.moveLegacyAside()
	if err != nil || archive == "" {
		t.Fatal("legacy tree was not staged", err)
	}
	if _, err := os.Stat(w.dir); !os.IsNotExist(err) {
		t.Fatal("destination remained after staging", err)
	}
	if err := restoreLegacy(archive, w.dir); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(w.exe()); err != nil || string(data) != "legacy" {
		t.Fatal("legacy tree was not restored", err)
	}
}

func TestMoveLegacyAsideRejectsRegularFile(t *testing.T) {
	w := tempLocation(t)
	if err := os.WriteFile(w.dir, []byte("not-a-dir"), 0600); err != nil {
		t.Fatal(err)
	}
	if archive, err := w.moveLegacyAside(); err == nil || archive != "" {
		t.Fatalf("expected regular file destination to be rejected, got archive=%q err=%v", archive, err)
	}
}

func TestMoveLegacyAsideHandlesEmptyAndLeftoverDirs(t *testing.T) {
	// Empty or shell-metadata-only directories are removed directly.
	w := tempLocation(t)
	if err := os.MkdirAll(w.dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.dir, "desktop.ini"), []byte("meta"), 0600); err != nil {
		t.Fatal(err)
	}
	ownCleanupFixture(t, w.dir)
	ownCleanupFixture(t, filepath.Join(w.dir, "desktop.ini"))
	archive, err := w.moveLegacyAside()
	if err != nil || archive != "" {
		t.Fatalf("expected empty/meta dir to be cleared directly, got archive=%q err=%v", archive, err)
	}
	if _, err := os.Stat(w.dir); !os.IsNotExist(err) {
		t.Fatalf("expected destination removed, err=%v", err)
	}

	// Incomplete leftover directory without YouYu.exe is moved aside safely and restorable.
	if err := os.MkdirAll(filepath.Join(w.dir, "locales"), 0700); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(w.dir, "locales", "zh-CN.pak")
	if err := os.WriteFile(leftover, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	archive, err = w.moveLegacyAside()
	if err != nil || archive == "" {
		t.Fatalf("expected leftover dir moved aside, got archive=%q err=%v", archive, err)
	}
	if err := restoreLegacy(archive, w.dir); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(leftover); err != nil || string(data) != "old" {
		t.Fatalf("leftover dir not restored: %v", err)
	}
}

func TestWindowsRegisterCleansLegacyAndDesktopShortcuts(t *testing.T) {
	w := tempLocation(t)
	base := filepath.Dir(w.dir)
	w.legacyLink = filepath.Join(base, "YouYu 2.lnk")
	w.desktopLink = filepath.Join(base, "DesktopYouYu.lnk")
	w.wantDesktop = true
	if err := os.MkdirAll(w.dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(w.exe(), []byte("placeholder"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := shortcut(w.legacyLink, w.exe()); err != nil {
		t.Fatal(err)
	}
	if err := w.register("2.0.5"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.legacyLink); !os.IsNotExist(err) {
		t.Fatal("expected legacy YouYu 2.lnk to be cleaned up")
	}
	if target, err := shortcut(w.desktopLink, ""); err != nil || !w.ownsShortcut(target) {
		t.Fatalf("expected desktop shortcut created, target=%q err=%v", target, err)
	}
	if err := w.register(""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(w.desktopLink); !os.IsNotExist(err) {
		t.Fatal("expected desktop shortcut removed on uninstall")
	}
}

func TestWindowsShellShortParent(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "install folder with spaces")
	w := windowsLocation{dir: filepath.Join(parent, "YouYu")}
	if err := os.MkdirAll(w.dir, 0700); err != nil {
		t.Fatal(err)
	}
	path, err := windows.UTF16PtrFromString(w.dir)
	if err != nil {
		t.Fatal(err)
	}
	long, short := make([]uint16, 32768), make([]uint16, 32768)
	if _, err = windows.GetLongPathName(path, &long[0], uint32(len(long))); err != nil {
		t.Fatal(err)
	}
	if _, err = windows.GetShortPathName(path, &short[0], uint32(len(short))); err != nil {
		t.Fatal(err)
	}
	w.dir = windows.UTF16ToString(short)
	dest := windows.UTF16ToString(long)
	if !w.ownsShortcut(filepath.Join(dest, "YouYu.exe")) || w.ownsShortcut(filepath.Join(dest, "Other.exe")) ||
		w.ownsShortcut(filepath.Join(parent, "Other", "YouYu.exe")) {
		t.Fatal("only the exact installation target may be managed")
	}
}

func TestCleanDownloadMatchesShortTempPath(t *testing.T) {
	base := filepath.Join(t.TempDir(), "long temp folder with spaces")
	if err := os.MkdirAll(base, 0700); err != nil {
		t.Fatal(err)
	}
	ptr, err := windows.UTF16PtrFromString(base)
	if err != nil {
		t.Fatal(err)
	}
	shortBuf, longBuf := make([]uint16, 32768), make([]uint16, 32768)
	if _, err := windows.GetShortPathName(ptr, &shortBuf[0], uint32(len(shortBuf))); err != nil {
		t.Fatal(err)
	}
	if _, err := windows.GetLongPathName(ptr, &longBuf[0], uint32(len(longBuf))); err != nil {
		t.Fatal(err)
	}
	shortBase := windows.UTF16ToString(shortBuf)
	longBase := windows.UTF16ToString(longBuf)
	t.Setenv("TMP", shortBase)
	t.Setenv("TEMP", shortBase)

	dlDir := filepath.Join(longBase, "YouYu-update-123")
	if err := os.MkdirAll(dlDir, 0700); err != nil {
		t.Fatal(err)
	}
	dlFile := filepath.Join(dlDir, "YouYu-2.2.2-x64.exe")
	if err := os.WriteFile(dlFile, []byte("stub"), 0600); err != nil {
		t.Fatal(err)
	}
	ownCleanupFixture(t, dlDir)
	ownCleanupFixture(t, dlFile)
	remove := completedDownload(dlFile, "2.2.2")
	if remove == nil {
		t.Fatal("unrecognized 8.3 path")
	}
	remove()
	if _, err := os.Stat(dlDir); !os.IsNotExist(err) {
		t.Fatalf("CleanDownload failed when TEMP is 8.3 short path (short=%q long=%q): err=%v", shortBase, longBase, err)
	}
}
