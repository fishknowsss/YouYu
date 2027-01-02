// SPDX-License-Identifier: GPL-3.0-only
package main

import _ "embed"

//go:embed assets/YouYuSansSC.ttf
var nativeSansSC string

const desktopFamily = "Inter, YouYuSansSC, Segoe UI Variable, Segoe UI, Microsoft YaHei UI"

func registerPlatformFont() {
	registerEmbeddedFont(nativeSansSC, "YouYuSansSC")
}
