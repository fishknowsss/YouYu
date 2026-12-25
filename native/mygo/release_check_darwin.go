//go:build youyucheck

package main

import (
	"errors"
	"fmt"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"time"
)

// Weak references verify native deallocation independently of Go's window list.
func observeWindowRelease(w *mygo.Window) func() error {
	var refs objc.ID
	sel := objc.RegisterName
	mygo.RunOnMain(func() {
		win := objc.ID(w.NativeHandle())
		views := win.Send(sel("contentView")).Send(sel("subviews"))
		for i, n := uintptr(0), uintptr(views.Send(sel("count"))); i < n; i++ {
			v := views.Send(sel("objectAtIndex:"), i)
			if v.Send(sel("isKindOfClass:"), objc.GetClass("WKWebView")) != 0 {
				refs = objc.ID(objc.GetClass("NSPointerArray")).Send(sel("weakObjectsPointerArray")).Send(sel("retain"))
				refs.Send(sel("addPointer:"), win)
				refs.Send(sel("addPointer:"), v)
				break
			}
		}
	})
	return func() error {
		if refs == 0 {
			return errors.New("no WKWebView observed before hibernation")
		}
		defer mygo.RunOnMain(func() { refs.Send(sel("release")) })
		var window, web bool
		err := nativeUntilFor(5*time.Second, func() bool {
			mygo.RunOnMain(func() {
				window = refs.Send(sel("pointerAtIndex:"), uintptr(0)) != 0
				web = refs.Send(sel("pointerAtIndex:"), uintptr(1)) != 0
			})
			return !window && !web
		})
		if err != nil {
			return fmt.Errorf("native retention NSWindow=%t WKWebView=%t: %w", window, web, err)
		}
		fmt.Println("Released NSWindow and WKWebView")
		return nil
	}
}
