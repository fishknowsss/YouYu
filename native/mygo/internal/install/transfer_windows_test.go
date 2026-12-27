package install

import (
	"context"
	"errors"
	"fmt"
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

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == CleanupArgument {
		if FinishUninstall() != nil {
			os.Exit(1)
		}
		os.Exit(0)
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
	case samePath(path, w.exe()) && len(os.Args) == 2 && os.Args[1] == "--stage-fixture":
		// Simulate a shortcut-launched older version (e.g. v2.0.5) whose CWD is
		// w.dir and that spawns the updater without overriding cmd.Dir.
		if !samePath(wd, w.dir) {
			os.Exit(20)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		pending, e := Start(ctx, exec.Command(stage, ApplyArgument), "staged "+info.Version)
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
	prior, err := os.Stat(w.exe())
	if err != nil {
		t.Fatal(err)
	}
	// Launch the simulated previous app with CWD = w.dir to match the Start Menu
	// and Desktop shortcuts created by shortcut_windows.go.
	cmd := exec.Command(w.exe(), "--stage-fixture")
	cmd.Dir = w.dir
	cmd.Env = append(os.Environ(), transferKey+"="+w.key)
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
	if path != filepath.Join(root, "worker.test.exe") {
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
	files := []string{"worker.test.exe", "update.archive", "worker.pid"}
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
