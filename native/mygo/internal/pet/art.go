// Package pet plays the same sprite sheets as the React gallery. It owns no
// OS windows or timers. Closing a companion releases its entire working set.
package pet

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"io/fs"
	"math"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/math/f64"
	"golang.org/x/image/webp"
)

const (
	Width  = 190
	Height = 212
	scale  = .78
)

type animation struct {
	Atlas                             string
	Row, FrameWidth, FrameHeight, FPS int
	FrameIndexes                      []int
	Loop, Docked                      bool
	frames                            []*image.RGBA
}

type step struct {
	State      string
	DurationMS int
}

type catalog struct {
	Images  map[string]string
	States  map[string]animation
	Ambient map[string][]step
}

// Sprites use premultiplied alpha. Scaling and compositing treat the
// three channels alike, so Windows can use its native order throughout.
type PixelOrder uint8

const (
	RGBA PixelOrder = iota
	BGRA
)

type scaledFrame struct {
	source, scaled *image.RGBA
	transform      f64.Aff3
}

type Art struct {
	catalog
	canvas *image.RGBA
	glyph  sleepGlyph
	order  PixelOrder
	loop   [4]scaledFrame
	slot   int
	axes   []axisSample
}

// Open runs on a worker only while a pet has been requested. The manifest
// is generated alongside the React assets, after their names are hashed.
func Open(ctx context.Context, web fs.FS, order PixelOrder) (*Art, error) {
	return openArt(ctx, web, order, nil)
}

type sheetReader func(fs.FS, string) (*image.NRGBA, func())

func openArt(ctx context.Context, web fs.FS, order PixelOrder, read sheetReader) (*Art, error) {
	data, err := fs.ReadFile(web, "assets/pet.json")
	if err != nil {
		return nil, err
	}
	a, err := newArt(data, order)
	if err != nil {
		return nil, err
	}
	var wg sync.WaitGroup
	var images [2]image.Image
	var release [2]func()
	var errs [2]error
	for i, key := range []string{"main", "extra"} {
		wg.Go(func() {
			if err := ctx.Err(); err != nil {
				errs[i] = err
				return
			}
			if read != nil {
				if img, free := read(web, a.Images[key]); img != nil {
					images[i], release[i] = img, free
					return
				}
			}
			f, err := web.Open(a.Images[key])
			if err != nil {
				errs[i] = err
				return
			}
			defer f.Close()
			images[i], errs[i] = webp.Decode(f)
		})
	}
	wg.Wait()
	for _, free := range release {
		if free != nil {
			defer free()
		}
	}
	if err := errors.Join(errs[:]...); err != nil {
		return nil, err
	}
	sheets := map[string]image.Image{"main": images[0], "extra": images[1]}
	return a.initialize(ctx, sheets)
}

func newArt(data []byte, order PixelOrder) (*Art, error) {
	a := &Art{order: order}
	a.glyph.ink.R, a.glyph.ink.G, a.glyph.ink.B = 111, 72, 168
	if order == BGRA {
		a.glyph.ink.R, a.glyph.ink.B = a.glyph.ink.B, a.glyph.ink.R
	}
	if err := json.Unmarshal(data, &a.catalog); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *Art) initialize(ctx context.Context, sheets map[string]image.Image) (*Art, error) {
	for _, key := range []string{"main", "extra"} {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		img, ok := sheets[key]
		if !ok || img == nil {
			return nil, errors.New("桌宠图集不可用")
		}
		if err := a.loadFrames(ctx, key, img); err != nil {
			return nil, err
		}
	}
	for _, s := range a.States {
		if len(s.frames) == 0 {
			return nil, errors.New("桌宠图集不可用")
		}
	}
	if len(a.States["idle"].frames) == 0 {
		return nil, errors.New("缺少桌宠待机动作")
	}
	return a, ctx.Err()
}

// HitBox is in window points. The top and bottom sleeping poses share the
// existing Mac target size, against their respective work-area edges.
func HitBox(name string) image.Rectangle {
	switch name {
	case "edgeLeft", "edgeLeftBlink", "edgeLeftSleep":
		return image.Rect(0, 45, 78, 167)
	case "edgeRight", "edgeRightBlink", "edgeRightSleep":
		return image.Rect(112, 45, 190, 167)
	case "topSleep":
		return image.Rect(36, 0, 154, 92)
	case "bottomSleep", "bottomAngry", "bottomDizzy":
		return image.Rect(36, 120, 154, 212)
	default:
		return image.Rect(33, 36, 157, 176)
	}
}

func (a *Art) Duration(name string) time.Duration {
	s, ok := a.States[name]
	if !ok {
		return 0
	}
	return time.Duration((len(s.FrameIndexes)*1000+s.FPS-1)/s.FPS) * time.Millisecond
}

func (a *Art) Docked(name string) bool { return a.States[name].Docked }

// Ambient returns the next idle pose and how long to wait before it starts.
func (a *Art) Ambient(base string, turn int) (string, time.Duration) {
	seq := a.catalog.Ambient[base]
	if len(seq) == 0 {
		seq = a.catalog.Ambient["idle"]
	}
	if len(seq) == 0 {
		return base, 0
	}
	item := seq[turn%len(seq)]
	return item.State, time.Duration(item.DurationMS) * time.Millisecond
}

// Keep only referenced frames, sharing repeats and mirrored poses. Convert
// and clip off the UI thread before the first pose becomes visible.
func (a *Art) loadFrames(ctx context.Context, key string, sheet image.Image) error {
	cache := make(map[image.Rectangle]*image.RGBA)
	var scratch *image.RGBA
	for name, s := range a.States {
		if s.Atlas != key {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		w, h := s.FrameWidth, s.FrameHeight
		if s.FPS < 1 || s.FPS > 60 || len(s.FrameIndexes) == 0 || w < 1 || w > sheet.Bounds().Dx() || h < 1 || s.Row < 0 || s.Row >= sheet.Bounds().Dy()/h {
			return errors.New("桌宠动作配置不可用")
		}
		frame := image.Rect(0, 0, w, h)
		for _, col := range s.FrameIndexes {
			if col < 0 || col >= sheet.Bounds().Dx()/w {
				return errors.New("桌宠帧超出图集")
			}
			src := frame.Add(image.Pt(col*w, s.Row*h))
			img := cache[src]
			if img == nil {
				if raw, ok := sheet.(*image.NRGBA); ok {
					r := alphaBounds(frame, raw.Pix[raw.PixOffset(src.Min.X, src.Min.Y):], raw.Stride)
					if !r.Empty() {
						img = image.NewRGBA(r)
						draw.Draw(img, r, sheet, src.Min.Add(r.Min), draw.Src)
					}
				} else {
					if scratch == nil || scratch.Rect != frame {
						scratch = image.NewRGBA(frame)
					}
					draw.Draw(scratch, frame, sheet, src.Min, draw.Src)
					img = trimFrame(scratch, nil)
				}
				if img == nil {
					return errors.New("桌宠动作缺少画面")
				}
				if a.order == BGRA {
					for i := 0; i < len(img.Pix); i += 4 {
						img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
					}
				}
				cache[src] = img
			}
			s.frames = append(s.frames, img)
		}
		a.States[name] = s
	}
	return nil
}

// Preserve source coordinates and a one-pixel interpolation margin.
func alphaBounds(bounds image.Rectangle, pix []byte, stride int) image.Rectangle {
	r := image.Rectangle{Min: bounds.Max}
	for y := 0; y < bounds.Dy(); y++ {
		row := pix[y*stride : y*stride+4*bounds.Dx()]
		for x := 0; x < bounds.Dx(); x++ {
			if row[4*x+3] == 0 {
				continue
			}
			r.Min.X = min(r.Min.X, x)
			r.Min.Y = min(r.Min.Y, y)
			r.Max.X = max(r.Max.X, x+1)
			r.Max.Y = y + 1
		}
	}
	if r.Empty() {
		return image.Rectangle{}
	}
	return r.Inset(-1).Intersect(bounds)
}

func trimFrame(src, reuse *image.RGBA) *image.RGBA {
	r := alphaBounds(src.Rect, src.Pix, src.Stride)
	if r.Empty() {
		return nil
	}
	if n := 4 * r.Dx() * r.Dy(); reuse == nil || cap(reuse.Pix) < n {
		reuse = image.NewRGBA(r)
	} else {
		reuse.Rect, reuse.Stride, reuse.Pix = r, 4*r.Dx(), reuse.Pix[:n]
	}
	draw.Draw(reuse, r, src, r.Min, draw.Src)
	return reuse
}

// Paint uses actual elapsed time, skipping obsolete frames after a busy
// interval. The buffer uses the requested pixel order until the next call.
// A zero delay means the surface stays still until a state, input or DPI change.
func (a *Art) Paint(name string, elapsed time.Duration, dpi float64, reduced, focused bool) (*image.RGBA, time.Duration) {
	s, ok := a.States[name]
	if !ok {
		name = "idle"
		s = a.States[name]
	}
	if reduced || elapsed < 0 {
		elapsed = 0
	}
	count := len(s.FrameIndexes)
	delay := time.Duration(0)
	index := 0
	if !reduced && count > 1 {
		interval := time.Second / time.Duration(s.FPS)
		index = int(elapsed / interval)
		if s.Loop || index < count-1 {
			delay = interval - elapsed%interval
			index %= count
		} else {
			index = count - 1
		}
	}
	img := s.frames[index]
	dpi = min(max(dpi, 1), 6)
	size := image.Rect(0, 0, int(math.Round(Width*dpi)), int(math.Round(Height*dpi)))
	if a.canvas == nil || a.canvas.Bounds() != size {
		a.canvas = image.NewRGBA(size)
		clear(a.loop[:])
	} else {
		clear(a.canvas.Pix)
	}
	pose, next := placement(name, elapsed, reduced)
	if next > 0 && (delay == 0 || next < delay) {
		delay = next
	}
	m := pose.transform(s, name, dpi)
	// Only the glyphs move in side sleep. The short idle cycles also
	// repeat the same few poses, without scaling or rotating mid-loop.
	edge := name == "edgeLeftSleep" || name == "edgeRightSleep"
	cycle := s.Loop && count > 1 && count <= len(a.loop) && next == 0 && dpi <= 2
	if !reduced && (edge || cycle) {
		if edge {
			clear(a.loop[1:])
			a.slot = 0
		}
		a.paintLoop(img, m)
	} else {
		if reduced || s.Docked {
			clear(a.loop[:])
			a.slot = 0
		}
		if name == "bottomSleep" || name == "topSleep" {
			a.breathe(img, m)
		} else {
			xdraw.ApproxBiLinear.Transform(a.canvas, m, img, img.Rect, draw.Src, nil)
		}
	}
	if focused {
		a.focus(dpi)
	}
	switch name {
	case "edgeLeftSleep", "edgeRightSleep", "topSleep", "bottomSleep":
		a.glyph.paint(a.canvas, name, m, dpi, elapsed, reduced)
	}
	return a.canvas, delay
}

func (p pose) transform(s animation, name string, dpi float64) f64.Aff3 {
	sx, sy := p.sx*scale*dpi, p.sy*scale*dpi
	sine, cosine := math.Sincos(p.angle * math.Pi / 180)
	middle := float64(s.FrameWidth) / 2
	origin := float64(s.FrameHeight)
	if name == "topSleep" {
		origin /= 2
	}
	center := (origin - float64(s.FrameHeight)*.5) * scale
	m := f64.Aff3{sx * cosine, -sy * sine, 0, sx * sine, sy * cosine, 0}
	m[2] = (Width*.5+p.x)*dpi - m[0]*middle - m[1]*origin
	m[5] = (Height*.5+center+p.y)*dpi - m[3]*middle - m[4]*origin
	return m
}

// Hit uses the pixel already presented by the native panel, in window points.
func (a *Art) Hit(x, y int) bool {
	if a.canvas == nil || x < 0 || x >= Width || y < 0 || y >= Height {
		return false
	}
	r := a.canvas.Rect
	return a.canvas.RGBAAt((2*x+1)*r.Dx()/(2*Width), (2*y+1)*r.Dy()/(2*Height)).A != 0
}

// Never cache a focused frame or a moving glyph. Reuse at most four
// cropped frames, including across transitions between ambient animations.
func (a *Art) paintLoop(src *image.RGBA, m f64.Aff3) {
	for i := range a.loop {
		c := &a.loop[i]
		if c.source == src && c.transform == m && c.scaled != nil {
			draw.Draw(a.canvas, c.scaled.Rect, c.scaled, c.scaled.Rect.Min, draw.Src)
			return
		}
	}
	xdraw.ApproxBiLinear.Transform(a.canvas, m, src, src.Rect, draw.Src, nil)
	c := &a.loop[a.slot]
	c.source, c.transform = src, m
	c.scaled = trimFrame(a.canvas, c.scaled)
	a.slot = (a.slot + 1) % len(a.loop)
}
