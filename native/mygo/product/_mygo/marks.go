// SPDX-License-Identifier: GPL-3.0-only
//go:build ignore

// Bake the two physical sizes from the renderer's original art.
package main

import (
	"image"
	"image/png"
	"os"
	"strconv"

	"golang.org/x/image/draw"
)

func main() {
	side, err := strconv.Atoi(os.Args[1])
	if err != nil || (side != 46 && side != 292) {
		panic("unexpected mark size")
	}
	src, err := png.Decode(os.Stdin)
	if err != nil {
		panic(err)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, side, side))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	if err := png.Encode(os.Stdout, dst); err != nil {
		panic(err)
	}
}
