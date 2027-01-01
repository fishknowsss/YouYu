// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"math"
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func (p *usagePage) breakdown() {
	surface(0, 220, 719, 295, 16).Children(func() {
		textAt("应用", 16, 0, 48, 46, 14, 650, txt)
		ui.Box().Style(at(258, 0, 1, 293), s.Background(edge))
		apps := ui.NewMemoFunc(func() []biz.UsagePoint {
			if r := p.current.Get(); r != nil && r.data != nil {
				return r.data.Apps
			}
			return nil
		}, slices.Equal[[]biz.UsagePoint])
		ui.DynamicOn(func() bool { return len(apps.Get()) > 6 || p.search.Get() != "" }, func(show bool) {
			if show {
				netSearch(p.search, "搜索应用", "搜索应用", 79, 7, 166)
			} else {
				ui.Text(func() string { return fmt.Sprintf("%d 个", len(apps.Get())) }).Style(at(202, 14, 46, 22), s.FontSize(12), s.TextColor(dim))
			}
		})
		filtered := ui.NewMemoFunc(func() []biz.UsagePoint {
			rows := apps.Get()
			term := strings.ToLower(strings.TrimSpace(p.search.Get()))
			if term == "" {
				return rows
			}
			var keep []biz.UsagePoint
			for _, row := range rows {
				if strings.Contains(strings.ToLower(row.Label), term) {
					keep = append(keep, row)
				}
			}
			return keep
		}, slices.Equal[[]biz.UsagePoint])
		amount := ui.NewMemo(func() int64 { b := usageTotal(apps.Get()); return max(1, b.up+b.down) })
		selected := ui.NewMemo(func() string {
			if r := p.current.Get(); r != nil && r.data != nil {
				return r.data.SelectedApp
			}
			return ""
		})
		list := ui.List(filtered.Get, func(v biz.UsagePoint) string { return v.Label }, func(a biz.UsagePoint, _ ui.ListRow) {
			current := func() bool { return selected.Get() == a.Label }
			total := a.Upload + a.Download
			ui.ButtonBase().Label(a.Label).Role(ui.RoleRadio).Checked(current).FocusRing(false).OnClick(func() {
				q := p.selection.Peek()
				q.app, q.offset = a.Label, 0
				p.selection.Set(q)
			}).Style(at(1, 1, 236, 37), s.Radius(8), s.Background(func() s.Color {
				if current() {
					return netSoft
				}
				return s.Transparent
			}), s.Hover(s.Background(fill)), s.FocusVisible(s.BorderColor(tint)), s.BorderWidth(1), s.BorderColor(s.Transparent)).Children(func() {
				p.icons.show(a.Label, a.Icon, 7, 5, 24)
				netCell(a.Label, 40, 1, 117, 26, 560, txt)
				netCell(netAmount(total), 161, 1, 71, 26, 640, txt)
				ui.Box().Style(at(40, 27, 183, 3), s.Radius(2), s.Background(edge))
				ui.Box().Style(at(40, 27, 183, 3), s.Width(func() float32 { return max(1, float32(total)*183/float32(amount.Get())) }), s.Radius(2), s.Background(tint))
			})
		}).RowHeight(39).Style(at(8, 46, 246, 241))
		list.Label("应用流量列表")
		ui.Watch(p.search.Get, func(_, _ string) { list.ScrollTo(0, s.Start) })
		ui.DynamicOn(func() bool { return len(filtered.Get()) == 0 }, func(blank bool) {
			if blank {
				netEmpty(7, 48, 239, 230, "没有匹配的应用", "", "", nil)
			}
		})
		ui.DynamicOn(p.current.Get, func(r *usageResponse) {
			if r == nil || r.data == nil {
				return
			}
			for _, a := range r.data.Apps {
				if a.Label == r.data.SelectedApp {
					p.targets(r, a, amount.Peek())
					return
				}
			}
			textAt("流量去向", 275, 0, 201, 45, 14, 650, txt)
			netEmpty(260, 48, 450, 230, "选择应用查看域名和节点", "", "", nil)
		})
	})
}

func (p *usagePage) targets(r *usageResponse, a biz.UsagePoint, amount int64) {
	share := float64(a.Upload+a.Download) * 100 / float64(amount)
	percent := "<1%"
	if share >= 1 {
		percent = fmt.Sprintf("%d%%", int(math.Round(share)))
	}
	netCell(a.Label, 275, 0, 144, 46, 670, txt)
	netCell(percent, 424, 0, 48, 46, 560, dim)
	usagePair(usageBar{down: a.Download, up: a.Upload}, 477, 9)
	ui.Box().Style(at(259, 46, 457, 27), s.Background(inset))
	for i, name := range []string{"域名", "节点", "下载", "上传"} {
		netCell(name, []float32{275, 436, 569, 641}[i], 46, 65, 27, 590, dim)
	}
	height := float32(215)
	data, offset := r.data, r.selection.offset
	if data.DestinationCount > 50 || offset > 0 {
		height -= 35
		page := func(n int) { q := p.selection.Peek(); q.offset = n; q.app = a.Label; p.selection.Set(q) }
		netLineAt(272, 254, 430)
		netButton("上一页", 352, 259, 64, 27, false, offset == 0, func() { page(max(0, offset-50)) })
		ui.Row().Style(at(416, 259, 136, 27), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
			label(fmt.Sprintf("%d–%d / %d", min(offset+1, offset+len(data.Destinations)), offset+len(data.Destinations), data.DestinationCount), 12, 500, dim)
		})
		netButton("下一页", 552, 259, 64, 27, false, offset+50 >= data.DestinationCount, func() { page(offset + 50) })
	}
	ui.List(func() []biz.UsagePoint { return data.Destinations }, func(v biz.UsagePoint) [2]string { return [2]string{v.Label, v.Node} }, func(d biz.UsagePoint, _ ui.ListRow) {
		netCell(d.Label, 10, 0, 155, 30, 520, txt)
		netRoute(netDisplay(d.Node), 171, 0, 126, 30, 500, dim)
		netCell(netAmount(d.Download), 304, 0, 70, 30, 575, txt)
		netCell(netAmount(d.Upload), 376, 0, 66, 30, 575, txt)
		netLineAt(10, 29, 428)
	}).RowHeight(30).Style(at(265, 73, 449, height)).Label("流量去向")
}

func (p *usagePage) history() {
	c := ui.Current()
	type archiveResult struct {
		owner string
		data  *biz.TrafficHistory
	}
	reply := ui.NewSignal[*archiveResult](nil)
	index := ui.NewSignal(0)
	reload := func() { reply.Set(nil); p.attempt.Set(p.attempt.Peek() + 1) }
	ui.Effect(func() {
		owner := p.owner.Get()
		p.attempt.Get()
		alive := true
		stop := c.After(0, func() {
			p.h.request("getTrafficHistory", func(v any, err error) {
				if !alive {
					return
				}
				r := &archiveResult{owner: owner}
				if data, ok := v.(biz.TrafficHistory); ok && err == nil && data.SubscriptionID == owner {
					r.data = &data
				}
				reply.Set(r)
			}, usageScope(owner))
		})
		ui.OnCleanup(func() { alive = false; stop() })
	})
	surface(0, 0, 719, 515, 16).Children(func() {
		textAt("本机汇总", 17, 11, 153, 26, 15, 660, txt)
		ui.DynamicOn(func() string {
			scope := "全部订阅"
			if p.owner.Get() != "" {
				scope = "本订阅"
			}
			return scope + "累计 " + netAmount(p.historic()) + "，含直连和旧版用量，按北京时间统计"
		}, func(title string) { netCell(title, 17, 37, 432, 26, 500, dim) })
		netTabs(464, 17, 235, 33, []string{"近 7 天", "近 30 天", "全部"}, index.Get, index.Set, false)
		netLineAt(16, 454, 683)
		netButton("返回流量页", 581, 466, 117, 34, false, false, func() { p.archive.Set(false) })
		ui.Dynamic(func() {
			r := reply.Get()
			footer := "此表最多保留 400 个有记录的日期"
			defer func() { netCell(footer, 17, 465, 510, 35, 520, dim) }()
			if r == nil || r.owner != p.owner.Get() {
				netEmpty(0, 67, 717, 378, "正在读取流量记录", "", "", nil)
				return
			}
			if r.data == nil {
				netEmpty(0, 67, 717, 378, "未能读取流量记录", "", "重试", reload)
				return
			}
			from := ""
			if days := []int{7, 30, 0}[index.Get()]; days != 0 {
				from = usageDate(r.data.Today, 1-days)
			}
			peak, sum := int64(1), int64(0)
			var rows []biz.DailyTraffic
			for _, d := range r.data.Days {
				if d.Date < from {
					continue
				}
				rows = append(rows, d)
				peak = max(peak, d.Download+d.Upload)
				sum += d.Download + d.Upload
			}
			if len(rows) == 0 {
				netEmpty(0, 67, 717, 378, "这段时间没有流量记录", "", "", nil)
				return
			}
			footer = "表内合计 " + netAmount(sum) + "，" + footer
			ui.Box().Style(at(1, 68, 715, 30), s.Background(inset))
			for i, name := range []string{"日期", "下载", "上传", "合计"} {
				netCell(name, []float32{19, 345, 470, 600}[i], 68, 97, 30, 600, dim)
			}
			ui.List(func() []biz.DailyTraffic { return rows }, func(d biz.DailyTraffic) string { return d.Date }, func(d biz.DailyTraffic, _ ui.ListRow) {
				netCell(d.Date, 4, 0, 100, 35, 560, txt)
				w0, w1 := float32(d.Download)*177/float32(peak), float32(d.Upload)*177/float32(peak)
				ui.Box().Style(at(112, 14, w0, 7), s.Background(tint), s.Radius(3))
				ui.Box().Style(at(112+w0, 14, w1, 7), s.Background(usageUp), s.Radius(3))
				for i, n := range []int64{d.Download, d.Upload, d.Download + d.Upload} {
					netCell(netAmount(n), []float32{330, 455, 585}[i], 0, 92, 35, 560, txt)
				}
				netLineAt(4, 34, 670)
			}).RowHeight(35).Style(at(15, 98, 685, 351)).Label("历史流量记录")
		})
	})
}
