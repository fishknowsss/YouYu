// Restricted experiment only. The published application never imports this driver.
package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
	"unsafe"
)

var privateStagePattern = regexp.MustCompile("^\\.youyu-uninstall-([0-9a-f]{32}|[0-9]{1,10})$")
var firstStream = windows.NewLazySystemDLL("kernel32.dll").NewProc("FindFirstStreamW")
var nextStream = windows.NewLazySystemDLL("kernel32.dll").NewProc("FindNextStreamW")

func noNamedData(p string, dir bool) bool {
	name, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return false
	}
	var data struct {
		Size int64
		Name [296]uint16
	}
	h, _, err := firstStream.Call(uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&data)), 0)
	if windows.Handle(h) == windows.InvalidHandle {
		return dir && errors.Is(err, windows.ERROR_HANDLE_EOF)
	}
	defer windows.FindClose(windows.Handle(h))
	if dir || windows.UTF16ToString(data.Name[:]) != "::$DATA" {
		return false
	}
	ok, _, err := nextStream.Call(h, uintptr(unsafe.Pointer(&data)))
	return ok == 0 && errors.Is(err, windows.ERROR_HANDLE_EOF)
}
func ownedByCaller(h windows.Handle) bool {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return false
	}
	sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return false
	}
	owner, _, err := sd.Owner()
	return err == nil && owner != nil && owner.Equals(u.User.Sid)
}
func historicalFixture(root, stage string) {
	if filepath.Dir(stage) != root || !privateStagePattern.MatchString(filepath.Base(stage)) {
		return
	}
	h, e := openCleanupStage(stage, windows.READ_CONTROL|windows.DELETE|windows.FILE_LIST_DIRECTORY)
	if e != nil {
		return
	}
	dir := os.NewFile(uintptr(h), stage)
	defer dir.Close()
	if !ownedByCaller(h) || !noNamedData(stage, true) {
		return
	}
	items, e := dir.ReadDir(2)
	if (e != nil && !errors.Is(e, io.EOF)) || len(items) > 1 {
		return
	}
	if len(items) == 1 {
		leaf := items[0].Name()
		if !validCleanupStage(stage) || (leaf != "cleanup.exe" && leaf != "cleanup.tmp") {
			return
		}
		path := filepath.Join(stage, leaf)
		f, e := openCleanupFile(path, windows.GENERIC_READ|windows.DELETE, windows.FILE_SHARE_READ)
		if e != nil {
			return
		}
		defer f.Close()
		if !ownedByCaller(windows.Handle(f.Fd())) || !noNamedData(path, false) {
			return
		}
		fi, e := f.Stat()
		if e != nil {
			return
		}
		expected := map[int64]string{
			20054528: "9836c0e08df58627d4c09525855e8fbe42a98e5fa050ae5eaacf88bf947668df",
			20201472: "f28c8943048822e517e6c4d1dda71eae974e07fb1eed315b22ecfcd41e562310",
			20249600: "bb17a163828415fa4f8c4b9dcdccaf61fb912ce6f41df3bfce8aebed3b6bc17c",
		}[fi.Size()]
		if expected == "" || leaf == "cleanup.tmp" && fi.Size() != 20249600 {
			return
		}
		hash := sha256.New()
		if n, e := io.Copy(hash, f); e != nil || n != fi.Size() || hex.EncodeToString(hash.Sum(nil)) != expected {
			return
		}
		if unlinkCleanupFile(f) != nil {
			return
		}
		if f.Close() != nil {
			return
		}
	}
	remove := byte(1)
	_ = windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &remove, 1)
}
func testHistoricalPolicy(t *testing.T, early, old, recent []byte) {
	t.Helper()
	root := t.TempDir()
	must := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	child := func() string { p, e := newCleanupStage(root); must(e); return p }
	put := func(dir, leaf string, data []byte) string {
		p := filepath.Join(dir, leaf)
		must(os.WriteFile(p, data, 0600))
		return p
	}
	sentinel := []byte("synthetic, must survive")
	empty := child()
	decimal := filepath.Join(root, cleanupPrefix+"123456789")
	must(os.Mkdir(decimal, 0700))
	clean := []string{empty, decimal}
	for i, b := range [][]byte{early, old, recent, recent} {
		p := child()
		leaf := "cleanup.exe"
		if i == 3 {
			leaf = retiredHelper
		}
		put(p, leaf, b)
		clean = append(clean, p)
	}
	keep := map[string]string{}
	keep["uncommitted"] = put(child(), "YouYu.exe", old)
	files := filepath.Join(child(), "files")
	must(os.Mkdir(files, 0700))
	keep["files"] = put(files, "notes.txt", sentinel)
	mixed := child()
	keep["helper-with-data"] = put(mixed, "cleanup.exe", old)
	keep["notes"] = put(mixed, "notes.txt", sentinel)
	wrong := bytes.Clone(old)
	wrong[len(wrong)-1] ^= 1
	keep["wrong-same-size"] = put(child(), "cleanup.exe", wrong)
	keep["unknown"] = put(child(), "cleanup.tmp", sentinel)
	keep["hardlink-src"] = put(root, "outside.exe", recent)
	keep["hardlink"] = filepath.Join(child(), "cleanup.exe")
	must(os.Link(keep["hardlink-src"], keep["hardlink"]))
	keep["alternate-data"] = put(child(), "cleanup.exe", recent)
	keep["file-stream"] = keep["alternate-data"] + ":personal"
	keep["dir-stream"] = child() + ":personal"
	for _, key := range []string{"file-stream", "dir-stream"} {
		must(os.WriteFile(keep[key], sentinel, 0600))
	}
	for _, leaf := range []string{".youyu-personal", ".YouYu.previous", ".YouYu-legacy-123", "YouYu-update-personal", ".youyu-uninstall-xyz", ".youyu-uninstall-100"} {
		p := filepath.Join(root, leaf)
		must(os.Mkdir(p, 0700))
		keep[leaf] = put(p, "cleanup.exe", old)
	}
	busy := child()
	busyFile := put(busy, "cleanup.exe", old)
	held, e := openCleanupFile(busyFile, windows.GENERIC_READ, windows.FILE_SHARE_READ)
	must(e)
	defer held.Close()
	hash := func(f string) [32]byte { b, e := os.ReadFile(f); must(e); return sha256.Sum256(b) }
	before := map[string][32]byte{}
	for name, p := range keep {
		before[name] = hash(p)
	}
	sweep := func() {
		entries, e := os.ReadDir(root)
		must(e)
		for _, entry := range entries {
			historicalFixture(root, filepath.Join(root, entry.Name()))
		}
		for name, p := range keep {
			if hash(p) != before[name] {
				t.Fatal("changed", name)
			}
		}
	}
	begin := time.Now()
	sweep()
	for i, p := range clean {
		if _, e := os.Lstat(p); !os.IsNotExist(e) {
			t.Error("unremoved clean sample", i, e)
		}
	}
	if hash(busyFile) != sha256.Sum256(old) {
		t.Fatal("busy changed")
	}
	t.Logf("EXPERIMENT initial elapsed=%s clean=%d protected=%d locked=1", time.Since(begin), len(clean), len(before))
	must(held.Close())
	sweep()
	if _, e := os.Lstat(busy); !os.IsNotExist(e) {
		t.Fatal("unreleased busy file")
	}
	sweep()
	t.Logf("EXPERIMENT retry=1 idempotent=true protected=%d", len(keep))
}
