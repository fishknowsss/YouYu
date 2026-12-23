//go:build windows

package main

import (
	"runtime"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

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
