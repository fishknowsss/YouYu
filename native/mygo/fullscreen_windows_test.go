package main

import (
	"golang.org/x/sys/windows"
	"testing"
	"time"
)

func TestMatchingFullscreenAndClearStabilization(t *testing.T) {
	screen := physicalRect{-2560, -240, 0, 1200}
	for _, tc := range []struct {
		frame physicalRect
		match bool
	}{
		{screen, true}, {physicalRect{-2559, -241, -3, 1198}, true},
		{physicalRect{-2560, -240, 0, 1160}, false}, {physicalRect{0, 0, 2560, 1440}, false},
		{physicalRect{-2564, -240, 0, 1200}, false},
	} {
		if coversDisplay(tc.frame, screen) != tc.match {
			t.Fatalf("bad physical bounds: %+v", tc)
		}
	}
	var guard fullscreenGuard
	for i, tc := range []struct{ full, changed, hidden bool }{
		{true, true, true}, {true, false, true}, {false, false, true}, {true, false, true}, {false, false, true}, {false, true, false}, {false, false, false},
	} {
		if guard.sample(tc.full) != tc.changed || guard.suppressed != tc.hidden {
			t.Fatalf("sample %d: %+v", i, guard)
		}
	}
	d := Desktop{petVisible: true, fullscreen: fullscreenGuard{suppressed: true}}
	d.hidePetLocked(false)
	d.updateFullscreen(time.Now())
	if d.petVisible || d.fullscreen.suppressed || !d.fullscreen.next.IsZero() {
		t.Fatal("manual hide retained fullscreen probe")
	}
}

func TestReadOnlyDesktopProbe(t *testing.T) {
	// Use an existing desktop handle only as a monitor anchor. No active
	// window, shell or display settings are changed.
	shell, _, _ := getShellWindow.Call()
	if shell == 0 {
		t.Skip("no interactive desktop")
	}
	monitor, _, _ := monitorFromWindow.Call(shell, 2)
	if monitor == 0 {
		t.Fatal("cannot resolve shell monitor")
	}
	if !windows.IsWindow(windows.HWND(shell)) {
		t.Fatal("shell anchor invalid")
	}
	_ = fullscreenOnPetDisplay(shell)
	if fullscreenOnPetDisplay(0) {
		t.Fatal("invalid window matched")
	}
}
