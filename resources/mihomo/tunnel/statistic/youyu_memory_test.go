// SPDX-License-Identifier: GPL-3.0-only
package statistic

import (
	"runtime/debug"
	"testing"
)

func TestYouYuMemory(t *testing.T) {
	t.Setenv("YOUYU_MANAGED_STDIN", "1")
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(48 << 20))
	m := new(Manager)
	adjust := m.desktopMemoryController()
	for i := 0; i < 1024; i++ {
		m.connections.Store(string(rune(i)), nil)
	}
	adjust()
	if budget := debug.SetMemoryLimit(-1); budget <= 128<<20 || budget > 160<<20 {
		t.Fatal(budget)
	}
	for i := 0; i < 1024; i++ {
		m.connections.Delete(string(rune(i)))
	}
	adjust()
	if debug.SetMemoryLimit(-1) != 48<<20 || desktopMemoryBudget(1<<30) > 768<<20 {
		t.Fatal("desktop memory budget did not reset or exceeded cap")
	}
}
