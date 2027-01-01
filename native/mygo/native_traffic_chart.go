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

func usagePair(b usageBar, x, y float32) {
	for i, n := range []int64{b.down, b.up} {
		col := []s.Color{tint, usageUp}[i]
		x0 := x + float32(i)*111
		ui.Box().Style(at(x0, y+10, 7, 7), s.Radius(4), s.Background(col))
		netCell([]string{"下载", "上传"}[i], x0+12, y, 28, 27, 500, dim)
		netCell(netAmount(n), x0+42, y, 67, 27, 640, txt)
	}
}
func (p *usagePage) chart(data *biz.ProxyUsage, q usageSelection) {
	bars, peak := usageBuckets(data.Timeline)
	if len(bars) == 0 {
		return
	}
	hourly := q.date(data.Today) != ""
	summary := usageTotal(data.Apps)
	caption := usageTick(bars[0].first) + " – " + usageTick(bars[len(bars)-1].last)
	summaryTop := float32(53)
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
		textAt(title, 17, summaryTop, 124, 27, 13, 580, dim)
		textAt(netAmount(b.up+b.down), 145, summaryTop, 216, 27, 19, 690, txt)
		usagePair(b, 477, summaryTop)
	})
	top := summaryTop + 37
	const left, width, bottom = float32(83), float32(614), float32(171)
	height := bottom - top
	dx := width / float32(len(bars))
	for i, v := range []int64{int64(peak), int64(peak / 2), 0} {
		netCell(netAmount(v), 17, top+float32(i)*height/2-9, 64, 18, 500, dim)
	}
	colors := []s.Color{tint, usageUp}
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
			paint.StrokePath(&path, 2.2, c)
			path.LineTo(r.X+width-dx/2, r.Y+height).LineTo(r.X+dx/2, r.Y+height).Close()
			paint.FillPath(&path, c.Alpha(.065))
		}
	})
	spacing := (len(bars) + 7) / 8
	for i, b := range bars {
		x := left + float32(i)*dx
		hour, _ := strconv.Atoi(b.first)
		marked := func() bool { return hover.Get() == i || hover.Get() == -1 && hourly && q.hour == hour }
		if i%spacing == 0 {
			tick := usageTick(b.first)
			ui.Row().Style(at(min(left+width-46, max(left, x+dx/2-23)), bottom+7, 46, 20), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
				ui.Text(tick).Style(s.FontSize(12), s.FontWeight(550), s.TextColor(func() s.Color {
					if marked() {
						return tint
					}
					return dim
				}))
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
