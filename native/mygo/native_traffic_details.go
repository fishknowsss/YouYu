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

const (
	usageAppsWidth   = 717 * usageAppsFraction
	usageLeft        = usageAppsWidth + usageInset
	usageTableWidth  = 717 - usageAppsWidth - 2*usageInset
	usageVariable    = usageTableWidth - 3*usageGap - 2*usageColumn
	usageDomainWidth = usageVariable * usageDomainFraction
	usageNodeX       = usageDomainWidth + usageGap
	usageDownloadX   = usageTableWidth - 2*usageColumn - usageGap
	usageUploadX     = usageTableWidth - usageColumn
)

func (p *usagePage) breakdown() {
	surface(0, 220, 719, workspaceHeight()-220, 16).Children(func() {
		textAt("应用", 8+usageAppInset, 0, 48, 46, 14, 650, txt)
		ui.Box().Style(at(usageAppsWidth-1, 0, 1, workspaceHeight()-222), s.Background(edge))
		apps := ui.NewMemoFunc(func() []biz.UsagePoint {
			if r := p.current.Get(); r != nil && r.data != nil {
				return r.data.Apps
			}
			return nil
		}, slices.Equal[[]biz.UsagePoint])
		ui.DynamicOn(func() bool { return len(apps.Get()) > 6 || p.search.Get() != "" }, func(show bool) {
			if show {
				ui.TextInput(p.search).Label("搜索应用").Placeholder("搜索应用").Style(at(usageAppsWidth-18-132, 9.5, 132, 27), desktopField(), s.Padding(2, 7, 0, 7), s.FontSize(12), s.FontWeight(650), s.Radius(6), s.Background(inset), s.BorderWidth(1), s.BorderColor(edge), s.Focused(s.BorderColor(focusInk)))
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
			}).Style(at(0, 0, 241, usageAppHeight), s.Radius(usageAppRadius), s.Background(func() s.Color {
				if current() {
					return accentSoft
				}
				return s.Transparent
			}), s.Hover(s.Background(fill)), s.FocusVisible(s.BorderColor(tint)), s.BorderWidth(1), s.BorderColor(s.Transparent)).Children(func() {
				icon := at(8, (usageAppHeight-usageIconSide)/2-1, usageIconSide, usageIconSide)
				if bmp := p.icons.bitmap(a.Icon); bmp != nil {
					ui.Image(bmp).Style(icon)
				} else {
					ui.Row().Style(icon, s.Radius(usageIconRadius), s.Background(raised), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						label(initialForApp(a.Label), usageIconSize, usageIconWeight, softInk)
					})
				}
				ink := txt
				if current() {
					ink = tint
				}
				ui.Text(a.Label).Style(at(43, (usageAppHeight-usageBottom-18)/2-1, 115, 18), s.FontSize(usageAppSize), s.FontWeight(usageAppWeight), s.TextColor(ink), s.SingleLine(true), s.Ellipsis("…"))
				usageNumber(total, 158, 8, 73, 20, 13, ink)
				ui.Box().Style(at(43, 33, 188, 3), s.Radius(2), s.Background(txt.Alpha(.08)))
				ui.Box().Style(at(43, 33, 188, 3), s.Width(func() float32 { return max(usageShareMin, float32(total)*188/float32(amount.Get())) }), s.Radius(2), s.Background(downloadColor))
			})
		}).RowHeight(usageAppHeight).Style(at(8, 46, 246, workspaceHeight()-277))
		overlayScroll(list.Element)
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
	ui.Row().Style(at(usageLeft, 0, 185, 46), s.Align(s.Center), s.Gap(7)).Children(func() {
		ui.Text(a.Label).Style(s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"), s.FontSize(14), s.FontWeight(650), s.TextColor(txt))
		ui.Text(percent).Style(s.FontSize(12), s.FontWeight(500), s.Y(.5), s.TextColor(dim), s.NoShrink(true))
	})
	usagePair(usageBar{down: a.Download, up: a.Upload}, usageLeft+usageTableWidth-227, 9.5)
	for i, name := range []string{"域名", "节点", "下载", "上传"} {
		x := []float32{0, usageNodeX, usageDownloadX, usageUploadX}[i]
		align := s.Start
		if i >= 2 {
			align = s.End
		}
		ui.Row().Style(at(usageLeft+x, 46, usageColumn, 29), s.Align(s.Center), s.Justify(align)).Children(func() { label(name, 12, 500, dim) })
	}
	ui.Box().Style(at(usageLeft, 74, usageTableWidth, 1), s.Background(edge))
	height := workspaceHeight() - 302
	data, offset := r.data, r.selection.offset
	if data.DestinationCount > 50 || offset > 0 {
		height -= 31
		page := func(n int) { q := p.selection.Peek(); q.offset = n; q.app = a.Label; p.selection.Set(q) }
		footer := workspaceHeight() - 258
		ui.Row().Style(at(usageLeft, footer, usageTableWidth, pagerHeight), s.Align(s.Center), s.Justify(s.End), s.Gap(pagerGap)).Children(func() {
			pager := func(text string, disabled bool, act func()) {
				ui.ButtonBase().Label(text).FocusRing(false).Disabled(disabled).OnClick(act).Style(s.Height(pagerHeight), s.Padding(0, pagerPadding), s.Radius(pagerRadius), s.Disabled(s.Opacity(.5)), s.Hover(s.Background(fill)), s.FocusVisible(s.BorderWidth(1), s.BorderColor(focusInk))).Children(func() { label(text, pagerText, 500, softInk) })
			}
			pager("上一页", offset == 0, func() { page(max(0, offset-50)) })
			ui.Text(fmt.Sprintf("%d–%d / %d", min(offset+1, offset+len(data.Destinations)), offset+len(data.Destinations), data.DestinationCount)).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(dim), s.MarginTop(1), s.NoShrink(true))
			pager("下一页", offset+50 >= data.DestinationCount, func() { page(offset + 50) })
		})
	}
	destinations := ui.List(func() []biz.UsagePoint { return data.Destinations }, func(v biz.UsagePoint) [2]string { return [2]string{v.Label, v.Node} }, func(d biz.UsagePoint, _ ui.ListRow) {
		ui.Row().Style(at(0, 0, usageDomainWidth, usageRow), s.Align(s.Center)).Children(func() {
			ui.Text(d.Label).Style(s.Width(s.Fill), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(13), s.FontWeight(500), s.TextColor(txt)).TooltipTruncated()
		})
		netRoute(netDisplay(d.Node), usageNodeX, 0, usageVariable-usageDomainWidth, usageRow, 500, txt)
		for i, n := range []int64{d.Download, d.Upload} {
			x := usageDownloadX + float32(i)*(usageColumn+usageGap)
			ui.Row().Style(at(x, 0, usageColumn, usageRow), s.Align(s.Center), s.Justify(s.End), s.Overflow(s.Clip)).Children(func() { label(dashboardBytes(n), 13, 500, txt) })
		}
		ui.Box().Style(at(0, usageRow-1, usageTableWidth, 1), s.Background(edge))
	}).RowHeight(usageRow).Style(at(usageLeft, 75, usageTableWidth+9, height)).Label("流量去向")
	overlayScroll(destinations.Element)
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
	surface(0, 0, 719, workspaceHeight(), 16).Children(func() {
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
