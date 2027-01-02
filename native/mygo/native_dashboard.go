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
	return p.FillRule(ui.EvenOdd)
})

//go:embed assets/navigation-1x.bin
var navCoverage string

var navigation = sync.OnceValue(func() []*ui.SVG {
	const area = navIconSize * navIconSize
	result := make([]*ui.SVG, len(navIcons))
	for i, svg := range navIcons {
		icon := ui.MustParseSVG([]byte(svg))
		if masks, ok := any(icon).(interface{ SetDesktopMask(string) }); ok {
			masks.SetDesktopMask(navCoverage[i*area : (i+1)*area])
		}
		result[i] = icon
	}
	return result
})
var names = []string{"首页", "节点", "测试", "流量", "连接", "桌宠", "设置"}

const (
	brandLabel      = "YouYu"
	throughputLabel = "实时吞吐"
	timeOriginLabel = "60 秒前"
)

var modeLabels = [...]string{"规则", "全局", "直连"}

func versionLabel() string { return "v" + productVersion }
func brandStyle() s.Attr {
	return s.Of(s.FontSize(brandSize), s.FontWeight(brandWeight), s.LetterSpacing(brandSpacing*brandSize))
}
func navWeight(active bool) int {
	if active {
		return 600
	}
	return 500
}

func workspaceHeight() float32 { return 569 - titleBarHeight }

func (h *home) professional() {
	ui.Box().Style(at(0, 0, 900, 600), s.Background(nav), ui.LiveOpacity(h.fading(0))).Children(func() {
		bar := titleBarHeight
		ui.Row().DragWindow().Style(at(0, 0, 900, bar))
		ui.Row().Style(at(193, 0, 100, bar), s.Align(s.Center)).Children(func() {
			ui.Text(brandLabel).Style(brandStyle(), s.TextColor(txt))
		})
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
				ui.Icon(navigation()[i]).Style(s.Size(navIconSize), s.FontSize(navIconSize), s.TextColor(ink))
				ui.Text(name).Style(s.FontSize(16), s.NoWrap(true), s.FontWeight(func() s.Weight {
					return s.Weight(navWeight(h.page.Get() == i))
				}), s.TextColor(ink))
			})
		}
		ui.Row().Style(at(28, 544, 88, 28), s.PaddingTop(2), s.Radius(14), s.BorderWidth(1), s.BorderColor(dual("#c5bbdf", "#584d6f")), s.Align(s.Center), s.Justify(s.Center), s.Background(versionFill)).Children(func() { label(versionLabel(), 12, 500, dim) })
		ui.DynamicOn(h.page.Get, func(page int) {
			if page == 0 {
				h.dashboard()
				return
			}
			workspace := ui.Box().Style(at(163, bar+15, 719, workspaceHeight()), ui.LiveOpacity(h.fading(160)))
			if page != 5 {
				workspace.Style(s.Overflow(s.Clip))
			}
			workspace.Children(func() {
				switch page {
				case 1:
					h.nodeList()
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
	surface(163, 69, 719, 54, 16).Style(panelShadow.style())
	ui.DynamicOn(func() string {
		d := h.data.Get()
		return d.Status + "|" + h.busy.Get() + "|" + nodeName(d)
	}, func(_ string) {
		d := h.data.Peek()
		ui.ButtonBase().Label("选择节点").OnClick(func() { h.page.Set(1) }).Style(at(179, 75, 352, 42), s.Justify(s.Start), s.Gap(triggerGap), s.Radius(8), s.Overflow(s.Clip)).Children(func() {
			n, flag := petRoute(nodeName(d))
			if flag != nil {
				mediumNodeFlag(flag)
			} else {
				ui.Icon(navigation()[1]).Style(s.Size(20, 16), s.FontSize(12), s.TextColor(dim), s.Background(fill))
			}
			ui.Text(n).Style(s.MarginLeft(8-triggerGap), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"), s.FontSize(16), s.FontWeight(600), s.TextColor(txt))
			ui.Icon(proChevron).Style(s.Size(12), s.X(directWriteAt1x(-1)), s.FontSize(12), s.TextColor(dim), s.Opacity(.76))
		})
		h.dashboardPower(d)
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
	ui.Box().Style(at(555, 77, 188, 38), s.Radius(11), s.Background(fill), s.BorderWidth(1), s.BorderColor(trackLine), trackShadow.style())
	ui.Box().PassThrough(true).Style(at(560, 82, 170.0/3, 28), s.X(func() float32 { return float32(mode.Get()) * (182.0 / 3) }), s.Radius(6), s.Background(onTint), s.BorderWidth(1), s.BorderColor(primaryEdge), segmentShadow.style(), slideHighlight(210))
	for i, title := range modeLabels {
		method := []string{"rule", "global", "direct"}[i]
		ui.ButtonBase().Label(title).FocusRing(false).OnClick(func() {
			if h.busy.Peek() == "" && h.data.Peek().Mode != method {
				h.savePreference("mode", method)
			}
		}).Style(at(560+float32(i)*(182.0/3), 82, 170.0/3, 28), s.Radius(6), s.Hover(s.Background(focusFill)), s.FocusVisible(s.Background(focusFill))).Children(func() {
			ui.Text(title).Style(s.FontSize(13), s.NoWrap(true), s.FontWeight(500), s.TextColor(func() s.Color {
				if mode.Get() == i {
					return on
				}
				return softInk
			}))
		})
	}
	h.routeMap()
	h.throughput()
	h.traffic()
	surface(163, 546, 719, 38, 16).Style(ui.LiveOpacity(h.fading(546))).Children(func() {
		h.connectionPreview()
		ui.Box().Style(at(419, 8, 1, 20), s.Background(edge))
		anchor := ui.ButtonBase().Label("诊断").Style(at(424, 0, 293, 36), s.Radius(12), s.Hover(s.Background(fill)))
		h.diagnosticsPopover(anchor)
	})
}
func (h *home) addRates(samples []biz.RateSample) {
	now := time.Now().UnixMilli()
	samples = slices.Clone(samples)
	samples = slices.DeleteFunc(samples, func(v biz.RateSample) bool { return v.At <= now-rateWindowMS || v.At > now+rateClockSkewMS })
	slices.SortFunc(samples, func(a, b biz.RateSample) int { return cmp.Compare(a.At, b.At) })
	if len(samples) > 0 || len(h.rates.Peek()) > 0 {
		h.rates.Set(samples)
	}
}

var proStart = ui.MustParseSVG([]byte(powerStartSVG))
var proChevron = ui.MustParseSVG([]byte(proChevronSVG))
var diagnosis = ui.MustParseSVG([]byte(utilityPulseSVG))
var utilityChevron = ui.MustParseSVG([]byte(utilityChevronSVG))
var dashboardMeter = ui.MustParseSVG([]byte(meterSVG))

// WebKit rounds an intrinsic grid or flex item up before placing its
// neighbour. Keep fractional advances inside the label itself.
func dashboardLabelWidth(text string, size float32, weight int) (float32, float32) {
	w := ui.ShapeText(text, s.Of(desktopTypography(), s.FontSize(size), s.FontWeight(weight)), 0).Lines[0].Width
	return w, float32(math.Ceil(float64(w)*64)) / 64
}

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
	type meterState struct {
		name, tip                  string
		disabled, loading, running bool
	}
	meter := ui.NewMemo(func() meterState {
		title, tip, disabled := h.bandwidthView("")
		return meterState{title, tip, disabled, p.bandwidth != nil, h.data.Get().Status == "running"}
	})
	ui.Dynamic(func() {
		view := meter.Get()
		now := time.Now().UnixMilli()
		samples := h.rates.Get()
		if !view.running {
			samples = nil
		}
		if n := len(samples); n > 0 {
			now = max(now, samples[n-1].At)
		}
		var peak, down, up int64
		for _, v := range samples {
			if v.At > now-rateWindowMS {
				peak = max(peak, v.Down, v.Up)
			}
			if v.At >= now-rateGapMS {
				down, up = v.Down, v.Up
			}
		}
		ceiling := throughputCeiling(peak)
		unit, scale := dashboardScale(ceiling)
		limit := ceiling / scale
		surface(588, 133, 294, 181, 16).Style(ui.LiveOpacity(h.fading(133))).Children(func() {
			// The two panels snap to whole device pixels, their contents
			// use the original 7/12 and 5/12 grid tracks.
			const inset = 12
			const start = mapViewportWidth + 2 + runtimeColumnGap
			const left = inset + start - (588 - 163)
			const rateColumn = (719 - start - 2 - 2*inset - telemetryRatesGap) / 2
			_, titleWidth := dashboardLabelWidth(throughputLabel, panelTitleSize, panelTitleWeight)
			textAt(throughputLabel, left, 12, 70, 24, panelTitleSize, panelTitleWeight, txt)
			textAt("峰值 "+dashboardBytes(peak)+"/s", left+titleWidth+telemetryHeaderGap, 12, 172, 24, 12, 500, dim)
			button(view.name, 250, 9, 30, 30, 8, false, func() { h.nodeBandwidth("") }).OnHover(activate).OnFocus(activate).Disabled(view.disabled).Tooltip(view.tip).Children(func() {
				if view.loading {
					ui.Spinner().Style(s.Size(16), s.TextColor(tint))
				} else {
					ui.Icon(dashboardMeter).Style(s.Size(16), s.FontSize(16), s.TextColor(dim))
				}
			})
			for i, t := range []float64{limit, limit / 2, 0} {
				rightText(fmt.Sprintf("%g", t), 4.734375, 43.5+float32(i)*31.4, 30, 14, 12, telemetryWeight, dim)
			}
			ui.Box().Style(at(38.734375, 50.98, 241.265625, 62.80)).Draw(func(p *ui.Painter, r ui.Rect) {
				drawThroughput(p, r, samples, now, ceiling)
			})
			textAt(unit+"/s", 6.25, 122, 34, 14, 12, telemetryWeight, dim)
			textAt(timeOriginLabel, 42.734375, 122, 70, 14, 12, telemetryWeight, dim)
			ui.Row().Style(at(42.734375, 122, 237.265625, 14), s.NoWrap(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() { label("30 秒前", 12, telemetryWeight, dim) })
			rightText("现在", 238, 122, 42, 14, 12, telemetryWeight, dim)
			ui.Box().Style(at(12, 142, 268, 1), s.Background(edge))
			for i, t := range []string{"下行", "上行"} {
				x := left + float32(i)*(rateColumn+telemetryRatesGap)
				ink := []s.Color{downloadColor, uploadColor}[i]
				ui.Box().Style(at(float32(math.Round(float64(x))), 153.5, 13, 13)).Draw(func(p *ui.Painter, r ui.Rect) {
					point := func(a, b float32) (float32, float32) {
						if i == 1 {
							b = 12 - b
						}
						return r.X + a*13/12, r.Y + b*13/12
					}
					var path ui.Path
					path.MoveTo(point(6, 1.5)).LineTo(point(6, 10.5))
					path.MoveTo(point(2.5, 7)).LineTo(point(6, 10.5)).LineTo(point(9.5, 7))
					p.StrokePath(&path, 1.6*13/12, ink)
				})
				textAt(t, x+16, 145, 44, 30, 12, 500, softInk)
				rate := dashboardBytes([]int64{down, up}[i]) + "/s"
				width, slot := dashboardLabelWidth(rate, 14, 600)
				rightText(rate, x+43, 145, rateColumn-43-(slot-width), 30, 14, 600, txt)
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
func dashboardScale(bytes float64) (string, float64) {
	size := 1.0
	for _, unit := range [...]string{"B", "KB", "MB", "GB", "TB", "PB", "EB"} {
		if math.Round(bytes/size) < 1024 || unit == "EB" {
			return unit, size
		}
		size *= 1024
	}
	return "B", 1
}

func dashboardBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%dB", max(n, 0))
	}
	unit, size := dashboardScale(float64(n))
	v := float64(n) / size
	if math.Round(v) >= 1000 {
		return fmt.Sprintf("%d%s", int(math.Round(v)), unit)
	}
	return fmt.Sprintf("%.1f%s", math.Round(v*10)/10, unit)
}

// HomeNetworkOverview uses the smallest readable step that contains the peak.
func throughputCeiling(peak int64) float64 {
	if peak <= 0 {
		return 100 * 1024
	}
	_, size := dashboardScale(float64(peak))
	v := max(1, float64(peak)/size)
	magnitude := math.Pow10(int(math.Floor(math.Log10(v))))
	for _, step := range chartSteps {
		if top := step * magnitude; top >= v {
			top = min(top, 1024)
			if size == 1 {
				return math.Ceil(top/2) * 2
			}
			return top * size
		}
	}
	return 1024 * size
}

func drawThroughput(p *ui.Painter, r ui.Rect, samples []biz.RateSample, now int64, ceiling float64) {
	const xSteps = chartWidth * 10
	const ySteps = (chartHeight - 2*chartPadding) * 10
	var grid, base ui.Path
	for i := range 2 {
		y := r.Y + r.H*float32(i)/2
		grid.MoveTo(r.X, y).LineTo(r.X+r.W, y)
	}
	for i := 1; i <= 3; i++ {
		x := r.X + r.W*float32(i)/4
		grid.MoveTo(x, r.Y).LineTo(x, r.Y+r.H)
	}
	p.StrokePath(grid.Cap(ui.ButtCap).Dash(0, gridDashes...), 1, strongLine.Alpha(gridOpacity))
	base.MoveTo(r.X, r.Y+r.H).LineTo(r.X+r.W, r.Y+r.H)
	p.StrokePath(base.Cap(ui.ButtCap), 1, strongLine)
	for i, ink := range []s.Color{downloadColor, uploadColor} {
		var line, area ui.Path
		var start, x, y float32
		var prev int64
		closeArea := func() { area.LineTo(x, r.Y+r.H).LineTo(start, r.Y+r.H).Close() }
		for _, v := range samples {
			if v.At <= now-rateWindowMS {
				continue
			}
			n := v.Down
			if i == 1 {
				n = v.Up
			}
			nx := r.X + r.W*float32(math.Round(xSteps*(1-float64(now-v.At)/rateWindowMS)))/xSteps
			ny := r.Y + r.H*float32(math.Round(ySteps*(1-float64(n)/ceiling)))/ySteps
			if prev == 0 || v.At-prev > rateGapMS {
				if prev != 0 {
					closeArea()
				}
				start = nx
				line.MoveTo(nx, ny)
				area.MoveTo(nx, ny)
			} else {
				mid := (x + nx) / 2
				line.CubeTo(mid, y, mid, ny, nx, ny)
				area.CubeTo(mid, y, mid, ny, nx, ny)
			}
			x, y, prev = nx, ny, v.At
		}
		if prev == 0 {
			continue
		}
		closeArea()
		opacity := float32(.2)
		if i == 1 {
			line.Dash(0, uploadDashes...)
			opacity *= uploadAreaOpacity
		}
		p.FillPathGradient(&area, ui.LinearGradient{From: ink.Alpha(opacity), To: ink.Alpha(0), Angle: 180})
		p.StrokePath(line.Cap(ui.ButtCap), plotStroke, ink)
		if y < r.Y+r.H {
			var tip ui.Path
			tip.Circle(x, y, 2.5)
			p.FillPath(&tip, ink)
			p.StrokePath(&tip, 1, card)
		}
	}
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

// RuntimePanel uses a 64-unit SVG rotated a quarter turn in a 56px box.
func trafficRing(p *ui.Painter, r ui.Rect, down, up int64) {
	const scale = ringBoxSize / 64.0
	const radius, stroke = 27 * scale, 6 * scale
	x, y := r.X+r.W/2, r.Y+r.H/2
	var circle ui.Path
	circle.Circle(x, y, radius).Cap(ui.ButtCap)
	p.StrokePath(&circle, stroke, edge)
	if down+up <= 0 {
		return
	}
	share := float32(float64(down) / float64(down+up))
	segment := func(start, end float32, color s.Color) {
		if end <= start {
			return
		}
		// A MyGo circle starts at three o'clock. Split at its seam.
		if start < 0 {
			p.StrokePath(circle.Trim(1+start, min(1, 1+end)), stroke, color)
			start = 0
		}
		if end > start {
			p.StrokePath(circle.Trim(start, end), stroke, color)
		}
	}
	segment(-.25, share-.25, downloadColor)
	segment(share-.25, .75, uploadColor)
	if min(share, 1-share) > .025 {
		var dividers ui.Path
		for _, theta := range []float64{0, 2 * math.Pi * float64(share)} {
			dx, dy := float32(math.Sin(theta))*scale, -float32(math.Cos(theta))*scale
			dividers.MoveTo(x+24*dx, y+24*dy).LineTo(x+31*dx, y+31*dy)
		}
		p.StrokePath(dividers.Cap(ui.ButtCap), 2*scale, card)
	}
}

func planFallback(d *biz.AppSnapshot) (status, source, meta, hint string) {
	status, hint = "未配置", "尚未添加订阅，前往设置添加订阅链接或手动节点"
	count := 0
	for i := range d.Nodes {
		if !biz.IsStrategyGroupName(d.Nodes[i].Name) {
			count++
		}
	}
	if strings.TrimSpace(d.SubscriptionURL) != "" {
		source = "当前订阅"
	}
	for _, profile := range d.Subscriptions {
		if profile.ID != d.ActiveSubscriptionID {
			continue
		}
		source = profile.Name
		if count == 0 {
			count = profile.NodeCount
		}
		if profile.Kind == "manual" {
			status, hint = "手动节点", "使用自定义节点列表，无远程套餐流量信息"
		}
		break
	}
	if source != "" && status == "未配置" {
		status, hint = "无流量配额", "当前订阅未提供套餐配额，代理连接与节点切换不受影响"
	}
	var parts []string
	if count > 0 {
		parts = append(parts, fmt.Sprintf("共 %d 个节点", count))
	}
	if n := len(d.FavoriteNodes); n > 0 {
		parts = append(parts, fmt.Sprintf("收藏 %d", n))
	}
	meta = strings.Join(parts, "，")
	if meta == "" {
		meta = "暂无节点"
		if source != "" {
			meta = "待刷新节点"
		}
	}
	return
}

// A usage patch shares the immutable profile and node slices. Keep the
// plan live when only counters changed, including the 4096-node case.
func samePlan(a, b *biz.AppSnapshot) bool {
	return a.ActiveSubscriptionID == b.ActiveSubscriptionID && a.SubscriptionURL == b.SubscriptionURL &&
		a.SubscriptionPace == b.SubscriptionPace && a.SubscriptionUserinfo == b.SubscriptionUserinfo &&
		len(a.FavoriteNodes) == len(b.FavoriteNodes) && slices.Equal(a.Subscriptions, b.Subscriptions) &&
		len(a.Nodes) == len(b.Nodes) && (len(a.Nodes) == 0 || &a.Nodes[0] == &b.Nodes[0])
}

type trafficSummary struct {
	totals      biz.ProxyTotals
	nodes       [2]biz.TrafficNodeUsageSummary
	present     [2]bool
	scoped, all bool
}

func (h *home) usageSummary() trafficSummary {
	d := h.data.Get()
	result := trafficSummary{scoped: d.SubscriptionTraffic != nil, all: h.all.Get()}
	current := &d.Traffic
	if result.scoped && !result.all {
		current = d.SubscriptionTraffic
	}
	if current.Proxy != nil {
		result.totals = *current.Proxy
	} else {
		result.totals = biz.ProxyTotals{
			TodayDownload: current.TodayDownload, TodayUpload: current.TodayUpload,
			TotalDownload: current.TotalDownload, TotalUpload: current.TotalUpload,
			AverageDays: current.AverageDays, AverageDownload: current.AverageDownload, AverageUpload: current.AverageUpload,
		}
	}
	for i, v := range []*biz.TrafficNodeUsageSummary{current.NodeUsage.MostUsed, current.NodeUsage.LongestUsed} {
		if v != nil {
			result.present[i] = true
			result.nodes[i] = *v
		}
	}
	return result
}

var usageChevron = ui.MustParseSVG([]byte(usageChevronSVG))

func (h *home) traffic() {
	const y = float32(324)
	const width = 719
	// WebKit keeps fractional grid tracks in 1/64px layout units.
	// Rounding the whole row first shifts the last label by one glyph phase.
	const units = (width - 2 + runtimeColumnGap) * 64
	const averageWidth = (units*runtimeTrafficSpan/runtimeColumns)/64.0 - runtimeColumnGap - 2*runtimeTrafficPad
	surface(163, y, width, 212, 16).Style(ui.LiveOpacity(h.fading(y))).Children(func() {
		textAt("流量统计", 14, 8, 90, 24, panelTitleSize, panelTitleWeight, txt)
		const rightColumn = 2*runtimeTrafficPad + averageWidth + runtimeColumnGap
		textAt("节点使用", rightColumn+runtimeTrafficPad, 8, 90, 24, panelTitleSize, panelTitleWeight, txt)
		ui.DynamicOn(h.usageSummary, func(summary trafficSummary) {
			t := summary.totals
			if summary.scoped {
				ui.Box().Style(at(runtimeTrafficPad+averageWidth-108, 8, 108, 26), s.Radius(8), s.Background(fill), s.BorderWidth(1), s.BorderColor(trackLine), trackShadow.style())
				ui.Box().PassThrough(true).Style(at(runtimeTrafficPad+averageWidth-105, 11, 51, 20), s.X(func() float32 {
					if h.all.Get() {
						return 51
					}
					return 0
				}), s.Background(activePill), s.Radius(5), s.BorderWidth(1), s.BorderColor(controlEdge), pillShadow.style(), slideHighlight(210))
				for i, name := range []string{"本订阅", "全部"} {
					ink, weight := softInk, 500
					if (i == 1) == h.all.Get() {
						ink, weight = tint, 600
					}
					ui.ButtonBase().Label(name).OnClick(func() { h.all.Set(i == 1) }).Style(at(runtimeTrafficPad+averageWidth-105+float32(i*51), 11, 51, 20), s.NoWrap(true), s.Radius(5)).Children(func() { label(name, 12, weight, ink) })
				}
			}
			for i, title := range []string{"今日", "累计"} {
				x := float32(16 + 200*i)
				end := float32(runtimeTrafficPad + averageWidth)
				if i == 0 {
					end = runtimeTrafficPad + float32(math.Floor((averageWidth-trafficRowsGap)*32))/64
				}
				down, up := t.TodayDownload, t.TodayUpload
				if i == 1 {
					down, up = t.TotalDownload, t.TotalUpload
				}
				ui.Row().Style(at(x-2, 45, ringBoxSize, ringBoxSize), s.NoWrap(true), s.Align(s.Center), s.Justify(s.Center)).Draw(func(p *ui.Painter, r ui.Rect) {
					trafficRing(p, r, down, up)
				}).Children(func() { label(title, 12, 500, txt) })
				textAt(dashboardBytes(up+down), x-2+ringBoxSize+ringTextGap, 44, 122, 20, 14, 600, txt)
				for j, v := range []int64{down, up} {
					y := float32(66 + 18*j)
					ui.Row().Style(at(x-2+ringBoxSize+ringTextGap, y, 94, 17), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
						ui.RichText(func() {
							ui.Text([]string{"↓", "↑"}[j]).Style(s.TextColor([]s.Color{downloadInk, uploadInk}[j]))
							ui.Text(" " + dashboardBytes(v)).Style(s.TextColor(softInk))
						}).Style(s.FontSize(12), s.FontWeight(500), s.MaxLines(1))
					})
					ui.Row().Style(at(end-36, y, 36, 17), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
						ui.Text(trafficShare(down, up, j == 1)).Style(s.Width(s.Fill), s.TextAlign(s.End), s.NoWrap(true), s.FontSize(12), s.FontWeight(500), s.TextColor(dim))
					})
				}
			}
			ui.Row().Style(at(runtimeTrafficPad, 112, averageWidth, averageButtonHeight), s.Align(s.Center), s.Gap(averageGap), s.Justify(s.SpaceBetween), s.LineHeight(16./12.), s.NoWrap(true)).Children(func() {
				if t.AverageDays > 0 {
					label(fmt.Sprintf("过去 %d 天日均", t.AverageDays), 12, 500, dim)
					for i, v := range []int64{t.AverageDownload, t.AverageUpload} {
						direction, amount := []string{"下载", "上传"}[i], dashboardBytes(v)
						ui.Row().Role(ui.RoleText).Label(direction+" "+amount).Style(s.Align(s.Center), s.Gap(averageGap), s.NoWrap(true)).Children(func() {
							ui.Box().Style(s.Size(8), s.Radius(3), s.Background([]s.Color{downloadColor, uploadColor}[i]))
							label(direction, 12, 500, dim)
							label(amount, 12, 600, softInk)
						})
					}
				} else {
					label("有完整一天的记录后显示日均用量", 12, 500, dim)
				}
				ui.ButtonBase().Label("明细").OnClick(func() { h.openPage(3) }).Style(s.Height(averageButtonHeight), s.Padding(0, averageButtonPad), s.MarginRight(averageButtonMargin), s.NoWrap(true), s.Gap(1), s.Radius(6), s.Hover(s.Background(fill))).Children(func() {
					label("明细", 12, 600, tint)
					ui.Icon(usageChevron).Style(s.Size(12), s.FontSize(12), s.TextColor(tint))
				})
			})
			ui.Box().Style(at(419, 12, 1, 118), s.Background(edge))
			for i, node := range summary.nodes {
				y := float32(54 + i*44)
				name, count := "暂无", "—"
				if summary.present[i] {
					name = node.Name
					count = dashboardBytes(node.Upload + node.Download)
					if i == 1 {
						count = nodeDuration(node.DurationMs)
					}
				}
				ui.Row().Style(at(438, y, 35, nodeUsageLabelHeight), s.NoWrap(true), s.Background(raised), s.Radius(6), s.Align(s.Center), s.Justify(s.Center)).Children(func() { label([]string{"最常", "最长"}[i], 12, 500, dim) })
				ui.Row().Style(at(481, y, 151, 20), s.Align(s.Center), s.Gap(6)).Children(func() {
					name, flag := petRoute(name)
					if flag != nil {
						smallNodeFlag(flag)
					}
					ui.Text(name).Style(s.MinWidth(0), s.FontSize(nodeUsageSize), s.FontWeight(500), s.TextColor(txt), s.MaxLines(1), s.Ellipsis("…"))
				})
				rightText(count, 635, y, 68, 20, 12, 500, softInk)
			}
		})
		ui.Box().Style(at(0, 142, 718, 1), s.Background(edge))
		plan := ui.NewMemoFunc(h.data.Get, samePlan)
		ui.Dynamic(func() { h.plan(plan.Get()) })
	})
}
func (h *home) plan(d *biz.AppSnapshot) {
	var plan, source, amount, hint string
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
	} else {
		plan, source, amount, hint = planFallback(d)
	}
	ui.ButtonBase().Label("订阅套餐").OnClick(func() { h.settingsTab("subscription"); h.openPro(6) }).Style(at(2, 144, 710, 64), s.Radius(10), s.Hover(s.Background(fill)))
	textAt("订阅套餐", 14, 152, 58, 24, panelTitleSize, panelTitleWeight, txt)
	if d.SubscriptionUserinfo == nil {
		_, titleWidth := dashboardLabelWidth("订阅套餐", panelTitleSize, panelTitleWeight)
		ui.Row().Style(at(runtimeTrafficPad+titleWidth+summaryTitleGap, 154, 394, 20), s.Align(s.Center), s.Gap(summaryTitleGap)).Children(func() {
			ui.Row().Style(s.Height(20), s.PaddingX(7), s.NoShrink(true), s.Align(s.Center), s.BorderWidth(1), s.BorderColor(edge), s.Background(raised), s.Radius(10)).Children(func() { label(plan, 12, 500, dim) })
			if source != "" {
				ui.Text(source).Style(s.MinWidth(0), s.FontSize(12), s.FontWeight(500), s.TextColor(softInk), s.MaxLines(1), s.Ellipsis("…"))
			}
		})
	} else {
		textAt(plan, 79, 152, 400, 24, 12, 500, dim)
	}
	rightText(amount, 493, 152, 210, 24, 12, 500, dim)
	textAt(hint, 14, 181, 628, 22, 12, 500, dim)
}
