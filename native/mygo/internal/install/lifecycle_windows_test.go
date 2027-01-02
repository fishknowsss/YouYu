package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"github.com/fishknowsss/YouYu/native/mygo/internal/winapi"
	"golang.org/x/sys/windows"
)

// Uses the unmodified GUI executable and an isolated shell link, registry key,
// user profile, app tree and WebView2 directory. Never install to known folders.
func TestWindowsInstallLifecycle(t *testing.T) {
	for _, mode := range []string{"native", "webview"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("YOUYU_NATIVE_UI", "0")
			if mode == "native" {
				if err := os.Unsetenv("YOUYU_NATIVE_UI"); err != nil {
					t.Fatal(err)
				}
			}
			if os.Getenv("YOUYU_PREVIOUS_VERSION") != "" {
				t.Run("same", func(t *testing.T) { windowsLifecycle(t, "") })
				t.Run("upgrade", func(t *testing.T) { windowsLifecycle(t, os.Getenv("YOUYU_PREVIOUS_VERSION")) })
				return
			}
			windowsLifecycle(t, "")
		})
	}
}

func windowsLifecycle(t *testing.T, previous string) {
	source := os.Getenv("YOUYU_TEST_APP_DIR")
	if source == "" {
		t.Skip("run npm run test:install after a native build")
	}
	w := tempLocation(t)
	profile, err := os.MkdirTemp("", "yi-")
	if err != nil {
		t.Fatal(err)
	}
	var browser windows.Handle
	var keepProfile bool
	t.Cleanup(func() {
		if browser != 0 {
			defer windows.CloseHandle(browser)
		}
		if keepProfile {
			return
		}
		// A timed-out browser can still be writing its profile. Spend the
		// existing cleanup budget waiting for it before removing any files.
		// This cannot turn a failed shutdown into a pass.
		until := time.Now().Add(5 * time.Second)
		if browser != 0 {
			wait := uint32(max(0, time.Until(until).Milliseconds()))
			if status, e := windows.WaitForSingleObject(browser, wait); e != nil || status != windows.WAIT_OBJECT_0 {
				t.Errorf("WebView2 still active during cleanup, kept isolated profile (status=%d err=%v)", status, e)
				return
			}
		}
		// Setenv cleanups may already have restored the parent environment.
		// Never inspect an ambient profile or remove one still owned by a child.
		if e := checkWebViewOwners(filepath.Join(profile, "YouYu", ".webview-sessions"), "", until); e != nil {
			t.Errorf("kept isolated profile after failed shutdown: %v", e)
			return
		}
		for {
			if err := os.RemoveAll(profile); err == nil {
				return
			}
			if time.Now().After(until) {
				t.Error("WebView profile remained locked")
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	for _, key := range []string{"APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "XDG_RUNTIME_DIR"} {
		t.Setenv(key, profile)
	}
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", filepath.Join(profile, "web"))
	legacy := filepath.Join(profile, "YouYu")
	if err = os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	prefs := filepath.Join(legacy, "pet-position.json")
	original := []byte(`{"Hidden":true,"X":30,"Y":60}`)
	if err = os.WriteFile(prefs, original, 0600); err != nil {
		t.Fatal(err)
	}
	meta, err := bundle.Inventory(source, bundle.Windows)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	var payload []byte
	if setup := os.Getenv("YOUYU_TEST_SETUP"); setup != "" {
		image, err := os.ReadFile(setup)
		if err != nil {
			t.Fatal(err)
		}
		frame, err := bundle.WindowsFrame(image)
		if err != nil || len(frame) == 0 {
			t.Fatal("missing or duplicate Windows payload", err)
		}
		payload = frame
		raw, found, err := bundle.WindowsPayload(image)
		if err != nil || !found {
			t.Fatal("damaged installer payload", err)
		}
		if err = bundle.InstalledTar(source, bundle.Windows, meta.Version, &archive); err != nil || !bytes.Equal(raw, archive.Bytes()) {
			t.Fatal("embedded content differs from the verified build", err)
		}
		t.Logf("using %d embedded bytes of %d-byte installer", len(payload), len(image))
	} else {
		if err = bundle.Pack(source, bundle.Windows, meta.Version, &archive); err != nil {
			t.Fatal(err)
		}
		payload = archive.Bytes()
	}
	reader := func() *bytes.Reader { return bytes.NewReader(payload) }
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	plan := Plan{Target: bundle.Windows, Destination: w.dir, Version: meta.Version, Register: w.register, Prepared: w.idle}
	var installedProcess *Pending
	var quitPosted bool
	var started, mounted time.Time
	plan.Activate = func(ctx context.Context, entry, version string) error {
		cmd := exec.Command(entry, AcceptArgument)
		cmd.Dir = filepath.Dir(entry)
		trace, e := os.CreateTemp(profile, "install-phase-")
		if e != nil {
			return e
		}
		defer trace.Close()
		cmd.Stderr = trace
		started = time.Now()
		launch, stop := context.WithTimeout(ctx, launchTimeout)
		process, e := Start(launch, cmd, "ready "+version)
		stop()
		if e != nil {
			phase := "before-window-probe"
			if _, err := os.Stat(filepath.Join(legacy, "v2", "migration.json")); err != nil {
				phase = "before-migration"
			} else if _, err := os.Stat(filepath.Join(legacy, "WebView2")); err != nil {
				phase = "before-webview-profile"
			}
			var buf [4096]byte
			n, _ := trace.ReadAt(buf[:], 0)
			for _, line := range strings.Split(string(buf[:n]), "\n") {
				_, value, ok := strings.Cut(strings.TrimSpace(line), "youyu-install-phase=")
				if ok {
					switch value {
					case "unreachable", "loading", "snapshot", "painting", "ready", "error":
						phase = value
					}
				}
			}
			return fmt.Errorf("installed GUI handshake after %s (phase=%s): %w", time.Since(started), phase, e)
		}
		mounted = time.Now()
		// The fixture keeps the child for the shutdown check. A late handshake
		// must still fail even if the overall lifecycle budget has time left.
		if elapsed := mounted.Sub(started); elapsed > launchTimeout {
			t.Errorf("installed GUI took %s to acknowledge startup, installer limit %s", elapsed, launchTimeout)
		}
		if _, err := os.Stat(filepath.Join(legacy, "v2", "pet-position.json")); err != nil {
			process.Abort()
			return err
		}
		if e = process.Commit(); e != nil {
			return e
		}
		installedProcess = process
		t.Logf("unmodified Windows GUI reported a mounted main window in %d ms", mounted.Sub(started).Milliseconds())
		second := exec.CommandContext(ctx, entry)
		second.Dir = cmd.Dir
		if err := second.Run(); err != nil {
			return fmt.Errorf("installed single-instance activation: %w", err)
		}
		return nil
	}
	defer func() {
		if installedProcess != nil {
			// Never interrupt an in-progress shutdown after a failed 5 s
			// assertion. The fixture may still be saving its browser profile.
			if !quitPosted {
				_ = quitInstalledApp(ctx, installedProcess.cmd.Path)
			}
			select {
			case <-installedProcess.done:
				keepProfile = browser == 0 && CheckWebViewIdle() != nil
			case <-ctx.Done():
				keepProfile = true
				t.Error("installed GUI still active during cleanup")
			}
		}
	}()
	installAndExit := func(input io.Reader) {
		t.Helper()
		quitPosted = false
		begin := time.Now()
		if err = plan.Apply(ctx, input); err != nil {
			t.Fatalf("install after %s: %v", time.Since(begin), err)
		}
		if installed, e := w.ownsRegistration(); !installed || e != nil {
			t.Fatal("no matching uninstall entry", e)
		}
		if _, e := os.Stat(filepath.Join(legacy, "v2", "migration.json")); e != nil {
			t.Fatal("profile not imported")
		}
		if _, e := os.Stat(filepath.Join(legacy, "v2", "cloud")); !errors.Is(e, os.ErrNotExist) {
			t.Fatal("unexpected cloud state")
		}
		if err = w.idle(); err == nil {
			t.Fatal("uninstall allowed while app running")
		}
		// A user running setup while the previous version is still open must
		// leave the running image intact and report the conflict.
		if err = w.apply(reader(), meta.Version, false, new(bool)); err == nil || err.Error() != "请先从托盘退出 YouYu" {
			t.Fatal("concurrent setup", err)
		}
		// Published versions before 2.6.0 always launched a WebView.
		wantBrowser := os.Getenv("YOUYU_NATIVE_UI") == "0" || bundle.Newer("2.6.0", meta.Version)
		if err = exitInstalledWindow(t, installedProcess.cmd, started, mounted, wantBrowser, &browser, &quitPosted); err != nil {
			t.Fatal(err)
		}
		select {
		case e := <-installedProcess.done:
			installedProcess = nil
			if e != nil {
				t.Fatal(e)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		dir, e := webViewOwners()
		if e != nil {
			t.Fatal(e)
		}
		if entries, e := os.ReadDir(dir); e != nil || len(entries) != 0 {
			t.Fatalf("installed GUI left %d ownership records before idle check: %v", len(entries), e)
		}
		if err := CheckWebViewIdle(); err != nil {
			t.Fatal("browser profile not released", err)
		}
		if browser != 0 {
			windows.CloseHandle(browser)
			browser = 0
		}
	}
	// Path-based Stat on Windows can defer looking up the file ID until
	// SameFile, which would compare the replacement with itself.
	imageInfo := func() os.FileInfo {
		t.Helper()
		f, e := os.Open(w.exe())
		if e != nil {
			t.Fatal(e)
		}
		info, e := f.Stat()
		if closeErr := f.Close(); e != nil || closeErr != nil {
			t.Fatal(e, closeErr)
		}
		return info
	}
	if previous != "" {
		if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || previous == meta.Version {
			t.Fatal("requires isolated previous release")
		}
		prior, err := os.ReadFile(os.Getenv("YOUYU_PREVIOUS_BUNDLE"))
		if err != nil {
			t.Fatal(err)
		}
		frame, err := bundle.WindowsFrame(prior)
		if err != nil || len(frame) == 0 {
			t.Fatal("previous installer payload", err)
		}
		next := meta.Version
		meta.Version, plan.Version = previous, previous
		installAndExit(bytes.NewReader(frame))
		if _, err := bundle.Inspect(w.dir, bundle.Windows, previous); err != nil {
			t.Fatal(err)
		}
		meta.Version, plan.Version = next, next
	} else {
		installAndExit(reader())
	}
	first := imageInfo()
	// An in-place replacement must commit only after the GUI mounts. Both
	// passes use the same payload unless testing a public upgrade.
	installAndExit(reader())
	if _, err = os.Stat(filepath.Join(filepath.Dir(w.dir), ".YouYu.previous")); !os.IsNotExist(err) {
		t.Fatal("backup retained after successful replacement", err)
	}
	// Pin the old executable's file identity so a second extraction cannot
	// masquerade as a successful rollback.
	replaced := imageInfo()
	if previous != "" {
		if _, err := bundle.Inspect(w.dir, bundle.Windows, meta.Version); err != nil {
			t.Fatal(err)
		}
	}
	if os.SameFile(first, replaced) {
		t.Fatal("installation did not replace the original executable")
	}
	t.Log("in-place replacement committed and released its predecessor")
	raw, fixture := prepareContentFixture(t, w, source, meta)
	plan.Content = &fixture.Content
	installAndExit(raw)
	plan.Content = nil
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	prior := imageInfo()
	if os.SameFile(replaced, prior) {
		t.Fatal("content update retained old executable")
	}
	t.Log("direct content replacement committed after the GUI mounted")
	bad := filepath.Join(profile, "not-a-directory")
	if err = os.WriteFile(bad, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("APPDATA", bad)
	plan.Activate = Launch
	if err = plan.Apply(ctx, reader()); err == nil || err.Error() != "新版未完成启动" {
		t.Fatal("unusable profile acknowledged", err)
	}
	current, err := os.Stat(w.exe())
	if err != nil || !os.SameFile(prior, current) {
		t.Fatal("original image not restored", err)
	}
	if got, e := os.ReadFile(prefs); e != nil || !bytes.Equal(got, original) {
		t.Fatal("legacy changes", e)
	}
	t.Log("failed GUI launch restored original Windows file identity and shell registration")
	// Real Windows installs often contain shell metadata, WebView2 artifacts, or a
	// partially cleaned .previous directory from an earlier update. Updates and uninstall
	// must tolerate those instead of blocking the user.
	if err = os.WriteFile(filepath.Join(w.dir, "desktop.ini"), []byte("[.ShellClassInfo]\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stalePrev := filepath.Join(filepath.Dir(w.dir), ".YouYu.previous")
	if err = os.MkdirAll(stalePrev, 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(stalePrev, "partial.tmp"), []byte("stale"), 0600); err != nil {
		t.Fatal(err)
	}
	// Use this test process as the mapped image in the isolated tree. Only
	// the final prompt and real auto-start key are outside this fixture.
	image, e := os.ReadFile(os.Args[0])
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(w.exe(), image, 0700); e != nil {
		t.Fatal(e)
	}
	guard, err := BeginWebViewSession(false)
	if err != nil {
		t.Fatal(err)
	}
	checkWindowsUpdate(t, ctx, w, image, payload, meta.Version, true)
	if err := guard.Finish(time.Now()); err != nil {
		t.Fatal(err)
	}
	checkWindowsUpdate(t, ctx, w, image, payload, meta.Version, false)
	raw, fixture = prepareContentFixture(t, w, source, meta)
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	runWindowsTransfer(t, ctx, w, fixture.From, false, fixture)
	t.Log("content update handed off a read-only archive, released it before shutdown and rolled back")
	// The test created partial.tmp. Verify it survived every failed update,
	// then reclaim just that fixture before the unchanged zero-residue check.
	saved := preservedFile(t, filepath.Dir(w.dir), ".YouYu.previous", "partial.tmp")
	if b, e := os.ReadFile(saved); e != nil || string(b) != "stale" {
		t.Fatal("partial backup was changed", e)
	}
	for _, path := range []string{saved, filepath.Dir(saved), filepath.Dir(filepath.Dir(saved))} {
		if e := os.Remove(path); e != nil {
			t.Fatal(e)
		}
	}
	t.Setenv("APPDATA", profile)
	remove := exec.CommandContext(ctx, w.exe(), "-test.run=^TestRemoveFixture$")
	remove.Dir = filepath.Dir(w.dir)
	remove.Env = append(os.Environ(), "YOUYU_REMOVE_FIXTURE_KEY="+w.key)
	removeStarted := time.Now()
	if out, e := remove.CombinedOutput(); e != nil {
		t.Fatalf("uninstall after %v: %s %v", time.Since(removeStarted), out, e)
	}
	t.Logf("uninstaller exited after %v, checking staged file removal", time.Since(removeStarted))
	if _, e = os.Stat(w.dir); !os.IsNotExist(e) {
		t.Error("application directory left behind", e)
	}
	if _, e = os.Stat(w.link); !os.IsNotExist(e) {
		t.Error("shortcut left behind", e)
	}
	if ok, e := w.ownsRegistration(); e != nil || ok {
		t.Error("uninstall record left behind", e)
	}
	if got, e := os.ReadFile(prefs); e != nil || !bytes.Equal(got, original) {
		t.Fatal("uninstall touched profile", e)
	}
	until := time.Now().Add(5 * time.Second)
	for {
		files, e := os.ReadDir(filepath.Dir(w.dir))
		if e != nil {
			t.Fatal(e)
		}
		if len(files) == 0 {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("uninstaller did not clean staging: %v", stagingSummary(filepath.Dir(w.dir), files))
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Log("uninstalled all registered app files and kept the profile")
}

func stagingSummary(root string, entries []os.DirEntry) []string {
	var summary []string
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), cleanupPrefix) || !e.IsDir() {
			summary = append(summary, "other")
			continue
		}
		dir := filepath.Join(root, e.Name())
		if st, err := os.Lstat(dir); err != nil || isReparsePoint(dir, st) {
			summary = append(summary, "invalid-stage")
			continue
		}
		children, err := os.ReadDir(dir)
		if err != nil {
			summary = append(summary, "unreadable-stage")
			continue
		}
		if len(children) == 0 {
			summary = append(summary, "empty-stage")
		}
		for _, child := range children {
			switch child.Name() {
			case "cleanup.exe", retiredHelper, "YouYu.exe", "files":
				summary = append(summary, child.Name())
			default:
				summary = append(summary, "other-in-stage")
			}
		}
	}
	return summary
}

func TestRemoveFixture(t *testing.T) {
	key := os.Getenv("YOUYU_REMOVE_FIXTURE_KEY")
	if key == "" {
		t.Skip("only in isolated replacement process")
	}
	path, e := os.Executable()
	if e != nil || !strings.HasPrefix(key, "Software\\YouYu-Install-Test-") || filepath.Base(path) != "YouYu.exe" || !strings.Contains(path, "TestWindowsInstallLifecycle") {
		t.Fatal("unexpected fixture location")
	}
	w := windowsLocation{dir: filepath.Dir(path), link: filepath.Join(filepath.Dir(filepath.Dir(path)), "快捷方式.lnk"), key: key}
	if err := w.remove(); err != nil {
		t.Fatal(err)
	}
}

// Close only windows belonging to the installed application in this test.
type closeTarget struct {
	pid    uint32
	window windows.HWND
}

var findTestWindow = windows.NewCallback(func(hwnd windows.HWND, target *closeTarget) uintptr {
	var owner uint32
	if _, err := windows.GetWindowThreadProcessId(hwnd, &owner); err == nil && owner == target.pid && windows.IsWindowVisible(hwnd) {
		var r struct{ left, top, right, bottom int32 }
		rect := windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowRect")
		if ok, _, _ := rect.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&r))); ok != 0 && r.right-r.left >= 300 && r.bottom-r.top >= 330 {
			target.window = hwnd
		}
	}
	return 1
})

func quitInstalledApp(ctx context.Context, entry string) error {
	cmd := exec.CommandContext(ctx, entry, QuitArgument)
	cmd.Dir = parentWorkDirForExe(entry)
	return cmd.Run()
}

func exitInstalledWindow(t *testing.T, app *exec.Cmd, started, mounted time.Time, wantBrowser bool, browser *windows.Handle, quitPosted *bool) error {
	t.Helper()
	pid := uint32(app.Process.Pid)
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)
	var item windows.ProcessEntry32
	item.Size = uint32(unsafe.Sizeof(item))
	for err = windows.Process32First(snap, &item); err == nil; err = windows.Process32Next(snap, &item) {
		if item.ParentProcessID != pid || !strings.EqualFold(windows.UTF16ToString(item.ExeFile[:]), "msedgewebview2.exe") {
			continue
		}
		break
	}
	if err != nil && !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return err
	}
	if (err == nil) != wantBrowser {
		return fmt.Errorf("installed WebView2 child present=%t, want %t", err == nil, wantBrowser)
	}
	var h windows.Handle
	if wantBrowser {
		h, err = windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, item.ProcessID)
		if err != nil {
			return err
		}
		*browser = h // owned by profile cleanup, even on timeout
	}
	host, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	var diagnoseLateExit bool
	defer func() {
		if !diagnoseLateExit {
			windows.CloseHandle(host)
		}
	}()
	if wantBrowser {
		if err := probeBusyBrowser(t, host, pid); err != nil {
			return err
		}
	}
	target := closeTarget{pid: pid}
	for until := time.Now().Add(2 * time.Second); target.window == 0 && time.Now().Before(until); {
		if err = winapi.EnumWindows(findTestWindow, &target); err != nil {
			return err
		}
		if target.window == 0 {
			time.Sleep(15 * time.Millisecond)
		}
	}
	if target.window == 0 {
		return errors.New("window not visible after ready signal")
	}
	var activePID uint32
	thread, err := windows.GetWindowThreadProcessId(target.window, &activePID)
	if err != nil || thread == 0 || activePID != pid {
		return errors.New("missing UI thread")
	}
	closed := time.Now()
	deadline := closed.Add(5 * time.Second)
	post := windows.NewLazySystemDLL("user32.dll").NewProc("PostMessageW")
	if ok, _, e := post.Call(uintptr(target.window), 0x10, 0, 0); ok == 0 {
		return e
	}
	// Ensure the installed application exits normally before another
	// version replaces it. The tray-only hibernation test runs separately.
	until := time.Now().Add(2 * time.Second)
	isWindow := windows.NewLazySystemDLL("user32.dll").NewProc("IsWindow")
	for {
		alive, _, _ := isWindow.Call(uintptr(target.window))
		if alive == 0 {
			break
		}
		if time.Now().After(until) {
			return errors.New("main window did not release")
		}
		time.Sleep(20 * time.Millisecond)
	}
	destroyed := time.Now()
	// The user-facing setup path acknowledges the request and runs the
	// normal service and window shutdown hooks. Keep WM_CLOSE's deadline.
	ctx, cancel := context.WithDeadline(t.Context(), deadline)
	defer cancel()
	if err := quitInstalledApp(ctx, app.Path); err != nil {
		return fmt.Errorf("installed shutdown request after %v: %w", time.Since(closed), err)
	}
	*quitPosted = true
	acknowledged := time.Now()
	remaining := uint32(max(0, time.Until(deadline).Milliseconds()))
	if !wantBrowser {
		status, e := windows.WaitForSingleObject(host, remaining)
		elapsed := time.Since(closed)
		if e != nil || status != windows.WAIT_OBJECT_0 || elapsed > 5*time.Second {
			return fmt.Errorf("installed native shutdown status=%d err=%v elapsed=%s", status, e, elapsed)
		}
		t.Logf("native launch to mount=%dms, close to destruction=%dms, close to exit=%dms",
			mounted.Sub(started).Milliseconds(), destroyed.Sub(closed).Milliseconds(), elapsed.Milliseconds())
		return nil
	}
	status, e := windows.WaitForMultipleObjects([]windows.Handle{host, h}, true, remaining)
	elapsed := time.Since(closed)
	// Read the existing browser handle only after the timed wait. Do not
	// poll the process tree or defer WM_CLOSE to collect diagnostics.
	var creation, browserExit, guiExit, kernel, user windows.Filetime
	browserErr := windows.GetProcessTimes(h, &creation, &browserExit, &kernel, &user)
	if browserErr == nil {
		created := time.Unix(0, creation.Nanoseconds())
		t.Logf("launch to WebView2 creation=%dms, creation to mount=%dms, close to window destruction=%dms",
			created.Sub(started).Milliseconds(), mounted.Sub(created).Milliseconds(), destroyed.Sub(closed).Milliseconds())
	}
	hostErr := windows.GetProcessTimes(host, &creation, &guiExit, &kernel, &user)
	if hostErr == nil && guiExit != (windows.Filetime{}) {
		t.Logf("close to GUI exit=%dms", time.Unix(0, guiExit.Nanoseconds()).Sub(closed).Milliseconds())
	}
	if browserErr == nil && browserExit != (windows.Filetime{}) {
		t.Logf("close to WebView2 exit=%dms", time.Unix(0, browserExit.Nanoseconds()).Sub(closed).Milliseconds())
	}
	if e != nil || status != windows.WAIT_OBJECT_0 || elapsed > 5*time.Second {
		appState, _ := windows.WaitForSingleObject(host, 0)
		browserState, _ := windows.WaitForSingleObject(h, 0)
		nodes, snapshotErr := snapshotProcessNodes()
		t.Logf("shutdown acknowledgement=%s host=%d browser=%d live WebView2 descendants=%v snapshot=%v", acknowledged.Sub(closed), pid, item.ProcessID, collectDescendantPIDs(pid, 0, nodes, isWebViewExeName), snapshotErr)
		// Record natural exit times after the existing cleanup wait. The
		// assertion below always fails even when both have since exited.
		diagnoseLateExit = true
		t.Cleanup(func() {
			defer windows.CloseHandle(host)
			for name, proc := range map[string]windows.Handle{"GUI": host, "WebView2": h} {
				var exit windows.Filetime
				if err := windows.GetProcessTimes(proc, &creation, &exit, &kernel, &user); err == nil && exit != (windows.Filetime{}) {
					t.Logf("shutdown cleanup %s exit after %s", name, time.Unix(0, exit.Nanoseconds()).Sub(closed))
				} else {
					t.Logf("shutdown cleanup %s pending after %s err=%v", name, time.Since(closed), err)
				}
			}
		})
		return fmt.Errorf("installed shutdown status=%d err=%v GUI=%d WebView2=%d elapsed=%s", status, e, appState, browserState, elapsed)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return err
	}
	if code != 0 {
		return fmt.Errorf("WebView2 exited abnormally with code %d", code)
	}
	if browserErr != nil || hostErr != nil || browserExit == (windows.Filetime{}) || guiExit == (windows.Filetime{}) {
		return fmt.Errorf("missing shutdown timestamps: GUI=%v WebView2=%v", hostErr, browserErr)
	}
	if tail := time.Duration(browserExit.Nanoseconds() - guiExit.Nanoseconds()); tail > 0 {
		return fmt.Errorf("WebView2 outlived its installed host by %s", tail)
	}
	t.Logf("first close to GUI and WebView2 exit %d ms", elapsed.Milliseconds())
	return nil
}

// Exercise the real process tree with an expired budget but a different
// reservation. The product must remove its own record without a later sweep.
func probeBusyBrowser(t *testing.T, host windows.Handle, pid uint32) error {
	t.Helper()
	birth, err := processBirth(host)
	if err != nil {
		return err
	}
	dir, err := webViewOwners()
	if err != nil {
		return err
	}
	probe := WebViewSession{pid: pid, born: birth, marker: t.TempDir()}
	if err := probe.Finish(time.Now()); !errors.Is(err, ErrWebViewBusy) {
		return fmt.Errorf("expected busy browser, got %v", err)
	}
	if err := probe.checkSavedBrowsers(time.Time{}); !errors.Is(err, ErrWebViewBusy) {
		return fmt.Errorf("missing busy child identity after timeout: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(dir, probe.name())); err != nil || len(entries) != 0 {
		return fmt.Errorf("live reservation missing or modified by timeout probe: %v", err)
	}
	return nil
}
