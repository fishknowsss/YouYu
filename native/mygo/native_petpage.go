// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io/fs"
	"math"
	"os"
	"path/filepath"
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
}
type nativePetAtlas struct {
	Images map[string]string
	States map[string]*gallerySprite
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
		cache := map[image.Rectangle]*ui.Bitmap{}
		for _, entry := range petGalleryStates {
			sprite := atlas.States[entry.key]
			if sprite == nil || sprite.FPS < 1 || sprite.FPS > 60 || len(sprite.FrameIndexes) == 0 {
				return nil, errors.New("缺少桌宠动作")
			}
			if sprite.Atlas != key {
				continue
			}
			w, h := sprite.FrameWidth, sprite.FrameHeight
			if compact {
				w, h = int(math.Ceil(float64(w)*petPreviewScale)), int(math.Ceil(float64(h)*petPreviewScale))
			}
			for _, column := range sprite.FrameIndexes {
				if err = ctx.Err(); err != nil {
					return nil, err
				}
				source := image.Rect(column*w, sprite.Row*h, (column+1)*w, (sprite.Row+1)*h)
				if w <= 0 || h <= 0 || !source.In(sheet.Bounds()) {
					return nil, errors.New("桌宠图集尺寸不匹配")
				}
				if cache[source] == nil {
					dw, dh := w, h
					if !compact {
						dw, dh = int(math.Ceil(float64(w)*2*petPreviewScale)), int(math.Ceil(float64(h)*2*petPreviewScale))
					}
					frame := image.NewRGBA(image.Rect(0, 0, dw, dh))
					if compact {
						draw.Draw(frame, frame.Rect, sheet, source.Min, draw.Src)
					} else {
						draw.ApproxBiLinear.Scale(frame, frame.Rect, sheet, source, draw.Src, nil)
					}
					cache[source] = ui.NewBitmap(frame)
				}
				sprite.pictures = append(sprite.pictures, cache[source])
			}
		}
	}
	for _, entry := range petGalleryStates {
		if len(atlas.States[entry.key].pictures) == 0 {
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
	const width = float32(719-2*petInset-5*petGap) / 6
	const meta = petNameHeight + petMetaGap + petHintHeight
	height := (available - 3*petGap) / 4
	metaY := height - 2 - petPadding - meta
	ui.Box().Style(s.Size(s.Fill)).Role(ui.RoleRadioGroup).Label("桌宠状态").FocusGroup(ui.Horizontal | ui.Vertical).Children(func() {
		cards := make([]ui.Element, len(petGalleryStates))
		for i, item := range petGalleryStates {
			active := func() bool { return selected.Get() == i }
			hover := ui.NewSignal(false)
			btn := ui.ButtonBase().OnHover(hover.Set).Role(ui.RoleRadio).Label(item.name).Checked(active).FocusRing(false).Style(
				at(petInset+float32(i%6)*(width+petGap), float32(i/6)*(height+petGap), width, height),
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
				ui.Watch(func() bool { return active() && h.visible.Get() && !ui.Current().Preferences().ReduceMotion }, func(animate, _ bool) {
					start = time.Time{}
					if animate {
						start = ui.Current().Now()
					}
					stage.Repaint()
				})
				stage.Draw(func(p *ui.Painter, r ui.Rect) { sprite.draw(p, r, item.key, start, selected.Peek() == i) })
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

func (sprite *gallerySprite) draw(p *ui.Painter, r ui.Rect, name string, start time.Time, active bool) {
	dt := time.Duration(0)
	index := 0
	if !start.IsZero() {
		dt = max(0, p.Now().Sub(start))
		interval := time.Second / time.Duration(sprite.FPS)
		n := len(sprite.pictures)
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
		sx *= 1.04
		sy *= 1.04
	}
	if name != "topSleep" {
		y += (1 - sy) * h / 2
	}
	// CSS snaps the origin before applying the pose's scale and reflection.
	if p.Scale() == 1 {
		x = float32(math.Round(float64(x-w/2))) + w/2
		y = float32(math.Round(float64(y-h/2))) + h/2
	}
	image := sprite.pictures[index]
	bw, bh := image.Size()
	p.Transform(ui.Matrix{A: sx, D: sy, X: x, Y: y}, func() {
		p.ImageRegion(image, ui.Rect{W: float32(bw), H: float32(bh)}, ui.Rect{X: -w / 2, Y: -h / 2, W: w, H: h})
	})
	if !strings.HasSuffix(name, "Sleep") {
		return
	}
	side := strings.HasPrefix(name, "edge")
	if !side && start.IsZero() {
		return
	}
	count := 1
	if side {
		count = 3
	}
	for i := range count {
		elapsed := dt - time.Duration(i)*280*time.Millisecond
		if elapsed < 0 && !start.IsZero() {
			continue
		}
		size, alpha, xx, yy := float32(16), float32(.76), x-18, y+26
		if side {
			size = []float32{18, 21, 23}[i] * .33
			dx := (-14 + float32(i)*16) * .33
			yy = y + (.33 * (20 - []float32{0, 14, 31}[i])) - size - 2
			if !start.IsZero() {
				t := float32(elapsed%(2200*time.Millisecond)) / float32(2200*time.Millisecond)
				rise := ui.EaseInOut(min(1, max(0, (t-.18)/.20)))
				fade := ui.EaseInOut(max(0, (t-.68)/.32))
				alpha = .92 * rise * (1 - fade)
				dx += (4*rise + 6*fade) * .33
				yy += (6 - 10*rise - 9*fade) * .33
				size *= .78 + .22*rise + .08*fade
			}
			xx = x + dx
			if sx < 0 {
				xx = x - dx - size*.7
			}
		} else {
			if name == "topSleep" {
				xx, yy = x+4, y+18
			}
			t := float32(elapsed%(1800*time.Millisecond)) / float32(1800*time.Millisecond)
			rise := ui.EaseInOut(min(1, t/.48))
			fade := ui.EaseInOut(max(0, (t-.48)/.52))
			alpha = .95 * rise * (1 - fade)
			xx += 8*rise + 7*fade
			yy += 6 - 10*rise - 11*fade
			size *= .74 + .26*rise + .16*fade
		}
		layout := p.ShapeText("Z", s.Of(s.FontSize(size), s.FontWeight(700)), 22)
		p.Text(layout, xx, yy, s.Hex("#6f48a8").Alpha(alpha))
	}
	if !start.IsZero() {
		p.RepaintAfter(time.Second / 15)
	}
}
