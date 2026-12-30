//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"golang.org/x/sys/windows"
)

func TestWindowsEndSessionRestoresProxy(t *testing.T) {
	runWindowsUIFixture(t, "--test-end-session")
}

func runWindowsUIFixture(t *testing.T, scenario string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	dir := t.TempDir()
	cmd := exec.CommandContext(ctx, os.Args[0], scenario)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "APPDATA="+dir, "LOCALAPPDATA="+dir, "TMP="+dir, "TEMP="+dir, "MYGO_GENERATE=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", scenario, err, out)
	}
}

type sessionTestPlatform struct{ biz.PlatformAdapter }

func (sessionTestPlatform) PlatformName() string { return "win32" }
func (sessionTestPlatform) RestoreSystemProxy(_ context.Context, path string) error {
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}
	return os.Remove(path)
}

// MyGo requires the process's initial thread. Only signal this child's hidden window.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "--test-signed-bounds" {
		mygo.App.WhenReady(func() {
			checkSignedWindowBounds()
			mygo.App.Quit()
		})
		if err := mygo.App.Run(); err != nil {
			panic(err)
		}
		return
	}
	if len(os.Args) != 2 || os.Args[1] != "--test-end-session" {
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "youyu-end-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	service.engine, err = biz.NewService(biz.Options{DataDir: dir, ResourcesDir: dir, Platform: sessionTestPlatform{}, AppVersion: "2.5.3"})
	if err != nil {
		panic(err)
	}
	record := filepath.Join(dir, "system-proxy-ownership.json")
	if err = os.WriteFile(record, []byte("fixture"), 0600); err != nil {
		panic(err)
	}
	verifyWindow = true
	if err = prepareWebViewSession(); err != nil {
		panic(err)
	}
	desktop.watchPower()
	mygo.App.WhenReady(func() {
		var app uintptr
		find := windows.NewCallback(func(hwnd, _ uintptr) uintptr {
			var buf [64]uint16
			if _, err := windows.GetClassName(windows.HWND(hwnd), &buf[0], int32(len(buf))); err == nil && windows.UTF16ToString(buf[:]) == "MyGoApp" {
				app = hwnd
			}
			return 1
		})
		procExitEnumThreadWnd.Call(uintptr(windows.GetCurrentThreadId()), find, 0)
		if app == 0 {
			panic("missing MyGoApp")
		}
		const wmPowerBroadcast = 0x218
		for _, event := range []uintptr{0x04, 0x12} { // suspend, automatic resume
			sendMessageW.Call(app, wmPowerBroadcast, event, 0)
			select {
			case <-updateChecks.changed:
				if _, _, sleeping := updateChecks.next(); sleeping != (event == 0x04) {
					panic("wrong power state")
				}
			case <-time.After(2 * time.Second):
				panic("missed power broadcast")
			}
		}
		const wmEndSession = 0x16
		sendMessageW.Call(app, wmEndSession, 0, 0)
		if _, err := os.Stat(record); err != nil {
			panic("cancelled shutdown stopped the service")
		}
		sendMessageW.Call(app, wmEndSession, 1, 0x80000000)
		if _, err := os.Stat(record); !os.IsNotExist(err) {
			panic("proxy not restored before WM_ENDSESSION returned")
		}
		exitUser32.NewProc("PostQuitMessage").Call(0)
	})
	if err = mygo.App.Run(); err != nil {
		panic(err)
	}
	cleanupNativeWindowsBeforeExit()
}

func TestIsOwnedExitCleanupClass(t *testing.T) {
	for _, owned := range []string{"MyGoApp", "MyGoWindow", "MyGoCaption", "YouYu.Companion"} {
		if !isOwnedExitCleanupClass(owned) {
			t.Fatalf("expected %q to be cleaned up before ExitProcess", owned)
		}
	}
	for _, system := range []string{"IME", "MSCTFIME UI", "OleMainThreadWndClass", "Shell_TrayWnd", ""} {
		if isOwnedExitCleanupClass(system) {
			t.Fatalf("system window class %q must not be destroyed by exit cleanup", system)
		}
	}
}

func TestCleanupOwnedThreadWindowsDestroysAppWindow(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	className, err := windows.UTF16PtrFromString("MyGoApp")
	if err != nil {
		t.Fatal(err)
	}
	mod, _, _ := exitKernel32.NewProc("GetModuleHandleW").Call(0)
	cb := windows.NewCallback(func(hwnd, msg, wp, lp uintptr) uintptr {
		r, _, _ := procExitDefWndProcW.Call(hwnd, msg, wp, lp)
		return r
	})
	type wndClassExW struct {
		size       uint32
		style      uint32
		wndProc    uintptr
		clsExtra   int32
		wndExtra   int32
		instance   uintptr
		icon       uintptr
		cursor     uintptr
		background uintptr
		menuName   *uint16
		className  *uint16
		iconSm     uintptr
	}
	wc := wndClassExW{
		wndProc:   cb,
		instance:  mod,
		className: className,
	}
	wc.size = uint32(unsafe.Sizeof(wc))
	_, _, _ = exitUser32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, err := exitUser32.NewProc("CreateWindowExW").Call(
		0, uintptr(unsafe.Pointer(className)), 0, 0,
		0, 0, 0, 0, 0, 0, mod, 0,
	)
	if hwnd == 0 {
		t.Fatalf("CreateWindowExW failed: %v", err)
	}
	destroyed, foundApp := cleanupOwnedThreadWindows()
	if destroyed < 1 || !foundApp {
		t.Fatalf("cleanupOwnedThreadWindows() = (%d, %v), want (>=1, true)", destroyed, foundApp)
	}
	if alive, _, _ := exitUser32.NewProc("IsWindow").Call(hwnd); alive != 0 {
		_, _, _ = procExitDestroyWindow.Call(hwnd)
		t.Fatal("MyGoApp window survived exit cleanup")
	}
}
