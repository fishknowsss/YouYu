// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	_ "embed"
	"log"
	"runtime"
	"sync"
	"unsafe"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/InterVariable.ttf
var nativeInter string

// MyGo reads registered fonts in place for the life of the process.
// Embedding a string keeps the font in the read-only image on Windows.
func registerEmbeddedFont(data, family string) {
	if err := ui.RegisterFont(unsafe.Slice(unsafe.StringData(data), len(data)), family); err != nil {
		log.Printf("%s: %v", family, err)
	}
}

var registerMainFonts = sync.OnceFunc(func() {
	registerEmbeddedFont(nativeInter, "Inter")
	registerPlatformFont()
})

func desktopTypography() s.Attr {
	return s.Of(s.Font(desktopFamily), s.FontFeatures(desktopFeatures), s.LineHeight(textLeading))
}

// DirectWrite rounds the ends of mixed text runs differently at 1x.
// Re-evaluate on display changes, including while a popover is open.
func directWriteAt1x(delta float32) func() float32 {
	ctx := ui.Current()
	return func() float32 {
		if runtime.GOOS == "windows" && ctx.Scale().Get()*ctx.Zoom() == 1 {
			return delta
		}
		return 0
	}
}
