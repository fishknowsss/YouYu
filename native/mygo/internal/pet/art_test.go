package pet

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPoseLimits(t *testing.T) {
	for _, name := range []string{"idle", "wave", "walkRight", "fallRecover", "bottomAngry", "bottomDizzy", "jump", "edgeLeft", "edgeRight", "liftHold"} {
		_, next := placement(name, 2*time.Second, false)
		if next != 0 {
			t.Errorf("settled %s still animating", name)
		}
	}
	for _, name := range []string{"edgeRightSleep", "edgeLeftSleep", "bottomSleep", "topSleep"} {
		if _, next := placement(name, 0, true); next != 0 {
			t.Fatal("reduced motion", name)
		}
		if _, next := placement(name, 0, false); next <= 0 {
			t.Fatal("sleep paused", name)
		}
	}
	if x, y := HitBox("edgeLeft"), HitBox("edgeRight"); x.Dx() != y.Dx() || x.Max.X+y.Min.X != Width {
		t.Fatal(x, y)
	}
	if a, b := HitBox("topSleep"), HitBox("bottomSleep"); a.Dy() != b.Dy() || a.Max.Y+b.Min.Y != Height {
		t.Fatal(a, b)
	}
}

func testArt(t testing.TB) *Art {
	t.Helper()
	path := os.Getenv("YOUYU_ART_ROOT")
	if path == "" {
		t.Skip("requires a built desktop web directory")
	}
	a, err := Open(t.Context(), os.DirFS(path))
	if err != nil {
		t.Fatal(err)
	}
	return a
}
func TestAtlasPlayback(t *testing.T) {
	a := testArt(t)
	states := []string{"idle", "happy", "focusWait", "wave", "walkLeft", "walkRight", "drag", "liftHold", "jump", "fallRecover", "bottomDizzy", "bottomAngry", "edgeLeft", "edgeRight", "edgeLeftBlink", "edgeRightBlink", "edgeLeftSleep", "edgeRightSleep", "topSleep", "bottomSleep", "rewardObserve", "comfortSad", "annoyed", "sleepWake"}
	if len(states) != len(a.States) {
		t.Fatal("unexpected state count", len(a.States))
	}
	sheet := image.NewRGBA(image.Rect(0, 0, Width*6, Height*4))
	draw.Draw(sheet, sheet.Rect, image.NewUniform(color.RGBA{245, 240, 251, 255}), image.Point{}, draw.Src)
	for i, name := range states {
		if a.Duration(name) <= 0 {
			t.Fatal("missing animation", name)
		}
		frame, delay := a.Paint(name, 1050*time.Millisecond, 1, false)
		if frame.Bounds() != image.Rect(0, 0, Width, Height) {
			t.Fatal("unexpected size", name)
		}
		var ink, outside int
		hit := HitBox(name)
		for y := 0; y < Height; y++ {
			for x := 0; x < Width; x++ {
				if frame.RGBAAt(x, y).A > 100 {
					ink++
					if !image.Pt(x, y).In(hit) {
						outside++
					}
				}
			}
		}
		if ink-outside < 500 || ink > Width*Height*2/3 {
			t.Fatal("invisible or opaque", name, ink, outside)
		}
		if name == "edgeLeft" && delay != 0 {
			t.Fatal("single frame still waking")
		}
		point := image.Pt(i%6*Width, i/6*Height)
		draw.Draw(sheet, frame.Bounds().Add(point), frame, image.Point{}, draw.Over)
		hi, next := a.Paint(name, time.Second, 2, true)
		if hi.Bounds().Dx() != 2*Width || next != 0 {
			t.Fatal("reduced motion or scale", name, next)
		}
	}
	if path := os.Getenv("YOUYU_REVIEW_SPRITES"); path != "" {
		f, err := os.Create(filepath.Join(path, "pet-overlay.png"))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err = png.Encode(f, sheet); err != nil {
			t.Fatal(err)
		}
	}
}
func BenchmarkNativeSprite(b *testing.B) {
	a := testArt(b)
	for _, name := range []string{"idle", "bottomSleep", "edgeRightSleep"} {
		b.Run(name, func(b *testing.B) {
			var elapsed time.Duration
			a.Paint(name, 0, 1, false)
			b.ReportAllocs()
			for b.Loop() {
				_, delay := a.Paint(name, elapsed, 1, false)
				elapsed += delay
			}
		})
	}
}
