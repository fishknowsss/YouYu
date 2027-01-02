// SPDX-License-Identifier: GPL-3.0-only
//go:build darwin && cgo

package pet

import (
	"bytes"
	"io/fs"
	"os"
	"testing"
)

// The second sheet must still load through the streaming reader.
type unsupportedSheet struct {
	fs.FS
	name string
}

func (s unsupportedSheet) ReadFile(name string) ([]byte, error) {
	if name == s.name {
		return nil, fs.ErrInvalid
	}
	return fs.ReadFile(s.FS, name)
}

func TestNativeSpriteParity(t *testing.T) {
	path := os.Getenv("YOUYU_ART_ROOT")
	if path == "" {
		t.Skip("requires a built desktop web directory")
	}
	original := testArt(t)
	web := os.DirFS(path)
	for label, src := range map[string]fs.FS{"system": web, "fallback": unsupportedSheet{web, original.Images["extra"]}} {
		t.Run(label, func(t *testing.T) {
			actual, err := OpenNative(t.Context(), src, RGBA)
			if err != nil {
				t.Fatal(err)
			}
			for name, state := range original.States {
				frames := actual.States[name].frames
				if len(frames) != len(state.frames) {
					t.Fatalf("%s: frame count %d, want %d", name, len(frames), len(state.frames))
				}
				for i, expected := range state.frames {
					if frames[i].Rect != expected.Rect || !bytes.Equal(frames[i].Pix, expected.Pix) {
						t.Fatalf("%s: frame %d does not match the WebP sheet", name, i)
					}
				}
			}
		})
	}
}
