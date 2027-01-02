// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	_ "embed"
	"encoding/json"
	"image"
	"maps"
	"slices"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

//go:embed assets/flags-1x.bin
var flagPixels string

type flagArtwork struct {
	index  int
	cached [6]struct {
		sync.Once
		src ui.ImageSource
	}
}

// The generated strips and the region catalog use the same sorted codes.
var desktopFlags = sync.OnceValue(func() map[*ui.SVG]*flagArtwork {
	flags := petFlags()
	result := make(map[*ui.SVG]*flagArtwork, len(flags))
	for index, code := range slices.Sorted(maps.Keys(flags)) {
		result[flags[code]] = &flagArtwork{index: index}
	}
	return result
})

var flagVectors = sync.OnceValue(func() []string {
	var data map[string]string
	if err := json.Unmarshal(petFlagData, &data); err != nil {
		panic(err)
	}
	sources := make([]string, 0, len(data))
	for _, code := range slices.Sorted(maps.Keys(data)) {
		sources = append(sources, data[code])
	}
	return sources
})

// Keep the original vectors on scaled surfaces. Only the CSS-sized
// artwork has its rounded clip pre-applied. Both retain the live theme.
func (a *flagArtwork) source(medium, dark, exact bool, w, h int) ui.ImageSource {
	i, offset := 0, 0
	n := len(desktopFlags())
	if medium {
		i = 2
		offset = 2 * n * flagSmallHeight * flagSmallWidth
	}
	if !exact {
		i = 4
	}
	if dark {
		i++
		offset += n * w * h
	}
	entry := &a.cached[i]
	entry.Do(func() {
		if exact {
			start := 4 * (offset + a.index*w*h)
			entry.src = ui.NewBitmap(&image.RGBA{Pix: []byte(flagPixels[start : start+4*w*h]), Stride: 4 * w, Rect: image.Rect(0, 0, w, h)})
			return
		}
		rim := flagRimLight
		if dark {
			rim = flagRimDark
		}
		svg := strings.Replace(flagVectors()[a.index], flagSourceRim, rim, 1)
		entry.src = ui.MustParseSVG([]byte(svg))
	})
	return entry.src
}

func smallNodeFlag(flag *ui.SVG) ui.Element  { return desktopNodeFlag(flag, false) }
func mediumNodeFlag(flag *ui.SVG) ui.Element { return desktopNodeFlag(flag, true) }
func desktopNodeFlag(flag *ui.SVG, medium bool) ui.Element {
	w, h := flagSmallWidth, flagSmallHeight
	if medium {
		w, h = flagMediumWidth, flagMediumHeight
	}
	art := desktopFlags()[flag]
	ctx := ui.Current()
	exact := func() bool { return art != nil && ctx.Scale().Get()*ctx.Zoom() == 1 }
	return ui.Image(func() ui.ImageSource {
		if art == nil {
			return flag
		}
		return art.source(medium, ctx.Theme().Dark, exact(), w, h)
	}).Style(s.Width(float32(w)), s.Height(float32(h)), s.Radius(func() float32 {
		if exact() {
			return 0
		}
		return flagRadius
	}), s.Overflow(s.Clip), s.NoShrink(true))
}
