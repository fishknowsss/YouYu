package raster

import (
	"math/rand/v2"
	"slices"
	"testing"
)

func TestBlendExactly(t *testing.T) {
	r := rand.New(rand.NewPCG(258, 8))
	for n := 0; n < 1024; n++ {
		width := 1 + r.IntN(1200)
		src := make([]byte, 4*width)
		dst := make([]byte, len(src))
		opacity := []float32{0, 1, .09, .5, .9999, r.Float32()}[n%6]
		for _, b := range [][]byte{src, dst} {
			for i := 0; i < width; i++ {
				start := 4 * i
				if i > 0 && r.IntN(4) != 0 {
					copy(b[start:start+4], b[start-4:start])
					continue
				}
				a := []int{0, 255, 1, 50, 128, 254, r.IntN(256)}[r.IntN(7)]
				b[start+3] = uint8(a)
				for j := 0; j < 3; j++ {
					b[start+j] = uint8(r.IntN(a + 1))
				}
			}
		}
		want := slices.Clone(dst)
		for i := 0; i < len(src); i += 4 {
			p := src[i : i+4]
			blend(want[i:i+4], [4]float32{float32(p[0]) / 255, float32(p[1]) / 255, float32(p[2]) / 255, float32(p[3]) / 255}, opacity)
		}
		compositeSpan(dst, src, opacity)
		if !slices.Equal(dst, want) {
			t.Fatalf("span %v, %v", n, opacity)
		}
	}
}
