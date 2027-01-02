//go:build windows

package main

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

func TestWindowsTrayLiteralNodeNames(t *testing.T) {
	const node = "A&B && C"
	v := traySnapshotView{Status: "running", Mode: "rule", CurrentNode: node, Nodes: []trayNodeView{{Name: node}}}
	items := buildProductTrayItems(&Desktop{}, v)
	var label string
	for _, item := range items {
		if item.ID == "nodes" {
			label = item.Submenu[len(item.Submenu)-1].Label
		}
	}
	dc, _, err := petNewDC.Call(0)
	if dc == 0 {
		t.Fatal(err)
	}
	defer petFreeDC.Call(dc)
	draw := desktopUser32.NewProc("DrawTextW")
	width := func(s string, flags uintptr) int32 {
		var rect physicalRect
		text := windows.StringToUTF16Ptr(s)
		if ok, _, err := draw.Call(dc, uintptr(unsafe.Pointer(text)), ^uintptr(0), uintptr(unsafe.Pointer(&rect)), flags|0x420); ok == 0 {
			t.Fatal(err)
		}
		return rect.Right
	}
	// Compare Win32's menu mnemonic layout with literal text.
	for got, want := range map[string]string{label: node, items[0].Label: formatTrayStatusLine(v)} {
		if width(got, 0x100000) != width(want, 0x800) {
			t.Errorf("menu rendered %q with missing characters", got)
		}
	}
	pet := newPetMenu(&Desktop{}, v, "light")
	nodes := pet.loadNodes()
	if nodes[len(nodes)-1].Label != node || pet.node != node || !strings.Contains(formatTrayTooltip(v), node) {
		t.Fatal("non-menu text should retain the original name")
	}
}

func TestWindowsTrayTooltipLongName(t *testing.T) {
	v := traySnapshotView{Status: "running", CurrentNode: strings.Repeat("沪", 118) + "𠮷野", CurrentDelay: 42}
	for _, local := range []bool{false, true} {
		v.LocalOnly = local
		tip := formatTrayTooltip(v)
		var buf [128]uint16
		copy(buf[:127], utf16.Encode([]rune(tip)))
		rendered := windows.UTF16ToString(buf[:])
		if rendered != tip || !strings.Contains(rendered, "…") || !local && !strings.HasSuffix(rendered, "(42 ms)") {
			t.Errorf("tooltip truncated on Windows: %q", rendered)
		}
	}
}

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

func TestWindowsIconAssetInventory(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("assets", "icon-windows.ico"))
	if err != nil {
		t.Fatalf("read icon-windows.ico: %v", err)
	}
	if len(data) < 6 {
		t.Fatalf("icon-windows.ico too short: %d bytes", len(data))
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	wantSizes := []int{16, 20, 24, 30, 32, 36, 40, 48, 64, 128, 256}
	if count != len(wantSizes) {
		t.Fatalf("icon-windows.ico frame count = %d, want %d", count, len(wantSizes))
	}
	got := map[int]bool{}
	for i := 0; i < count; i++ {
		off := 6 + i*16
		w := int(data[off])
		if w == 0 {
			w = 256
		}
		h := int(data[off+1])
		if h == 0 {
			h = 256
		}
		sz := binary.LittleEndian.Uint32(data[off+8 : off+12])
		pos := binary.LittleEndian.Uint32(data[off+12 : off+16])
		if int(pos+sz) > len(data) {
			t.Fatalf("frame %d out of bounds", i)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(data[pos : pos+sz]))
		if err != nil || cfg.Width != w || cfg.Height != h || w != h {
			t.Fatalf("frame %d declared %dx%d decoded %dx%d err=%v", i, w, h, cfg.Width, cfg.Height, err)
		}
		got[w] = true
	}
	for _, want := range wantSizes {
		if !got[want] {
			t.Fatalf("icon-windows.ico missing %dx%d frame", want, want)
		}
	}

	onImg, err := png.Decode(bytes.NewReader(windowsTrayIcon))
	if err != nil {
		t.Fatalf("decode connected tray icon: %v", err)
	}
	offImg, err := png.Decode(bytes.NewReader(windowsTrayDisconnectedIcon))
	if err != nil {
		t.Fatalf("decode disconnected tray icon: %v", err)
	}
	if onImg.Bounds().Dx() != 64 || onImg.Bounds().Dy() != 64 || offImg.Bounds().Dx() != 64 || offImg.Bounds().Dy() != 64 {
		t.Fatalf("tray icons must be 64x64, got on=%v off=%v", onImg.Bounds(), offImg.Bounds())
	}
	// Sample upper tile body: connected is brand purple (B clearly > G), disconnected is neutral gray.
	onR, onG, onB, onA := onImg.At(32, 12).RGBA()
	offR, offG, offB, offA := offImg.At(32, 12).RGBA()
	if onA == 0 || offA == 0 {
		t.Fatalf("expected opaque tile body sample, got alpha on=%d off=%d", onA>>8, offA>>8)
	}
	if int(onB>>8)-int(onG>>8) < 25 || int(onR>>8)-int(onG>>8) < 15 {
		t.Fatalf("connected tray tile should remain brand purple, got rgb(%d,%d,%d)", onR>>8, onG>>8, onB>>8)
	}
	if d := int(offB>>8) - int(offR>>8); d < -16 || d > 16 {
		t.Fatalf("disconnected tray tile should remain neutral gray, got rgb(%d,%d,%d)", offR>>8, offG>>8, offB>>8)
	}
}

func TestNativeMovingButtonHit(t *testing.T) {
	point := func(x, y int16) uintptr { return uintptr(uint16(x)) | uintptr(uint16(y))<<16 }
	frames := []modeButtonFrame{
		{1032, physicalRect{191, 108, 268, 136}},
		{1016, physicalRect{152, 95, 229, 123}},
	}
	// A point sent at (172,101) went to HTTOPLEFT 29 ms later.
	if !hitMovingButton(frames, 1003, 1032, point(172, 101)) ||
		hitMovingButton(frames, 1017, 1032, point(172, 101)) ||
		hitMovingButton(frames, 1003, 1032, point(150, 94)) ||
		hitMovingButton(frames, 1003, 1100, point(172, 101)) {
		t.Fatal("wrong button or resize target")
	}
	// The WM_NCLBUTTONDOWN observed on the hosted VM was stamped as the
	// frame changed. The press was still inside the prior button padding.
	vm := []modeButtonFrame{{486828, movingButtonBounds(physicalRect{168, 93, 856, 621}, 1)}}
	if !hitMovingButton(vm, 486828, 486828, point(181, 104)) || hitMovingButton(vm, 486828, 486828, point(167, 104)) {
		t.Fatal("moving target diverged from the native button bounds")
	}
	second := []modeButtonFrame{{2, physicalRect{-500, -120, -346, -64}}}
	if !hitMovingButton(second, ^uint32(0)-9, 6, point(-401, -79)) {
		t.Fatal("negative display coordinates or tick rollover")
	}
}

func TestNativeButtonArrival(t *testing.T) {
	var a buttonArrival
	m := &frameMotion{}
	box := movingButtonBounds(physicalRect{134, 81, 890, 631}, 1)
	start := petPoint{117, 83}
	target := petPoint{189, 107}
	now := time.Now()
	if a.approach(m, start, box, now) || !a.approach(m, target, box, now) || !a.approach(m, target, box, now.Add(45*time.Millisecond)) || a.approach(m, petPoint{195, 107}, box, now.Add(61*time.Millisecond)) {
		t.Fatal("pointer delivery interval extended or cut short")
	}
	if a.approach(m, target, physicalRect{221, 111, 331, 165}, now) || a.approach(m, target, box, now) || a.approach(&frameMotion{}, start, box, now) {
		t.Fatal("window travel or a new spring was mistaken for pointer input")
	}
	from := mygo.Rectangle{X: 134, Y: 81, Width: 754, Height: 550}
	to := mygo.Rectangle{X: 196, Y: 103, Width: 630, Height: 506}
	for range 5 {
		from = presentNativeFrame(from, to, true)
		if from.X >= int(target.X)-8 || from.Y >= int(target.Y)-8 {
			t.Fatal("pointer fell onto the sizing frame", from)
		}
	}
}
