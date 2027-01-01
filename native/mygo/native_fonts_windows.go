// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	_ "embed"
	"log"

	"github.com/egoist/mygo/ui"
)

//go:embed assets/YouYuSansSC.ttf
var nativeSansSC []byte

const desktopFamily = "Inter, YouYuSansSC, Segoe UI Variable, Segoe UI, Microsoft YaHei UI"

func registerPlatformFont() {
	if err := ui.RegisterFont(nativeSansSC, "YouYuSansSC"); err != nil {
		log.Printf("YouYuSansSC: %v", err)
	}
}
