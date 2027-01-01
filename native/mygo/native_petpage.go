// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

var petGalleryStates = []struct{ key, name, hint string }{
	{"idle", "待机", "自然停留"}, {"walkRight", "右移", "向右游动"}, {"walkLeft", "左移", "向左游动"}, {"wave", "挥手", "挥手打招呼"}, {"jump", "跳起", "轻盈跳起"}, {"liftHold", "提起", "提起拉伸"},
	{"drag", "拖拽", "悬空摆动"}, {"sleepWake", "困醒", "困意苏醒"}, {"focusWait", "等待", "安静等候"}, {"happy", "开心", "开心晃动"}, {"edgeLeft", "左贴", "贴靠左缘"}, {"edgeRight", "右贴", "贴靠右缘"},
	{"edgeLeftBlink", "左眨", "左侧眨眼"}, {"edgeRightBlink", "右眨", "右侧眨眼"}, {"edgeLeftSleep", "左睡", "左侧入睡"}, {"edgeRightSleep", "右睡", "右侧入睡"}, {"topSleep", "倒睡", "顶栏倒睡"}, {"bottomSleep", "趴睡", "底栏趴睡"},
	{"bottomDizzy", "晕倒", "落地微晕"}, {"bottomAngry", "生气", "醒来气鼓鼓"}, {"fallRecover", "落地", "落地回稳"}, {"annoyed", "不悦", "略显不悦"}, {"comfortSad", "低落", "安静低落"}, {"rewardObserve", "观察", "端详星星"},
}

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
// frames at 2× the 0.33 gallery size, not two decoded desktop atlases.
func loadPetGallery(ctx context.Context, root fs.FS) (*nativePetAtlas, error) {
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
		file, err := root.Open(atlas.Images[key])
		if err != nil {
			return nil, err
		}
		sheet, err := webp.Decode(file)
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
			for _, column := range sprite.FrameIndexes {
				if err = ctx.Err(); err != nil {
					return nil, err
				}
				source := image.Rect(column*w, sprite.Row*h, (column+1)*w, (sprite.Row+1)*h)
				if w <= 0 || h <= 0 || !source.In(sheet.Bounds()) {
					return nil, errors.New("桌宠图集尺寸不匹配")
				}
				if cache[source] == nil {
					frame := image.NewRGBA(image.Rect(0, 0, (w*66+99)/100, (h*66+99)/100))
					draw.ApproxBiLinear.Scale(frame, frame.Rect, sheet, source, draw.Src, nil)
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
	gallery := ui.NewAsync(nil, func(ctx context.Context, _ int) (*nativePetAtlas, error) {
		return loadPetGallery(ctx, os.DirFS(filepath.Join(resourceDir, "web")))
	})
	ui.Dynamic(func() {
		if gallery.Err() != nil {
			textAt("无法加载桌宠图集", 248, 210, 292, 30, 14, 600, txt)
			settingsAction("重新加载", 253, 256, 147, false, func() { ui.Refresh(gallery) })
			return
		}
		h.petGallery(gallery.Get(), workspaceHeight())
	})
}

func (h *home) petGallery(atlas *nativePetAtlas, available float32) {
	selected := ui.NewSignal(0)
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
	w, h := float32(sprite.FrameWidth)*.33, float32(sprite.FrameHeight)*.33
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
	if active {
		sx *= 1.04
		sy *= 1.04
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
			yy = y + (.33 * (20 - []float32{0, 14, 31}[i])) - size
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
