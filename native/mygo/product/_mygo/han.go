// SPDX-License-Identifier: GPL-3.0-only
package text

import (
	"runtime"
	"unicode"

	"github.com/egoist/mygo/internal/scene"
)

// Two sets of five luminance levels in the desktop mask range. The
// original font, glyph ID and position remain part of the atlas key.
const (
	hanMask        = desktopMask | 1<<4
	hanHeavy Shade = 1 << 3
)

func hanLabel(l *Layout, scale float32, shade Shade, c scene.Color) (Shade, float32) {
	if runtime.GOOS != "windows" || scale != 1 || shade > Thick || !desktopBody(l) || len(l.Lines) != 1 {
		return 0, 0
	}
	st := l.Params.Style
	// The compact 18px capsule already sits on the original pen.
	if st.LineHeight*st.Size == 18 || st.Weight != 500 && st.Weight != 600 {
		return 0, 0
	}
	body := (st.Size == 12 || st.Size == 13) && st.LineHeight > 1.15
	caption := st.Size == 12 && st.Weight == 500 && st.LineHeight == 13./12.
	heading := st.Size == 14 && st.Weight == 600
	large := st.Size == 16 && st.LineHeight == 1.45
	if !body && !caption && !heading && !large {
		return 0, 0
	}
	if shade == Shades-1 && .2126*linear[c.R]+.7152*linear[c.G]+.0722*linear[c.B] >= .875 {
		shade = Thick
	}
	if st.Weight == 600 {
		shade |= hanHeavy
	}
	return hanMask | shade, st.Size * winHanEm
}

func hanGlyph(g *Glyph, l *Layout, size float32) bool {
	f := g.Font
	if f.Size != size || f.color || g.RTL || g.ID == 0 || g.ID > 65535 || g.Cluster < 0 || g.Cluster >= len(l.Runes) {
		return false
	}
	face, ok := f.data.(interface{ bundledHan() bool })
	return ok && face.bundledHan() && unicode.Is(unicode.Han, l.Runes[g.Cluster])
}
