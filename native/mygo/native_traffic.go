// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

var usageView = ui.MustParseSVG([]byte(usageViewSVG))

type usageSelection struct {
	period                int
	from, until, day, app string
	hour, offset          int
}

func (s usageSelection) date(today string) string {
	if s.day != "" {
		return s.day
	}
	if s.period == 0 {
		return today
	}
	return ""
}
func (s usageSelection) query(owner, today string) biz.UsageQuery {
	q := biz.UsageQuery{Scope: usageScope(owner), App: s.app, Offset: s.offset}
	if day := s.date(today); day != "" {
		q.Period = day
		if s.hour >= 0 {
			q.Hour = &s.hour
		}
	} else if s.from != "" {
		q.Period, q.Until = s.from, s.until
	} else {
		q.Period = []string{"", "week", "month", "all"}[s.period]
	}
	return q
}
func usageScope(owner string) string {
	if owner != "" {
		return "current"
	}
	return "all"
}
func (s usageSelection) drill(today, first, last string) usageSelection {
	s.offset = 0
	if s.date(today) != "" {
		hour, err := strconv.Atoi(first)
		if err != nil || hour < 0 || hour >= 24 {
			return s
		}
		if s.hour == hour {
			hour = -1
		}
		s.hour = hour
	} else if first != last {
		s.from, s.until = first, last
	} else {
		s.day = first
	}
	return s
}
func (s usageSelection) back() usageSelection {
	if s.day == "" {
		s.from, s.until = "", ""
	}
	s.day, s.hour, s.offset = "", -1, 0
	return s
}
func (s usageSelection) forDay(day string) usageSelection {
	s.day, s.hour, s.offset = day, -1, 0
	return s
}
func usageDate(date string, days int) string {
	d, _ := time.Parse(time.DateOnly, date)
	return d.AddDate(0, 0, days).Format(time.DateOnly)
}

type usageResponse struct {
	owner     string
	selection usageSelection
	today     string
	data      *biz.ProxyUsage
}
type usagePage struct {
	h             *home
	selection     *ui.Signal[usageSelection]
	today, search *ui.Signal[string]
	archive       *ui.Signal[bool]
	attempt       *ui.Signal[int]
	reply         *ui.Signal[*usageResponse]
	owner         *ui.Memo[string]
	current       *ui.Memo[*usageResponse]
	icons         netIcons
}

func (h *home) trafficPage() {
	p := &usagePage{h: h, selection: ui.NewSignal(usageSelection{period: 1, hour: -1}), today: ui.NewSignal(biz.BeijingDateKey(time.Now())), search: ui.NewSignal(""), archive: ui.NewSignal(false), attempt: ui.NewSignal(0), reply: ui.NewSignal[*usageResponse](nil), icons: make(netIcons)}
	p.owner = ui.NewMemo(func() string {
		if h.all.Get() {
			return ""
		}
		return h.data.Get().ActiveSubscriptionID
	})
	p.current = ui.NewMemo(func() *usageResponse {
		r := p.reply.Get()
		if r == nil || r.owner != p.owner.Get() {
			return nil
		}
		q := p.selection.Get()
		if q == r.selection && r.today == p.today.Get() {
			return r
		}
		if r.data == nil {
			return nil
		}
		a, b := q.query(r.owner, p.today.Get()), r.selection.query(r.owner, r.today)
		if a.Period != b.Period || a.Until != b.Until || q.hour != r.selection.hour {
			return nil
		}
		return r
	})
	ui.DynamicOn(p.archive.Get, func(archive bool) {
		if archive {
			p.history()
			return
		}
		p.followUsage()
		p.overview()
		ui.DynamicOn(func() bool { r := p.current.Get(); return r != nil && r.data != nil && len(r.data.Apps) > 0 }, func(show bool) {
			if show {
				p.breakdown()
			}
		})
	})
}

func (p *usagePage) followUsage() {
	c := ui.Current()
	running := ui.NewMemo(func() bool { return p.h.data.Get().Status == "running" })
	ui.Effect(func() {
		if !p.h.visible.Get() {
			return
		}
		key, owner, today, live := p.selection.Get(), p.owner.Get(), p.today.Get(), running.Get()
		p.attempt.Get()
		query := key.query(owner, today)
		alive := true
		var timer func()
		var load func()
		load = func() {
			p.h.request("getProxyUsage", func(v any, err error) {
				if !alive {
					return
				}
				reply := &usageResponse{selection: key, owner: owner, today: today}
				if data, ok := v.(biz.ProxyUsage); ok && err == nil && data.SubscriptionID == owner && data.Today != "" {
					reply.data = &data
					p.today.Set(data.Today)
				}
				p.reply.Set(reply)
				if live && (key.date(today) == "" || key.date(today) == today) {
					timer = c.After(15*time.Second, load)
				}
			}, query)
		}
		timer = c.After(0, load)
		ui.OnCleanup(func() { alive = false; timer() })
	})
}

func (p *usagePage) retry() { p.reply.Set(nil); p.attempt.Set(p.attempt.Peek() + 1) }
func (p *usagePage) choosePeriod(n int) {
	p.selection.Set(usageSelection{period: n, hour: -1})
	p.search.Set("")
}
func (p *usagePage) changeScope(n int) {
	q := p.selection.Peek()
	q.offset = 0
	p.selection.Set(q)
	p.search.Set("")
	p.h.all.Set(n == 1)
}
func (p *usagePage) historic() int64 {
	d := p.h.data.Get()
	stats := &d.Traffic
	if p.owner.Get() != "" {
		stats = d.SubscriptionTraffic
	}
	if stats == nil {
		return 0
	}
	return stats.TotalUpload + stats.TotalDownload
}
func (p *usagePage) openArchive() { p.archive.Set(true) }
func (p *usagePage) overview() {
	empty := ui.NewMemo(func() bool { r := p.current.Get(); return r != nil && r.data != nil && len(r.data.Apps) == 0 })
	surface(0, 0, 719, 210, 16).Style(s.Height(func() float32 {
		if empty.Get() {
			return workspaceHeight()
		}
		return 210
	})).Children(func() {
		_, titleWidth := dashboardLabelWidth("代理流量", 14, 650)
		const viewIconSize = 15
		viewWidth := titleWidth + 2*usageViewPad + usageViewGap + viewIconSize
		ui.DynamicOn(func() bool {
			return p.historic() > 0 && (!empty.Get() || p.current.Get().data.First != "")
		}, func(menu bool) {
			const note = "仅统计经过订阅代理的上下行流量，按北京时间记录"
			if !menu {
				ui.Row().Style(at(17, 13, 88, 32), s.Align(s.Center)).Tooltip(note).Children(func() { label("代理流量", 14, 650, txt) })
				return
			}
			ui.ButtonBase().Label("统计内容").Tooltip(note).PopoverMenuButton(func(m *ui.Menu) {
				m.Item("代理流量").OnClick(func() {})
				m.Item("本机汇总（含直连）").OnClick(p.openArchive)
			}).Style(at(12, 14, viewWidth, 32), s.Justify(s.Start), s.PaddingX(usageViewPad), s.Gap(usageViewGap), s.Radius(7), s.Hover(s.Background(fill)), s.FocusVisible(s.Background(netSoft))).Children(func() {
				label("代理流量", 14, 650, txt)
				ui.Icon(usageView).Style(s.Size(viewIconSize), s.MarginTop(1./32.), s.FontSize(viewIconSize), s.TextColor(txt))
			})
		})
		ui.DynamicOn(func() bool { return p.h.data.Get().ActiveSubscriptionID == "" }, func(disabled bool) {
			netTabs(12+viewWidth+usageScopeGap, 14, 124, 32, []string{"本订阅", "全部"}, func() int {
				if p.owner.Get() != "" {
					return 0
				}
				return 1
			}, p.changeScope, disabled)
		})
		ui.DynamicOn(func() string {
			q := p.selection.Get()
			if q.day != "" && q.day != p.today.Get() {
				return "按日"
			}
			if q.from != "" && q.day == "" {
				return "选段"
			}
			return "今天"
		}, func(first string) {
			netTabs(471, 14, 228, 32, []string{first, "7 天", "30 天", "累计"}, func() int {
				q := p.selection.Get()
				if q.day != "" || q.from != "" {
					return 0
				}
				return q.period
			}, func(n int) {
				if first == "今天" || n != 0 {
					p.choosePeriod(n)
				}
			}, false)
		})
		p.drillButtons()
		ui.DynamicOn(p.current.Get, func(reply *usageResponse) {
			if reply == nil {
				netEmpty(0, 73, 717, 122, "正在读取流量记录", "", "", nil)
				return
			}
			data := reply.data
			if data == nil {
				netEmpty(0, 76, 717, 124, "未能读取流量记录", "", "重试", p.retry)
				return
			}
			if len(data.Apps) == 0 {
				p.empty(data.First)
				return
			}
			p.chart(data, reply.selection)
		})
	})
}
func (p *usagePage) empty(first string) {
	ui.Image(p.h.logos().active).Style(at(336, 154, 44, 44))
	ui.Box().Style(at(239, 158, 240, 36)).Draw(func(p *ui.Painter, r ui.Rect) {
		x, y := r.X, r.Y
		for i := range 2 {
			start := x + 45 + float32(i)*108
			for k := range 7 {
				t := start + float32(k)*7
				p.Line(t, y+18, t+3, y+18, 1.5, edge)
			}
		}
		var a, b ui.Path
		a.MoveTo(x+3, y+13).LineTo(x+33, y+13)
		a.MoveTo(x+8, y+9).LineTo(x+10, y+9)
		a.MoveTo(x+13, y+9).LineTo(x+15, y+9)
		a.MoveTo(x+9, y+24).LineTo(x+14, y+19).LineTo(x+18, y+23).LineTo(x+25, y+16)
		a.MoveTo(x+9, y+5).LineTo(x+27, y+5).CubeTo(x+31, y+5, x+33, y+7, x+33, y+11).LineTo(x+33, y+25).CubeTo(x+33, y+29, x+31, y+31, x+27, y+31).LineTo(x+9, y+31).CubeTo(x+5, y+31, x+3, y+29, x+3, y+25).LineTo(x+3, y+11).CubeTo(x+3, y+7, x+5, y+5, x+9, y+5).Close()
		p.StrokePath(&a, 1.6, dim)
		x += 222
		b.Circle(x, y+18, 15)
		b.MoveTo(x, y+3).CubeTo(x-9, y+3, x-9, y+33, x, y+33).CubeTo(x+9, y+33, x+9, y+3, x, y+3)
		b.MoveTo(x-14, y+13).LineTo(x+14, y+13)
		b.MoveTo(x-14, y+23).LineTo(x+14, y+23)
		p.StrokePath(&b, 1.6, dim)
	})
	title, note := "还没有代理流量", "应用通过订阅节点联网后，就能按小时查看用量和访问的域名。"
	if first != "" {
		title, note = "这段时间没有代理流量", "换个日期，或查看从 "+first+" 起的全部记录。"
	}
	for i, str := range []string{title, note, "直连不计入，明细仅保存在这台设备上。"} {
		ui.Row().Style(at(0, 225+float32(i)*26, 717, 24), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
			if i == 0 {
				label(str, 15, 650, txt)
			} else {
				label(str, 13, 500, dim)
			}
		})
	}
	if first != "" {
		action("查看累计", 306, 322, 105, 32, 8, false, func() { p.choosePeriod(3) })
	} else {
		ui.DynamicOn(func() bool { return p.historic() > 0 }, func(show bool) {
			if show {
				action("查看汇总", 306, 322, 105, 32, 8, false, p.openArchive)
			}
		})
	}
}
func (p *usagePage) drillButtons() {
	type drill struct {
		date, first, today string
		back, hour         bool
	}
	ui.DynamicOn(func() drill {
		q := p.selection.Get()
		d := drill{date: q.date(p.today.Get()), today: p.today.Get(), back: q.day != "" || q.from != "", hour: q.hour >= 0}
		if r := p.current.Get(); r != nil && r.data != nil {
			d.first = r.data.First
		}
		return d
	}, func(d drill) {
		x := float32(17)
		if d.back {
			netButton("返回", x, 50, 58, 27, false, false, func() { p.selection.Set(p.selection.Peek().back()) })
			x += 66
		}
		if d.date == "" {
			return
		}
		day := func(date string) { p.selection.Set(p.selection.Peek().forDay(date)) }
		netButton("‹", x, 50, 29, 27, false, d.first == "" || d.date <= d.first, func() { day(usageDate(d.date, -1)) }).Label("前一天")
		netButton(d.date, x+32, 50, 111, 27, false, false, func() {
			p.h.modal("选择日期", 244, 268, func() {
				date, _ := time.Parse(time.DateOnly, d.date)
				chosen := ui.NewSignal(date)
				ui.Calendar(chosen).Browse().OnChoose(func(dt time.Time) {
					next := dt.Format(time.DateOnly)
					if next < d.first || next > d.today {
						return
					}
					day(next)
					p.h.dismiss()
				}).Style(at(10, 0, 224, 235))
				ui.DynamicOn(chosen.Get, func(value time.Time) {
					note := "按北京时间统计"
					if value.Format(time.DateOnly) < d.first || value.Format(time.DateOnly) > d.today {
						note = "请选择有记录的日期范围"
					}
					netCell(note, 12, 236, 222, 30, 500, dim)
				})
			})
		}).Label("选择日期")
		netButton("›", x+146, 50, 29, 27, false, d.date >= d.today, func() { day(usageDate(d.date, 1)) }).Label("后一天")
		x += 184
		if d.date != d.today {
			netButton("今天", x, 50, 58, 27, false, false, func() { p.choosePeriod(0) })
			x += 66
		}
		if d.hour {
			netButton("查看全天", x, 50, 84, 27, false, false, func() { q := p.selection.Peek(); q.hour = -1; q.offset = 0; p.selection.Set(q) })
		}
	})
}
