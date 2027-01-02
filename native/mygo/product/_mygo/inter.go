// SPDX-License-Identifier: GPL-3.0-only
package text

import (
	"encoding/binary"
	"math"
	"runtime"
	"unicode"
	"unsafe"

	"github.com/egoist/mygo/internal/scene"
)

// PlainLabel marks a draw call from a plain label. Editable, selectable,
// attributed and transformed text always uses the platform path.
const PlainLabel Shade = 1 << 6

// Reserved atlas shades sit above Flat and below the label flag.
// A font's own shades and the 1x fallback mask have separate keys.
const firstInk Shade = Flat + 1
const _ Shade = PlainLabel - firstInk - Shade(5*len(interSizes))
const interCount = 94
const glyphTable = 2048
const header = 4 + 32 // format and the SHA-256 of InterVariable.ttf
var interMasks string
var interSizes = [...]struct {
	size   float32
	weight int
}{
	{12, 400}, {12, 500}, {12, 600}, {12, 700}, {13, 500}, {13, 550}, {13, 600}, {14, 600}, {14, 650}, {16, 600},
}

// Keep the original glyph IDs, advances, kerning and clusters. The atlas
// stores only coverage, with three horizontal phases per device pixel.
func interLabel(l *Layout, x, scale float32, shade Shade, ink scene.Color) (Shade, float32) {
	if scale != 1 || shade > Thick || !desktopBody(l) || len(l.Lines) != 1 || len(l.Lines[0].Glyphs) != len(l.Runes) {
		return 0, x
	}
	st := l.Params.Style
	if runtime.GOOS == "darwin" {
		if st.Size == 12 && st.Weight == 500 {
			for _, r := range l.Runes {
				if r < 32 || r > 126 {
					return 0, x
				}
			}
			// WebKit places the left edge of a centered text box on the
			// 1/64px layout grid before the 1/3px glyph phase is chosen.
			x = float32(math.Floor(float64(x)*64)) / 64
		}
		return 0, x
	}
	if runtime.GOOS != "windows" || len(interMasks) == 0 {
		return 0, x
	}
	han, latin := false, false
	for _, r := range l.Runes {
		switch {
		case r >= 33 && r <= 126:
			latin = true
		case r == ' ' || r == 0xa0:
		case unicode.Is(unicode.Han, r):
			han = true
		default:
			return 0, x
		}
	}
	if !latin {
		return 0, x
	}
	for i, f := range interSizes {
		if f.size != st.Size || f.weight != st.Weight {
			continue
		}
		if shade == Shades-1 && .2126*linear[ink.R]+.7152*linear[ink.G]+.0722*linear[ink.B] >= .875 {
			shade = Thick
		}
		// Cancel the Han pen adjustment for Latin in mixed labels.
		if han && st.LineHeight*st.Size != 18 && st.Weight >= 500 {
			x += .25
		}
		return firstInk + Shade(i*5) + shade, float32(math.Floor(float64(x)*64)) / 64
	}
	return 0, x
}

func interGlyph(g *Glyph, l *Layout) bool {
	if g.RTL || g.ID >= glyphTable || g.Cluster < 0 || g.Cluster >= len(l.Runes) {
		return false
	}
	f := g.Font
	if f.Size != l.Params.Style.Size || f.color || f.Ascent != f.Size*(1984./2048) || f.Descent != f.Size*(494./2048) {
		return false
	}
	c := l.Runes[g.Cluster]
	return c >= 33 && c <= 126 && interMasks[header+g.ID] == byte(c-32)
}

func interBitmap(key glyphKey) bitmap {
	id := int(interMasks[header+key.id]) - 1
	ix := header + glyphTable + 8*((int(key.shade-firstInk)*interCount+id)*3+int(key.subX))
	s := interMasks[ix : ix+8]
	start := int(binary.LittleEndian.Uint32([]byte(s[:4])))
	w, h := int(s[6]), int(s[7])
	// System.rasterize copies this read-only slice into its existing atlas.
	src := interMasks[start : start+w*h]
	return bitmap{left: int(int8(s[4])), top: int(int8(s[5])), w: w, h: h, pix: unsafe.Slice(unsafe.StringData(src), len(src))}
}
