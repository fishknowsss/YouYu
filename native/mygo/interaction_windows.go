//go:build windows && youyucheck

package main

import (
	"context"
	"fmt"
	"unsafe"

	"github.com/egoist/mygo"
)

// Exercise real layered-window hit testing without moving the user's cursor
// or sending input to the foreground application.
func init() { checkPetInput = checkLayeredPet }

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
	fmt.Println("Native pet: transparent corner to underlay, body to sprite, Enter and double click passed")
	mygo.RunOnMain(func() { p.window.Destroy() })
	return nil
}
