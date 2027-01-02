// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"math"
	"strconv"
	"strings"
)

type usageBar struct {
	first, last string
	up, down    int64
}

func usageTotal(points []biz.UsagePoint) (r usageBar) {
	for _, p := range points {
		r.up += p.Upload
		r.down += p.Download
	}
	return
}
func usageBuckets(points []biz.UsagePoint) ([]usageBar, float64) {
	width := max(1, (len(points)+30)/31)
	maxAmount := int64(1)
	bars := make([]usageBar, 0, 31)
	for i := 0; i < len(points); i += width {
		part := points[i:min(i+width, len(points))]
		b := usageTotal(part)
		b.first, b.last = part[0].Label, part[len(part)-1].Label
		bars = append(bars, b)
		maxAmount = max(maxAmount, b.up, b.down)
	}
	peak := float64(maxAmount)
	unit := math.Pow(1024, math.Floor(math.Log2(peak)/10))
	step := unit * math.Pow10(int(math.Floor(math.Log10(peak/unit))))
	for _, n := range []float64{1, 2, 3, 4, 5, 6, 8, 10} {
		if n*step >= peak {
			return bars, n * step
		}
	}
	return bars, peak
}
func usageTick(label string) string {
	if len(label) == 10 {
		return strings.ReplaceAll(label[5:], "-", "/")
	}
	return label + ":00"
}
func (b usageBar) label(hourly bool) string {
	if hourly {
		return b.first + ":00"
	}
	if b.first != b.last {
		return b.first + " 至 " + b.last
	}
	return b.first
}

var usageUp = dual("#087b63", "#51d8ac")

func usageNumber(n int64, x, y, w, height, size float32, ink s.Color) {
	ui.Row().Style(at(x, y, w, height), s.Align(s.Center), s.Justify(s.End), s.Overflow(s.Clip)).Children(func() {
		label(dashboardBytes(n), size, 600, ink)
	})
}
func usagePair(b usageBar, x, y float32) {
	ui.Row().Style(at(x, y, 227, 27), s.Align(s.Center), s.Justify(s.End), s.Gap(usagePairGap)).Children(func() {
		for i, n := range []int64{b.down, b.up} {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Box().Style(s.Size(8), s.Radius(3), s.Background([]s.Color{downloadColor, uploadColor}[i]))
				label([]string{"下载", "上传"}[i], 12, 500, dim)
				label(dashboardBytes(n), 12, 600, txt)
			})
		}
	})
}

func (p *usagePage) chart(data *biz.ProxyUsage, q usageSelection) {
	bars, peak := usageBuckets(data.Timeline)
	if len(bars) == 0 {
		return
	}
	hourly := q.date(data.Today) != ""
	summary := usageTotal(data.Apps)
	caption := usageTick(bars[0].first) + " – " + usageTick(bars[len(bars)-1].last)
	summaryTop := float32(70.5)
	if hourly || q.from != "" {
		summaryTop = 80
	}
	if hourly {
		caption = "全天合计"
		if q.hour >= 0 {
			caption = fmt.Sprintf("%02d:00 – %02d:00", q.hour, q.hour+1)
		}
	}
	hover := ui.NewSignal(-1)
	ui.DynamicOn(hover.Get, func(i int) {
		b, title := summary, caption
		if i >= 0 {
			b = bars[i]
			title = b.label(hourly)
			if b.first != b.last {
				title = usageTick(b.first) + " – " + usageTick(b.last)
			}
		}
		textAt(title, 18, summaryTop+.5, 144, 17, 12, 500, dim)
		value := dashboardBytes(b.up + b.down)
		size := float32(usageTotalSize)
		if len(value) > 7 {
			size = 22
		}
		ui.Row().Style(at(18, summaryTop+22, 144, usageTotalLine), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
			ui.Text(value).Style(s.FontSize(size), s.FontWeight(usageTotalWeight), s.LineHeight(usageTotalLine/size), s.LetterSpacing(usageTotalSpacing*size), s.TextColor(txt), s.NoShrink(true))
		})
		for k, n := range []int64{b.down, b.up} {
			y := summaryTop + 65 + float32(k)*(usageLabelLine+usageLabelGap)
			ui.Box().Style(at(18, y+(usageLabelLine-8)/2, 8, 8), s.Radius(3), s.Background([]s.Color{downloadColor, uploadColor}[k]))
			textAt([]string{"下载", "上传"}[k], 32, y+.5, 38, usageLabelLine, usageLabelSize, 500, dim)
			usageNumber(n, 70, y+.5, 83, usageLabelLine, usageLabelSize, txt)
		}
	})
	top := summaryTop + .5
	const left, width, bottom = float32(234), float32(465), float32(168)
	height := bottom - top
	dx := width / float32(len(bars))
	for i, v := range []int64{int64(peak), int64(peak / 2), 0} {
		title := strings.Replace(dashboardBytes(v), ".0", "", 1)
		if v == 0 {
			title = "0"
		}
		ui.Row().Style(at(161, top+float32(i)*height/2-8.5, 63, 18), s.Align(s.Center), s.Justify(s.End)).Children(func() { label(title, 12, 500, dim) })
	}
	colors := []s.Color{downloadColor, uploadColor}
	ordinate := func(b usageBar, k int) float32 {
		n := b.down
		if k == 1 {
			n = b.up
		}
		return height * (1 - float32(float64(n)/peak))
	}
	ui.Box().Style(at(left, top, width, height)).Draw(func(paint *ui.Painter, r ui.Rect) {
		for i := range 2 {
			y := r.Y + float32(i)*height/2
			for x := r.X; x < r.X+r.W; x += 6 {
				paint.Line(x, y, x+3, y, 1, edge)
			}
		}
		paint.Line(r.X, r.Y+r.H, r.X+r.W, r.Y+r.H, 1, edge)
		if len(bars) < 2 {
			return
		}
		for k, c := range colors {
			var path ui.Path
			var prev float32
			for i, b := range bars {
				x, y := r.X+(float32(i)+.5)*dx, r.Y+ordinate(b, k)
				if i == 0 {
					path.MoveTo(x, y)
				} else {
					path.CubeTo(x-dx*.57, prev, x-dx*.43, y, x, y)
				}
				prev = y
			}
			area := path
			area.LineTo(r.X+width-dx/2, r.Y+height).LineTo(r.X+dx/2, r.Y+height).Close()
			paint.FillPath(&area, c.Alpha(usageFillOpacity))
			paint.StrokePath(&path, usageStroke, c)
		}
	})
	// The SVG uses its full viewBox. The adjacent flex columns use
	// layout units and share their rounded boundaries with the marker dots.
	column := float32(math.Floor(float64(width)*64/float64(len(bars))) / 64)
	spacing := (len(bars) + 7) / 8
	for i, b := range bars {
		x := left + float32(i)*column
		dx := column
		if i == len(bars)-1 {
			dx = left + width - x
		}
		hour, _ := strconv.Atoi(b.first)
		marked := func() bool { return hover.Get() == i || hover.Get() == -1 && hourly && q.hour == hour }
		if i%spacing == 0 {
			tick := usageTick(b.first)
			ui.DynamicOn(marked, func(active bool) {
				weight, ink := usageTickWeight, dim
				if active {
					weight, ink = usageTickActiveWeight, tint
				}
				style := s.Of(s.FontSize(usageTickSize), s.FontWeight(weight), s.SingleLine(true))
				w := ui.ShapeText(tick, s.Of(desktopTypography(), style), 0).Width
				// The flex column's 50% origin uses layout units. The
				// translateX(-50%) uses the painted text box's width.
				scale := ui.Current().Scale().Get() * ui.Current().Zoom()
				start := x + float32(math.Floor(float64(column*32))/64-math.Round(float64(w*scale))/(2*float64(scale)))
				if len(bars) > 8 {
					if i == 0 {
						start = x
					} else if i >= len(bars)-2 {
						start = x + dx - w
					}
				}
				ui.Row().Style(at(start, bottom+7, 46, 20), s.Justify(s.Start), s.Align(s.Center)).Children(func() { ui.Text(tick).Style(style, s.TextColor(ink)) })
			})
		}
		update := func(in bool) {
			if in {
				hover.Set(i)
			} else if hover.Peek() == i {
				hover.Set(-1)
			}
		}
		name := fmt.Sprintf("%s 合计 %s，下载 %s，上传 %s", b.label(hourly), netAmount(b.up+b.down), netAmount(b.down), netAmount(b.up))
		ui.ButtonBase().Label(name).Disabled(b.up+b.down == 0).OnHover(update).OnFocus(update).FocusRing(false).OnClick(func() {
			hover.Set(-1)
			p.selection.Set(p.selection.Peek().drill(data.Today, b.first, b.last))
		}).Style(at(x, top-6, dx, height+12), s.FocusVisible(s.Background(netSoft.Alpha(.5))), s.Radius(4)).Children(func() {
			ui.DynamicOn(marked, func(show bool) {
				if show {
					ui.Box().Style(at(dx/2-.5, 0, 1, height+6), s.Background(dim.Alpha(.55)))
				}
				if !show && len(bars) > 8 {
					return
				}
				for k, col := range colors {
					r, bg, bd := float32(4), card, col
					if show {
						r, bg, bd = 5.5, col, card
					}
					ui.Box().Style(at(dx/2-r, ordinate(b, k)+6-r, 2*r, 2*r), s.Background(bg), s.Radius(r), s.BorderWidth(2), s.BorderColor(bd))
				}
			})
		})
	}
}
