// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

type gallerySprite struct {
	Atlas                             string
	Row, FrameWidth, FrameHeight, FPS int
	FrameIndexes                      []int
	Loop                              bool
	pictures                          []*ui.Bitmap
	preview                           *ui.Bitmap
	poses                             []galleryFrame
	sleep                             [3]struct {
		glyphs  []ui.Glyph
		descent float32
	}
}
type nativePetAtlas struct {
	Images map[string]string
	States map[string]*gallerySprite
}

//go:embed assets/preview-frames.json
var previewFrames []byte

// Each entry stores a packed source region and a destination offset relative
// to the center of its stage. Frame zero is the inactive pose.
type galleryFrame [6]int

func desktopBitmap(src image.Image) (*ui.Bitmap, error) {
	sheet, ok := src.(*image.NRGBA)
	if !ok {
		return nil, errors.New("图像缺少透明通道")
	}
	// WebKit rounds the premultiplied channels before blending. Reuse the
	// decoder's storage, avoiding a second full-sized atlas.
	for j := 0; j < len(sheet.Pix); j += 4 {
		px := sheet.Pix[j : j+4]
		a := uint32(px[3])
		if a != 255 {
			for c := 0; c < 3; c++ {
				px[c] = uint8((uint32(px[c])*a + 127) / 255)
			}
		}
	}
	return ui.NewBitmap(&image.RGBA{Pix: sheet.Pix, Stride: sheet.Stride, Rect: sheet.Rect}), nil
}

// Use the bundled manifest's exact frame order. Keep only unique, visible
// frames. At 1× use the original CSS raster, on denser screens keep
// the high-resolution atlas downsampled to twice the preview size.
func loadPetGallery(ctx context.Context, root fs.FS, compact bool) (*nativePetAtlas, error) {
	data, err := fs.ReadFile(root, "assets/pet.json")
	if err != nil {
		return nil, err
	}
	atlas := &nativePetAtlas{}
	if err = json.Unmarshal(data, atlas); err != nil {
		return nil, err
	}

	var poses map[string][]galleryFrame
	if compact {
		if err = json.Unmarshal(previewFrames, &poses); err != nil {
			return nil, err
		}
	}
	for _, key := range []string{"main", "extra"} {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		source, path, decode := root, atlas.Images[key], webp.Decode
		if compact {
			source, path, decode = previewFiles, "assets/preview-"+key+"-1.png", png.Decode
		}
		file, err := source.Open(path)
		if err != nil {
			return nil, err
		}
		sheet, err := decode(file)
		file.Close()
		if err != nil {
			return nil, err
		}

		var bitmap *ui.Bitmap
		if compact {
			if bitmap, err = desktopBitmap(sheet); err != nil {
				return nil, err
			}
		}
		cache := map[image.Rectangle]*ui.Bitmap{}
		for _, entry := range petGalleryStates {
			sprite := atlas.States[entry.key]
			if sprite == nil || sprite.FPS < 1 || sprite.FPS > 60 || len(sprite.FrameIndexes) == 0 {
				return nil, errors.New("缺少桌宠动作")
			}
			if sprite.Atlas != key {
				continue
			}

			if compact {
				sprite.preview = bitmap
				sprite.poses = poses[entry.key]
				if len(sprite.poses) != 1+len(sprite.FrameIndexes) {
					return nil, errors.New("桌宠动作帧数不匹配")
				}
				for _, v := range sprite.poses {
					if v[2] <= 0 || v[3] <= 0 || !image.Rect(v[0], v[1], v[0]+v[2], v[1]+v[3]).In(sheet.Bounds()) {
						return nil, errors.New("桌宠图集尺寸不匹配")
					}
				}
				continue
			}
			w, h := sprite.FrameWidth, sprite.FrameHeight
			for _, column := range sprite.FrameIndexes {
				if err = ctx.Err(); err != nil {
					return nil, err
				}
				source := image.Rect(column*w, sprite.Row*h, (column+1)*w, (sprite.Row+1)*h)
				if w <= 0 || h <= 0 || !source.In(sheet.Bounds()) {
					return nil, errors.New("桌宠图集尺寸不匹配")
				}
				if cache[source] == nil {
					dw, dh := int(math.Ceil(float64(w)*2*petPreviewScale)), int(math.Ceil(float64(h)*2*petPreviewScale))
					frame := image.NewRGBA(image.Rect(0, 0, dw, dh))
					draw.ApproxBiLinear.Scale(frame, frame.Rect, sheet, source, draw.Src, nil)
					cache[source] = ui.NewBitmap(frame)
				}
				sprite.pictures = append(sprite.pictures, cache[source])
			}
		}
	}
	for _, entry := range petGalleryStates {
		if sprite := atlas.States[entry.key]; sprite.preview == nil && len(sprite.pictures) == 0 {
			return nil, errors.New("缺少桌宠图集")
		}
	}
	return atlas, nil
}

func (h *home) petPage() {
	c := ui.Current()
	selected := ui.NewSignal(0)
	gallery := ui.NewAsync(func() bool { return c.Scale().Get() <= 1 }, func(ctx context.Context, compact bool) (*nativePetAtlas, error) {
		return loadPetGallery(ctx, os.DirFS(filepath.Join(resourceDir, "web")), compact)
	})
	ui.Dynamic(func() {
		if gallery.Err() != nil {
			textAt("无法加载桌宠图集", 248, 210, 292, 30, 14, 600, txt)
			settingsAction("重新加载", 253, 256, 147, false, func() { ui.Refresh(gallery) })
			return
		}
		h.petGallery(gallery.Get(), workspaceHeight(), selected)
	})
}

func (h *home) petGallery(atlas *nativePetAtlas, available float32, selected *ui.Signal[int]) {
	// Fractional grid tracks carry the remaining 1/64 CSS pixel to the next
	// column. Rounding each origin separately moves the center column by a pixel.
	const free = 719 - 2*petInset - 5*petGap
	step, carry := float64(free*64)/6, 0.0
	var tracks [7]float32
	for i := range 6 {
		carry += step
		pixels := math.Floor(carry)
		tracks[i+1] = tracks[i] + float32(pixels)/64
		carry -= pixels
	}
	tracks[6] = free
	const meta = petNameHeight + petMetaGap + petHintHeight
	height := (available - 3*petGap) / 4
	metaY := height - 2 - petPadding - meta
	ui.Box().Style(s.Size(s.Fill)).Role(ui.RoleRadioGroup).Label("桌宠状态").FocusGroup(ui.Horizontal | ui.Vertical).Children(func() {
		cards := make([]ui.Element, len(petGalleryStates))
		for i, item := range petGalleryStates {
			column := i % 6
			left, width := tracks[column]+petInset+float32(column)*petGap, tracks[column+1]-tracks[column]
			active := func() bool { return selected.Get() == i }
			hover := ui.NewSignal(false)
			btn := ui.ButtonBase().OnHover(hover.Set).Role(ui.RoleRadio).Label(item.name).Checked(active).FocusRing(false).Style(
				at(left, float32(i/6)*(height+petGap), width, height),
				s.BorderWidth(1), s.BorderColor(edge), s.Background(card), s.Radius(nodeCardRadius), surfaceShadow.states(hover.Get, &nodeHoverShadow, active, &activeNodeShadow), s.Overflow(s.Clip),
				s.Hover(s.BorderColor(strongLine), s.Background(nodeHover)), s.Checked(s.BorderColor(activeNodeEdge), s.Background(activeNodeFill)),
				s.FocusVisible(s.BorderColor(txt)), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 140 * time.Millisecond}}))
			cards[i] = btn
			btn.OnClick(func() { selected.Set(i) })
			for _, m := range []struct {
				key   ui.Key
				delta int
			}{{ui.KeyRight, 1}, {ui.KeyLeft, -1}, {ui.KeyDown, 6}, {ui.KeyUp, -6}} {
				btn.OnShortcut(0, m.key, func() {
					n := (i + m.delta + len(cards)) % len(cards)
					cards[n].Focus()
					selected.Set(n)
				})
			}
			btn.Children(func() {
				sprite := atlas.States[item.key]
				stage := ui.Box().PassThrough(true).Style(at(0, 0, width-2, metaY-petStageGap), s.Overflow(s.Clip))
				var start time.Time
				type play struct{ active, animate bool }
				var entering, ready bool
				ui.Watch(func() play {
					on := active()
					return play{on, on && h.visible.Get() && !ui.Current().Preferences().ReduceMotion}
				}, func(state, prev play) {
					start = time.Time{}
					entering = ready && state.animate && !prev.active
					ready = true
					if state.animate {
						start = ui.Current().Now()
					}
					stage.Repaint()
				})
				stage.Draw(func(p *ui.Painter, r ui.Rect) { sprite.draw(p, r, item.key, start, selected.Peek() == i, entering) })
				ui.Column().Style(at(0, metaY, width-2, meta), s.Align(s.Center), s.Justify(s.Center), s.Gap(petMetaGap)).Children(func() {
					ui.Text(item.name).Style(s.LineHeight(float32(petNameHeight)/petFont), s.FontSize(petFont), s.FontWeight(petNameWeight), s.TextColor(func() s.Color {
						if active() {
							return tint
						}
						return txt
					}))
					ui.Text(item.hint).Style(s.FontSize(petFont), s.LineHeight(float32(petHintHeight)/petFont), s.FontWeight(petHintWeight), s.TextColor(func() s.Color {
						if active() {
							return softInk
						}
						return dim
					}))
				})
			})
		}
	})
}

func (sprite *gallerySprite) draw(p *ui.Painter, r ui.Rect, name string, start time.Time, active, entering bool) {
	dt := time.Duration(0)
	index := 0
	if !start.IsZero() {
		dt = max(0, p.Now().Sub(start))
		interval := time.Second / time.Duration(sprite.FPS)
		n := max(len(sprite.poses)-1, len(sprite.pictures))
		index = int(dt / interval)
		if sprite.Loop {
			index %= n
		} else {
			index = min(index, n-1)
		}
		if n > 1 && (sprite.Loop || index < n-1) {
			p.RepaintAfter(interval - dt%interval)
		}
	}
	w, h := float32(sprite.FrameWidth)*petPreviewScale, float32(sprite.FrameHeight)*petPreviewScale
	x, y := r.X+r.W/2, r.Y+r.H/2
	sx, sy := float32(1), float32(1)
	switch {
	case strings.HasPrefix(name, "edgeLeft"):
		x = r.X + w/2 - 2
	case strings.HasPrefix(name, "edgeRight"):
		x = r.X + r.W - w/2 + 2
		sx = -1
	case name == "topSleep":
		y = r.Y + h/2 - 10
		sx, sy = -.94, -.94
	case strings.HasPrefix(name, "bottom"):
		y -= 2
		sx, sy = .92, .92
	case name == "liftHold" || name == "drag":
		y += 2
	case name == "walkLeft" || name == "walkRight":
		y -= 2
	}
	// The CSS transform origin is the bottom of the sprite except for topSleep.
	if active {
		sx *= petSelectedScale
		sy *= petSelectedScale
	}
	if name != "topSleep" {
		y += (1 - sy) * h / 2
	}
	// CSS snaps the origin before applying the pose's scale and reflection.
	if p.Scale() == 1 && sprite.preview == nil {
		x = float32(math.Round(float64(x-w/2))) + w/2
		y = float32(math.Round(float64(y-h/2))) + h/2
	}

	paint := func() {
		if sprite.preview != nil {
			pose := 0
			if active {
				pose = index + 1
			}
			v := sprite.poses[pose]
			src := ui.Rect{X: float32(v[0]), Y: float32(v[1]), W: float32(v[2]), H: float32(v[3])}
			dst := ui.Rect{X: float32(math.Round(float64(r.X+r.W/2))) + float32(v[4]), Y: float32(math.Round(float64(r.Y+r.H/2))) + float32(v[5]), W: src.W, H: src.H}
			p.ImageRegion(sprite.preview, src, dst)
		} else {
			image := sprite.pictures[index]
			bw, bh := image.Size()
			p.Transform(ui.Matrix{A: sx, D: sy, X: x, Y: y}, func() {
				p.ImageRegion(image, ui.Rect{W: float32(bw), H: float32(bh)}, ui.Rect{X: -w / 2, Y: -h / 2, W: w, H: h})
			})
		}
		if strings.HasSuffix(name, "Sleep") {
			sprite.sleepLetters(p, name, dt, !start.IsZero(), x, y, sx, sy)
		}
	}
	if !start.IsZero() {
		motion, more := petPose(name, dt, entering)
		if more {
			p.AnimationFrame()
		}
		if motion != ui.Identity {
			originY := y
			if name != "topSleep" {
				originY += sy * h / 2
			}
			p.Transform(motion.Around(x, originY), paint)
			return
		}
	}
	paint()
}

func (sprite *gallerySprite) sleepLetters(p *ui.Painter, name string, dt time.Duration, moving bool, x, y, sx, sy float32) {
	side := strings.HasPrefix(name, "edge")
	if !side && !moving {
		return
	}
	count := 1
	if side {
		count = 3
	}
	changing := false
	for i := range count {
		elapsed := dt - time.Duration(i)*280*time.Millisecond
		if elapsed < 0 && moving {
			continue
		}
		zoom := float32(1)
		size, alpha, xx, yy := float32(16), float32(.76), x-18, y+26
		if side {
			size = []float32{18, 21, 23}[i] * petPreviewScale
			dx := ([]float32{0, 15, 35}[i] - 14) * petPreviewScale
			yy = y + sy*petPreviewScale*(20-[]float32{0, 14, 31}[i])
			if moving {
				const cycle = 2200 * time.Millisecond
				phase := elapsed % cycle
				// The 18–38% rise and 68–100% fade need display frames. A letter
				// holding still only needs a wakeup when its next phase begins.
				switch {
				case phase < cycle*18/100:
					p.RepaintAfter(cycle*18/100 - phase)
					continue
				case phase >= cycle*38/100 && phase < cycle*68/100:
					p.RepaintAfter(cycle*68/100 - phase)
				default:
					changing = true
				}
				t := float32(phase) / float32(cycle)
				rise := petEaseInOut(min(1, max(0, (t-.18)/.20)))
				fade := petEaseInOut(max(0, (t-.68)/.32))
				alpha = .92 * rise * (1 - fade)
				dx += (4*rise + 6*fade) * petPreviewScale
				yy += sy * (6 - 10*rise - 9*fade) * petPreviewScale
				zoom = .78 + .22*rise + .08*fade
			}
			xx = x + sx*dx
		} else {
			if name == "topSleep" {
				xx, yy = x+4, y+18
			}
			t := float32(elapsed%(1800*time.Millisecond)) / float32(1800*time.Millisecond)
			rise := petEaseInOut(min(1, t/.48))
			fade := petEaseInOut(max(0, (t-.48)/.52))
			alpha = .95 * rise * (1 - fade)
			xx += 8*rise + 7*fade
			yy += 6 - 10*rise - 11*fade
			zoom = .74 + .26*rise + .16*fade
			yy += size
		}

		if alpha == 0 {
			continue
		}
		z := &sprite.sleep[i]
		if z.glyphs == nil {
			font := ui.Font{Family: desktopFamily, Size: size, Weight: panelTitleWeight, Features: desktopFeatures}
			z.glyphs = ui.Shape("Z", font)
			z.descent = font.Metrics().Descent
		}
		yy -= z.descent
		glyphs := z.glyphs
		if len(glyphs) == 0 {
			continue
		}
		if side {
			if runtime.GOOS == "windows" && p.Scale() == 1 {
				yy++
			}
			if sx < 0 {
				xx -= glyphs[0].Advance + .875
			}
			zoom *= sy
		}
		ink := s.Hex("#6f48a8").Alpha(alpha)
		paint := func(a, b float32) {
			p.GlyphShadow(glyphs, a, b, ink, 0, 0, 8, s.RGBA(143, 88, 215, .30*alpha))
			p.Glyphs(glyphs, a, b+1, s.Hex("#ffffff").Alpha(alpha))
			p.Glyphs(glyphs, a, b, ink)
		}
		if zoom == 1 {
			paint(xx, yy)
		} else {
			cx, cy := glyphs[0].Advance/2, size/2
			p.Transform(ui.Matrix{A: zoom, D: zoom, X: xx + cx, Y: yy - cy}, func() { paint(-cx, cy) })
		}
	}
	if changing {
		p.AnimationFrame()
	}
}
