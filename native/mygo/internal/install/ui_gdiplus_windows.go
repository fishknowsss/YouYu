//go:build windows

package install

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	gdiplusDLL                    = windows.NewLazySystemDLL("gdiplus.dll")
	procGdiplusStartup            = gdiplusDLL.NewProc("GdiplusStartup")
	procGdiplusShutdown           = gdiplusDLL.NewProc("GdiplusShutdown")
	procGdipCreateFromHDC         = gdiplusDLL.NewProc("GdipCreateFromHDC")
	procGdipDeleteGraphics        = gdiplusDLL.NewProc("GdipDeleteGraphics")
	procGdipSetSmoothingMode      = gdiplusDLL.NewProc("GdipSetSmoothingMode")
	procGdipSetInterpolationMode  = gdiplusDLL.NewProc("GdipSetInterpolationMode")
	procGdipSetPixelOffsetMode    = gdiplusDLL.NewProc("GdipSetPixelOffsetMode")
	procGdipCreateSolidFill       = gdiplusDLL.NewProc("GdipCreateSolidFill")
	procGdipCreateLineBrushI      = gdiplusDLL.NewProc("GdipCreateLineBrushI")
	procGdipDeleteBrush           = gdiplusDLL.NewProc("GdipDeleteBrush")
	procGdipCreatePath2I          = gdiplusDLL.NewProc("GdipCreatePath2I")
	procGdipDeletePath            = gdiplusDLL.NewProc("GdipDeletePath")
	procGdipFillPath              = gdiplusDLL.NewProc("GdipFillPath")
	procGdipFillRectangleI        = gdiplusDLL.NewProc("GdipFillRectangleI")
	procGdipFillEllipseI          = gdiplusDLL.NewProc("GdipFillEllipseI")
	procGdipSetClipPath           = gdiplusDLL.NewProc("GdipSetClipPath")
	procGdipResetClip             = gdiplusDLL.NewProc("GdipResetClip")
	procGdipCreateBitmapFromHICON = gdiplusDLL.NewProc("GdipCreateBitmapFromHICON")
	procGdipDrawImageRectI        = gdiplusDLL.NewProc("GdipDrawImageRectI")
	procGdipDisposeImage          = gdiplusDLL.NewProc("GdipDisposeImage")
)

type gdiplusStartupInput struct {
	GdiplusVersion           uint32
	DebugEventCallback       uintptr
	SuppressBackgroundThread int32
	SuppressExternalCodecs   int32
}

// gdiPlusRuntime uses ONLY integer/pointer GDI+ Flat API functions (*I variants)
// so Go's syscall.SyscallN on windows/amd64 never mis-passes float32 arguments.
type gdiPlusRuntime struct {
	token     uintptr
	available bool
}

func startGdiPlus() *gdiPlusRuntime {
	rt := &gdiPlusRuntime{}
	if procGdiplusStartup.Find() != nil {
		return rt
	}
	in := gdiplusStartupInput{GdiplusVersion: 1}
	var token uintptr
	st, _, _ := procGdiplusStartup.Call(
		uintptr(unsafe.Pointer(&token)),
		uintptr(unsafe.Pointer(&in)),
		0,
	)
	if st == 0 && token != 0 {
		rt.token = token
		rt.available = true
	}
	return rt
}

func (rt *gdiPlusRuntime) Close() {
	if rt != nil && rt.available && rt.token != 0 {
		_, _, _ = procGdiplusShutdown.Call(rt.token)
		rt.token = 0
		rt.available = false
	}
}

type canvas2D struct {
	hdc uintptr
	gp  uintptr
}

func (rt *gdiPlusRuntime) beginCanvas(hdc uintptr) canvas2D {
	c := canvas2D{hdc: hdc}
	if rt == nil || !rt.available {
		return c
	}
	var gp uintptr
	if st, _, _ := procGdipCreateFromHDC.Call(hdc, uintptr(unsafe.Pointer(&gp))); st == 0 && gp != 0 {
		c.gp = gp
		_, _, _ = procGdipSetSmoothingMode.Call(gp, 4)     // SmoothingModeAntiAlias
		_, _, _ = procGdipSetInterpolationMode.Call(gp, 7) // InterpolationModeHighQualityBicubic
		_, _, _ = procGdipSetPixelOffsetMode.Call(gp, 2)   // PixelOffsetModeHighQuality
	}
	return c
}

func (c *canvas2D) Close() {
	if c.gp != 0 {
		_, _, _ = procGdipDeleteGraphics.Call(c.gp)
		c.gp = 0
	}
}

func (c *canvas2D) fillRect(r uiRect, col uiColor) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	if c.gp != 0 {
		var brush uintptr
		if st, _, _ := procGdipCreateSolidFill.Call(uintptr(col.argb()), uintptr(unsafe.Pointer(&brush))); st == 0 && brush != 0 {
			_, _, _ = procGdipFillRectangleI.Call(c.gp, brush, uintptr(r.X), uintptr(r.Y), uintptr(r.W), uintptr(r.H))
			_, _, _ = procGdipDeleteBrush.Call(brush)
			return
		}
	}
	br := mustBrush(col.colorref())
	if br != 0 {
		rc := winRect{Left: r.X, Top: r.Y, Right: r.X + r.W, Bottom: r.Y + r.H}
		_, _, _ = procFillRect.Call(c.hdc, uintptr(unsafe.Pointer(&rc)), br)
		_, _, _ = procDeleteObject.Call(br)
	}
}

func (c *canvas2D) makeRoundedPath(r uiRect, radius int32) uintptr {
	if c.gp == 0 || r.W <= 0 || r.H <= 0 {
		return 0
	}
	pts, types := roundedRectPathPoints(r.X, r.Y, r.W, r.H, radius)
	if len(pts) == 0 {
		return 0
	}
	var path uintptr
	st, _, _ := procGdipCreatePath2I.Call(
		uintptr(unsafe.Pointer(&pts[0])),
		uintptr(unsafe.Pointer(&types[0])),
		uintptr(len(pts)),
		1, // FillModeWinding
		uintptr(unsafe.Pointer(&path)),
	)
	if st != 0 {
		return 0
	}
	return path
}

func (c *canvas2D) fillRoundedRect(r uiRect, radius int32, col uiColor) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	if path := c.makeRoundedPath(r, radius); path != 0 {
		defer procGdipDeletePath.Call(path)
		var brush uintptr
		if st, _, _ := procGdipCreateSolidFill.Call(uintptr(col.argb()), uintptr(unsafe.Pointer(&brush))); st == 0 && brush != 0 {
			_, _, _ = procGdipFillPath.Call(c.gp, brush, path)
			_, _, _ = procGdipDeleteBrush.Call(brush)
			return
		}
	}
	c.gdiRoundRectFallback(r, radius, col, col)
}

func (c *canvas2D) fillRoundedGradientH(r uiRect, radius int32, leftCol, rightCol uiColor) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	if path := c.makeRoundedPath(r, radius); path != 0 {
		defer procGdipDeletePath.Call(path)
		p1 := gpPoint{X: r.X, Y: r.Y}
		p2 := gpPoint{X: r.X + max(1, r.W), Y: r.Y}
		var brush uintptr
		st, _, _ := procGdipCreateLineBrushI.Call(
			uintptr(unsafe.Pointer(&p1)),
			uintptr(unsafe.Pointer(&p2)),
			uintptr(leftCol.argb()),
			uintptr(rightCol.argb()),
			3, // WrapModeTileFlipXY
			uintptr(unsafe.Pointer(&brush)),
		)
		if st == 0 && brush != 0 {
			_, _, _ = procGdipFillPath.Call(c.gp, brush, path)
			_, _, _ = procGdipDeleteBrush.Call(brush)
			return
		}
	}
	c.fillRoundedRect(r, radius, leftCol)
}

// drawRoundedBox draws a crisp anti-aliased rounded rectangle with a uniform
// 1px border (no single-side thick bars) and optional top ceramic rim light.
func (c *canvas2D) drawRoundedBox(r uiRect, radius int32, fill, border uiColor, rim *uiColor) {
	if r.W <= 2 || r.H <= 2 {
		c.fillRoundedRect(r, radius, fill)
		return
	}
	c.fillRoundedRect(r, radius, border)
	inner := uiRect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
	innerR := max(1, radius-1)
	c.fillRoundedRect(inner, innerR, fill)
	if rim != nil && c.gp != 0 {
		if clip := c.makeRoundedPath(inner, innerR); clip != 0 {
			defer procGdipDeletePath.Call(clip)
			_, _, _ = procGdipSetClipPath.Call(c.gp, clip, 0) // CombineModeReplace
			c.fillRect(uiRect{X: inner.X, Y: inner.Y, W: inner.W, H: 1}, *rim)
			_, _, _ = procGdipResetClip.Call(c.gp)
		}
	}
}

func (c *canvas2D) drawFocusOutline(r uiRect, radius int32, col uiColor) {
	if c.gp == 0 || r.W <= 0 || r.H <= 0 {
		return
	}
	outer := uiRect{X: r.X - 2, Y: r.Y - 2, W: r.W + 4, H: r.H + 4}
	inner := uiRect{X: r.X, Y: r.Y, W: r.W, H: r.H}
	outerPath := c.makeRoundedPath(outer, radius+2)
	if outerPath == 0 {
		return
	}
	defer procGdipDeletePath.Call(outerPath)
	innerPath := c.makeRoundedPath(inner, radius)
	if innerPath != 0 {
		defer procGdipDeletePath.Call(innerPath)
		_, _, _ = procGdipSetClipPath.Call(c.gp, innerPath, 4) // CombineModeExclude
		defer procGdipResetClip.Call(c.gp)
	}
	var brush uintptr
	if st, _, _ := procGdipCreateSolidFill.Call(uintptr(col.argb()), uintptr(unsafe.Pointer(&brush))); st == 0 && brush != 0 {
		_, _, _ = procGdipFillPath.Call(c.gp, brush, outerPath)
		_, _, _ = procGdipDeleteBrush.Call(brush)
	}
}

func (c *canvas2D) fillCircle(cx, cy, diameter int32, col uiColor) {
	if diameter <= 0 {
		return
	}
	r := diameter / 2
	if c.gp != 0 {
		var brush uintptr
		if st, _, _ := procGdipCreateSolidFill.Call(uintptr(col.argb()), uintptr(unsafe.Pointer(&brush))); st == 0 && brush != 0 {
			_, _, _ = procGdipFillEllipseI.Call(c.gp, brush, uintptr(cx-r), uintptr(cy-r), uintptr(diameter), uintptr(diameter))
			_, _, _ = procGdipDeleteBrush.Call(brush)
			return
		}
	}
	c.fillRect(uiRect{X: cx - r, Y: cy - r, W: diameter, H: diameter}, col)
}

func (c *canvas2D) drawCheckmark(box uiRect, col uiColor) {
	pts, types := checkmarkPolygon(box)
	if len(pts) == 0 || c.gp == 0 {
		return
	}
	var path uintptr
	st, _, _ := procGdipCreatePath2I.Call(
		uintptr(unsafe.Pointer(&pts[0])),
		uintptr(unsafe.Pointer(&types[0])),
		uintptr(len(pts)),
		1,
		uintptr(unsafe.Pointer(&path)),
	)
	if st != 0 || path == 0 {
		return
	}
	defer procGdipDeletePath.Call(path)
	var brush uintptr
	if st, _, _ := procGdipCreateSolidFill.Call(uintptr(col.argb()), uintptr(unsafe.Pointer(&brush))); st == 0 && brush != 0 {
		_, _, _ = procGdipFillPath.Call(c.gp, brush, path)
		_, _, _ = procGdipDeleteBrush.Call(brush)
	}
}

// drawProgressPill paints YouYu's custom rounded capsule progress bar with a
// smooth brand-purple fill and gentle moving highlight sheen while active.
func (c *canvas2D) drawProgressPill(r uiRect, pct float64, shimmer float64, p dialogPalette, phase dialogPhase) {
	if r.W <= 4 || r.H <= 2 {
		return
	}
	radius := max(1, r.H/2)
	c.drawRoundedBox(r, radius, p.TrackBg, p.TrackBorder, nil)

	if pct <= 0 {
		return
	}
	if pct > 100 {
		pct = 100
	}
	inner := uiRect{X: r.X + 1, Y: r.Y + 1, W: r.W - 2, H: r.H - 2}
	innerR := max(1, inner.H/2)
	fillW := int32(float64(inner.W)*pct/100.0 + 0.5)
	if fillW < inner.H {
		fillW = min(inner.W, inner.H)
	}
	fillRect := uiRect{X: inner.X, Y: inner.Y, W: fillW, H: inner.H}

	startCol, endCol := p.ProgStart, p.ProgEnd
	switch phase {
	case phaseDone:
		startCol, endCol = p.Success, p.SuccessEnd
	case phaseError:
		startCol, endCol = p.Danger, p.DangerHover
	}

	if c.gp != 0 {
		if clip := c.makeRoundedPath(inner, innerR); clip != 0 {
			defer procGdipDeletePath.Call(clip)
			_, _, _ = procGdipSetClipPath.Call(c.gp, clip, 0)
			defer procGdipResetClip.Call(c.gp)
		}
	}
	c.fillRoundedGradientH(fillRect, innerR, startCol, endCol)

	if phase == phaseRunning && c.gp != 0 && fillW > inner.H*2 {
		// Gentle travelling sheen clipped inside the filled progress capsule.
		bandW := max(inner.H*4, inner.W/5)
		centerX := inner.X + int32(float64(fillW)*shimmer)
		leftX := centerX - bandW/2
		midX := centerX
		rightX := centerX + bandW/2
		if rightX > inner.X && leftX < inner.X+fillW {
			if fillClip := c.makeRoundedPath(fillRect, innerR); fillClip != 0 {
				defer procGdipDeletePath.Call(fillClip)
				_, _, _ = procGdipSetClipPath.Call(c.gp, fillClip, 1) // CombineModeIntersect
				transparent := alphaColor(255, 255, 255, 0)
				c.fillLinearBandH(leftX, inner.Y, max(1, midX-leftX), inner.H, transparent, p.ShimmerPeak)
				c.fillLinearBandH(midX, inner.Y, max(1, rightX-midX), inner.H, p.ShimmerPeak, transparent)
			}
		}
	}
}

func (c *canvas2D) fillLinearBandH(x, y, w, h int32, leftCol, rightCol uiColor) {
	if c.gp == 0 || w <= 0 || h <= 0 {
		return
	}
	p1 := gpPoint{X: x, Y: y}
	p2 := gpPoint{X: x + w, Y: y}
	var brush uintptr
	st, _, _ := procGdipCreateLineBrushI.Call(
		uintptr(unsafe.Pointer(&p1)),
		uintptr(unsafe.Pointer(&p2)),
		uintptr(leftCol.argb()),
		uintptr(rightCol.argb()),
		3,
		uintptr(unsafe.Pointer(&brush)),
	)
	if st == 0 && brush != 0 {
		_, _, _ = procGdipFillRectangleI.Call(c.gp, brush, uintptr(x), uintptr(y), uintptr(w), uintptr(h))
		_, _, _ = procGdipDeleteBrush.Call(brush)
	}
}

func (c *canvas2D) drawIcon(hIcon windows.Handle, dst uiRect) {
	if hIcon == 0 || dst.W <= 0 || dst.H <= 0 {
		return
	}
	if c.gp != 0 {
		var bmp uintptr
		if st, _, _ := procGdipCreateBitmapFromHICON.Call(uintptr(hIcon), uintptr(unsafe.Pointer(&bmp))); st == 0 && bmp != 0 {
			_, _, _ = procGdipDrawImageRectI.Call(c.gp, bmp, uintptr(dst.X), uintptr(dst.Y), uintptr(dst.W), uintptr(dst.H))
			_, _, _ = procGdipDisposeImage.Call(bmp)
			return
		}
	}
	_, _, _ = procDrawIconEx.Call(c.hdc, uintptr(dst.X), uintptr(dst.Y), uintptr(hIcon), uintptr(dst.W), uintptr(dst.H), 0, 0, 0x0003) // DI_NORMAL
}

func (c *canvas2D) gdiRoundRectFallback(r uiRect, radius int32, fill, border uiColor) {
	br := mustBrush(fill.colorref())
	pen, _, _ := procCreatePen.Call(0, 1, border.colorref())
	oldBr, _, _ := procSelectObject.Call(c.hdc, br)
	oldPen, _, _ := procSelectObject.Call(c.hdc, pen)
	_, _, _ = procRoundRect.Call(c.hdc, uintptr(r.X), uintptr(r.Y), uintptr(r.X+r.W), uintptr(r.Y+r.H), uintptr(radius*2), uintptr(radius*2))
	_, _, _ = procSelectObject.Call(c.hdc, oldBr)
	_, _, _ = procSelectObject.Call(c.hdc, oldPen)
	_, _, _ = procDeleteObject.Call(br)
	_, _, _ = procDeleteObject.Call(pen)
}
