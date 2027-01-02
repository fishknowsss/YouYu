package pet

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

func TestPoseLimits(t *testing.T) {
	t.Parallel()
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

type cachedAtlas struct {
	data   []byte
	sheets map[string]image.Image
}

var (
	atlasCacheMu sync.Mutex
	atlasCache   = map[string]*cachedAtlas{}
)

func loadCachedAtlas(path string) (*cachedAtlas, error) {
	atlasCacheMu.Lock()
	defer atlasCacheMu.Unlock()
	if cached, ok := atlasCache[path]; ok {
		return cached, nil
	}
	web := os.DirFS(path)
	data, err := fs.ReadFile(web, "assets/pet.json")
	if err != nil {
		return nil, err
	}
	var meta struct {
		Images map[string]string
	}
	if err = json.Unmarshal(data, &meta); err != nil {
		return nil, err
	}
	sheets := make(map[string]image.Image, 2)
	for _, key := range []string{"main", "extra"} {
		f, err := web.Open(meta.Images[key])
		if err != nil {
			return nil, err
		}
		img, err := webp.Decode(f)
		f.Close()
		if err != nil {
			return nil, err
		}
		sheets[key] = img
	}
	cached := &cachedAtlas{data: data, sheets: sheets}
	atlasCache[path] = cached
	return cached, nil
}

func testArt(t testing.TB) *Art {
	return testOrder(t, RGBA)
}

func testOrder(t testing.TB, order PixelOrder) *Art {
	t.Helper()
	path := os.Getenv("YOUYU_ART_ROOT")
	if path == "" {
		t.Skip("requires a built desktop web directory")
	}
	cached, err := loadCachedAtlas(path)
	if err != nil {
		t.Fatal(err)
	}
	a, err := newArt(cached.data, order)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.initialize(t.Context(), cached.sheets); err != nil {
		t.Fatal(err)
	}
	return a
}

func BenchmarkOpenFirstFrame(b *testing.B) {
	path := os.Getenv("YOUYU_ART_ROOT")
	if path == "" {
		b.Skip("requires a built desktop web directory")
	}
	web := os.DirFS(path)
	b.ReportAllocs()
	for b.Loop() {
		a, err := Open(b.Context(), web, RGBA)
		if err != nil {
			b.Fatal(err)
		}
		a.Paint("idle", 0, 2, false, false)
	}
}

func TestCroppedSheetMatchesFullConversion(t *testing.T) {
	raw := image.NewNRGBA(image.Rect(0, 0, 28, 16))
	raw.SetNRGBA(16, 9, color.NRGBA{R: 101, G: 8, B: 223, A: 128})
	raw.SetNRGBA(23, 12, color.NRGBA{R: 54, G: 90, B: 167, A: 248})
	pose := animation{Atlas: "main", Row: 1, FrameWidth: 14, FrameHeight: 8, FPS: 4, FrameIndexes: []int{1}}
	load := func(sheet image.Image) *image.RGBA {
		a := &Art{catalog: catalog{States: map[string]animation{"idle": pose}}}
		if err := a.loadFrames(t.Context(), "main", sheet); err != nil {
			t.Fatal(err)
		}
		return a.States["idle"].frames[0]
	}
	full := image.NewRGBA(raw.Rect)
	draw.Draw(full, full.Rect, raw, raw.Rect.Min, draw.Src)
	got, want := load(raw), load(full)
	if got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
		t.Fatalf("incorrect pixel bounds or alpha %v vs %v", got.Rect, want.Rect)
	}
}

func TestAtlasPlayback(t *testing.T) {
	t.Parallel()
	path := os.Getenv("YOUYU_ART_ROOT")
	if path == "" {
		t.Skip("requires a built desktop web directory")
	}
	a, err := Open(t.Context(), os.DirFS(path), RGBA)
	if err != nil {
		t.Fatal(err)
	}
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
		frame, delay := a.Paint(name, 1050*time.Millisecond, 1, false, false)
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
		hi, next := a.Paint(name, time.Second, 2, true, false)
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

func TestSurfaceOrderAndReuse(t *testing.T) {
	t.Parallel()
	mac, win := testOrder(t, RGBA), testOrder(t, BGRA)
	for _, dpi := range []float64{1, 1.5, 2, 1} {
		for _, name := range []string{"idle", "happy", "focusWait", "edgeLeftSleep", "edgeRightSleep", "bottomSleep", "wave"} {
			for i := 0; i < 6; i++ {
				// Compare the reused buffer to a fresh transform. Draw the
				// focus ring every other frame so a stale ring is visible.
				clear(mac.loop[:])
				at := time.Duration(i) * 250 * time.Millisecond
				ref, next := mac.Paint(name, at, dpi, false, i%2 == 0)
				winFrame, delay := win.Paint(name, at, dpi, false, i%2 == 0)
				if next != delay || ref.Rect != winFrame.Rect {
					t.Fatal("playback changed", name, dpi)
				}
				a, b := ref.Pix, winFrame.Pix
				for j := 0; j < len(a); j += 4 {
					if b[j] != a[j+2] || b[j+1] != a[j+1] || b[j+2] != a[j] || b[j+3] != a[j+3] {
						t.Fatalf("color or alpha changed for %s at %v scale, frame %d pixel %d", name, dpi, i, j/4)
					}
				}
			}
		}
	}
}

func TestBreathingMatchesBilinear(t *testing.T) {
	t.Parallel()
	art := testArt(t)
	for _, dpi := range []float64{1, 1.25, 1.5, 2, 1} {
		for _, name := range []string{"topSleep", "bottomSleep"} {
			s := art.States[name]
			img := s.frames[0]
			for _, at := range []time.Duration{0, 267 * time.Millisecond, 950 * time.Millisecond, 1200 * time.Millisecond, 1797 * time.Millisecond} {
				frame, delay := art.Paint(name, at, dpi, false, false)
				pose, next := placement(name, at, false)
				m := pose.transform(s, name, dpi)
				ref := image.NewRGBA(frame.Rect)
				xdraw.ApproxBiLinear.Transform(ref, m, img, img.Rect, draw.Src, nil)
				art.glyph.paint(ref, name, m, dpi, at, false)
				if !bytes.Equal(frame.Pix, ref.Pix) || delay != next {
					t.Fatalf("changed %s at %v scale, %s", name, dpi, at)
				}
			}
		}
	}
}

func TestFocusPreservesSprite(t *testing.T) {
	t.Parallel()
	a := testArt(t)
	for _, dpi := range []float64{1, 1.5, 2} {
		for _, name := range []string{"idle", "wave", "edgeRight", "topSleep", "bottomSleep"} {
			frame, delay := a.Paint(name, time.Second, dpi, false, false)
			plain := bytes.Clone(frame.Pix)
			frame, _ = a.Paint(name, time.Second, dpi, false, true)
			if a.Hit(-1, 0) || a.Hit(Width, 0) || a.Hit(0, Height) || a.Hit(12, 12) {
				t.Fatal("transparent or out-of-bounds hit", name, dpi)
			}
			if name == "idle" && (!a.Hit(102, 120) || a.Hit(34, 37)) {
				t.Fatal("incorrect visible and transparent pixels inside the old box", dpi)
			}
			if bytes.Equal(plain, frame.Pix) {
				t.Fatal("missing keyboard focus", name, dpi)
			}
			for i := 3; i < len(plain); i += 4 {
				if plain[i] != frame.Pix[i] {
					t.Fatal("focus changed the sprite silhouette", name, dpi)
				}
			}
			again, next := a.Paint(name, time.Second, dpi, false, false)
			if delay != next || !bytes.Equal(plain, again.Pix) {
				t.Fatal("focus persisted after blur", name, dpi)
			}
		}
	}
}

// Include the final copy into the Windows BGRA bitmap, but not composition
// by the OS. Native rendering itself is measured separately below.
func BenchmarkLayeredSprite(b *testing.B) {
	a := testOrder(b, BGRA)
	for _, dpi := range []float64{1, 2} {
		for _, name := range []string{"idle", "bottomSleep", "edgeRightSleep"} {
			b.Run(fmt.Sprintf("%s/%.0fx", name, dpi), func(b *testing.B) {
				var elapsed time.Duration
				frame, _ := a.Paint(name, 0, dpi, false, false)
				dst := make([]byte, len(frame.Pix))
				b.ReportAllocs()
				for b.Loop() {
					frame, delay := a.Paint(name, elapsed, dpi, false, false)
					copy(dst, frame.Pix)
					elapsed += delay
				}
				n := 0
				for _, c := range a.loop {
					if c.scaled != nil {
						n += cap(c.scaled.Pix)
					}
				}
				b.ReportMetric(float64(n)/1024, "KiB-retained")
			})
		}
	}
}

func BenchmarkNativeSprite(b *testing.B) {
	a := testArt(b)
	for _, name := range []string{"idle", "bottomSleep", "edgeRightSleep"} {
		b.Run(name, func(b *testing.B) {
			var elapsed time.Duration
			a.Paint(name, 0, 1, false, false)
			b.ReportAllocs()
			for b.Loop() {
				_, delay := a.Paint(name, elapsed, 1, false, false)
				elapsed += delay
			}
		})
	}
}
