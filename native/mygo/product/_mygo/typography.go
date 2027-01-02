// SPDX-License-Identifier: GPL-3.0-only
package text

import (
	"math"
	"runtime"
	"strings"
	"unicode"

	"github.com/egoist/mygo/internal/scene"
)

// Restrict the desktop font policy to the app's Inter stack. The OS menus,
// inline objects and explicitly styled rich text keep their own faces.
func DesktopText(st Style) bool {
	return strings.HasPrefix(st.Family, "Inter, ") && st.Features == "tnum,cv05"
}

func desktopBody(l *Layout) bool {
	st := l.Params.Style
	return l.Params.Spans == "" && !st.Italic && st.Size >= 12 && st.Size <= 16 && DesktopText(st)
}

// Only the empty, single-line hint is a label. The value, selection,
// composition string and insertion point keep the editor's own origin.
func DesktopPlaceholder(l *Layout) (float32, bool) {
	if runtime.GOOS != "windows" || !desktopBody(l) || len(l.Lines) != 1 {
		return 0, false
	}
	st := l.Params.Style
	if st.Size == 12 && st.Weight == 500 {
		return 0, true
	}
	if (st.Size == 13 && st.Weight == 400 || st.Size == 12 && st.Weight == 650) &&
		strings.IndexFunc(l.Params.Text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0 {
		return -.25, true
	}
	return 0, false
}

// ShadeOf clamps the brightest quarter to 3/4. Match the WebView's
// white fill for near-white ink only when font smoothing is enabled.
func DesktopShade(l *Layout, r, g, b uint8, shade Shade) Shade {
	if runtime.GOOS != "darwin" || shade != Shades-1 || !desktopBody(l) || len(l.Lines) == 0 || len(l.Lines[0].Glyphs) == 0 {
		return shade
	}
	f := l.Lines[0].Glyphs[0].Font
	if f != nil && f.shaded && .2126*linear[r]+.7152*linear[g]+.0722*linear[b] >= .875 {
		return Thick
	}
	return shade
}

// Use MyGo's existing grayscale coverage correction for lighter ink at
// 1x. Leave font weights, advances and the higher-DPI masks untouched.
func desktopThin(l *Layout, ink scene.Color, scale float32) bool {
	if runtime.GOOS != "windows" || scale != 1 || !desktopBody(l) {
		return false
	}
	return l.Params.Style.Size >= 13 || min(ink.R, ink.G, ink.B) > 160
}

const (
	desktopHan = "YouYu System Han"
	winHanEm   = .959
	// Use a spare bit in the atlas key so a shared font may still
	// supply its unmodified masks to rich text, menus and the pet.
	desktopMask Shade = 1 << 7
)

// Quantize the 1x Desktop faces, leaving other runs unchanged. The same line can contain
// Inter digits, Han, an emoji or a mark from another font.
func desktopMaskSize(l *Layout, scale float32) float32 {
	if scale != 1 || !desktopBody(l) {
		return 0
	}
	st := l.Params.Style
	switch runtime.GOOS {
	case "darwin":
		return st.Size
	case "windows":
		switch st.Size {
		case 12, 14, 16:
			return st.Size * winHanEm
		case 13:
			return st.Size // Inter uses the unscaled em.
		}
	}
	return 0
}

// DirectWrite's symmetric grayscale raster has quarter-pixel vertical
// phases. At 1x the selected Han and Inter masks need opposite phases.
func desktopDirectWrite(f *Font, shade Shade) float32 {
	if shade&desktopMask == 0 {
		return 0
	}
	if f.Size == 13 {
		return -.25
	}
	return .25
}

// Match the WebView's device-pixel baseline. Compact lines have different
// leading from body text. Use DirectWrite's measured Han origin only on
// the 1x grid; a translated layer already has its own subpixel phase.
func DesktopPen(l *Layout, x, y, scale float32) (float32, float32) {
	st := l.Params.Style
	size := st.FontSize()
	if scale == 1 && size == 13 && st.LineHeight == 16./13. && len(l.Lines) == 1 {
		// Flex allocates the next 1/64 point to a node name and centers
		// the actual line in that slot before choosing the glyph phase.
		width := l.Lines[0].Width
		x += (float32(math.Ceil(float64(width)*64))/64 - width) / 2
	}
	if runtime.GOOS == "darwin" && scale > 0 {
		if scale == 1 && size == 12 && len(l.Lines) > 0 &&
			(st.LineHeight == 1.25 && st.Weight == 600 || st.LineHeight == 13./12. && st.Weight == 500) {
			// WebKit snaps the top of these compact line boxes first. Its
			// baseline is 12px into a 15px line, and 11px into a 13px line.
			return x, nearest(y) + (st.LineHeight*size+9)/2 - l.Lines[0].Baseline
		}
		if scale == 1 && size == 14 && st.LineHeight == 1.25 && st.Weight == 600 {
			return x, y
		}
		return x, y - .499/scale
	}
	if runtime.GOOS != "windows" || scale != 1 || (st.Weight < 500 && !(size == 12 && st.Weight == 400)) {
		return x, y
	}
	for _, r := range l.Runes {
		if !unicode.Is(unicode.Han, r) {
			continue
		}
		// The compact capsule shares one 18px line across both sizes.
		// Its inline runs already start on the WebKit pen.
		if st.LineHeight*size != 18 && st.Weight >= 500 {
			x -= .25
		}
		switch {
		case size == 13 && len(l.Lines) == 1 && (st.LineHeight == 16./13. || st.LineHeight == 1.45 && st.Weight == 500):
			// Inter's 1984/-494 vertical metrics on a 2048-unit em
			// set WebKit's optical baseline even on Han-only lines.
			line := l.Lines[0]
			y += line.Height/2 + size*((1984.0-494)/(2*2048)) - line.Baseline
		case size == 12 && st.LineHeight == 1 && st.Weight == 500:
			y -= .75
		case size == 13 && st.LineHeight == 17./13. && st.Weight == 600,
			size == 14 && (st.LineHeight > 1.25 && st.Weight >= 650 || st.LineHeight == 1 && st.Weight == 600):
			// In a mixed line DirectWrite places the run one grid line
			// below the all-Latin baseline at the same optical size.
			y--
		case size == 12 && st.LineHeight == 1.25 && st.Weight == 600:
			y -= 1.25
		case size == 12 && st.LineHeight == 13./12. && st.Weight == 500:
			y -= 4
		case st.LineHeight > 1.25 && (size == 12 || size == 16):
			y -= .75
		}
		break
	}
	return x, y
}

// Resolve fallback before wrapping so caret positions and ellipses use
// the same advances. WebKit measured 11.515 and 15.338 DIPs for a Han
// glyph at 12 and 16. The system cascade already adjusts its own em.
func desktopRuns(chars []rune, st *Style, spans, scratch []Span) []Span {
	if len(spans) != 0 || !DesktopText(*st) {
		return spans
	}
	spans = scratch[:0]
	size := st.FontSize()
	cjk := Span{Family: "system-ui", Size: size}
	if runtime.GOOS == "windows" {
		cjk.Family = "YouYuSansSC, Microsoft YaHei UI"
		cjk.Size = size * winHanEm
		// DirectWrite needs the OpenType feature explicitly. Preserve the
		// compact line and the larger optical sizes' measured advances.
		if !st.Italic && size >= 12 && size <= 14 && st.LineHeight*size != 18 {
			st.Features = "tnum,cv05,kern"
		}
	} else if runtime.GOOS == "darwin" {
		// Core Text can add 1/8 em even across a space. Keep Latin
		// kerning and use the document's language for conflicting locales.
		if writesHan(st.Lang) && !strings.HasPrefix(st.Lang, "zh") {
			cjk.Lang = "zh-CN"
		}
		cjk.Features = "kern=0"
		if !st.Italic {
			cjk.Family = desktopHan
		}
	}
	// Inter includes a wider space in its tabular figures. WebKit uses
	// the normal space advance while keeping the digits tabular.
	space := Span{Features: "tnum=0"}
	var latin Span
	current := &latin
	from := 0
	for i, c := range chars {
		if c >= 0x300 && (unicode.IsMark(c) || c == 0x200d) {
			continue
		}
		next := &latin
		switch {
		case c == ' ':
			next = &space
		case c >= 0x3000 && (unicode.Is(unicode.Han, c) || c <= 0x303f || c >= 0xff01 && c <= 0xff60):
			next = &cjk
		}
		if next == current {
			continue
		}
		if i > from {
			current.End = i
			spans = append(spans, *current)
		}
		current, from = next, i
	}
	if current != &latin {
		current.End = len(chars)
		spans = append(spans, *current)
	}
	return spans
}
