package install

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
)

// Only a disposable install tree can run this driver. The owner holds its
// executable mapped while the real automatic pre-extraction and parent check
// run in another process. The replacement GUI is the normal product.
const transferKey = "YOUYU_TEST_WINDOWS_TRANSFER"
const transferRoot = "YOUYU_TEST_CONTENT_TRANSFER_ROOT"

type contentFixture struct {
	Version string
	Content
}

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == CleanupArgument {
		os.Exit(FinishUninstall())
	}
	key := os.Getenv(transferKey)
	if key == "" {
		os.Exit(m.Run())
	}
	wd, err := os.Getwd()
	path, e := os.Executable()
	var root string
	if e == nil {
		switch {
		case strings.EqualFold(filepath.Base(path), "YouYu.exe"):
			root = filepath.Dir(filepath.Dir(path))
		case strings.EqualFold(filepath.Base(path), "worker.test.exe"):
			root = filepath.Dir(path)
		case len(os.Args) == 4 && os.Args[1] == ApplyArgument && validPrivateStage(filepath.Dir(path), updateStagePrefix):
			root = os.Getenv(transferRoot)
		}
	}
	if err != nil || e != nil || root == "" || !strings.HasPrefix(key, `Software\YouYu-Install-Test-`) ||
		!strings.Contains(root, "TestWindowsInstallLifecycle") || filepath.Base(os.Getenv("APPDATA")) != "not-a-directory" {
		os.Exit(10)
	}
	w := windowsLocation{dir: filepath.Join(root, "YouYu"), link: filepath.Join(root, "快捷方式.lnk"), key: key}
	stage := filepath.Join(root, "worker.test.exe")
	info, err := bundle.ReadProduct(w.dir, bundle.Windows)
	if err != nil {
		os.Exit(11)
	}
	switch {
	case samePath(path, w.exe()) && len(os.Args) == 1:
		// Only the production rollback path relaunches the old owner with no args.
		if os.WriteFile(filepath.Join(root, "restored"), []byte(info.Version), 0600) != nil {
			os.Exit(12)
		}
	case samePath(path, w.exe()) && (len(os.Args) == 2 || len(os.Args) == 3) && os.Args[1] == "--stage-fixture":
		// Simulate a shortcut-launched older version (e.g. v2.0.5) whose CWD is
		// w.dir and that spawns the updater without overriding cmd.Dir.
		if !samePath(wd, w.dir) {
			os.Exit(20)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		var pending *Pending
		if len(os.Args) == 3 {
			var fixture contentFixture
			if json.Unmarshal([]byte(os.Args[2]), &fixture) != nil || fixture.From != info.Version {
				os.Exit(22)
			}
			pending, e = w.startContent(ctx, filepath.Join(root, "update.archive"), fixture.Version, os.Args[2])
		} else {
			pending, e = Start(ctx, exec.Command(stage, ApplyArgument), "staged "+info.Version)
		}
		cancel()
		if e != nil {
			os.Exit(13)
		}
		if os.WriteFile(filepath.Join(root, "worker.pid"), []byte(strconv.Itoa(pending.cmd.Process.Pid)), 0600) != nil {
			pending.Abort()
			os.Exit(14)
		}
		if pending.Commit() != nil || Confirm("old owner still running") != nil {
			os.Exit(15)
		}
	case len(os.Args) == 4 && os.Args[1] == ApplyArgument:
		var fixture contentFixture
		if json.Unmarshal([]byte(os.Args[2]), &fixture) != nil || fixture.From != info.Version {
			os.Exit(23)
		}
		file, e := contentFile(os.Args[3], fixture.Version, &fixture.Content)
		if e != nil {
			os.Exit(24)
		}
		committed := false
		e = w.applyPackage(file, fixture.Version, true, &committed, nil, &fixture.Content)
		file.Close()
		if !committed || e == nil || e.Error() != "新版未完成启动" {
			os.Exit(25)
		}
	case samePath(path, stage) && len(os.Args) == 2 && os.Args[1] == ApplyArgument:
		// Verify the updater actually inherited w.dir from the shortcut-launched parent.
		if !samePath(wd, w.dir) {
			os.Exit(20)
		}
		file, e := os.Open(filepath.Join(root, "update.archive"))
		if e != nil {
			os.Exit(16)
		}
		committed := false
		e = w.apply(file, info.Version, true, &committed)
		file.Close()
		afterWD, wdErr := os.Getwd()
		if wdErr != nil || !samePath(afterWD, root) {
			os.Exit(21)
		}
		if !committed && errors.Is(e, ErrWebViewBusy) {
			os.Exit(19)
		}
		if !committed || e == nil || e.Error() != "新版未完成启动" {
			os.Exit(17)
		}
	default:
		os.Exit(18)
	}
	os.Exit(0)
}

func checkWindowsUpdate(t *testing.T, ctx context.Context, w windowsLocation, image, payload []byte, version string, busy bool) {
	t.Helper()
	root := filepath.Dir(w.dir)
	for name, data := range map[string][]byte{"worker.test.exe": image, "update.archive": payload} {
		if err := os.WriteFile(filepath.Join(root, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	runWindowsTransfer(t, ctx, w, version, busy, nil)
}

func prepareContentFixture(t *testing.T, w windowsLocation, source string, meta bundle.Product) (*os.File, *contentFixture) {
	t.Helper()
	raw, err := os.Create(filepath.Join(filepath.Dir(w.dir), "update.archive"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	h := sha256.New()
	if err = bundle.InstalledTar(source, bundle.Windows, meta.Version, io.MultiWriter(raw, h)); err != nil {
		t.Fatal(err)
	}
	size, err := raw.Seek(0, io.SeekCurrent)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = raw.Seek(0, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	fixture := &contentFixture{meta.Version, Content{From: "2.0.0", Size: size, SHA256: hex.EncodeToString(h.Sum(nil))}}
	meta.Version = fixture.From
	b, _ := json.Marshal(meta)
	if err = os.WriteFile(filepath.Join(w.dir, "resources", "YouYu.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	return raw, fixture
}

func runWindowsTransfer(t *testing.T, ctx context.Context, w windowsLocation, version string, busy bool, fixture *contentFixture) {
	t.Helper()
	root := filepath.Dir(w.dir)
	prior, err := os.Stat(w.exe())
	if err != nil {
		t.Fatal(err)
	}
	// Launch the simulated previous app with CWD = w.dir to match the Start Menu
	// and Desktop shortcuts created by shortcut_windows.go.
	cmd := exec.Command(w.exe(), "--stage-fixture")
	cmd.Dir = w.dir
	cmd.Env = append(os.Environ(), transferKey+"="+w.key)
	if fixture != nil {
		meta, _ := json.Marshal(fixture)
		cmd.Args = append(cmd.Args, string(meta))
		cmd.Env = append(cmd.Env, transferRoot+"="+root)
	}
	owner, err := Start(ctx, cmd, "old owner still running")
	if err != nil {
		t.Fatalf("automatic stage: %v", err)
	}
	defer func() {
		if owner != nil {
			owner.Abort()
		}
	}()
	id, err := os.ReadFile(filepath.Join(root, "worker.pid"))
	if err != nil {
		t.Fatal(err)
	}
	pid, e := strconv.ParseUint(string(id), 10, 32)
	if e != nil {
		t.Fatal(e)
	}
	worker, path, e := processHandle(uint32(pid))
	if e != nil {
		t.Fatal(e)
	}
	defer windows.CloseHandle(worker)
	if fixture != nil {
		if !validPrivateStage(filepath.Dir(path), updateStagePrefix) || filepath.Base(path) != "YouYu-"+fixture.Version+"-x64.exe" {
			t.Fatal("unexpected content worker")
		}
		if e := os.Remove(filepath.Join(root, "update.archive")); e != nil {
			t.Fatal("staged worker retained update file", e)
		}
	} else if path != filepath.Join(root, "worker.test.exe") {
		t.Fatal("unexpected update worker")
	}
	current, e := os.Stat(w.exe())
	if e != nil || !os.SameFile(prior, current) {
		t.Fatal("previous app replaced before exit")
	}
	if _, e = os.Stat(filepath.Join(root, ".YouYu.previous")); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("previous tree moved before exit")
	}
	if e = owner.Commit(); e != nil {
		t.Fatal(e)
	}
	select {
	case e = <-owner.done:
		owner = nil
		if e != nil {
			t.Fatal(e)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	deadline, _ := ctx.Deadline()
	status, e := windows.WaitForSingleObject(worker, uint32(max(0, time.Until(deadline).Milliseconds())))
	if e != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatalf("update worker still running: %d %v", status, e)
	}
	var code uint32
	var expected uint32
	if busy {
		expected = 19
	}
	if e = windows.GetExitCodeProcess(worker, &code); e != nil || code != expected {
		t.Fatalf("worker exit: %d want %d, %v", code, expected, e)
	}
	for !busy {
		if v, _ := os.ReadFile(filepath.Join(root, "restored")); string(v) == version {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("previous app was not relaunched")
		case <-time.After(20 * time.Millisecond):
		}
	}
	current, e = os.Stat(w.exe())
	if e != nil || !os.SameFile(prior, current) {
		t.Fatal("different image restored after automatic update failure")
	}
	if registered, e := w.ownsRegistration(); e != nil || !registered {
		t.Fatal("unregistered after rollback", e)
	}
	files := []string{"worker.pid"}
	if fixture != nil {
		remove := completedDownload(path, fixture.Version)
		if remove == nil {
			t.Fatal("unrecognized worker")
		}
		remove()
		if _, err := os.Stat(filepath.Dir(path)); !os.IsNotExist(err) {
			t.Fatal("content worker cleanup", err)
		}
	} else {
		files = append(files, "worker.test.exe", "update.archive")
	}
	if busy {
		if _, err := os.Stat(filepath.Join(root, "restored")); !os.IsNotExist(err) {
			t.Fatal("automatic update reopened a busy profile")
		}
		t.Log("automatic update stopped before replacement while the browser profile was busy")
	} else {
		files = append(files, "restored")
		t.Log("automatic handoff retained live owner, rejected unusable GUI, restored original file and relaunched previous owner")
	}
	for _, name := range files {
		if err := os.Remove(filepath.Join(root, name)); err != nil {
			t.Fatal(fmt.Errorf("retire transfer fixture: %w", err))
		}
	}
}
