package install

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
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
func TestLegacyResidue(t *testing.T) {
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
	variant := os.Getenv("ROUTE")
	if variant != "full" && variant != "delta" {
		t.Fatal(variant)
	}
	fixture := func(version string) string { return filepath.Join(src, "YouYu-"+version+"-x64.exe") }
	image := func(version string) []byte { b, e := os.ReadFile(fixture(version)); must(e); return b }
	read := func(path string) []byte { b, e := os.ReadFile(path); must(e); return b }
	digest := func(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
	extract := func(path, version string) []byte {
		must(os.Mkdir(path, 0700))
		raw := image(version)
		body, e := bundle.WindowsFrame(raw)
		must(e)
		if version == "2.4.9" {
			marker := []byte{31, 139, 8, 0, 0, 0, 0, 0, 2, 255}
			if bytes.Count(raw, marker) != 1 {
				t.Fatal("gzip frame")
			}
			pos := bytes.Index(raw, marker)
			body = raw[pos : pos+30591180]
		}
		must(bundle.Extract(t.Context(), bytes.NewReader(body), path, bundle.Windows, version))
		_, e = bundle.Inspect(path, bundle.Windows, version)
		must(e)
		b := read(filepath.Join(path, "YouYu.exe"))
		t.Log("ENTRY", version, len(b), digest(b))
		return b
	}
	profile, e := os.MkdirTemp(temp, "yy-legacy-")
	must(e)
	for _, name := range []string{"TEMP", "TMP", "APPDATA", "LOCALAPPDATA", "XDG_RUNTIME_DIR"} {
		t.Setenv(name, profile)
	}
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", filepath.Join(profile, "browser"))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	installOld := func() []byte {
		checkEmpty()
		b := extract(w.dir, "2.4.10")
		must(w.register("2.4.10"))
		return b
	}
	old := installOld()
	uninstall := func(mode string, stages func() []string) {
		c, stop := context.WithTimeout(ctx, 35*time.Second)
		defer stop()
		cmd := exec.CommandContext(c, w.exe(), UninstallArgument)
		cmd.Dir = parent
		driveRealUninstall(t, cmd, mode, stages)
		checkEmpty()
	}
	uninstall("clear", staging)
	original := filepath.Join(parent, staging()[0])
	originalFile := original
	if os.Getenv("REAL_CASE") == "helper" {
		originalFile = filepath.Join(original, "cleanup.exe")
		if !bytes.Equal(read(originalFile), old) {
			t.Fatal("wrong historical residue")
		}
	} else if list, e := os.ReadDir(original); e != nil || len(list) != 0 {
		t.Fatal("expected empty old stage", list, e)
	}
	// Restore the old application and registration without triggering another installer sweep.
	if !bytes.Equal(installOld(), old) {
		t.Fatal("source changed")
	}
	recent := extract(filepath.Join(src, "new-app"), "2.4.11")
	early := extract(filepath.Join(src, "earlier-app"), "2.4.9")
	t.Run("isolated-policy", func(t *testing.T) { testHistoricalPolicy(t, early, old, recent) })
	paths := map[string]string{}
	contents := map[string]string{}
	var labels []string
	add := func(key, path string, b []byte) {
		labels = append(labels, key)
		paths[key] = path
		if b != nil {
			contents[key] = digest(b)
		}
	}
	add("real", originalFile, nil)
	if originalFile != original {
		contents["real"] = digest(old)
	}
	canary := []byte("handwritten-synthetic-only-字节")
	newDir := func() string { dir, e := newCleanupStage(parent); must(e); return dir }
	put := func(key, dir, name string, b []byte) string {
		p := filepath.Join(dir, name)
		must(os.MkdirAll(filepath.Dir(p), 0700))
		must(os.WriteFile(p, b, 0600))
		add(key, p, b)
		return p
	}
	add("empty", newDir(), nil)
	decimal := filepath.Join(parent, cleanupPrefix+"3628401952")
	must(os.Mkdir(decimal, 0700))
	add("decimal", decimal, nil)
	put("helper9", newDir(), "cleanup.exe", early)
	put("helper10", newDir(), "cleanup.exe", old)
	put("helper11", newDir(), "cleanup.exe", recent)
	put("tmp11", newDir(), "cleanup.tmp", recent)
	put("original10", newDir(), "YouYu.exe", old)
	put("unknown", newDir(), "cleanup.exe", canary)
	mixed := newDir()
	put("mixed", mixed, "cleanup.exe", recent)
	put("notes", mixed, "notes.txt", canary)
	put("saved", newDir(), "files/notes.txt", canary)
	put("other", filepath.Join(parent, ".youyu-personal"), "diary.txt", canary)
	put("prev", filepath.Join(parent, ".YouYu.previous"), "notes.txt", canary)
	put("legacy", filepath.Join(parent, ".YouYu-legacy-123"), "notes.txt", canary)
	tmp := filepath.Join(profile, "YouYu-update-personal")
	put("temp", tmp, "notes.txt", canary)
	past := time.Now().Add(-time.Hour)
	must(os.Chtimes(tmp, past, past))
	put("profile", filepath.Join(profile, "YouYu", "v2"), "personal-note.txt", canary)
	sameVolume, e := os.MkdirTemp(parent, "probe-")
	must(e)
	link := put("outside", sameVolume, "outside.exe", recent)
	hard := filepath.Join(newDir(), "cleanup.exe")
	must(os.Link(link, hard))
	add("hard", hard, recent)
	ads := put("baseADS", newDir(), "cleanup.exe", recent)
	must(os.WriteFile(ads+":personal", canary, 0600))
	add("fileADS", ads+":personal", canary)
	stream := newDir() + ":personal"
	must(os.WriteFile(stream, canary, 0600))
	add("dirADS", stream, canary)
	locked := put("locked", newDir(), "cleanup.exe", recent)
	held, e := openCleanupFile(locked, windows.GENERIC_READ, windows.FILE_SHARE_READ)
	must(e)
	check := func(stage string) string {
		var lost, kept []string
		for _, name := range labels {
			file := paths[name]
			if want, ok := contents[name]; ok {
				b, err := os.ReadFile(file)
				if os.IsNotExist(err) {
					lost = append(lost, name)
					continue
				}
				must(err)
				if digest(b) != want {
					t.Fatal("content changed", name)
				}
			} else {
				_, err := os.Stat(file)
				if os.IsNotExist(err) {
					lost = append(lost, name)
					continue
				}
				must(err)
			}
			kept = append(kept, name)
		}
		t.Logf("OBS %s %s gone=%v kept=%v", variant, stage, lost, kept)
		return strings.Join(lost, ",")
	}
	if check("before") != "" {
		t.Fatal("missing fixture")
	}
	wait := func(what string, limit time.Duration, ok func() bool) {
		until := time.Now().Add(limit)
		for !ok() {
			if time.Now().After(until) {
				t.Fatal("timeout", what)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	stopApp := func() {
		must(quitInstalledApp(ctx, w.exe()))
		wait("idle", 5*time.Second, func() bool { return w.idle() == nil })
	}
	if variant == "full" {
		setup := exec.CommandContext(ctx, fixture("2.4.11"))
		setup.Dir = parent
		setup.Stderr = os.Stderr
		must(setup.Start())
		var dialog windows.HWND
		cb := windows.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
			var pid uint32
			if _, e := windows.GetWindowThreadProcessId(h, &pid); e == nil && pid == uint32(setup.Process.Pid) && windows.IsWindowVisible(h) {
				var b [64]uint16
				uiUser32.NewProc("GetClassNameW").Call(uintptr(h), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
				if windows.UTF16ToString(b[:]) == "YouYuSetupWindow" {
					dialog = h
				}
			}
			return 1
		})
		wait("setup dialog", 20*time.Second, func() bool { must(windows.EnumWindows(cb, nil)); return dialog != 0 })
		if ok, _, e := procPostMessageW.Call(uintptr(dialog), wmKeyDown, vkReturn, 1); ok == 0 {
			t.Fatal(e)
		}
		done := make(chan error, 1)
		go func() { done <- setup.Wait() }()
		select {
		case e := <-done:
			must(e)
		case <-time.After(50 * time.Second):
			t.Fatal("setup stalled")
		}
		t.Log("FULL 2.4.11 unmodified GUI installer exited successfully")
	} else {
		runner := exec.CommandContext(ctx, "node", filepath.Join(src, "update.mjs"), w.exe())
		if endpoint := os.Getenv("ENDPOINT"); endpoint == "accessible" || endpoint == "native" {
			runner = exec.CommandContext(ctx, filepath.Join(src, "Observe.exe"), w.exe())
		}
		runner.Dir = parent
		runner.Stderr = os.Stderr
		runner.Stdout = os.Stdout
		must(runner.Start())
		done := make(chan error, 1)
		go func() { done <- runner.Wait() }()
		seen := false
		for !seen {
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
				done = nil
			default:
			}
			if ctx.Err() != nil || done == nil {
				t.Fatal("could not observe native content worker")
			}
			list, _ := filepath.Glob(filepath.Join(profile, "YouYu-update-*", "YouYu-2.4.11-x64.exe"))
			for _, file := range list {
				info, e := os.Stat(file)
				if e != nil || info.Size() != int64(len(old)) {
					continue
				}
				if b, e := os.ReadFile(file); e == nil && bytes.Equal(b, old) {
					t.Log("DELTA worker byte-identical to installed 2.4.10", digest(b))
					seen = true
					break
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		must(<-done)
		wait("new version", 45*time.Second, func() bool {
			meta, e := bundle.ReadProduct(w.dir, bundle.Windows)
			return e == nil && meta.Version == "2.4.11" && w.hasRunningApp()
		})
		wait("old installer finished", 30*time.Second, func() bool {
			list, e := filepath.Glob(filepath.Join(profile, "YouYu-update-*", "YouYu-2.4.11-x64.exe"))
			return e == nil && len(list) == 0
		})
	}
	if !bytes.Equal(read(w.exe()), recent) || !w.hasRunningApp() {
		t.Fatal("no new live GUI")
	}
	check("upgrade")
	must(held.Close())
	stopApp()
	before := check("stopped")
	ordinary := exec.CommandContext(ctx, w.exe())
	ordinary.Dir = parent
	ordinary.Stderr = os.Stderr
	must(ordinary.Start())
	win := closeTarget{pid: uint32(ordinary.Process.Pid)}
	wait("first visible main window", launchTimeout, func() bool {
		must(windows.EnumWindows(findTestWindow, unsafe.Pointer(&win)))
		return win.window != 0
	})
	time.Sleep(time.Second)
	check("live-restart")
	stopApp()
	must(ordinary.Wait())
	if check("restart") != before {
		t.Fatal("unexpected change on ordinary launch")
	}
	prior := map[string]bool{}
	for _, entry := range staging() {
		prior[entry] = true
	}
	fresh := func() []string {
		var r []string
		for _, entry := range staging() {
			if !prior[entry] {
				r = append(r, entry)
			}
		}
		return r
	}
	caseLabel := os.Getenv("REAL_CASE")
	t.Setenv("REAL_CASE", "")
	uninstall("keep", fresh)
	check("uninstall")
	if variant == "full" {
		start := time.Now()
		historicalFixture(parent, original)
		if _, err := os.Lstat(original); !os.IsNotExist(err) {
			t.Fatal("real old residue not removed", err)
		}
		t.Log("EXPERIMENT original 2.4.10 residue gone", caseLabel, time.Since(start))
		for _, name := range []string{"decimal", "helper9", "helper10", "original10", "hard", "unknown", "mixed", "saved"} {
			dir := filepath.Dir(paths[name])
			if name == "decimal" {
				dir = paths[name]
			}
			if name == "saved" {
				dir = filepath.Dir(dir)
			}
			historicalFixture(parent, dir)
		}
		check("policy")
		for _, key := range []string{"decimal", "helper9", "helper10"} {
			if _, e := os.Lstat(paths[key]); !os.IsNotExist(e) {
				t.Fatal("unremoved old sample", key)
			}
		}
		for _, key := range []string{"original10", "hard", "unknown", "mixed", "notes", "saved"} {
			if digest(read(paths[key])) != contents[key] {
				t.Fatal("unexpected removal", key)
			}
		}
	}
	for _, key := range []string{"profile", "outside"} {
		if digest(read(paths[key])) != contents[key] {
			t.Fatal("out of scope", key)
		}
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
				if shell == 0 || worker == 0 {
					t.Fatal("missed old worker handles")
				}
				status, e := windows.WaitForMultipleObjects([]windows.Handle{worker, shell}, true, 3500)
				if e != nil || status != windows.WAIT_OBJECT_0 {
					t.Fatal("old helper wait", status, e)
				}

				recordTail(t, "before-release", staged, shell, worker, exited)
				if e := held.Close(); e != nil {
					t.Fatal(e)
				}
				heldClosed = true
				time.Sleep(150 * time.Millisecond)
				recordTail(t, "historical-residue", staged, shell, worker, exited)
				if len(staging()) != 1 || flash != "" || !helper {
					t.Fatal("missing original residue")
				}
				return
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
