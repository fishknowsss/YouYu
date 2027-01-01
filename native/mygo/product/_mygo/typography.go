// SPDX-License-Identifier: GPL-3.0-only
package text

import (
	"runtime"
	"strings"
	"unicode"
)

// Restrict the desktop font policy to the app's Inter stack. The OS menus,
// inline objects and explicitly styled rich text keep their own faces.
func DesktopText(st Style) bool {
	return strings.HasPrefix(st.Family, "Inter, ") && st.Features == "tnum,cv05"
}

// WebKit rounds to the nearest device pixel. Core Text rounds up.
// At 1x the 12 and 16 DIP Chinese body faces in DirectWrite land on
// the next row. Keep the axis labels, Latin runs and other scales untouched.
func DesktopPen(l *Layout, y, scale float32) float32 {
	if runtime.GOOS == "darwin" && scale > 0 {
		return y - .499/scale
	}
	st := l.Params.Style
	if runtime.GOOS == "windows" && scale == 1 && st.LineHeight > 1.25 && st.Weight >= 500 && (st.FontSize() == 12 || st.FontSize() == 16) {
		for _, r := range l.Runes {
			if unicode.Is(unicode.Han, r) {
				return y - .75
			}
		}
	}
	return y
}

// Resolve fallback before wrapping so caret positions and ellipses use
// the same advances. WebKit measured 11.515 and 15.338 DIPs for a Han
// glyph at 12 and 16. The system cascade already adjusts its own em.
func desktopRuns(chars []rune, st Style, spans []Span) []Span {
	if len(spans) != 0 || !DesktopText(st) {
		return spans
	}
	cjk := Span{Family: "system-ui", Size: st.FontSize() * .96616}
	if runtime.GOOS == "windows" {
		cjk.Family = "YouYuSansSC, Microsoft YaHei UI"
		cjk.Size = st.FontSize() * .959
	} else if runtime.GOOS == "darwin" && st.Weight == 500 && (st.FontSize() == 13 || st.FontSize() == 16) {
		// Adjust the medium body and navigation faces. Compact captions
		// use the original cascade, including the pet gallery and status line.
		cjk.Weight = 515
	}
	var current Span
	from := 0
	for i, c := range chars {
		if c >= 0x300 && (unicode.IsMark(c) || c == 0x200d) {
			continue
		}
		han := c >= 0x3000 && (unicode.Is(unicode.Han, c) || c <= 0x303f || c >= 0xff01 && c <= 0xff60)
		if han == (current.Family != "") {
			continue
		}
		// Core Text inserts an extra eighth-em after an inter-script
		// space. WebKit shapes that space with the preceding Latin run.
		if runtime.GOOS == "darwin" && han && i > from+1 && chars[i-1] == ' ' && chars[i-2] < 128 && chars[i-2] > ' ' {
			current.End = i - 1
			spans = append(spans, current)
			current = Span{SpacingSet: true, LetterSpacing: st.LetterSpacing - st.FontSize()/8}
		}
		if i > from {
			current.End = i
			spans = append(spans, current)
		}
		current = Span{}
		if han {
			current = cjk
		}
		from = i
	}
	if current.Family != "" {
		current.End = len(chars)
		spans = append(spans, current)
	}
	return spans
}
