//go:build darwin

package main

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

func configureMainChrome(w *mygo.Window) {
	mygo.RunOnMain(func() {
		bounds := w.ContentBounds()
		// NSWindowToolbarStyleUnified (macOS 11+). Keep AppKit's circular
		// controls in one row, with its larger, inset toolbar margins.
		objc.ID(w.NativeHandle()).Send(objc.RegisterName("setToolbarStyle:"), int64(3))
		// AppKit changes the frame/content conversion when the toolbar style
		// changes. Restore the requested content size before recording it.
		w.SetContentBounds(bounds)
	})
}
