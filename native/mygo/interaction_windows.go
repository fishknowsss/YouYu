//go:build windows && youyucheck

package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
)

// Exercise real layered-window hit testing without moving the user's cursor
// or sending input to the foreground application.
func init() { checkPetInput = checkLayeredPet }

func pinCheckWindow(w *mygo.Window) {
	w.SetVisibleOnAllWorkspaces(true)
	w.SetAlwaysOnTop(true)
}

func checkLayeredPet() error {
	p := interactionProbe
	under := p.window.NativeHandle()
	pet := desktop.petWindow().NativeHandle()
	point := desktopUser32.NewProc("WindowFromPoint")
	ancestor := desktopUser32.NewProc("GetAncestor")
	post := desktopUser32.NewProc("PostMessageW")
	var bounds physicalRect
	if ok, _, err := getWindowRect.Call(pet, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
		return err
	}
	hit := func(x, y int32) uintptr {
		px := bounds.Left + (bounds.Right-bounds.Left)*x/190
		py := bounds.Top + (bounds.Bottom-bounds.Top)*y/212
		hwnd, _, _ := point.Call(uintptr(uint32(px)) | uintptr(uint32(py))<<32)
		root, _, _ := ancestor.Call(hwnd, 2)
		return root
	}
	if err := nativeUntil(func() bool {
		return hit(12, 12) == under && hit(102, 120) == pet && hit(80, 150) == pet
	}); err != nil {
		return fmt.Errorf("transparent corner or visible sprite hit test failed: %w", err)
	}
	send := func(msg, key uintptr, accepted func() bool) error {
		if ok, _, err := post.Call(pet, msg, key, 0); ok == 0 {
			return err
		}
		return nativeUntil(func() bool {
			var ok bool
			_, _ = desktop.perform(context.Background(), func() (DesktopReply, error) {
				ok = desktop.pet != nil && accepted()
				return DesktopReply{}, nil
			})
			return ok
		})
	}
	// Dispatch the captured drag inside one UI turn so that no other
	// application receives any of the test messages.
	deliver := desktopUser32.NewProc("SendMessageW")
	at := func(x, y int32) uintptr {
		return uintptr(uint16((bounds.Right-bounds.Left)*x/190)) | uintptr(uint16((bounds.Bottom-bounds.Top)*y/212))<<16
	}
	mygo.RunOnMain(func() {
		deliver.Call(pet, 0x201, 1, at(102, 120))
		deliver.Call(pet, 0x200, 1, at(150, 84))
		deliver.Call(pet, 0x202, 0, at(150, 84))
	})
	var moved physicalRect
	if err := nativeUntil(func() bool {
		var complete bool
		_, _ = desktop.perform(context.Background(), func() (DesktopReply, error) {
			complete = p.drags == 1 && p.drops == 1 && desktop.drag == nil
			return DesktopReply{}, nil
		})
		if !complete {
			return false
		}
		ok, _, _ := getWindowRect.Call(pet, uintptr(unsafe.Pointer(&moved)))
		return ok != 0 && abs(int(moved.Left-bounds.Left-(bounds.Right-bounds.Left)*48/190)) <= 2 &&
			abs(int(moved.Top-bounds.Top+(bounds.Bottom-bounds.Top)*36/212)) <= 2
	}); err != nil {
		return fmt.Errorf("native drag moved by %d x %d: %w", moved.Left-bounds.Left, moved.Top-bounds.Top, err)
	}
	fmt.Printf("Native drag: %d display(s), %d x %d pixels\n", len(mygo.Screen.Displays()), moved.Left-bounds.Left, moved.Top-bounds.Top)
	if err := send(0x100, 13, func() bool { return p.waves > 0 && desktop.pet.focus && desktop.state == "wave" }); err != nil {
		return fmt.Errorf("keyboard activation: %w", err)
	}
	if err := send(0x203, 0, func() bool { return desktop.main.IsVisible() && desktop.state == "jump" }); err != nil {
		return fmt.Errorf("double click: %w", err)
	}
	x := moved.Left + (moved.Right-moved.Left)*2/5
	y := moved.Top + (moved.Bottom-moved.Top)*3/5
	if err := checkPetContextMenu(pet, x, y, uintptr(uint16(x))|uintptr(uint16(y))<<16); err != nil {
		return err
	}
	if err := checkPetContextMenu(pet, (moved.Left+moved.Right)/2, (moved.Top+moved.Bottom)/2, ^uintptr(0)); err != nil {
		return err
	}
	fmt.Println("Native pet: transparent corner to underlay, body to sprite, Enter and double click passed")
	mygo.RunOnMain(func() { p.window.Destroy() })
	return nil
}

// Deliver pointer and keyboard menu requests without moving the user's cursor.
func checkPetContextMenu(pet uintptr, x, y int32, info uintptr) error {
	screen := pointerScreen(mygo.Point{X: int(x), Y: int(y)}, mygo.Screen.Displays(), mygo.Screen.PrimaryDisplay())
	scale := screen.ScaleFactor
	atClick := mygo.Point{X: int(math.Round(float64(x) / scale)), Y: int(math.Round(float64(y) / scale))}
	sendMessageW.Call(pet, 0x7b, pet, info)
	var actual mygo.Rectangle
	if err := nativeUntil(func() bool {
		mygo.RunOnMain(func() {
			if shownPet != nil && shownPet.quick != nil {
				actual = shownPet.quick.Bounds()
				shownPet.closeMenu()
			}
		})
		return actual.Width > 0
	}); err != nil {
		return fmt.Errorf("pet context menu missing: %w", err)
	}
	expected := petMenuBounds(screen.WorkArea, atClick, actual.Height, 1)
	if abs(actual.X-expected.X) > 1 || abs(actual.Y-expected.Y) > 1 {
		return fmt.Errorf("context menu at %+v opened at %+v, want %+v", atClick, actual, expected)
	}
	fmt.Printf("Native context menu at %+v opened at %+v\n", atClick, actual)
	return nil
}

func checkNativeWindowControls(w *mygo.Window) error {
	const (
		wmSysCommand      = 0x0112
		scMaximize        = 0xf030
		wmNCLButtonDblClk = 0x00a3
		htCaption         = 2
	)
	if w.IsMaximizable() || w.IsMaximized() || w.IsFullScreen() {
		return fmt.Errorf("unexpected Windows maximize or full screen state")
	}
	sendMessageW.Call(w.NativeHandle(), wmSysCommand, scMaximize, 0)
	sendMessageW.Call(w.NativeHandle(), wmNCLButtonDblClk, htCaption, 0)
	return nil
}

func checkPlatformLayout(w *mygo.Window) error {
	original := mainContentBounds(w)
	area := chooseDisplay(desktopDisplays(), windowMonitor(w), "", original).WorkArea
	var expanded atomic.Bool
	defer w.OnMaximize(func() { expanded.Store(true) })()
	defer w.OnEnterFullScreen(func() { expanded.Store(true) })()
	matches := func(actual, want mygo.Rectangle) bool {
		return abs(actual.X-want.X) <= 1 && abs(actual.Y-want.Y) <= 1 && abs(actual.Width-want.Width) <= 1 && abs(actual.Height-want.Height) <= 1
	}
	fit := func(ctx context.Context) bool {
		b := mainContentBounds(w)
		ok, err := nativeEvalContext(ctx, w, fmt.Sprintf(`const surface=document.querySelector('.advanced-shell .main-surface')?.getBoundingClientRect();
  const brand=document.querySelector('.mac-titlebar-brand')?.getBoundingClientRect();
  const workspace=document.querySelector('.main-surface .workspace')?.getBoundingClientRect();
  const button=document.querySelector('.mac-mode-button')?.getBoundingClientRect();
  const inset=parseFloat(getComputedStyle(document.documentElement).getPropertyValue('--mygo-titlebar-inset-right'))||138;
  const zoom=Number(getComputedStyle(document.querySelector('.advanced-shell')).zoom);
  return !!surface && !!brand && !!button && brand.right<=button.left && button.right<=innerWidth-inset &&
   !!workspace && Math.abs(brand.left-workspace.left)<=2 && surface.height>=548*zoom-1 &&
   !document.fullscreenElement && !document.documentElement.dataset.youyuTransition &&
   Math.abs(innerWidth-%d)<=1 && Math.abs(innerHeight-%d)<=1 &&
   Math.abs(surface.right-innerWidth)<=1 && Math.abs(surface.bottom-innerHeight)<=1 &&
   Number(getComputedStyle(document.getElementById('root')).opacity)>=.99;`, b.Width, b.Height))
		return err == nil && ok == true
	}
	narrow := original
	narrow.Width = max(380, min(original.Width-32, area.Width/2))
	minimum := centeredFrame(original, 380, 420, area)
	short := centeredFrame(original, original.Width, 420, area)
	for _, bounds := range []mygo.Rectangle{narrow, minimum, short, original} {
		setMainContentBounds(w, bounds)
		if err := nativePageUntil(func(ctx context.Context) bool { return matches(mainContentBounds(w), bounds) && fit(ctx) }); err != nil {
			return fmt.Errorf("Windows resize to %+v: got %+v: %w", bounds, mainContentBounds(w), err)
		}
	}
	fmt.Printf("Windows professional resize and caption clearance passed at widths %d, %d, %d and height %d\n", original.Width, narrow.Width, minimum.Width, short.Height)
	if err := checkWindowsPetMenu(); err != nil {
		return err
	}
	// Only a disposable GitHub-hosted desktop exercises the real shell hotkeys.
	if os.Getenv("YOUYU_VERIFY_WIN_SNAP") != "1" {
		return nil
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || !verifyWindow || liveNetworkCheck {
		return fmt.Errorf("Windows snap requires an isolated hosted desktop")
	}
	foreground := desktopUser32.NewProc("GetForegroundWindow")
	key := desktopUser32.NewProc("keybd_event")
	scanCode := desktopUser32.NewProc("MapVirtualKeyW")
	hwnd := w.NativeHandle()
	focused := func() bool { active, _, _ := foreground.Call(); return active == hwnd }
	press := func(code uintptr, win bool) error {
		if !focused() {
			w.Focus()
			if err := nativeUntil(focused); err != nil {
				return fmt.Errorf("test window lacks focus: %w", err)
			}
		}
		// Deliver the modifier and arrow separately. Back-to-back synthetic
		// press/release events can miss the shell's restore command.
		const hold = 80 * time.Millisecond
		scan, _, _ := scanCode.Call(code, 0)
		var flags uintptr
		if win {
			flags = 1 // Extended keys: Windows and the navigation arrows.
			key.Call(0x5b, 0x5b, flags, 0)
			time.Sleep(hold)
		}
		key.Call(code, scan, flags, 0)
		time.Sleep(hold)
		key.Call(code, scan, flags|2, 0)
		if win {
			time.Sleep(hold)
			key.Call(0x5b, 0x5b, flags|2, 0)
		}
		time.Sleep(700 * time.Millisecond)
		return nil
	}
	for _, code := range []uintptr{0x7a, 0x26} { // F11, Win+Up
		if err := press(code, code == 0x26); err != nil {
			return err
		}
		if expanded.Load() || w.IsFullScreen() || w.IsMaximized() || !matches(mainContentBounds(w), original) || !fit(context.Background()) {
			return fmt.Errorf("expanded after key %#x: %+v", code, mainContentBounds(w))
		}
	}
	const left, right = 0x25, 0x27
	if !focused() {
		return fmt.Errorf("test window lost focus before interactive resizing")
	}
	// Start the system right-border sizing loop and adjust it through the keyboard.
	const wmSysCommand, sizeRight = 0x0112, 0xf002
	if ok, _, err := desktopUser32.NewProc("PostMessageW").Call(hwnd, wmSysCommand, sizeRight, 0); ok == 0 {
		return fmt.Errorf("start interactive resize: %w", err)
	}
	time.Sleep(350 * time.Millisecond)
	if err := press(left, false); err != nil {
		return err
	}
	if err := press(0x0d, false); err != nil {
		return err
	}
	if err := nativePageUntil(func(ctx context.Context) bool { return mainContentBounds(w).Width < original.Width && fit(ctx) }); err != nil {
		return fmt.Errorf("manual size failed %v: %w", mainContentBounds(w), err)
	}
	fmt.Printf("Interactive right border resize %+v -> %+v passed\n", original, mainContentBounds(w))
	setMainContentBounds(w, original)
	if err := nativePageUntil(func(ctx context.Context) bool { return matches(mainContentBounds(w), original) && fit(ctx) }); err != nil {
		return err
	}
	for _, side := range []uintptr{left, right} {
		if err := press(side, true); err != nil {
			return err
		}
		if err := nativePageUntil(func(ctx context.Context) bool {
			b := mainContentBounds(w)
			edge := b.X - area.X
			if side == right {
				edge = b.X + b.Width - area.X - area.Width
			}
			return mainWindowSnapped(w) && abs(edge) <= 16 && abs(b.Width-area.Width/2) <= 16 && fit(ctx)
		}); err != nil {
			return fmt.Errorf("Win+%#x snap: work=%+v content=%+v arranged=%t: %w", side, area, mainContentBounds(w), mainWindowSnapped(w), err)
		}
		snapped := mainContentBounds(w)
		for _, mode := range []string{"easy", "advanced"} {
			if _, err := nativeEval(w, `document.querySelector('.mac-mode-button').click();return true;`); err != nil {
				return err
			}
			if err := nativePageUntil(func(ctx context.Context) bool {
				ready, err := nativeEvalContext(ctx, w, fmt.Sprintf(`return !document.documentElement.dataset.youyuTransition && document.documentElement.dataset.youyuMode===%q;`, mode))
				return err == nil && ready == true
			}); err != nil || !mainWindowSnapped(w) || !matches(mainContentBounds(w), snapped) {
				return fmt.Errorf("lost snap changing to %s: %+v -> %+v (%v)", mode, snapped, mainContentBounds(w), err)
			}
		}
		if err := press(left+right-side, true); err != nil {
			return err
		}
		if err := nativePageUntil(func(ctx context.Context) bool {
			if mainWindowSnapped(w) || !matches(mainContentBounds(w), original) || !fit(ctx) {
				return false
			}
			// WebView2 may still be presenting the snapped surface after the HWND
			// has its original bounds. Confirm presentation before testing reload.
			stable, err := nativeEvalContext(ctx, w, `
				const size = [innerWidth, innerHeight];
				for (let i = 0; i < 2; i++) {
					await new Promise(requestAnimationFrame);
					if (document.hidden || innerWidth !== size[0] || innerHeight !== size[1]) return false;
				}
				return true;`)
			return err == nil && stable == true && !mainWindowSnapped(w) && matches(mainContentBounds(w), original) && fit(ctx)
		}); err != nil || expanded.Load() {
			return fmt.Errorf("restore after Win+%#x: %+v -> %+v (%v)", side, original, mainContentBounds(w), err)
		}
		fmt.Printf("Windows snap key %#x, bounds %+v: both modes and restore passed\n", side, snapped)
	}
	return nil
}

func checkWindowsPetMenu() error {
	screen := mygo.Screen.PrimaryDisplay()
	work := screen.WorkArea
	at := mygo.Point{X: work.X + work.Width - 16, Y: work.Y + work.Height - 16}
	d := &Desktop{petVisible: true, petDisplay: screen, pet: &petWindow{bounds: work}}
	var problem error
	mygo.RunOnMain(func() {
		d.openPetMenu(at)
		defer d.pet.closeMenu()
		menu := d.pet.quick
		parent := menu.Bounds()
		wantX := max(work.X+6, at.X-6-parent.Width)
		wantY := max(work.Y+6, at.Y-6-parent.Height)
		if menu.IsMovable() || abs(parent.X-wantX) > 1 || abs(parent.Y-wantY) > 1 {
			problem = fmt.Errorf("pet menu at %+v opened at %+v", at, parent)
			return
		}
		fmt.Printf("Windows pet menu at %+v opened at %+v\n", at, parent)
		if expanded, ok, _ := petCascadeBounds(work, parent); ok {
			positionWindow(menu, expanded, screen.ScaleFactor)
			if got := menu.Bounds(); menu.IsMovable() || abs(got.X-expanded.X) > 1 || abs(got.Width-expanded.Width) > 1 {
				problem = fmt.Errorf("pet submenu expected %+v, got %+v", expanded, got)
			}
		}
	})
	return problem
}
