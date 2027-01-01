// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"cmp"
	_ "embed"
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"math"
	"slices"
	"strings"
	"sync"
	"time"
)

//go:embed assets/native-land.txt
var land string
var coast = sync.OnceValue(func() *ui.Path {
	p, err := ui.ParsePath(land)
	if err != nil {
		panic(err)
	}
	return p
})
var navigation = sync.OnceValue(func() []*ui.SVG {
	var result []*ui.SVG
	for _, d := range navPaths {
		result = append(result, ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.55" stroke-linejoin="round" stroke-linecap="round"><path d="`+d+`"/></svg>`)))
	}
	return result
})
var names = []string{"首页", "节点", "测试", "流量", "连接", "桌宠", "设置"}

func workspaceHeight() float32 { return 569 - titleBarHeight() }

func (h *home) professional() {
	ui.Box().Style(at(0, 0, 900, 600), s.Background(nav), ui.LiveOpacity(h.fading(0))).Children(func() {
		bar := titleBarHeight()
		ui.Row().DragWindow().Style(at(0, 0, 900, bar))
		textAt("YouYu", 193, 0, 100, bar, 14, 650, txt)
		ui.Box().Style(at(144, bar, 776, 580), s.Background(inset), s.Radius(16), s.BorderWidth(1), s.BorderColor(frameLine))
		const step = navRow + navGap
		ui.Box().PassThrough(true).Style(at(10, bar+10, 124, navRow), s.Y(func() float32 { return float32(h.page.Get() * step) }), s.Background(activePill), s.BorderWidth(1), s.BorderColor(controlEdge), s.Radius(8), pillShadow.style(), slideHighlight(220))
		for i, name := range names {
			ink := func() s.Color {
				if h.page.Get() == i {
					return tint
				}
				return softInk
			}
			ui.ButtonBase().Label(name).FocusRing(false).OnClick(func() { h.openPage(i) }).Style(
				at(10, bar+10+float32(i*step), 124, navRow), s.Justify(s.Start), s.Gap(9), s.Padding(0, 11), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Radius(8), s.Hover(s.Background(focusFill)), s.FocusVisible(s.BorderColor(focusInk))).Children(func() {
				ui.Icon(navigation()[i]).Style(s.Size(18), s.FontSize(18), s.TextColor(ink))
				ui.Text(name).Style(s.FontSize(16), s.FontWeight(func() s.Weight {
					if h.page.Get() == i {
						return 600
					}
					return 500
				}), s.TextColor(ink))
			})
		}
		ui.Row().Style(at(28, 544, 88, 28), s.Radius(14), s.BorderWidth(1), s.BorderColor(dual("#c6b6ec", "#665480")), s.Align(s.Center), s.Justify(s.Center), s.Background(fill)).Children(func() { label("v"+productVersion, 12, 500, dim) })
		ui.DynamicOn(h.page.Get, func(page int) {
			if page == 0 {
				h.dashboard()
				return
			}
			ui.Box().Style(at(163, bar+15, 719, workspaceHeight()), ui.LiveOpacity(h.fading(160))).Children(func() {
				switch page {
				case 1:
					h.nodeList(true)
				case 2:
					h.testPage()
				case 3:
					h.trafficPage()
				case 4:
					h.connectionsPage()
				case 5:
					h.petPage()
				case 6:
					h.settingsPage()
				}
			})
		})
	})
}
func slideHighlight(ms time.Duration) s.Attr {
	return ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: ms * time.Millisecond, Ease: ui.CubicBezier(.22, 1, .36, 1)}})
}

func (h *home) dashboard() {
	dy := titleBarHeight() - 54
	surface(163, 69+dy, 719, 54, 16)
	ui.DynamicOn(func() string {
		d := h.data.Get()
		return d.Status + "|" + h.busy.Get() + "|" + nodeName(d)
	}, func(_ string) {
		d := h.data.Peek()
		ui.ButtonBase().Label("选择节点").OnClick(func() { h.page.Set(1) }).Style(at(178, 75+dy, 353, 42), s.Justify(s.Start), s.Gap(8), s.Radius(8), s.Overflow(s.Clip)).Children(func() {
			n, flag := petRoute(nodeName(d))
			if flag != nil {
				petMenuFlag(flag)
			} else {
				ui.Icon(navigation()[1]).Style(s.Size(20, 16), s.FontSize(12), s.TextColor(dim), s.Background(fill))
			}
			ui.Text(n).Style(s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"), s.FontSize(16), s.FontWeight(650), s.TextColor(txt))
			petIcon("next", dim)
		})
		name := "启动代理"
		if d.Status == "running" {
			name = "停止代理"
		} else if d.Status == "failed" {
			name = "重试恢复"
		}
		switch ui.Untrack(h.powerAction) {
		case "cancel":
			name = "取消连接"
		case "":
			name = "处理中"
			if h.busy.Peek() == "stop" {
				name = "停止中"
			}
		}
		button(name, 753, 77+dy, 114, 38, 8, true, h.power).Disabled(func() bool { return h.powerAction() == "" }).Style(s.Gap(7)).Children(func() {
			petIcon("power", on)
			ui.Text(func() string {
				if name == "停止代理" && h.connected.Get() {
					if !d.Features.TUNEnabled && !d.Features.SystemProxyEnabled {
						return "仅本地端口"
					}
					if d.Mode == "direct" || d.Strategy == "direct" {
						return "直连模式"
					}
					return "已连接"
				}
				return name
			}).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(on))
		})
	})
	mode := ui.NewMemo(func() int {
		switch h.data.Get().Mode {
		case "global":
			return 1
		case "direct":
			return 2
		}
		return 0
	})
	ui.Box().Style(at(555, 77+dy, 188, 38), s.Radius(10), s.Background(fill), s.BorderWidth(1), s.BorderColor(trackLine), trackShadow.style())
	ui.Box().PassThrough(true).Style(at(560, 82+dy, 57, 28), s.X(func() float32 { return float32(mode.Get() * 61) }), s.Radius(6), s.Background(onTint), s.BorderWidth(1), s.BorderColor(primaryEdge), segmentShadow.style(), slideHighlight(210))
	for i, title := range []string{"规则", "全局", "直连"} {
		method := []string{"rule", "global", "direct"}[i]
		ui.ButtonBase().Label(title).FocusRing(false).OnClick(func() {
			if h.busy.Peek() == "" && h.data.Peek().Mode != method {
				h.savePreference("mode", method)
			}
		}).Style(at(560+float32(i*61), 82+dy, 57, 28), s.Radius(6), s.Hover(s.Background(focusFill)), s.FocusVisible(s.Background(focusFill))).Children(func() {
			ui.Text(title).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(func() s.Color {
				if mode.Get() == i {
					return on
				}
				return softInk
			}))
		})
	}
	h.routeMap()
	h.throughput()
	ui.Dynamic(func() { h.traffic(h.data.Get()) })
	surface(163, 546, 719, 38, 16).Style(ui.LiveOpacity(h.fading(546))).Children(func() {
		ui.ButtonBase().Label("活动连接").OnClick(func() { h.openPage(4) }).Style(at(0, 0, 414, 36), s.Radius(12), s.Hover(s.Background(fill))).Children(func() {
			ui.Icon(nodeSwap).Style(at(14, 11, 14, 14), s.FontSize(14), s.TextColor(dim))
			textAt("活动连接", 34, 0, 54, 36, 12, 600, txt)
			ui.DynamicOn(func() string {
				d := h.data.Get()
				if d.Status != "running" {
					return "未连接"
				}
				return fmt.Sprintf("%d 个连接", d.Runtime.ActiveConnections)
			}, func(v string) { textAt(v, 90, 0, 160, 36, 12, 500, dim) })
			ui.Row().Style(at(360, 9, 22, 18), s.Background(raised), s.Radius(9), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				ui.Text(func() string { return fmt.Sprint(h.data.Get().Runtime.ActiveConnections) }).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(dim))
			})
			textAt("⌃", 391, 0, 20, 36, 12, 600, dim)
		})
		ui.Box().Style(at(419, 8, 1, 20), s.Background(edge))
		anchor := ui.ButtonBase().Label("诊断").Style(at(424, 0, 293, 36), s.Radius(12), s.Hover(s.Background(fill)))
		h.diagnosticsPopover(anchor)
	})
}
func (h *home) addRates(samples []biz.RateSample) {
	now := time.Now().UnixMilli()
	samples = slices.Clone(samples)
	samples = slices.DeleteFunc(samples, func(v biz.RateSample) bool { return v.At <= now-60000 || v.At > now+500 })
	slices.SortFunc(samples, func(a, b biz.RateSample) int { return cmp.Compare(a.At, b.At) })
	h.rates.Set(samples)
}

var dashboardMeter = ui.MustParseSVG([]byte(meterSVG))

func (h *home) throughput() {
	// The dashboard shows only an icon. Restore details on first interaction,
	// without loading a second test session during the initial view switch.
	p := h.routesUI()
	ui.Effect(func() { p.reset(netContextOf(h.data.Get())) })
	inspect := ui.NewSignal(p.bandwidth != nil)
	activate := func(on bool) {
		if on {
			inspect.Set(true)
		}
	}
	ui.DynamicOn(inspect.Get, func(active bool) {
		if active {
			h.followBandwidth()
		}
	})
	ui.DynamicOn(func() bool { return h.visible.Get() && h.data.Get().Status == "running" }, func(running bool) {
		if !running {
			return
		}
		pending, disposed := false, false
		ui.OnCleanup(func() { disposed = true })
		read := func() {
			if pending {
				return
			}
			pending = true
			h.request("getThroughput", func(value any, err error) {
				pending = false
				if disposed {
					return
				}
				v, ok := value.([]biz.RateSample)
				if !ok || err != nil {
					v = h.rates.Peek()
				}
				h.addRates(v)
			})
		}
		h.every(time.Second, read)
		ui.AfterFrame(func() {
			if !disposed {
				read()
			}
		})
	})
	ui.Dynamic(func() {
		d := h.data.Get()
		samples := h.rates.Get()
		peak := max(d.Runtime.UploadPerSecond, d.Runtime.DownloadPerSecond)
		for _, v := range samples {
			peak = max(peak, v.Down, v.Up)
		}
		unit, scale := "KB/s", int64(1024)
		if peak >= 1024*1024 {
			unit, scale = "MB/s", 1024*1024
		}
		limit := max(int64(100), ((peak+scale*10-1)/(scale*10))*10)
		if scale > 1024 {
			limit = max(int64(2), (peak+scale*2-1)/(scale*2)*2)
		}
		surface(588, 133, 294, 181, 16).Style(ui.LiveOpacity(h.fading(133))).Children(func() {
			textAt("实时吞吐", 12, 12, 70, 24, 12, 650, txt)
			textAt("峰值 "+dashboardBytes(peak)+"/s", 66, 12, 180, 24, 12, 500, dim)
			title, tip, disabled := h.bandwidthView("")
			button(title, 250, 9, 30, 30, 8, false, func() { h.nodeBandwidth("") }).OnHover(activate).OnFocus(activate).Disabled(disabled).Tooltip(tip).Children(func() {
				if h.netUI.bandwidth != nil {
					ui.Spinner().Style(s.Size(16), s.TextColor(tint))
				} else {
					ui.Icon(dashboardMeter).Style(s.Size(16), s.FontSize(16), s.TextColor(dim))
				}
			})
			for i, t := range []string{fmt.Sprint(limit), fmt.Sprint(limit / 2), "0"} {
				rightText(t, 5, 40+float32(i*31), 30, 21, 12, 500, dim)
			}
			ui.Box().Style(at(39, 51, 242, 63)).Draw(func(p *ui.Painter, r ui.Rect) {
				for i := range 3 {
					y := r.Y + float32(i)*31
					for j := range 41 {
						x := r.X + float32(j)*6
						p.Line(x, y, x+1.4, y, 1, edge)
					}
				}
				for i := range 3 {
					x := r.X + float32(i+1)*60
					for j := range 11 {
						y := r.Y + float32(j)*6
						p.Line(x, y, x, y+1.4, 1, edge)
					}
				}
				p.Line(r.X, r.Y+62, r.X+r.W, r.Y+62, 1, edge)
				now := time.Now().UnixMilli()
				for i, c := range []s.Color{tint, s.Hex("#16af8a")} {
					var path ui.Path
					var prev int64
					for _, v := range samples {
						a := v.Down
						if i == 1 {
							a = v.Up
						}
						x := r.X + r.W*norm(1-float32(now-v.At)/60000)
						y := r.Y + 62*(1-norm(float32(a)/float32(limit*scale)))
						if prev == 0 || v.At-prev >= 3500 {
							path.MoveTo(x, y)
						} else {
							path.LineTo(x, y)
						}
						prev = v.At
					}
					if len(samples) > 1 {
						p.StrokePath(&path, 1.6, c)
					}
				}
			})
			textAt(unit+"   60 秒前", 6, 117, 99, 21, 12, 500, dim)
			textAt("30 秒前", 140, 117, 74, 21, 12, 500, dim)
			textAt("现在", 256, 117, 35, 21, 12, 500, dim)
			ui.Box().Style(at(12, 142, 268, 1), s.Background(edge))
			for i, t := range []string{"下行", "上行"} {
				x := float32(12 + i*141)
				textAt([]string{"↓", "↑"}[i], x, 145, 16, 30, 14, 650, []s.Color{downloadInk, uploadInk}[i])
				textAt(t, x+16, 145, 44, 30, 12, 500, txt)
				rightText(dashboardBytes([]int64{d.Runtime.DownloadPerSecond, d.Runtime.UploadPerSecond}[i])+"/s", x+42, 145, 84, 30, 14, 650, txt)
			}
		})

	})
}
func bytesLabel(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%dB", n)
	}
	v := float64(n)
	for _, unit := range []string{"KB", "MB", "GB", "TB"} {
		v /= 1024
		if v < 1024 || unit == "TB" {
			return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.1f", v), "0"), ".") + unit
		}
	}
	return ""
}
func dashboardBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%dB", max(n, 0))
	}
	v := float64(n)
	for _, unit := range []string{"KB", "MB", "GB", "TB", "PB", "EB"} {
		v /= 1024
		if math.Round(v) >= 1024 {
			continue
		}
		if math.Round(v) >= 1000 {
			return fmt.Sprintf("%d%s", int(math.Round(v)), unit)
		}
		return fmt.Sprintf("%.1f%s", math.Round(v*10)/10, unit)
	}
	return "0B"
}

func nodeDuration(ms int64) string {
	m := int64(math.Round(float64(ms) / 60000))
	switch {
	case m >= 60 && m%60 != 0:
		return fmt.Sprintf("%d小时%d分", m/60, m%60)
	case m >= 60:
		return fmt.Sprintf("%d小时", m/60)
	case m > 0:
		return fmt.Sprintf("%d分钟", m)
	default:
		return "不足1分钟"
	}
}

func trafficShare(down, up int64, upload bool) string {
	if down+up == 0 {
		return "—"
	}
	pct := int(math.Round(100 * float64(down) / float64(down+up)))
	if upload {
		down, up, pct = up, down, 100-pct
	}
	if pct == 0 && down > 0 {
		return "<1%"
	}
	if pct == 100 && up > 0 {
		return ">99%"
	}
	return fmt.Sprintf("%d%%", pct)
}

func (h *home) traffic(d *biz.AppSnapshot) {
	y := float32(324)
	if h.page.Peek() != 0 {
		y = 69
	}
	surface(163, y, 719, 212, 16).Style(ui.LiveOpacity(h.fading(y))).Children(func() {
		textAt("流量统计", 14, 8, 90, 24, 12, 650, txt)
		textAt("节点使用", 438, 8, 90, 24, 12, 650, txt)
		ui.Dynamic(func() {
			scoped := &d.Traffic
			if !h.all.Get() && d.SubscriptionTraffic != nil {
				scoped = d.SubscriptionTraffic
			}
			t := scoped.Proxy
			if t == nil {
				t = &biz.ProxyTotals{
					TodayDownload: scoped.TodayDownload, TodayUpload: scoped.TodayUpload,
					TotalDownload: scoped.TotalDownload, TotalUpload: scoped.TotalUpload,
					AverageDays: scoped.AverageDays, AverageDownload: scoped.AverageDownload, AverageUpload: scoped.AverageUpload,
				}
			}
			if d.SubscriptionTraffic != nil {
				ui.Box().Style(at(292, 8, 108, 26), s.Radius(7), s.Background(fill))
				for i, name := range []string{"本订阅", "全部"} {
					color, fg := s.Transparent, dim
					if (i == 1) == h.all.Get() {
						color, fg = card, tint
					}
					ui.ButtonBase().Label(name).OnClick(func() { h.all.Set(i == 1) }).Style(at(295+float32(i*53), 11, 50, 20), s.Background(color), s.Radius(5)).Children(func() { label(name, 12, 600, fg) })
				}
			}
			for i, title := range []string{"今日", "累计"} {
				x := float32(16 + 200*i)
				down, up := t.TodayDownload, t.TodayUpload
				if i == 1 {
					down, up = t.TotalDownload, t.TotalUpload
				}
				ui.Row().Style(at(x, 47, 52, 52), s.Align(s.Center), s.Justify(s.Center)).Draw(func(p *ui.Painter, r ui.Rect) {
					ring := edge
					if down+up > 0 {
						ring = downloadColor
					}
					var path ui.Path
					path.Circle(r.X+26, r.Y+26, 23.5)
					p.StrokePath(&path, 5, ring)
					if up > 0 {
						var arc ui.Path
						arc.MoveTo(r.X+26, r.Y+2.5)
						for j := 1; j <= 48; j++ {
							a := float64(j) / 48 * 2 * math.Pi * float64(up) / float64(up+down)
							arc.LineTo(r.X+26-23.5*float32(math.Sin(a)), r.Y+26-23.5*float32(math.Cos(a)))
						}
						p.StrokePath(&arc, 5, uploadColor)
					}
				}).Children(func() { label(title, 12, 550, txt) })
				textAt(dashboardBytes(up+down), x+62, 43, 114, 20, 14, 650, txt)
				for j, v := range []int64{down, up} {
					y := float32(65 + 18*j)
					pct := trafficShare(down, up, j == 1)
					textAt([]string{"↓ ", "↑ "}[j]+dashboardBytes(v), x+62, y, 100, 19, 12, 500, dim)
					textAt(pct, x+164, y, 36, 19, 12, 500, dim)
				}
			}
			if t.AverageDays > 0 {
				textAt(fmt.Sprintf("过去 %d 天日均", t.AverageDays), 14, 110, 96, 24, 12, 500, dim)
				for i, value := range []int64{t.AverageDownload, t.AverageUpload} {
					x := float32(118 + i*118)
					ui.Box().Style(at(x, 118, 8, 8), s.Radius(3), s.Background([]s.Color{tint, uploadColor}[i]))
					textAt([]string{"下载 ", "上传 "}[i]+dashboardBytes(value), x+12, 110, 104, 24, 12, 550, dim)
				}
			} else {
				textAt("有完整一天的记录后显示日均用量", 14, 110, 334, 24, 12, 500, dim)
			}
			ui.ButtonBase().Label("明细").OnClick(func() { h.openPage(3) }).Style(at(350, 109, 58, 26), s.Radius(7), s.Hover(s.Background(fill))).Children(func() { label("明细 〉", 12, 550, tint) })
			ui.Box().Style(at(419, 12, 1, 118), s.Background(edge))
			for i, node := range []*biz.TrafficNodeUsageSummary{scoped.NodeUsage.MostUsed, scoped.NodeUsage.LongestUsed} {
				y := float32(53 + i*44)
				name, count := "暂无", "—"
				if node != nil {
					name = node.Name
					count = dashboardBytes(node.Upload + node.Download)
					if i == 1 {
						count = nodeDuration(node.DurationMs)
					}
				}
				ui.Row().Style(at(438, y, 35, 21), s.Background(fill), s.Radius(6), s.Align(s.Center), s.Justify(s.Center)).Children(func() { label([]string{"最常", "最长"}[i], 12, 550, dim) })
				ui.Row().Style(at(481, y, 141, 23), s.Align(s.Center), s.Gap(5)).Children(func() {
					name, flag := petRoute(name)
					if flag != nil {
						petMenuFlag(flag)
					}
					ui.Text(name).Style(s.MinWidth(0), s.FontSize(13), s.FontWeight(550), s.TextColor(txt), s.MaxLines(1), s.Ellipsis("…"))
				})
				rightText(count, 624, y, 79, 23, 12, 550, dim)
			}
		})
		ui.Box().Style(at(0, 142, 718, 1), s.Background(edge))
		plan, amount, hint := "未配置", "暂无节点", "尚未添加订阅，前往设置添加订阅链接或手动节点"
		for _, v := range d.Subscriptions {
			if v.ID == d.ActiveSubscriptionID {
				plan = "无流量配额   " + v.Name
				amount = fmt.Sprintf("共 %d 个节点，收藏 %d", len(d.Nodes), len(d.FavoriteNodes))
				hint = "当前订阅未提供套餐配额，代理连接与节点切换不受影响"
			}
		}
		if info := d.SubscriptionUserinfo; info != nil {
			plan = subscriptionMeta(biz.SubscriptionProfile{}, info)
			if info.Total != nil && *info.Total > 0 {
				used := int64(0)
				if info.Upload != nil {
					used += *info.Upload
				}
				if info.Download != nil {
					used += *info.Download
				}
				left := max(0, *info.Total-used)
				amount = "剩余 " + bytesLabel(left)
				hint = fmt.Sprintf("已用 %.1f%%", 100*float64(used)/float64(*info.Total))
				if pace := d.SubscriptionPace; pace != nil && pace.DailyBytes > 0 {
					hint += fmt.Sprintf("    近期日均 %s    预计可用 %.1f 天", bytesLabel(int64(pace.DailyBytes)), float64(left)/pace.DailyBytes)
				}
				ui.Box().Style(at(14, 178, 690, 3), s.Radius(1.5), s.Background(fill))
				ui.Box().Style(at(14, 178, 690*norm(float32(used)/float32(*info.Total)), 3), s.Radius(1.5), s.Background(tint))
			}
		}
		ui.ButtonBase().Label("订阅套餐").OnClick(func() { h.settingsTab("subscription"); h.openPro(6) }).Style(at(2, 144, 710, 64), s.Radius(10), s.Hover(s.Background(fill)))
		textAt("订阅套餐", 14, 152, 60, 24, 12, 650, txt)
		textAt(plan, 79, 152, 400, 24, 12, 500, dim)
		rightText(amount, 492, 152, 210, 24, 12, 500, dim)
		textAt(hint, 14, 180, 628, 22, 12, 500, dim)
	})
}
