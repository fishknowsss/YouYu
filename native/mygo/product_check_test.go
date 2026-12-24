//go:build youyucheck

package main

import "testing"

func TestFirstPaintConfirmation(t *testing.T) {
	if !paintedBeforeDeadline(`{"painted":1781,"now":1847,"hidden":false}`) {
		t.Fatal("visible WebKit document already painted within its deadline")
	}
	for _, state := range []string{
		"", `{"painted":0,"now":1847,"hidden":false}`,
		`{"painted":1781,"now":1847,"hidden":true}`,
		`{"painted":1781,"now":1847}`,
		`{"painted":1781,"now":1234,"hidden":false}`,
		`{"painted":3000,"now":3100,"hidden":false}`,
	} {
		if paintedBeforeDeadline(state) {
			t.Errorf("unexpected confirmation for %q", state)
		}
	}
}
