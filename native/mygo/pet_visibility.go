package main

import (
	"log"
	"runtime"
	"time"
)

const fullscreenInterval = 450 * time.Millisecond

// Requested visibility and temporary full-screen suppression are independent.
// Release only after two clear samples to avoid flicker during task switches.
type fullscreenGuard struct {
	suppressed bool
	clear      int
	next       time.Time
}

func (g *fullscreenGuard) sample(fullscreen bool) bool {
	before := g.suppressed
	if fullscreen {
		g.suppressed = true
		g.clear = 0
	} else if g.suppressed {
		g.clear++
		if g.clear >= 2 {
			g.suppressed = false
			g.clear = 0
		}
	}
	return g.suppressed != before
}

// Called exclusively on the desktop request loop. A hidden pet incurs no timer
// and no native probing. macOS uses its own Spaces behavior.
func (d *Desktop) updateFullscreen(now time.Time) {
	if runtime.GOOS != "windows" || !d.petVisible || d.pet == nil || !d.petReady || d.drag != nil || now.Before(d.fullscreen.next) {
		return
	}
	d.fullscreen.next = now.Add(fullscreenInterval)
	if !d.fullscreen.sample(fullscreenOnPetDisplay(d.pet.NativeHandle())) {
		return
	}
	// Native ShowWindow(SW_HIDE) need not change document.hidden in WebView2.
	if err := PetSuppressed.Emit(d.pet, d.fullscreen.suppressed); err != nil && !d.stopping.Load() {
		log.Printf("桌宠可见状态同步失败: %v", err)
	}
	if d.fullscreen.suppressed {
		d.resetDock()
		d.petNearCursor = false
		d.pet.Hide()
	} else if !verifyWindow {
		d.pet.ShowInactive()
	}
	d.layoutNotice()
}
