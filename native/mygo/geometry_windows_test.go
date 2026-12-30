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
