package main

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
	"github.com/fishknowsss/YouYu/native/mygo/internal/winapi"
	"golang.org/x/sys/windows"
)

var user32Test = windows.NewLazySystemDLL("user32.dll")
var windowStyleTest = user32Test.NewProc("GetWindowLongW")
var windowRectTest = user32Test.NewProc("GetWindowRect")
var postMessageTest = user32Test.NewProc("PostMessageW")

func TestWindowsMainHibernateFromClose(t *testing.T) {
	d := &Desktop{}
	closeAt := time.Now().Add(-3600 * time.Millisecond)
	d.scheduleMainHibernate(closeAt)
	want := closeAt.Add(1500 * time.Millisecond)
	if !d.mainHibernateAt.Equal(want) {
		t.Fatal("slow native hide restarted the reopen grace")
	}
	d.scheduleMainHibernate(time.Now())
	if !d.mainHibernateAt.Equal(want) {
		t.Fatal("duplicate close deferred hibernation")
	}
}

func TestWindowsPostInstallProfileRelease(t *testing.T) {
	prior := acceptingInstallation
	defer func() { acceptingInstallation = prior }()
	acceptingInstallation = true
	d := &Desktop{mainGen: 1}
	at := time.Now()
	d.scheduleMainHibernate(at)
	if !d.mainHibernateAt.Equal(at) {
		t.Fatal("first post-install close deferred the profile flush")
	}
	acceptingInstallation = false
	d = &Desktop{mainGen: 1, freshWebViewProfile: true}
	d.scheduleMainHibernate(at)
	if !d.mainHibernateAt.Equal(at) {
		t.Fatal("first manual close deferred the new profile flush")
	}
	// A reopened window and a cold launch with existing data retain the grace.
	for _, tc := range []struct {
		install bool
		gen     uint64
		fresh   bool
	}{{true, 3, false}, {false, 1, false}, {false, 3, true}} {
		acceptingInstallation = tc.install
		d = &Desktop{mainGen: tc.gen, freshWebViewProfile: tc.fresh}
		d.scheduleMainHibernate(at)
		if !d.mainHibernateAt.Equal(at.Add(1500 * time.Millisecond)) {
			t.Fatal("changed the normal reopen grace", tc)
		}
	}
}

type visibleWindow struct {
	topmost       *bool
	pid           uint32
	hwnd          windows.HWND
	width, height int32
}

var findTestWindow = windows.NewCallback(func(hwnd windows.HWND, p *visibleWindow) uintptr {
	var pid uint32
	_, err := windows.GetWindowThreadProcessId(hwnd, &pid)
	if err != nil || pid != p.pid || !windows.IsWindowVisible(hwnd) {
		return 1
	}
	if p.topmost != nil {
		style, _, _ := windowStyleTest.Call(uintptr(hwnd), ^uintptr(19)) // GWL_EXSTYLE
		if (style&0x8 != 0) != *p.topmost {                              // WS_EX_TOPMOST
			return 1
		}
	}
	var bounds struct{ left, top, right, bottom int32 }
	if ok, _, _ := windowRectTest.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&bounds))); ok != 0 {
		w, h := bounds.right-bounds.left, bounds.bottom-bounds.top
		if w > p.width && h > p.height {
			p.hwnd, p.width, p.height = hwnd, w, h
		}
	}
	return 1
})

func testWindow(t *testing.T, pid uint32, visible bool) visibleWindow {
	t.Helper()
	return matchingWindow(t, pid, visible, nil)
}

func matchingWindow(t *testing.T, pid uint32, visible bool, topmost *bool) visibleWindow {
	t.Helper()
	return matchingWindowUntil(t, pid, visible, topmost, time.Now().Add(12*time.Second))
}

func matchingWindowUntil(t *testing.T, pid uint32, visible bool, topmost *bool, deadline time.Time) visibleWindow {
	t.Helper()
	var w visibleWindow
	for time.Now().Before(deadline) {
		w = visibleWindow{pid: pid, topmost: topmost}
		if err := winapi.EnumWindows(findTestWindow, &w); err != nil {
			t.Fatal(err)
		}
		if (w.hwnd != 0) == visible {
			return w
		}
		time.Sleep(min(15*time.Millisecond, time.Until(deadline)))
	}
	t.Fatalf("expected visible=%t, last bounds %d x %d", visible, w.width, w.height)
	return w
}

type sampledProcess struct {
	pid     uintptr
	created int64
}

type treeStats struct {
	count, web                         int
	resident, private, privateResident uint64
	cpu                                map[sampledProcess]uint64
}

func measureTree(t *testing.T, root sampledProcess) treeStats {
	t.Helper()
	return measureTrackedTree(t, root, nil)
}
func measureTrackedTree(t *testing.T, root sampledProcess, known map[sampledProcess]bool) treeStats {
	t.Helper()
	// Capture ancestry and counters together. Reopening a PID after enumeration
	// can sample a different process, including a protected system process.
	var used uint32
	for size := uint32(1 << 20); size <= 64<<20; size = max(size*2, used) {
		buf := make([]byte, size)
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, unsafe.Pointer(&buf[0]), size, &used)
		if errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) {
			continue
		}
		if err != nil || used > size {
			t.Fatalf("process snapshot (%d bytes): %v", used, err)
		}
		buf = buf[:used]
		var rows []*windows.SYSTEM_PROCESS_INFORMATION
		const header = int(unsafe.Sizeof(windows.SYSTEM_PROCESS_INFORMATION{}))
		for {
			if len(buf) < header {
				t.Fatal("truncated process snapshot")
			}
			row := (*windows.SYSTEM_PROCESS_INFORMATION)(unsafe.Pointer(&buf[0]))
			rows = append(rows, row)
			next := int(row.NextEntryOffset)
			if next == 0 {
				break
			}
			if next < header || next > len(buf) {
				t.Fatal("invalid process snapshot offset")
			}
			buf = buf[next:]
		}
		stats, err := summarizeTrackedTree(root, rows, known)
		if err != nil {
			t.Fatal(err)
		}
		return stats
	}
	t.Fatal("process snapshot too large")
	return treeStats{}
}

func summarizeTrackedTree(root sampledProcess, rows []*windows.SYSTEM_PROCESS_INFORMATION, known map[sampledProcess]bool) (treeStats, error) {
	children := make(map[uintptr][]*windows.SYSTEM_PROCESS_INFORMATION)
	var pending []*windows.SYSTEM_PROCESS_INFORMATION
	for _, row := range rows {
		if row.UniqueProcessID == root.pid && row.CreateTime == root.created {
			pending = append(pending, row)
		}
		parent := row.InheritedFromUniqueProcessID
		children[parent] = append(children[parent], row)
	}
	if len(pending) == 0 {
		return treeStats{}, errors.New("product exited")
	}
	// Follow identities captured before WM_CLOSE even if the parent
	// disappeared. Creation time prevents attributing a reused PID.
	if known != nil {
		for _, row := range rows {
			if known[sampledProcess{row.UniqueProcessID, row.CreateTime}] {
				pending = append(pending, row)
			}
		}
	}
	stats := treeStats{cpu: make(map[sampledProcess]uint64)}
	for len(pending) > 0 {
		row := pending[0]
		pending = pending[1:]
		id := sampledProcess{row.UniqueProcessID, row.CreateTime}
		if _, seen := stats.cpu[id]; seen {
			continue
		}
		for _, child := range children[id.pid] {
			// A stale parent PID may now belong to a younger process.
			if child.CreateTime >= id.created {
				pending = append(pending, child)
			}
		}
		switch name := strings.ToLower(row.ImageName.String()); name {
		case "msedgewebview2.exe":
			stats.web++
			if known != nil {
				known[id] = true
			}
		case "node.exe", "electron.exe", "mihomo.exe":
			return treeStats{}, fmt.Errorf("unexpected idle child: %s", name)
		}
		stats.count++
		stats.resident += uint64(row.WorkingSetSize)
		stats.private += uint64(row.PrivatePageCount)
		stats.privateResident += uint64(row.WorkingSetPrivateSize)
		stats.cpu[id] = 100 * uint64(row.KernelTime+row.UserTime)
	}
	return stats, nil
}

func TestWindowsProductProcessIdentity(t *testing.T) {
	web, err := windows.NewNTUnicodeString("msedgewebview2.exe")
	if err != nil {
		t.Fatal(err)
	}
	rows := []*windows.SYSTEM_PROCESS_INFORMATION{
		{UniqueProcessID: 1, CreateTime: 10},
		{UniqueProcessID: 2, InheritedFromUniqueProcessID: 1, CreateTime: 20, ImageName: *web, UserTime: 2, KernelTime: 3},
		{UniqueProcessID: 3, InheritedFromUniqueProcessID: 2, CreateTime: 15, ImageName: *web},
		{UniqueProcessID: 4, InheritedFromUniqueProcessID: 3, CreateTime: 30},
		{UniqueProcessID: 5, InheritedFromUniqueProcessID: 2, CreateTime: 20, WorkingSetSize: 42},
	}
	known := map[sampledProcess]bool{}
	stats, err := summarizeTrackedTree(sampledProcess{1, 10}, rows, known)
	if err != nil || stats.count != 3 || stats.web != 1 || stats.resident != 42 || stats.cpu[sampledProcess{2, 20}] != 500 {
		t.Fatalf("unexpected product tree: %+v, %v", stats, err)
	}
	rows[1].InheritedFromUniqueProcessID = 42
	if stats, err = summarizeTrackedTree(sampledProcess{1, 10}, rows, known); err != nil || stats.web != 1 {
		t.Fatal("lost live orphan")
	}
	rows[1].CreateTime++
	if stats, err = summarizeTrackedTree(sampledProcess{1, 10}, rows, known); err != nil || stats.web != 0 {
		t.Fatal("reused orphan PID")
	}
	if _, err := summarizeTrackedTree(sampledProcess{1, 9}, rows, known); err == nil {
		t.Fatal("accepted a different product with a reused PID")
	}
}

func sampleIdle(t *testing.T, root sampledProcess, phase string, interval time.Duration) treeStats {
	start := time.Now()
	first := measureTree(t, root)
	time.Sleep(interval)
	last := measureTree(t, root)
	var cpu uint64
	for pid, before := range first.cpu {
		if after := last.cpu[pid]; after > before {
			cpu += after - before
		}
	}
	t.Logf("%s over %.2fs: processes=%d webview=%d private_working_set=%.1fMiB summed_working_set=%.1fMiB private_commit=%.1fMiB cpu_one_logical_core=%.2f%% logical_cores=%d", phase, time.Since(start).Seconds(), last.count, last.web, float64(last.privateResident)/1048576, float64(last.resident)/1048576, float64(last.private)/1048576, 100*float64(cpu)/float64(time.Since(start)), runtime.NumCPU())
	return last
}

func checkWindowsLaunchManifest(t *testing.T, exe string) {
	t.Helper()
	image, err := windows.LoadLibraryEx(exe, 0, windows.LOAD_LIBRARY_AS_DATAFILE)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.FreeLibrary(image)
	resource, err := windows.FindResource(image, windows.CREATEPROCESS_MANIFEST_RESOURCE_ID, windows.RT_MANIFEST)
	if err != nil {
		t.Fatal(err)
	}
	data, err := windows.LoadResourceData(image, resource)
	if err != nil {
		t.Fatal(err)
	}
	var app struct {
		Execution struct {
			Level    string `xml:"level,attr"`
			UIAccess string `xml:"uiAccess,attr"`
		} `xml:"trustInfo>security>requestedPrivileges>requestedExecutionLevel"`
	}
	if err := xml.Unmarshal(data, &app); err != nil || app.Execution.Level != "asInvoker" || app.Execution.UIAccess != "false" {
		t.Fatalf("unexpected desktop execution level: %+v %v", app.Execution, err)
	}
}

// Exercises the normal GUI executable without the verification tag. Only a
// disposable APPDATA profile is used. This never requests a real proxy change.
func TestWindowsProductProcess(t *testing.T) {
	for _, mode := range []string{"native", "webview"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("YOUYU_NATIVE_UI", "0")
			if mode == "native" {
				if err := os.Unsetenv("YOUYU_NATIVE_UI"); err != nil {
					t.Fatal(err)
				}
			}
			t.Run("manual", func(t *testing.T) { testWindowsProductProcess(t, "", false) })
			t.Run("login", func(t *testing.T) { testWindowsProductProcess(t, "--mygo-opened-at-login", false) })
			t.Run("hidden", func(t *testing.T) { testWindowsProductProcess(t, "--hidden", false) })
			if os.Getenv("YOUYU_SAMPLE_PET") == "1" {
				t.Run("pet", func(t *testing.T) { testWindowsProductProcess(t, "", true) })
			}
		})
	}
}

func checkTaskbar(t *testing.T, phase string) {
	t.Helper()
	if os.Getenv("YOUYU_VERIFY_TASKBAR") != "1" {
		return
	}
	dir := os.Getenv("YOUYU_TASKBAR_DIR")
	if dir == "" {
		t.Fatal("missing taskbar observer")
	}
	if os.Getenv("YOUYU_NATIVE_UI") == "0" {
		phase = "webview-" + phase
	}
	path := filepath.Join(dir, phase)
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(40 * time.Second); time.Now().Before(deadline); {
		if _, err := os.Stat(path + ".ok"); err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("taskbar observer did not confirm %s", phase)
}

func testWindowsProductProcess(t *testing.T, loginArg string, pet bool) {
	login := loginArg != ""
	if os.Getenv("YOUYU_RUN_PRODUCT") != "1" {
		t.Skip("run via the Windows product measurement command")
	}
	// Build Desktop has already compared this tree with the payload embedded
	// in the signed installer. Never silently test a development copy there.
	tree := ".cache/windows"
	if os.Getenv("YOUYU_TEST_SETUP") != "" {
		tree = ".cache/windows-release"
	}
	dist, err := filepath.Abs(tree)
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dist, "YouYu.exe")
	if !login && !pet {
		checkWindowsLaunchManifest(t, exe)
	}
	base, err := os.MkdirTemp("", "yy-")
	if err != nil {
		t.Fatal(err)
	}
	var keepProfile bool
	t.Cleanup(func() {
		if keepProfile {
			return
		}
		// WebView2 subprocesses release their profile files asynchronously.
		for deadline := time.Now().Add(5 * time.Second); ; {
			err := os.RemoveAll(base)
			if err == nil {
				return
			}
			if time.Now().After(deadline) {
				t.Error("cannot release isolated WebView profile", err)
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
	})
	if len(base) > 70 {
		t.Fatal("short temporary path required for an isolated instance")
	}
	for _, key := range []string{"APPDATA", "LOCALAPPDATA", "TEMP", "TMP", "XDG_RUNTIME_DIR"} {
		t.Setenv(key, base)
	}
	if loginArg == "--hidden" {
		long := filepath.Join(base, strings.Repeat("临时目录 ", 8)+"Temp")
		if err = os.Mkdir(long, 0700); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"TEMP", "TMP", "XDG_RUNTIME_DIR"} {
			t.Setenv(key, long)
		}
	}
	t.Setenv("WEBVIEW2_USER_DATA_FOLDER", filepath.Join(base, "webview"))
	t.Setenv("MYGO_GENERATE", "")
	legacy := filepath.Join(base, "YouYu")
	if err = os.Mkdir(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	position := fmt.Sprintf("{\"Hidden\":%t,\"X\":100,\"Y\":100}", !pet)
	for name, data := range map[string]string{
		"settings.json":     `{"settingsVersion":6,"mode":"rule","subscriptionUrl":"","ruleProfile":"subscription"}`,
		"pet-position.json": position,
	} {
		if err = os.WriteFile(filepath.Join(legacy, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	app := exec.Command(exe)
	if login {
		app.Args = append(app.Args, loginArg)
	}
	app.Dir = dist
	app.Stderr = os.Stderr
	started := time.Now()
	if err = app.Start(); err != nil {
		t.Fatal(err)
	}
	spawnDelay := time.Since(started)
	pid := uint32(app.Process.Pid)
	var uiThread uint32
	var uiHandle windows.Handle
	defer func() {
		// WM_CLOSE leaves the tray alive. Even when the 5 s check has
		// failed, let OnQuit run before touching the disposable profile.
		if uiHandle != 0 {
			defer windows.CloseHandle(uiHandle)
			if state, err := windows.WaitForSingleObject(uiHandle, 0); err == nil && state == uint32(windows.WAIT_TIMEOUT) {
				_, _, _ = user32Test.NewProc("PostThreadMessageW").Call(uintptr(uiThread), 0x12, 0, 0)
			}
		}
		done := make(chan error, 1)
		go func() { done <- app.Wait() }()
		select {
		case err := <-done:
			if err != nil {
				t.Error("GUI shutdown", err)
			}
			if err := install.CheckWebViewIdle(); err != nil {
				keepProfile = true
				t.Error("kept busy browser profile", err)
			}
		case <-time.After(webViewShutdownBudget + 2*time.Second):
			keepProfile = true
			t.Error("GUI still active, kept isolated profile")
		}
	}()
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		t.Fatal(err)
	}
	var creation, exitTime, kernel, user windows.Filetime
	var token windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token); err != nil {
		windows.CloseHandle(h)
		t.Fatal(err)
	}
	elevated := token.IsElevated()
	token.Close()
	err = windows.GetProcessTimes(h, &creation, &exitTime, &kernel, &user)
	windows.CloseHandle(h)
	if err != nil {
		t.Fatal(err)
	}
	if elevated != windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("desktop changed the caller's elevation level")
	}
	t.Logf("desktop inherited caller token, elevated=%t", elevated)
	productID := sampledProcess{uintptr(pid), int64(creation.HighDateTime)<<32 | int64(creation.LowDateTime)}
	created := time.Unix(0, creation.Nanoseconds()).Sub(started)
	t.Logf("OS creation stamp at %dms, Start returned after another %dms", created.Milliseconds(), (spawnDelay - created).Milliseconds())
	defer func() {
		if t.Failed() {
			stats := measureTree(t, productID)
			_, err := os.Stat(filepath.Join(legacy, "v2", "migration.json"))
			t.Logf("at failure: processes=%d web=%d migrated=%v", stats.count, stats.web, err == nil)
		}
	}()

	profileAt := time.Duration(-1)
	for time.Since(started) < 12*time.Second {
		if _, err := os.Stat(filepath.Join(legacy, "v2", "migration.json")); err == nil {
			profileAt = time.Since(started)
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if login {
		testWindow(t, pid, false)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		duplicate := exec.CommandContext(ctx, exe, loginArg)
		duplicate.Dir = dist
		err = duplicate.Run()
		cancel()
		if err != nil {
			t.Fatal("duplicate background launch", err)
		}
		idle := sampleIdle(t, productID, "login, pet disabled", 3*time.Second)
		if idle.web != 0 || idle.count != 1 {
			t.Errorf("login eagerly started %d child processes including %d WebView processes", idle.count-1, idle.web)
		}
		ctx, cancel = context.WithTimeout(t.Context(), 8*time.Second)
		defer cancel()
		started = time.Now()
		first := exec.CommandContext(ctx, exe)
		first.Dir = dist
		if loginArg == "--hidden" {
			first.Env = append(os.Environ(), "TEMP="+base, "TMP="+base, "XDG_RUNTIME_DIR=")
		}
		if err = first.Run(); err != nil {
			t.Fatal(err)
		}
		t.Logf("login process created %dms, migrated %dms", spawnDelay.Milliseconds(), profileAt.Milliseconds())
	}
	var mainOnly, petOnly *bool
	if pet {
		mainOnly, petOnly = new(false), new(true)
	}
	window := matchingWindow(t, pid, true, mainOnly)
	var owner uint32
	thread, err := windows.GetWindowThreadProcessId(window.hwnd, &owner)
	if err != nil || thread == 0 || owner != pid {
		t.Fatal("missing product UI thread")
	}
	uiThread = thread
	uiHandle, err = windows.OpenThread(windows.SYNCHRONIZE, false, thread)
	if err != nil {
		t.Fatal(err)
	}
	if login {
		t.Logf("first activation from tray-only launch=%dms frame=%dx%d", time.Since(started).Milliseconds(), window.width, window.height)
	} else {
		t.Logf("isolated profile, process created=%dms migrated=%dms first visible window=%dms frame=%dx%d", spawnDelay.Milliseconds(), profileAt.Milliseconds(), time.Since(started).Milliseconds(), window.width, window.height)
	}
	checkPetStyle := func(hwnd windows.HWND) {
		t.Helper()
		style, _, _ := windowStyleTest.Call(uintptr(hwnd), ^uintptr(19))
		const toolWindow, appWindow = 0x80, 0x40000
		if style&(toolWindow|appWindow) != toolWindow {
			t.Fatalf("pet eligible for a taskbar preview: %#x", style)
		}
	}
	if pet {
		companion := matchingWindow(t, pid, true, petOnly)
		// Keep the notification and native style assertions independent of Explorer.
		message, _, _ := user32Test.NewProc("RegisterWindowMessageW").Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("TaskbarCreated"))))
		var result uintptr
		ok, _, err := user32Test.NewProc("SendMessageTimeoutW").Call(uintptr(companion.hwnd), message, 0, 0, 2, 3000, uintptr(unsafe.Pointer(&result)))
		if message == 0 || ok == 0 {
			t.Fatal("taskbar recreation notification failed", err)
		}
		companion = matchingWindow(t, pid, true, petOnly)
		checkPetStyle(companion.hwnd)
		t.Logf("main and pet visible=%dms pet=%dx%d", time.Since(started).Milliseconds(), companion.width, companion.height)
	}
	if window.width < 300 || window.height < 330 {
		t.Fatalf("unexpected main frame size %+v", window)
	}
	for _, name := range []string{"migration.json", "settings.json", "pet-position.json"} {
		if _, err = os.Stat(filepath.Join(legacy, "v2", name)); err != nil {
			t.Fatalf("missing %s in isolated v2 data", name)
		}
	}
	if _, err = os.Stat(filepath.Join(legacy, "v2", "cloud")); !os.IsNotExist(err) {
		t.Fatal("account initialized without consent")
	}
	duration := 3 * time.Second
	if !login {
		time.Sleep(1500 * time.Millisecond)

		if value, err := strconv.Atoi(os.Getenv("YOUYU_SAMPLE_SECONDS")); err == nil && value >= 1 && value <= 3600 {
			duration = time.Duration(value) * time.Second
		}
		visible := sampleIdle(t, productID, "visible", duration)
		if os.Getenv("YOUYU_NATIVE_UI") == "0" {
			if visible.web == 0 {
				t.Fatal("no real WebView2 child")
			}
		} else if visible.web != 0 || visible.count != 1 {
			t.Fatal("native main window spawned unexpected processes", visible.count, visible.web)
		}
	}
	closeWindow := func(w visibleWindow) {
		t.Helper()
		known := make(map[sampledProcess]bool)
		measureTrackedTree(t, productID, known)
		// Include dispatch and hiding in the same budget as the installer.
		start := time.Now()
		deadline := start.Add(5 * time.Second)
		if ok, _, err := postMessageTest.Call(uintptr(w.hwnd), 0x0010, 0, 0); ok == 0 {
			t.Fatal(err)
		}
		matchingWindowUntil(t, pid, false, mainOnly, deadline)
		hiddenAt := time.Since(start)
		if pet {
			matchingWindowUntil(t, pid, true, petOnly, deadline)
		}
		destroyed := false
		for {
			if !destroyed && !windows.IsWindow(w.hwnd) {
				destroyed = true
				t.Logf("main native window destroyed in %dms", time.Since(start).Milliseconds())
			}
			tree := measureTrackedTree(t, productID, known)
			if time.Now().After(deadline) {
				t.Errorf("5s from WM_CLOSE exceeded: hidden after %dms, destroyed=%v, WebView processes remaining=%d private commit=%.1fMiB", hiddenAt.Milliseconds(), destroyed, tree.web, float64(tree.private)/1048576)
				for end := start.Add(12 * time.Second); tree.web > 0 && time.Now().Before(end); {
					time.Sleep(100 * time.Millisecond)
					tree = measureTrackedTree(t, productID, known)
				}
				t.Fatalf("post-deadline observation at %dms: web=%d", time.Since(start).Milliseconds(), tree.web)
			}
			if destroyed && tree.web == 0 {
				t.Logf("window and browser processes released in %dms from WM_CLOSE (hidden after %dms)", time.Since(start).Milliseconds(), hiddenAt.Milliseconds())
				return
			}
			time.Sleep(min(100*time.Millisecond, time.Until(deadline)))
		}
	}
	if pet {
		checkTaskbar(t, "main")
	}
	closeWindow(window)
	if login {
		return
	}
	if pet {
		time.Sleep(2 * time.Second) // main hibernation grace
		matchingWindow(t, pid, true, petOnly)
		idle := sampleIdle(t, productID, "pet only", duration)
		companion := matchingWindow(t, pid, true, petOnly)
		if idle.web != 0 || idle.count != 1 || companion.width < 180 || companion.height < 204 {
			t.Fatal("native pet missing or retained a browser", idle.count, idle.web, companion.width, companion.height)
		}
		checkPetStyle(companion.hwnd)
		checkTaskbar(t, "pet")
		if os.Getenv("YOUYU_VERIFY_TASKBAR") == "1" {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			activate := exec.CommandContext(ctx, exe)
			activate.Dir = dist
			if err := activate.Run(); err != nil {
				t.Fatal(err)
			}
			reopened := matchingWindow(t, pid, true, mainOnly)
			checkTaskbar(t, "reopened")
			closeWindow(reopened)
			checkTaskbar(t, "hidden")
		}
		matchingWindow(t, pid, true, petOnly)
		if ok, _, err := postMessageTest.Call(uintptr(companion.hwnd), 0x0010, 0, 0); ok == 0 {
			t.Fatal(err)
		}
		matchingWindow(t, pid, false, petOnly)
		after := sampleIdle(t, productID, "pet closed", 2*time.Second)
		if after.web != 0 || after.count != 1 {
			t.Fatal("unexpected process after closing pet", after.count, after.web)
		}
		return
	}
	hidden := sampleIdle(t, productID, "hidden", duration)
	if hidden.web != 0 {
		t.Error("WebView child processes retained after last window destroyed")
	}
	for cycle := range 3 {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)

		before := time.Now()
		second := exec.CommandContext(ctx, exe)
		second.Dir = dist
		err = second.Run()
		cancel()
		if err != nil {
			t.Fatal(fmt.Errorf("activate running instance: %w", err))
		}
		restored := testWindow(t, pid, true)
		t.Logf("second-instance activation=%dms frame=%dx%d cycle=%d", time.Since(before).Milliseconds(), restored.width, restored.height, cycle+1)
		if restored.width != window.width || restored.height != window.height {
			t.Fatal("window changed size on reopen")
		}
		closeWindow(restored)
	}
}
