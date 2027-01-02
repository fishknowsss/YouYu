// SPDX-License-Identifier: GPL-3.0-only
package raster

import (
	"image"
	"runtime"

	"github.com/egoist/mygo/internal/scene"
)

// Reserve the normal professional viewport only after expansion starts.
// Keep the live stride and height for GDI. Release still belongs to the host.
func (r *Renderer) PrepareDesktopFrame(s *scene.Scene, moving bool) {
	r.desktopMoving = runtime.GOOS == "windows" && moving && s.DesktopCSS
	r.reserve = 0
	if !r.desktopMoving || r.Image.W <= 0 || s.Width <= r.Image.W || s.Height < r.Image.H {
		return
	}
	scale := s.Scale
	if s.Zoom > 0 {
		scale /= s.Zoom
	}
	if scale > 0 && scale <= 4 {
		r.reserve = 4 * int(900*scale+.5) * int(600*scale+.5)
	}
}

// A desktop group can hold another fading group. Retain the last op
// comparison only, never a second image. The outer canvas already owns
// the pixels that stay unchanged.
type canvasHistory struct {
	diff        scene.Differ
	id, version uint64
}

func (r *Renderer) desktopHistory(c *scene.Image) *canvasHistory {
	s := c.Scene
	if !r.desktopMoving || !r.Snap || !s.DesktopCSS || s.Frame != 0 || len(s.Effects) != 0 || c.W*c.H < 500000 {
		return nil
	}
	if r.canvas.history == nil {
		r.canvas.history = new(canvasHistory)
	}
	h := r.canvas.history
	if h.id != c.ID() || h.version != c.PixVersion || c.PixVersion+1 != c.Version() || len(c.Pix) != 4*c.W*c.H {
		h.diff.Invalidate()
	}
	return h
}

func (h *canvasHistory) remember(c *scene.Image) {
	h.diff.Remember(c.Scene)
	h.id, h.version = c.ID(), c.Version()
}

func (h *canvasHistory) update(d *drawer, img *Image, c *scene.Image, dirty []image.Rectangle) {
	for _, rect := range dirty {
		rect = rect.Intersect(image.Rect(0, 0, c.W, c.H))
		if rect.Empty() {
			continue
		}
		d.draw(img, c.Scene, rect, h.diff.Bounds())
		for y := rect.Min.Y; y < rect.Max.Y; y++ {
			i, j := 4*(y*c.W+rect.Min.X), 4*(y*c.W+rect.Max.X)
			canvasRGBA(c.Pix[i:j], img.Pix[i:j])
		}
	}
	c.PixVersion = c.Version()
}

// The desktop's root background fully overwrites the window, and the
// transition sometimes covers it with a second solid fill. Fold those
// fills into the clear. The raster loop still visits every clip entry.
func desktopClear(ops []scene.Op, width, height int, color scene.Color) (scene.Color, int) {
	start := 0
	for i := range ops {
		op := &ops[i]
		if op.Transform.Set || op.Paint != scene.PaintSolid || op.Radii != [4]float32{} ||
			op.Rect.X != 0 || op.Rect.Y != 0 || !(op.Rect.W >= float32(width) && op.Rect.H >= float32(height)) {
			break
		}
		if op.Kind == scene.OpPushClip && op.ImageIdx == 0 {
			continue
		}
		if op.Kind != scene.OpFill || op.Color.A != 255 || op.Opacity != 0 && op.Opacity != 1 || op.BorderPaint || op.Border != [4]float32{} {
			break
		}
		color, start = op.Color, i+1
	}
	return color, start
}
