// SPDX-License-Identifier: GPL-3.0-only
package statistic

import (
	"os"
	"runtime/debug"
)

// Several thousand live TCP sockets alone exceed the desktop's 48 MiB target.
// Reuse the statistics tick and avoid changing the target for each socket.
func desktopMemoryBudget(active int) int64 {
	const base = 48 << 20
	if active < 128 {
		return base
	}
	if active >= 56*128 {
		return 768 << 20
	}
	return base + int64(active/128)*(13<<20)
}

func (m *Manager) desktopMemoryController() func() {
	if os.Getenv("YOUYU_MANAGED_STDIN") != "1" || debug.SetMemoryLimit(-1) != desktopMemoryBudget(0) {
		return func() {}
	}
	limit := desktopMemoryBudget(0)
	return func() {
		if next := desktopMemoryBudget(m.ActiveCount()); next != limit {
			debug.SetMemoryLimit(next)
			limit = next
		}
	}
}
