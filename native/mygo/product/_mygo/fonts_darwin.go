// SPDX-License-Identifier: GPL-3.0-only
package ui

import (
	"sync/atomic"

	"github.com/egoist/mygo/internal/text"
)

var desktopFontsStarted atomic.Bool

func (c *Context) PrepareDesktopFonts() {
	if c.e.desktopCSS && desktopFontsStarted.CompareAndSwap(false, true) {
		go text.PrepareDesktopBounds()
	}
}
