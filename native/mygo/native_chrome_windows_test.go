//go:build windows

package main

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/egoist/mygo"
)

func TestResolveNativeDarkMode(t *testing.T) {
	darkReg := func() (uint32, bool) { return 0, true }
	lightReg := func() (uint32, bool) { return 1, true }
	missingReg := func() (uint32, bool) { return 0, false }

	cases := []struct {
		pref string
		reg  func() (uint32, bool)
		want bool
	}{
		{"dark", lightReg, true},
		{" DARK ", lightReg, true},
		{"light", darkReg, false},
		{" Light ", darkReg, false},
		{"system", darkReg, true},
		{"system", lightReg, false},
		{"", darkReg, true},
		{"", lightReg, false},
		{"system", missingReg, false},
		{"unknown", darkReg, true},
		{"system", nil, false},
	}
	for _, tc := range cases {
		if got := resolveNativeDarkMode(tc.pref, tc.reg); got != tc.want {
			t.Fatalf("resolveNativeDarkMode(%q) = %v, want %v", tc.pref, got, tc.want)
		}
	}
}

func TestNormalizeWindowDPI(t *testing.T) {
	for _, tc := range []struct {
		in   uint32
		want uint32
	}{
		{0, 96},
		{72, 96},
		{96, 96},
		{144, 144},
		{192, 192},
		{480, 480},
		{960, 96},
	} {
		if got := normalizeWindowDPI(tc.in); got != tc.want {
			t.Fatalf("normalizeWindowDPI(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestCalcMinFrameSize(t *testing.T) {
	frame := mygo.Rectangle{X: 100, Y: 100, Width: 916, Height: 609}
	content := mygo.Rectangle{X: 108, Y: 101, Width: 900, Height: 600}
	w, h := calcMinFrameSize(380, 420, frame, content)
	if w != 396 || h != 429 {
		t.Fatalf("got (%d, %d), want (396, 429)", w, h)
	}

	// Negative frame/content delta must never shrink below requested minimum content size.
	w, h = calcMinFrameSize(380, 420, mygo.Rectangle{Width: 300, Height: 300}, content)
	if w != 380 || h != 420 {
		t.Fatalf("negative border delta shrunk minimum: got (%d, %d), want (380, 420)", w, h)
	}

	if w, h := calcMinFrameSize(0, 420, frame, content); w != 0 || h != 0 {
		t.Fatalf("invalid minimum should return 0, got (%d, %d)", w, h)
	}
}

func TestCalcDPICorrectedContentBounds(t *testing.T) {
	work := mygo.Rectangle{X: 0, Y: 0, Width: 1280, Height: 680}

	// Below minimum content size after DPI rounding -> expands back to minimum.
	shrunk := mygo.Rectangle{X: 200, Y: 120, Width: 368, Height: 405}
	got := calcDPICorrectedContentBounds(shrunk, 380, 420, work)
	if got != (mygo.Rectangle{X: 200, Y: 120, Width: 380, Height: 420}) {
		t.Fatalf("shrunk bounds not restored: got %+v", got)
	}

	// Oversized window moved from high-res low-DPI screen onto smaller logical work area -> clamped to work area size while preserving drag origin.
	oversized := mygo.Rectangle{X: 900, Y: 400, Width: 1400, Height: 800}
	got = calcDPICorrectedContentBounds(oversized, 760, 520, work)
	if got != (mygo.Rectangle{X: 900, Y: 400, Width: 1280, Height: 680}) {
		t.Fatalf("oversized bounds not clamped to work area size: got %+v", got)
	}

	// Valid size straddling monitor edge during drag -> untouched (never yanked under cursor).
	straddling := mygo.Rectangle{X: -120, Y: 100, Width: 400, Height: 440}
	got = calcDPICorrectedContentBounds(straddling, 380, 420, work)
	if got != straddling {
		t.Fatalf("straddling window should not be yanked during drag: got %+v", got)
	}

	// Empty work area -> still enforces minimum without zeroing coordinates.
	got = calcDPICorrectedContentBounds(shrunk, 380, 420, mygo.Rectangle{})
	if got != (mygo.Rectangle{X: 200, Y: 120, Width: 380, Height: 420}) {
		t.Fatalf("empty work area altered origin: got %+v", got)
	}
}

func TestThemeSourceAndWindowIconScaling(t *testing.T) {
	for _, tc := range []struct {
		pref string
		want mygo.ThemeSource
	}{
		{"dark", mygo.ThemeDark},
		{" DARK ", mygo.ThemeDark},
		{"light", mygo.ThemeLight},
		{"system", mygo.ThemeSystem},
		{"", mygo.ThemeSystem},
	} {
		if got := themeSourceForPreference(tc.pref); got != tc.want {
			t.Fatalf("themeSourceForPreference(%q) = %q, want %q", tc.pref, got, tc.want)
		}
	}

	for _, tc := range []struct {
		dpi        uint32
		big, small int
	}{
		{96, 32, 16},
		{120, 40, 20},
		{144, 48, 24},
		{192, 64, 32},
	} {
		big, small := fallbackWindowIconSizes(tc.dpi)
		if big != tc.big || small != tc.small {
			t.Fatalf("fallbackWindowIconSizes(%d) = (%d, %d), want (%d, %d)", tc.dpi, big, small, tc.big, tc.small)
		}
	}

	for _, sz := range []int{16, 20, 24, 32} {
		out := scalePNGToSquare(windowsTrayIcon, sz)
		cfg, err := png.DecodeConfig(bytes.NewReader(out))
		if err != nil || cfg.Width != sz || cfg.Height != sz {
			t.Fatalf("scalePNGToSquare(%d) => %dx%d err=%v", sz, cfg.Width, cfg.Height, err)
		}
	}
}
