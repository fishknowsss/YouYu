//go:build youyucheck

package main

import (
	"fmt"
	"github.com/egoist/mygo"
	"time"
)

func observeWindowRelease(_ *mygo.Window) func() error {
	before := browserExits.Load()
	return func() error {
		if err := nativeUntilFor(5*time.Second, func() bool { return browserExits.Load() > before && webViewSession.BrowsersReleased() }); err != nil {
			return fmt.Errorf("WebView2 exit event=%v handles released=%v: %w", browserExits.Load() > before, webViewSession.BrowsersReleased(), err)
		}
		fmt.Println("Received BrowserProcessExited and released WebView2 handles")
		return nil
	}
}
