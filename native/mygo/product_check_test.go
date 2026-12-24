//go:build youyucheck

package main

import "testing"

func TestFirstPaintConfirmation(t *testing.T) {
	first := readReopenTiming(`{"shell":1123,"frame":1282,"painted":0,"now":1689,"hidden":false}`)
	if !first.canConfirm() || first.paintedInTime() {
		t.Fatal("first frame may extend observation but cannot pass without paint")
	}
	painted := readReopenTiming(`{"painted":1781,"now":1847,"hidden":false}`)
	if !painted.canConfirm() || !painted.paintedInTime() {
		t.Fatal("visible WebKit document already painted within its deadline")
	}
	for _, state := range []string{
		"", `{"painted":0,"now":1847,"hidden":false}`,
		`{"painted":1781,"now":1847,"hidden":true}`,
		`{"painted":1781,"now":1847}`,
		`{"painted":1781,"now":1234,"hidden":false}`,
		`{"painted":3000,"now":3100,"hidden":false}`,
	} {
		if doc := readReopenTiming(state); doc.canConfirm() || doc.paintedInTime() {
			t.Errorf("unexpected confirmation for %q", state)
		}
	}
}
