package main

import (
	"fmt"
	"math"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/pet"
)

func TestSignedWindowBounds(t *testing.T) {
	runWindowsUIFixture(t, "--test-signed-bounds")
}

// A frame that crosses zero used to shrink on every write. Use the real
// non-client borders on the child's initial thread with a hidden window.
func checkSignedWindowBounds() {
	w := mygo.NewWindow(mygo.WindowOptions{
		Hidden: true, Width: 380, Height: 420, UseContentSize: true,
		TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 52, Content: ui.View(func(*ui.Context) {}),
	})
	defer w.Destroy()
	for _, v := range []int{-487, -163, 0, 129} {
		b := mygo.Rectangle{X: v, Y: v, Width: 380, Height: 420}
		dpi := windowDPI(w.NativeHandle())
		setMainContentBounds(w, b)
		if dpi != windowDPI(w.NativeHandle()) {
			setMainContentBounds(w, b)
		}
		first, ok := clientPixels(w.NativeHandle())
		for range 20 {
			setMainContentBounds(w, mainContentBounds(w))
		}
		if last, valid := clientPixels(w.NativeHandle()); !ok || !valid || last != first || mainContentBounds(w) != b {
			panic(fmt.Sprintf("client area drifted for %+v: pixels %+v -> %+v", b, first, last))
		}
	}
}

func TestPetPixelDocking(t *testing.T) {
	for _, scale := range []float64{1, 1.25, 1.5, 1.75, 2} {
		for _, work := range []physicalRect{
			{0, 0, 1920, 1032}, {-1920, -348, 0, 684}, {-2537, -1401, -47, -30}, {1969, 41, 4480, 1440},
		} {
			a := logicalRect(work, scale)
			b := mygo.Rectangle{X: a.X, Y: a.Y, Width: pet.Width, Height: pet.Height}
			x, y := petPixelOrigin(b, scale, work)
			if x != int(work.Left) || y != int(work.Top) {
				t.Fatalf("top left at %.2f on %+v: %d,%d", scale, work, x, y)
			}
			b.X += a.Width - b.Width
			b.Y += a.Height - b.Height
			x, y = petPixelOrigin(b, scale, work)
			right := x + int(math.Round(pet.Width*scale))
			bottom := y + int(math.Round(pet.Height*scale))
			if right != int(work.Right) || bottom != int(work.Bottom) {
				t.Fatalf("bottom right at %.2f on %+v: %d,%d", scale, work, right, bottom)
			}
			b.X, b.Y = a.X+207, a.Y+109
			x, y = petPixelOrigin(b, scale, work)
			if int(math.Round(float64(x)/scale)) != b.X || int(math.Round(float64(y)/scale)) != b.Y {
				t.Fatalf("interior drift at %.2f: %+v", scale, b)
			}
		}
	}
}

func TestMainDisplayRecovery(t *testing.T) {
	old := mygo.Rectangle{X: -1920, Y: -360, Width: 1920, Height: 1040}
	primary := desktopScreen{mygo.Display{Primary: true, ID: 1, WorkArea: mygo.Rectangle{Y: 40, Width: 1920, Height: 1040}}, "primary"}
	reused := desktopScreen{mygo.Display{ID: 2, Label: "display2", WorkArea: old}, "other"}
	home := desktopScreen{mygo.Display{ID: 3, Label: "display3", WorkArea: mygo.Rectangle{X: 1280, Y: -80, Width: 960, Height: 520}}, "home"}
	last := mygo.Rectangle{X: -900, Y: 80, Width: 900, Height: 600}
	s, fallback := restoreScreen([]desktopScreen{reused, primary}, "home", "display2", last)
	if s.key != primary.key || !fallback {
		t.Fatal("adopted a recycled monitor ID or label")
	}
	s, fallback = restoreScreen([]desktopScreen{reused, primary, home}, "home", "display2", last)
	d := &Desktop{}
	if s.key != home.key || fallback || !d.updateMainMetrics(s.Display) {
		t.Fatal("failed to follow the original device")
	}
	w, h := d.mainModeSize("advanced")
	fit := projectPosition(last, old, s.WorkArea, w, h)
	if fit != (mygo.Rectangle{X: 1460, Y: -80, Width: 780, Height: 520}) {
		t.Fatalf("right dock on a smaller display: %+v", fit)
	}
	d.rememberAdvancedSize(fit)
	d.updateMainMetrics(primary.Display)
	w, h = d.mainModeSize("advanced")
	if got := projectPosition(fit, s.WorkArea, primary.WorkArea, w, h); got != (mygo.Rectangle{X: 1020, Y: 260, Width: 900, Height: 600}) {
		t.Fatalf("automatic size after reconnect: %+v", got)
	}
	d.rememberAdvancedSize(mygo.Rectangle{Width: 840, Height: 540})
	if w, h := d.mainModeSize("advanced"); w != 840 || h != 540 {
		t.Fatalf("lost manual resize: %dx%d", w, h)
	}
}
