// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	_ "embed"
	"log"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/InterVariable.ttf
var nativeInter []byte

var registerMainFonts = sync.OnceFunc(func() {
	if err := ui.RegisterFont(nativeInter, "Inter"); err != nil {
		log.Printf("Inter: %v", err)
	}
	registerPlatformFont()
})

func desktopTypography() s.Attr {
	return s.Of(s.Font(desktopFamily), s.FontFeatures(desktopFeatures), s.LineHeight(textLeading))
}
