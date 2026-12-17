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
	"golang.org/x/sys/windows"
)

var user32Test = windows.NewLazySystemDLL("user32.dll")
var windowStyleTest = user32Test.NewProc("GetWindowLongW")
var windowRectTest = user32Test.NewProc("GetWindowRect")
var postMessageTest = user32Test.NewProc("PostMessageW")
var processMemoryTest = windows.NewLazySystemDLL("psapi.dll").NewProc("GetProcessMemoryInfo")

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
		if err := windows.EnumWindows(findTestWindow, unsafe.Pointer(&w)); err != nil {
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

type memoryCounters struct {
	Size, PageFaultCount                                                                               uint32
	PeakWorkingSetSize, WorkingSetSize, QuotaPeakPagedPoolUsage, QuotaPagedPoolUsage                   uintptr
	QuotaPeakNonPagedPoolUsage, QuotaNonPagedPoolUsage, PagefileUsage, PeakPagefileUsage, PrivateUsage uintptr
	PrivateWorkingSetSize                                                                              uintptr
	SharedCommitUsage                                                                                  uint64
}
type treeStats struct {
	count, web                         int
	resident, private, privateResident uint64
	privateResidentAvailable           bool
	cpu                                map[uint32]uint64
}

func measureTree(t *testing.T, root uint32) treeStats {
	t.Helper()
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(snapshot)
	var item windows.ProcessEntry32
	item.Size = uint32(unsafe.Sizeof(item))
	children := map[uint32][]uint32{}
	names := map[uint32]string{}
	for err = windows.Process32First(snapshot, &item); err == nil; err = windows.Process32Next(snapshot, &item) {
		children[item.ParentProcessID] = append(children[item.ParentProcessID], item.ProcessID)
		names[item.ProcessID] = strings.ToLower(windows.UTF16ToString(item.ExeFile[:]))
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		t.Fatal(err)
	}
	toVisit := []uint32{root}
	stats := treeStats{cpu: map[uint32]uint64{}, privateResidentAvailable: true}
	for len(toVisit) > 0 {
		pid := toVisit[0]
		toVisit = toVisit[1:]
		if _, seen := stats.cpu[pid]; seen {
			continue
		}
		toVisit = append(toVisit, children[pid]...)
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_INFORMATION|windows.PROCESS_VM_READ, false, pid)
		if err != nil {
			if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
				continue
			}
			t.Fatalf("cannot sample %s: %v", names[pid], err)
		}
		var creation, exit, kernel, user windows.Filetime
		err = windows.GetProcessTimes(h, &creation, &exit, &kernel, &user)
		var mem memoryCounters
		mem.Size = uint32(unsafe.Sizeof(mem))
		mem.PrivateWorkingSetSize = ^uintptr(0)
		ok, _, memErr := processMemoryTest.Call(uintptr(h), uintptr(unsafe.Pointer(&mem)), uintptr(mem.Size))
		// Windows builds predating PROCESS_MEMORY_COUNTERS_EX2 can
		// reject the larger struct or only populate the EX fields.
		if ok == 0 && errors.Is(memErr, windows.ERROR_INVALID_PARAMETER) {
			mem.Size = uint32(unsafe.Offsetof(mem.PrivateWorkingSetSize))
			ok, _, memErr = processMemoryTest.Call(uintptr(h), uintptr(unsafe.Pointer(&mem)), uintptr(mem.Size))
		}
		windows.CloseHandle(h)
		if err != nil || ok == 0 {
			t.Fatalf("cannot sample %s %v %v", names[pid], err, memErr)
		}
		if names[pid] == "msedgewebview2.exe" {
			stats.web++
		}
		if names[pid] == "node.exe" || names[pid] == "electron.exe" || names[pid] == "mihomo.exe" {
			t.Fatalf("unexpected idle child: %s", names[pid])
		}
		stats.count++
		stats.resident += uint64(mem.WorkingSetSize)
		stats.private += uint64(mem.PrivateUsage)
		if mem.PrivateWorkingSetSize == ^uintptr(0) || mem.Size < uint32(unsafe.Sizeof(mem)) {
			stats.privateResidentAvailable = false
		} else {
			stats.privateResident += uint64(mem.PrivateWorkingSetSize)
		}
		stats.cpu[pid] = 100 * ((uint64(kernel.HighDateTime)+uint64(user.HighDateTime))<<32 + uint64(kernel.LowDateTime) + uint64(user.LowDateTime))
	}
	if stats.count < 1 {
		t.Fatal("product exited")
	}
	return stats
}

func sampleIdle(t *testing.T, root uint32, phase string, interval time.Duration) treeStats {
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
	privateResident := "n/a"
	if last.privateResidentAvailable {
		privateResident = fmt.Sprintf("%.1fMiB", float64(last.privateResident)/1048576)
	}
	t.Logf("%s over %.2fs: processes=%d webview=%d private_working_set=%s summed_working_set=%.1fMiB private_commit=%.1fMiB cpu_one_logical_core=%.2f%% logical_cores=%d", phase, time.Since(start).Seconds(), last.count, last.web, privateResident, float64(last.resident)/1048576, float64(last.private)/1048576, 100*float64(cpu)/float64(time.Since(start)), runtime.NumCPU())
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
	t.Run("manual", func(t *testing.T) { testWindowsProductProcess(t, "", false) })
	t.Run("login", func(t *testing.T) { testWindowsProductProcess(t, "--mygo-opened-at-login", false) })
	t.Run("hidden", func(t *testing.T) { testWindowsProductProcess(t, "--hidden", false) })
	if os.Getenv("YOUYU_SAMPLE_PET") == "1" {
		t.Run("pet", func(t *testing.T) { testWindowsProductProcess(t, "", true) })
	}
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
	created := time.Unix(0, creation.Nanoseconds()).Sub(started)
	t.Logf("OS creation stamp at %dms, Start returned after another %dms", created.Milliseconds(), (spawnDelay - created).Milliseconds())
	defer func() {
		if t.Failed() {
			stats := measureTree(t, pid)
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
		idle := sampleIdle(t, pid, "login, pet disabled", 3*time.Second)
		if idle.web != 0 || idle.count != 1 {
			t.Errorf("login eagerly started %d child processes including %d WebView processes", idle.count-1, idle.web)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		started = time.Now()
		first := exec.CommandContext(ctx, exe)
		first.Dir = dist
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
	if pet {
		companion := matchingWindow(t, pid, true, petOnly)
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
		visible := sampleIdle(t, pid, "visible", duration)
		if visible.web == 0 {
			t.Fatal("no real WebView2 child")
		}
	}
	closeWindow := func(w visibleWindow) {
		t.Helper()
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
			tree := measureTree(t, pid)
			if time.Now().After(deadline) {
				t.Fatalf("5s from WM_CLOSE exceeded: hidden after %dms, destroyed=%v, WebView processes remaining=%d private commit=%.1fMiB", hiddenAt.Milliseconds(), destroyed, tree.web, float64(tree.private)/1048576)
			}
			if destroyed && tree.web == 0 {
				t.Logf("last WebView released in %dms from WM_CLOSE (hidden after %dms)", time.Since(start).Milliseconds(), hiddenAt.Milliseconds())
				return
			}
			time.Sleep(min(100*time.Millisecond, time.Until(deadline)))
		}
	}
	closeWindow(window)
	if login {
		return
	}
	if pet {
		time.Sleep(2 * time.Second) // main hibernation grace
		matchingWindow(t, pid, true, petOnly)
		idle := sampleIdle(t, pid, "pet only", duration)
		companion := matchingWindow(t, pid, true, petOnly)
		if idle.web != 0 || idle.count != 1 || companion.width < 180 || companion.height < 204 {
			t.Fatal("native pet missing or retained a browser", idle.count, idle.web, companion.width, companion.height)
		}
		if ok, _, err := postMessageTest.Call(uintptr(companion.hwnd), 0x0010, 0, 0); ok == 0 {
			t.Fatal(err)
		}
		matchingWindow(t, pid, false, petOnly)
		after := sampleIdle(t, pid, "pet closed", 2*time.Second)
		if after.web != 0 || after.count != 1 {
			t.Fatal("unexpected process after closing pet", after.count, after.web)
		}
		return
	}
	hidden := sampleIdle(t, pid, "hidden", duration)
	if hidden.web != 0 {
		t.Error("WebView child processes retained after last window destroyed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	before := time.Now()
	second := exec.CommandContext(ctx, exe)
	second.Dir = dist
	if err = second.Run(); err != nil {
		t.Fatal(fmt.Errorf("activate running instance: %w", err))
	}
	restored := testWindow(t, pid, true)
	t.Logf("second-instance activation=%dms frame=%dx%d", time.Since(before).Milliseconds(), restored.width, restored.height)
	if restored.width != window.width || restored.height != window.height {
		t.Fatal("window changed size on reopen")
	}
	closeWindow(restored)
}
