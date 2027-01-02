// SPDX-License-Identifier: GPL-3.0-only
package text

import (
	"crypto/sha256"
	"encoding/binary"
	"os"
	"strings"
	"testing"

	"github.com/ebitengine/purego"
)

// Regenerate with product/native-inter.mjs on macOS. Use the actual
// SDK font driver and refuse any system fallback or unknown face.
func TestGenerateInterMasks(t *testing.T) {
	data, err := os.ReadFile(os.Getenv("YOUYU_INTER_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	if err := RegisterAppFont(data, "Inter"); err != nil {
		t.Fatal(err)
	}
	var name func(uintptr) uintptr
	lib, err := purego.Dlopen("/System/Library/Frameworks/CoreText.framework/CoreText", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Fatal(err)
	}
	purego.RegisterLibFunc(&name, lib, "CTFontCopyPostScriptName")
	s := New()
	defer s.Release()
	table := header + glyphTable
	dst := make([]byte, table+len(interSizes)*5*interCount*3*8)
	copy(dst, "YI01")
	digest := sha256.Sum256(data)
	copy(dst[4:], digest[:])
	for _, strike := range interSizes {
		st := Style{Size: strike.size, Weight: strike.weight, Family: "Inter", Features: "tnum,cv05", LineHeight: 1.45}
		for shade := Shade(0); shade <= Thick; shade++ {
			for c := rune(33); c <= 126; c++ {
				l := s.Layout(Params{Text: string(c), Style: st})
				g := l.Lines[0].Glyphs[0]
				n := name(g.Font.native)
				face := goString(n)
				ct.release(n)
				if !strings.HasPrefix(face, "InterVariable") || !g.Font.shaded || g.ID == 0 || g.ID >= glyphTable {
					t.Fatal("unexpected font or smoothing", face, g.ID)
				}
				if old := dst[header+g.ID]; old != 0 && old != byte(c-32) {
					t.Fatal("duplicate ID", g.ID)
				}
				dst[header+g.ID] = byte(c - 32)
				for q := 0; q < 3; q++ {
					im := s.engine().glyph(g.Font, g.ID, 1, float32(q)/3, shade|desktopMask, false)
					x0, y0, x1, y1 := im.w, im.h, 0, 0
					for i, m := range im.pix {
						if m == 0 {
							continue
						}
						x, y := i%im.w, i/im.w
						x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x+1), max(y1, y+1)
					}
					if im.color || x1 <= x0 || y1 <= y0 || im.w > 64 || im.h > 64 {
						t.Fatal("unexpected glyph bounds", face, g.ID)
					}
					binary.LittleEndian.PutUint32(dst[table:], uint32(len(dst)))
					dst[table+4], dst[table+5] = byte(im.left+x0), byte(im.top+y0)
					dst[table+6], dst[table+7] = byte(x1-x0), byte(y1-y0)
					table += 8
					for y := y0; y < y1; y++ {
						dst = append(dst, im.pix[y*im.w+x0:y*im.w+x1]...)
					}
				}
			}
		}
	}
	if err := os.WriteFile(os.Getenv("YOUYU_INTER_OUTPUT"), dst, 0644); err != nil {
		t.Fatal(err)
	}
}
