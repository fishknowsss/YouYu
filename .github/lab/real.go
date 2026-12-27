package install

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Only for an empty disposable runner. The unmodified GUI resolves its own
// shell folders, so redirecting a profile alone cannot isolate this test.
func TestRealUninstall(t *testing.T) {
	src := os.Getenv("YOUYU_TEST_APP_DIR")
	if src == "" {
		t.Skip("explicit release payload required")
	}
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("YOUYU_CI_STANDARD_USER") != "1" || windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("requires a disposable GitHub-hosted Windows VM and a reduced token")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	empty := func(path string) {
		t.Helper()
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("expected unused path %q: %v", path, err)
		}
	}
	safeDir := func(path string) {
		t.Helper()
		if !filepath.IsAbs(path) || strings.HasPrefix(path, "\\\\") {
			t.Fatal("local absolute directory required")
		}
		for name := filepath.Clean(path); name != filepath.Dir(name); name = filepath.Dir(name) {
			st, err := os.Lstat(name)
			if err != nil || !st.IsDir() || isReparsePoint(name, st) {
				t.Fatalf("unsafe directory %q: %v", name, err)
			}
		}
	}
	temp := os.Getenv("RUNNER_TEMP")
	safeDir(temp)
	safeDir(src)
	for _, folder := range []*windows.KNOWNFOLDERID{windows.FOLDERID_LocalAppData, windows.FOLDERID_RoamingAppData} {
		dir, err := windows.KnownFolderPath(folder, 0)
		must(err)
		empty(filepath.Join(dir, "YouYu"))
	}
	w, err := location()
	must(err)
	if w.desktopLink == "" {
		t.Fatal("missing desktop")
	}
	w.wantDesktop = true
	parent := filepath.Dir(w.dir)
	safeDir(filepath.Dir(parent))
	must(os.MkdirAll(parent, 0700))
	for _, dir := range []string{parent, filepath.Dir(w.link), filepath.Dir(w.desktopLink)} {
		safeDir(dir)
	}
	checkEmpty := func() {
		t.Helper()
		for _, path := range []string{w.dir, w.link, w.desktopLink, w.legacyLink} {
			empty(path)
		}
		for _, name := range []string{w.key, `Software\118 Studio\YouYu`, `Software\Microsoft\Windows\CurrentVersion\Run`, `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`} {
			k, err := registry.OpenKey(registry.CURRENT_USER, name, registry.QUERY_VALUE)
			if errors.Is(err, registry.ErrNotExist) {
				continue
			}
			must(err)
			defer k.Close()
			if !strings.HasSuffix(name, `\Run`) {
				t.Fatalf("unexpected existing registration %s", name)
			}
			for _, value := range []string{LoginValue, "YouYu"} {
				if _, _, err := k.GetValue(value, nil); !errors.Is(err, registry.ErrNotExist) {
					t.Fatalf("startup entry in use: %s", name)
				}
			}
		}
	}
	checkEmpty()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	must(err)
	system, err := windows.GetSystemDirectory()
	must(err)
	for _, task := range []string{"YouYu", "YouYu-Startup-" + user.User.Sid.String()} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		query := exec.CommandContext(ctx, filepath.Join(system, "schtasks.exe"), "/Query", "/TN", task, "/XML")
		query.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
		err = query.Run()
		cancel()
		var failed *exec.ExitError
		if !errors.As(err, &failed) || failed.ExitCode() != 1 {
			t.Fatalf("task already present or unavailable: %v", err)
		}
	}
	staging := func() []string {
		files, err := os.ReadDir(parent)
		must(err)
		var matches []string
		for _, f := range files {
			if isOwnedStagingArtifact(f.Name(), "") {
				matches = append(matches, f.Name())
			}
		}
		return matches
	}
	if len(staging()) != 0 {
		t.Fatal("existing YouYu staging artifacts")
	}
	meta, err := bundle.Inventory(src, bundle.Windows)
	must(err)
	var payload bytes.Buffer
	must(bundle.PackLevel(src, bundle.Windows, meta.Version, gzip.BestSpeed, &payload))
	hash := func(path string) [32]byte { b, err := os.ReadFile(path); must(err); return sha256.Sum256(b) }
	digest := hash(filepath.Join(src, "YouYu.exe"))
	t.Logf("real GUI %s exe SHA256=%x elevated=false", meta.Version, digest)
	profile, err := os.MkdirTemp(temp, "real-yy-")
	must(err)
	t.Cleanup(func() {
		if err := os.RemoveAll(profile); err != nil {
			t.Error(err)
		}
	})
	roaming, local, scratch := filepath.Join(profile, "roaming"), filepath.Join(profile, "local"), filepath.Join(profile, "temp")
	for _, dir := range []string{roaming, local, scratch} {
		must(os.Mkdir(dir, 0700))
	}
	files := []string{filepath.Join(roaming, "YouYu", "v2", "retention-sentinel.txt"), filepath.Join(local, "YouYu", "WebView2", "test.txt"), filepath.Join(local, "unrelated.txt")}
	for _, file := range files {
		must(os.MkdirAll(filepath.Dir(file), 0700))
		must(os.WriteFile(file, []byte("test"), 0600))
	}
	registered := func() {
		owned, err := w.ownsRegistration()
		must(err)
		if !owned || hash(w.exe()) != digest {
			t.Fatal("changed executable or registration")
		}
		k, err := registry.OpenKey(registry.CURRENT_USER, w.key, registry.QUERY_VALUE)
		must(err)
		defer k.Close()
		str, _, err := k.GetStringValue("UninstallString")
		must(err)
		if str != `"`+w.exe()+`" --uninstall` {
			t.Fatal("unexpected uninstall entry")
		}
		for _, link := range []string{w.link, w.desktopLink} {
			target, err := shortcut(link, "")
			must(err)
			if !w.ownsShortcut(target) {
				t.Fatal("shortcut changed")
			}
		}
	}
	for _, mode := range []string{"cancel", "keep", "clear"} {
		if mode != "keep" {
			checkEmpty()
			must(os.Mkdir(w.dir, 0700))
			must(bundle.Extract(t.Context(), bytes.NewReader(payload.Bytes()), w.dir, bundle.Windows, meta.Version))
			_, err := bundle.Inspect(w.dir, bundle.Windows, meta.Version)
			must(err)
			must(w.register(meta.Version))
		}
		registered()
		ctx, cancel := context.WithTimeout(t.Context(), 35*time.Second)
		cmd := exec.CommandContext(ctx, w.exe(), UninstallArgument)
		cmd.Dir = parent
		cmd.Env = append(os.Environ(), "APPDATA="+roaming, "LOCALAPPDATA="+local, "TEMP="+scratch, "TMP="+scratch, "WEBVIEW2_USER_DATA_FOLDER="+filepath.Join(local, "YouYu", "WebView2"))
		var app *Pending
		if mode == "keep" && os.Getenv("REAL_CASE") != "" {
			start := exec.Command(w.exe(), AcceptArgument)
			start.Env = append(cmd.Env, "XDG_RUNTIME_DIR="+scratch)
			cmd.Env = start.Env
			start.Dir = cmd.Dir
			start.Stderr = os.Stderr
			app, err = Start(ctx, start, "ready "+meta.Version)
			must(err)
			must(app.Commit())
			must(CheckRunning(w))
			t.Log("REAL started official GUI before keep")
		}
		driveRealUninstall(t, cmd, mode, staging)
		if app != nil {
			select {
			case err := <-app.done:
				must(err)
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			t.Log("REAL running application exited cleanly")
		}
		cancel()
		if mode == "cancel" {
			registered()
		} else {
			checkEmpty()
		}
		for _, file := range files {
			if mode == "clear" && file != files[2] {
				empty(file)
				continue
			}
			b, err := os.ReadFile(file)
			must(err)
			if string(b) != "test" {
				t.Fatal("unrelated data changed")
			}
		}
		if mode == "clear" {
			empty(filepath.Join(roaming, "YouYu"))
			empty(filepath.Join(local, "YouYu"))
		}
		t.Logf("%s verified registration, links, files, profile, cache and unrelated sentinel", mode)
	}
}

func driveRealUninstall(t *testing.T, cmd *exec.Cmd, mode string, staging func() []string) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	getClass := uiUser32.NewProc("GetClassNameW")
	className := func(h windows.HWND) string {
		var buf [256]uint16
		getClass.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		return windows.UTF16ToString(buf[:])
	}
	console := func(c string) bool { return c == "ConsoleWindowClass" || c == "CASCADIA_HOSTING_WINDOW_CLASS" }
	before := make(map[windows.HWND]bool)
	var pid uint32
	var dialog windows.HWND
	var flash string
	enumerate := windows.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		if !windows.IsWindowVisible(h) {
			return 1
		}
		c := className(h)
		if console(c) {
			if pid == 0 {
				before[h] = true
			} else if !before[h] {
				flash = c
			}
		}
		if c == "YouYuUninstallWindow" {
			var owner uint32
			if _, e := windows.GetWindowThreadProcessId(h, &owner); e == nil && owner == pid {
				dialog = h
			}
		}
		return 1
	})
	if err := windows.EnumWindows(enumerate, nil); err != nil {
		t.Fatal(err)
	}
	event := windows.NewCallback(func(_ uintptr, _ uintptr, h windows.HWND, obj uintptr, _ uintptr, _ uintptr, _ uintptr) uintptr {
		if obj == 0 && !before[h] {
			if c := className(h); console(c) {
				flash = c
			}
		}
		return 0
	})
	const eventObjectShow = 0x8002
	hook, _, err := uiUser32.NewProc("SetWinEventHook").Call(eventObjectShow, eventObjectShow, 0, event, 0, 0, 0)
	if hook == 0 {
		t.Fatal("cannot watch console visibility", err)
	}
	defer uiUser32.NewProc("UnhookWinEvent").Call(hook)
	peek := uiUser32.NewProc("PeekMessageW")
	begin := time.Now()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid = uint32(cmd.Process.Pid)
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	var pressed, exited time.Time
	var helper bool
	var scans int
	var held *os.File
	var shell, worker windows.Handle
	var staged string
	var heldClosed bool
	hold := os.Getenv("REAL_CASE")
	inject := mode == "clear" && (hold == "dir" || hold == "helper" || hold == "owner" || hold == "share")
	defer func() {
		if held != nil && !heldClosed {
			held.Close()
		}
		if worker != 0 {
			windows.CloseHandle(worker)
		}
		if shell != 0 {
			windows.CloseHandle(shell)
		}
	}()
	for {
		var msg winMsg
		for {
			ok, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1)
			if ok == 0 {
				break
			}
		}
		if err := windows.EnumWindows(enumerate, nil); err != nil {
			t.Fatal(err)
		}
		scans++
		if dialog != 0 && pressed.IsZero() {
			keys := []uintptr{vkReturn}
			if mode == "keep" {
				keys = []uintptr{vkTab, vkTab, vkTab, vkReturn}
			}
			if mode == "clear" {
				keys = []uintptr{vkTab, vkSpace, vkTab, vkTab, vkReturn}
			}
			pressed = time.Now()
			for _, k := range keys {
				if ok, _, err := procPostMessageW.Call(uintptr(dialog), wmKeyDown, k, 1); ok == 0 {
					t.Fatal("key rejected", err)
				}
			}
		}
		left := staging()
		for _, name := range left {
			if !strings.HasPrefix(name, ".youyu-uninstall-") {
				continue
			}
			stage := filepath.Join(cmd.Dir, name)
			if _, e := os.Lstat(filepath.Join(stage, "cleanup.exe")); e == nil {
				if _, e := os.Lstat(filepath.Join(stage, "YouYu.exe")); e == nil {
					helper = true
					if staged == "" {
						staged = stage
						shell = childOf(t, pid, "cmd.exe")
						if shell != 0 {
							id, _ := windows.GetProcessId(shell)
							worker = childOf(t, id, "cleanup.exe")
						}
						if inject {
							var err error
							if hold == "dir" {
								var h windows.Handle
								h, err = pinCleanupStage(stage)
								if err == nil {
									held = os.NewFile(uintptr(h), stage)
								}
							} else {
								file := "cleanup.exe"
								access := uint32(windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE)
								if hold == "share" || hold == "owner" {
									access |= windows.FILE_SHARE_DELETE
								}
								if hold == "owner" {
									file = "YouYu.exe"
								}
								held, err = openCleanupFile(filepath.Join(stage, file), windows.GENERIC_READ, access)
							}
							if err != nil {
								t.Fatal(err)
							}
						}
					}
				}
			}
		}
		select {
		case err := <-done:
			exited = time.Now()
			if err != nil {
				t.Fatalf("%s GUI exit: %v", mode, err)
			}
			if pressed.IsZero() {
				t.Fatal("no uninstall GUI observed")
			}
		default:
		}
		if !exited.IsZero() {
			if inject && held != nil && !heldClosed && time.Since(exited) >= 100*time.Millisecond {
				recordTail(t, "before-release", staged, shell, worker, exited)
				if e := held.Close(); e != nil {
					t.Fatal(e)
				}
				heldClosed = true
			}
			if time.Since(exited) > 5*time.Second {
				recordTail(t, "5s-limit", staged, shell, worker, exited)
				t.Fatalf("%s cleanup residue %v", mode, left)
			}
			if len(left) == 0 && time.Since(exited) > 150*time.Millisecond {
				if mode != "cancel" {
					// Removing the directory precedes the CMD process exit signal.
					// Require both within the original shared deadline.
					remaining := time.Until(exited.Add(5 * time.Second))
					status, e := windows.WaitForMultipleObjects([]windows.Handle{worker, shell}, true, uint32(max(0, remaining.Milliseconds())))
					if e != nil || status != windows.WAIT_OBJECT_0 || time.Since(exited) > 5*time.Second {
						recordTail(t, "late child", staged, shell, worker, exited)
						t.Fatalf("cleanup wait failed status=%d err=%v", status, e)
					}
					if len(staging()) != 0 {
						t.Fatal("residue returned after shell exit")
					}
					recordTail(t, "clean", staged, shell, worker, exited)
					for _, h := range []windows.Handle{shell, worker} {
						var code uint32
						if h == 0 || windows.GetExitCodeProcess(h, &code) != nil || code != 0 {
							t.Fatalf("uninstaller child exit: %d", code)
						}
					}
				}
				if inject && !heldClosed {
					t.Fatal("missed injection")
				}
				break
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Logf("%s shown=%s action-to-exit=%s staged-pair=%t console=%q scans=%d", mode, pressed.Sub(begin), exited.Sub(pressed), helper, flash, scans)
	if flash != "" || helper != (mode != "cancel") {
		t.Fatal(fmt.Errorf("unexpected GUI self-removal state %s", mode))
	}
}

func CheckRunning(w windowsLocation) error {
	if !w.hasRunningApp() {
		return errors.New("no running app")
	}
	return nil
}
func recordTail(t *testing.T, label, stage string, cmd, worker windows.Handle, exited time.Time) {
	var files []string
	entries, err := os.ReadDir(stage)
	if os.IsNotExist(err) {
		files = append(files, "<absent>")
	} else if err != nil {
		t.Fatal(err)
	} else {
		for _, f := range entries {
			files = append(files, f.Name())
		}
	}
	code := func(h windows.Handle) string {
		if h == 0 {
			return "no handle"
		}
		var c uint32
		if e := windows.GetExitCodeProcess(h, &c); e != nil {
			t.Fatal(e)
		}
		var birth, exit, k, u windows.Filetime
		if e := windows.GetProcessTimes(h, &birth, &exit, &k, &u); e != nil {
			t.Fatal(e)
		}
		if exit == (windows.Filetime{}) {
			return fmt.Sprintf("%d:live", c)
		}
		return fmt.Sprintf("%d:exit%+dms", c, time.Unix(0, exit.Nanoseconds()).Sub(exited).Milliseconds())
	}
	t.Logf("REAL %s at=%s after observed parent exit, helper=%s cmd=%s files=%v", label, time.Since(exited), code(worker), code(cmd), files)
}
func childOf(t *testing.T, pid uint32, name string) windows.Handle {
	snap, e := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if e != nil {
		t.Fatal(e)
	}
	defer windows.CloseHandle(snap)
	var proc windows.ProcessEntry32
	proc.Size = uint32(unsafe.Sizeof(proc))
	for e = windows.Process32First(snap, &proc); e == nil; e = windows.Process32Next(snap, &proc) {
		if proc.ParentProcessID == pid && strings.EqualFold(windows.UTF16ToString(proc.ExeFile[:]), name) {
			h, e := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, proc.ProcessID)
			if e != nil {
				t.Fatal(e)
			}
			return h
		}
	}
	return 0
}
