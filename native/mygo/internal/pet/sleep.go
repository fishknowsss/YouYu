package pet

import (
	"encoding/binary"
	"image"
	"math"

	"golang.org/x/image/math/f64"
)

// Sleep poses breathe along the two image axes, even upside down. Keep
// the same pixel centers and 16-bit premultiplied weights as ApproxBiLinear.
type axisSample struct {
	lo, hi   int
	fraction float64
}

func sleepAxis(dst []axisSample, start, end, step int, scale, shift float64) (int, int) {
	left, right := float64(start)*scale+shift, float64(end)*scale+shift
	lo := max(0, int(math.Ceil(min(left, right)-.5)))
	hi := min(len(dst), int(math.Ceil(max(left, right)-.5)))
	for i := lo; i < hi; i++ {
		v := (float64(i)+.5-shift)/scale - .5
		a := int(math.Floor(v))
		b := min(a+1, end-1)
		dst[i] = axisSample{(max(a, start) - start) * step, (b - start) * step, v - float64(a)}
	}
	return lo, hi
}

func mixChannel(a, b, c, d uint32, x, y float64) byte {
	top := float64(byte(a))*257*(1-x) + float64(byte(b))*257*x
	bottom := float64(byte(c))*257*(1-x) + float64(byte(d))*257*x
	return byte(uint32(top*(1-y)+bottom*y) >> 8)
}

func (a *Art) breathe(src *image.RGBA, m f64.Aff3) {
	dst := a.canvas
	r := src.Rect
	n := dst.Rect.Dx() + dst.Rect.Dy()
	if cap(a.axes) < n {
		a.axes = make([]axisSample, n)
	}
	xs, ys := a.axes[:dst.Rect.Dx()], a.axes[dst.Rect.Dx():n]
	left, right := sleepAxis(xs, r.Min.X, r.Max.X, 4, m[0], m[2])
	top, bottom := sleepAxis(ys, r.Min.Y, r.Max.Y, src.Stride, m[4], m[5])
	for j := top; j < bottom; j++ {
		y := ys[j]
		p := src.Pix[y.lo : y.lo+src.Stride]
		q := src.Pix[y.hi : y.hi+src.Stride]
		row := dst.Pix[j*dst.Stride:][:dst.Stride]
		for i := left; i < right; i++ {
			x := xs[i]
			a, b := binary.LittleEndian.Uint32(p[x.lo:]), binary.LittleEndian.Uint32(p[x.hi:])
			c, d := binary.LittleEndian.Uint32(q[x.lo:]), binary.LittleEndian.Uint32(q[x.hi:])
			changed := (a ^ b) | (a ^ c) | (a ^ d)
			if changed == 0 {
				binary.LittleEndian.PutUint32(row[4*i:], a)
				continue
			}
			pixel := row[4*i : 4*i+4]
			pixel[0] = mixChannel(a, b, c, d, x.fraction, y.fraction)
			pixel[1] = mixChannel(a>>8, b>>8, c>>8, d>>8, x.fraction, y.fraction)
			pixel[2] = mixChannel(a>>16, b>>16, c>>16, d>>16, x.fraction, y.fraction)
			if changed>>24 == 0 {
				pixel[3] = byte(a >> 24)
			} else {
				pixel[3] = mixChannel(a>>24, b>>24, c>>24, d>>24, x.fraction, y.fraction)
			}
		}
	}
}
