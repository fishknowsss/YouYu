// SPDX-License-Identifier: GPL-3.0-only
package ui

import (
	"runtime"
	"time"

	"github.com/egoist/mygo/internal/scene"
	"github.com/egoist/mygo/internal/text"
)

// A zero-opacity parent skips paint. During this interval fill the regular
// glyph cache from already laid-out labels, without mounting another tree,
// allocating a surface or requesting a frame. Never keep a node pointer
// across frames: the tree may change when the user reverses the switch.
func (p *Painter) PrepareDesktopText(cursor int) int {
	e := p.e
	if cursor < 0 || e == nil || !e.desktopCSS || p.scale <= 0 {
		return -1
	}
	start := time.Now()
	var scratch [32]scene.Glyph
	// tc.plain is a layout fast path disabled during motion in beta.20.
	// A valid single-line layout can still supply the final glyph positions.
	for i, end := max(cursor, 1), min(len(e.nodes), len(e.tcache)); i < end; i++ {
		n, tc := &e.nodes[i], &e.tcache[i]
		if n.kind != kindText || n.flags&(flagRemoved|flagHidden) != 0 || !tc.ok || tc.l == nil {
			continue
		}
		if !text.DesktopText(tc.l.Params.Style) || len(tc.l.Lines) != 1 || len(tc.l.Lines[0].Glyphs) > len(scratch) {
			continue
		}
		id := nodeID(i)
		c := e.theme.Resolve(tc.color)
		if c.A == 0 {
			continue
		}
		box := e.absRect(id)
		l, t, _, _ := e.style(id).edges()
		x, y := box.X+l, box.Y+t
		gs := p.glyphSpace(tc.l, x, y)
		shade := text.DesktopShade(tc.l, c.R, c.G, c.B, text.ShadeOf(c.R, c.G, c.B))
		x, y = text.DesktopPen(tc.l, x, y, gs.scale)
		gs.settle(e.text, (y+tc.l.Lines[0].Baseline)*gs.scale+gs.dy)
		e.text.AppendGlyphs(scratch[:0], tc.l, x, y, gs.scale, gs.dx, gs.dy, y, y+box.H, shade|text.PlainLabel, false, gs.hint(), sceneColor(c), 0)
		if time.Since(start) >= 900*time.Microsecond {
			return i + 1
		}
	}
	return -1
}

// Windows can keep the DWM wait pending for two refresh intervals.
// The desktop frame loop already owns the clock during a view change.
func (r *refreshWaiter) desktopWait(e *engine) time.Duration {
	if runtime.GOOS == "windows" && e != nil && e.desktopCSS && e.loops != nil && e.loops.running() {
		r.notBefore = time.Now().Add(r.period / 2)
		return r.period
	}
	r.notBefore = time.Time{}
	return 2 * r.period
}

// A resize that painted while waiting counts as the most recent frame.
// Only the pending animation wake is deferred, never input or forced paint.
func (r *refreshWaiter) justPresented() bool {
	if r.wake != nil && !r.notBefore.IsZero() {
		if d := time.Until(r.notBefore); d > 0 {
			time.AfterFunc(d, func() { r.post(r.refreshed) })
			return true
		}
	}
	return false
}
