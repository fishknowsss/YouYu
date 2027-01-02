// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"cmp"
	"fmt"
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

type probeRow struct {
	biz.ConnectivityResult
	testing, stopping bool
}
type probeSummary struct {
	available, blocked, timeout, failed, ips, average, tested int
}

func (p *nativeNetworkState) probes(filter int) ([]probeRow, probeSummary) {
	rows := make([]probeRow, 0, len(probeCatalog()))
	var summary probeSummary
	ips := map[string]bool{}
	elapsed, timed := 0, 0
	for _, def := range probeCatalog() {
		r, done := p.sites[def.Key]
		if !done {
			r = def
		}
		r.Name = cmp.Or(r.Name, def.Name)
		r.URL = cmp.Or(r.URL, def.URL)
		r.Category = cmp.Or(r.Category, def.Category, "global")
		if r.Status == "blocked" && r.Reachability == "unknown" && r.StatusText == "地区受限" {
			r.StatusText = "可能受限"
		}
		row := probeRow{ConnectivityResult: r}
		if run := p.runs[def.Key]; run != nil {
			row.testing = true
			row.stopping = run.stopping
		}
		if all := p.runs[""]; all != nil && !done {
			row.testing = true
			row.stopping = all.stopping
		}
		if done && r.Status != "untested" {
			summary.tested++
			switch r.Status {
			case "available":
				summary.available++
			case "blocked":
				summary.blocked++
			case "timeout":
				summary.timeout++
			case "failed":
				summary.failed++
			}
			if r.IP != "" {
				ips[r.IP] = true
			}
			if ms := r.Timings.TotalMs; ms != nil && *ms > 0 {
				elapsed += *ms
				timed++
			}
		}
		switch filter {
		case 1, 2, 3:
			if r.Category != []string{"", "ai", "special", "global"}[filter] {
				continue
			}
		case 4:
			if !(row.testing && p.runs[""] == nil) && r.Status != "blocked" && r.Status != "timeout" && r.Status != "failed" {
				continue
			}
		}
		rows = append(rows, row)
	}
	if timed > 0 {
		summary.average = int(math.Round(float64(elapsed) / float64(timed)))
	}
	summary.ips = len(ips)
	return rows, summary
}

var testRetry = ui.MustParseSVG([]byte(testRetrySVG))
var probeProgress = ui.MustParseSVG([]byte(probeProgressSVG))

// CSS flex distributes the available content height equally, excluding
// the last row's absent border. WebKit keeps 1/64 DIP in each flex item.
func testRowPitch(height float32, count int) float32 {
	return float32(math.Floor(float64(height+1)*64/float64(count)) / 64)
}

// MyGo snaps every rectangle to whole device pixels. Preserve partial
// coverage on each side of a fractional rule, even at nonintegral DPI.
func testRowDivider(p *ui.Painter, r ui.Rect, active bool, cutoff float32) {
	ink, bg := p.Theme().Resolve(edge), p.Theme().Resolve(card)
	if active {
		c := p.Theme().Resolve(testRowActive)
		bg = bg.Mix(c, float32(c.A)/255)
	}
	scale := p.Scale()
	top, bottom := r.Y*scale, (r.Y+r.H)*scale
	for y := float32(math.Floor(float64(top))); y < bottom; y++ {
		coverage := min(y+1, bottom) - max(y, top)
		if y >= cutoff*scale-.5 {
			bg = p.Theme().Resolve(card)
		}
		p.Fill(ui.Rect{X: r.X, Y: y / scale, W: r.W, H: 1 / scale}, desktopRuleColor(ink, bg, testDivider, coverage), 0)
	}
}

// Compact test.css grid: 697 DIP after padding, 7 gaps, 5 fixed columns.
const (
	probeUnit      = float32(697-7*6-48-54-62-60-48) / (1.08 + 1 + 1.12)
	probeNameWidth = probeUnit * 1.08
	probeTypeX     = 9 + probeNameWidth + 6
	probeStatusX   = probeTypeX + 48 + 6
	probeIPX       = probeStatusX + 54 + 6
	probeRegionX   = probeIPX + probeUnit + 6
	probeDurationX = probeRegionX + 62 + 6
	probeChainX    = probeDurationX + 60 + 6
)

func (r probeRow) statusCell(height, offset float32) {
	status, ink := r.status()
	bg, weight := s.Transparent, 500
	switch {
	case r.testing:
		bg, weight = accentSoft, 600
	case r.Status == "available":
		bg, weight = dual("#e3f4ee", "#244638"), 600
	case r.Status == "failed" || r.Status == "blocked" || r.Status == "timeout":
		bg, weight = dual("#ffe7f0", "#442838"), 600
	}
	ui.Row().Style(at(probeStatusX, (height-18)/2, 54, 18), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		ui.Row().Style(s.MinWidth(50), s.NoShrink(true), s.Height(18), s.Padding(0, 6), s.Radius(9), s.Background(bg), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(status).Style(s.FontSize(12), s.FontWeight(weight), s.LineHeight(1), s.MarginBottom(1.75-2*offset), s.SingleLine(true), s.TextColor(ink))
		})
	})
}

func probeValue(value string, ink s.Color) (string, int, s.Color) {
	if value == "" || value == "-" {
		return "-", 500, dim
	}
	return value, 600, ink
}

func (r probeRow) resultCells(height float32) {
	value, weight, ink := probeValue(r.IP, txt)
	netCell(value, probeIPX, 0, probeUnit, height, weight, ink)
	value, weight, ink = probeValue(r.Region, softInk)
	netCell(value, probeRegionX, 0, 62, height, weight, ink)
	value, weight, ink = probeValue(r.duration(), softInk)
	rightText(value, probeDurationX, 0, 52, height, 12, weight, ink)
	if len(r.Chains) == 0 {
		netCell("-", probeChainX, 0, probeUnit*1.12, height, 500, dim)
		return
	}
	ui.Row().Style(at(probeChainX, 0, probeUnit*1.12, height), s.Gap(3), s.Align(s.Center), s.Overflow(s.Clip)).Tooltip(strings.Join(r.Chains, " / ")).Children(func() {
		for index, chain := range r.Chains {
			if index > 0 {
				label("/", 12, 600, dim)
			}
			probeRoute(chain, 12)
		}
	})
}

func probeRoute(node string, size float32) {
	title, flag := petRoute(node)
	ui.Row().Style(s.MinWidth(0), s.Gap(flagGap), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
		if flag != nil {
			smallNodeFlag(flag)
		}
		ui.Text(title).Style(s.MinWidth(0), s.FontSize(size), s.FontWeight(600), s.TextColor(softInk), s.SingleLine(true), s.Ellipsis("…")).TooltipTruncated()
	})
}

func (r probeRow) duration() string {
	if ms := r.Timings.TotalMs; ms != nil && *ms > 0 {
		return fmt.Sprint(*ms, " ms")
	}
	return "-"
}
func (r probeRow) status() (string, s.Color) {
	if r.testing {
		if r.stopping {
			return "取消中", dim
		}
		return "测试中", tint
	}
	switch r.Status {
	case "available":
		return r.StatusText, netGood
	case "blocked", "failed", "timeout":
		return r.StatusText, netBad
	}
	return "-", dim
}
func probeNode(d *biz.AppSnapshot) string {
	if d.Mode == "direct" || d.Strategy == "direct" {
		return "直连"
	}
	return netDisplay(d.CurrentNode)
}
func (p *nativeNetworkState) summaryText(d *biz.AppSnapshot) string {
	rows, r := p.probes(0)
	var b strings.Builder
	fmt.Fprintf(&b, "节点 %s | 可用 %d/%d | 受限 %d | 超时 %d | 失败 %d | 出口 %d", probeNode(d), r.available, len(rows), r.blocked, r.timeout, r.failed, r.ips)
	if r.average > 0 {
		fmt.Fprintf(&b, " | 平均 %d ms", r.average)
	}
	for _, r := range rows {
		if r.Status == "untested" || r.Status == "" {
			continue
		}
		fmt.Fprintf(&b, "\n%s  %s  %s", r.Name, r.StatusText, r.duration())
		if r.IP != "" {
			b.WriteString(" " + r.IP)
			if r.Region != "" {
				b.WriteString(" (" + r.Region + ")")
			}
		}
		if r.Error != "" {
			b.WriteString(" [" + r.Error + "]")
		}
	}
	return b.String()
}

func (h *home) testPage() {
	p := h.routesUI()
	h.followBandwidth()
	h.followNetworkSession("sites")
	filter := ui.NewSignal(0)
	copied := ui.NewSignal(false)
	active := p.selected
	header := ui.NewMemo(func() [2]string { d := h.data.Get(); return [2]string{d.Status, probeNode(d)} })
	ui.Dynamic(func() {
		p.sitesChanged.Get()
		line := header.Get()
		_, sum := p.probes(0)
		running := line[0] == "running"

		batch := p.runs[""]
		if running {
			ui.Row().Style(at(0, 0, 425, 28), s.Gap(6), s.Align(s.Center)).Children(func() {
				label("当前线路", testTitleSize, 600, softInk)
				probeRoute(line[1], testTitleSize)
				if batch != nil {
					label(fmt.Sprintf("已测 %d/%d", sum.tested, len(probeCatalog())), testTitleSize, 600, tint)
				}
			})
		} else {
			textAt("开启代理后可测各站点连通状态", 0, 0, 325, 28, testTitleSize, 600, softInk)
		}
		caption := "测全部"
		if batch != nil {
			caption = "停止"
			if batch.stopping {
				caption = "停止中"
			}

		}
		title := "复制摘要"
		if copied.Get() {
			title = "已复制"
		}
		button(title, 557, 0, 80, 28, 8, false, func() {
			h.copyText(p.summaryText(h.data.Peek()))
			copied.Set(true)
			ui.Current().After(1800*time.Millisecond, func() { copied.Set(false) })
		}).Style(centeredLabelInset(title, 80, testTitleSize, 500)).Disabled(sum.tested == 0).Children(func() { label(title, testTitleSize, 500, softInk) })
		button(caption, 645, 0, 74, 28, 8, true, func() { copied.Set(false); h.siteTest("") }).Disabled(!running || batch == nil && len(p.runs) > 0 || batch != nil && batch.stopping).Children(func() { label(caption, testTitleSize, 600, on) }).Tooltip(fmt.Sprintf("测试全部 %d 个站点", len(probeCatalog())))
	})
	type bandStatus struct {
		title, tip string
		disabled   bool
	}
	ui.DynamicOn(func() bandStatus {
		title, tip, disabled := h.bandwidthView("")
		return bandStatus{title, tip, disabled}
	}, func(state bandStatus) {
		title, tip, disabled := state.title, state.tip, state.disabled
		b := button(title, 433, 0, 116, 28, 8, false, func() { h.nodeBandwidth("") }).Disabled(disabled).Tooltip(tip)
		b.Style(s.Gap(5)).Children(func() {
			if p.bandwidth != nil {
				ui.Spinner().Style(s.Size(13), s.TextColor(tint))
			} else {
				ui.Icon(dashboardMeter).Style(s.Size(16), s.FontSize(16), s.TextColor(softInk))
			}
			ui.Text(func() string { return h.bandwidthLabel("") }).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(softInk))
		})
	})
	bodyHeight := workspaceHeight() - 140
	ui.Box().Style(at(0, 34, 719, workspaceHeight()-34)).Children(func() {
		const summaryWidth = 719 - testFilterWidth - 6
		const summaryColumn = float32(summaryWidth) / 6.65
		ui.Box().Style(at(0, 0, summaryWidth, 28), s.Background(raised), s.Radius(8))
		ui.Dynamic(func() {
			p.sitesChanged.Get()
			_, sum := p.probes(0)
			avg := "-"
			if sum.average > 0 {
				avg = fmt.Sprint(sum.average, " ms")
			}
			values := []string{fmt.Sprint(sum.available), fmt.Sprint(sum.blocked), fmt.Sprint(sum.timeout), fmt.Sprint(sum.failed), fmt.Sprint(sum.ips), avg}
			for i, title := range []string{"可用", "受限", "超时", "失败", "出口", "平均"} {
				x := float32(i) * summaryColumn
				col := txt
				if i == 0 {
					col = netGood
				} else if i < 4 {
					col = netBad
				}
				netCell(title, x+10, 0, 28, 28, 600, dim)
				right := x + summaryColumn - 10
				if i == 5 {
					right = summaryWidth - 10
				}
				ui.Row().Style(at(x+36, 0, right-x-36, 28), s.Justify(s.End), s.Align(s.Center)).Children(func() { label(values[i], 12, 600, col) })
				if i < 5 {
					ui.Box().Style(at(x+summaryColumn, 7, 1, 14), s.Background(strongLine))
				}
			}
		})
		netTabs(719-testFilterWidth, 0, testFilterWidth, 28, []string{"全部", "AI", "专项", "国际", "异常"}, filter.Get, filter.Set, false)
		surface(0, 34, 719, bodyHeight+26, 16).Children(func() {
			ui.Box().Style(at(0, 0, 717, 24), s.Background(raised))
		})
		for i, name := range []string{"网站", "类型", "状态", "出口 IP", "归属地", "耗时", "策略链"} {
			x := []float32{9, probeTypeX, probeStatusX, probeIPX, probeRegionX, probeDurationX, probeChainX}[i] + 2
			switch i {
			case 1, 2:
				ui.Row().Style(at(x, 35, []float32{48, 54}[i-1], 24), s.Justify(s.Center), s.Align(s.Center)).Children(func() { label(name, 12, 600, dim) })
			case 5:
				rightText(name, x, 35, 52, 24, 12, 600, dim)
			default:
				netCell(name, x, 35, 86, 24, 600, dim)
			}
		}
		ui.Box().Style(at(1, 58, 717, 1), s.Background(edge))
		ui.DynamicOn(filter.Get, func(f int) {
			height, pitch := float32(32), float32(32)
			if f == 0 {
				height = bodyHeight / float32(len(probeCatalog()))
				pitch = testRowPitch(bodyHeight, len(probeCatalog()))
			}
			rows := ui.NewMemoFunc(func() []probeRow { p.sitesChanged.Get(); r, _ := p.probes(f); return r }, nil)
			selected := ui.NewMemo(func() string {
				key := active.Get()
				list := rows.Get()
				for _, r := range list {
					if r.Key == key {
						return key
					}
				}
				if len(list) > 0 {
					return list[0].Key
				}
				return ""
			})
			ui.List(rows.Get, func(r probeRow) string { return r.Key }, func(r probeRow, row ui.ListRow) {
				// Flex row origins accumulate WebKit layout units. Keep the
				// virtual list stride integral while aligning to the painted dividers.
				offset := (float32(row.Index()) + .5) * (pitch - height)
				selectRow := func() { active.Set(r.Key) }
				ui.Box().Style(s.Width(s.Fill), s.Height(height), s.Background(func() s.Color {
					if selected.Get() == r.Key {
						return testRowActive
					}
					return s.Transparent
				})).Children(func() {
					ui.ButtonBase().Label("查看 "+r.Name).FocusRing(false).Role(ui.RoleRadio).Checked(func() bool { return selected.Get() == r.Key }).OnClick(selectRow).Style(at(0, 0, 658, height), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Hover(s.Background(fill)), s.FocusVisible(s.BorderColor(tint))).Children(func() {
						color := dual("#305bb0", "#a7c4ff")
						cat := "国际"
						switch r.Category {
						case "ai":
							cat = "AI"
							color = tint
						case "special":
							cat = "专项"
							color = dual("#9a4a13", "#f0bf90")
						case "domestic":
							cat = "国内"
							color = dual("#107253", "#8fd6b8")
						}
						ui.Row().Style(at(9, 0, probeNameWidth, height-2), s.Align(s.Center)).Children(func() {
							ui.Text(r.Name).Style(s.FontSize(13), s.LineHeight(float32(testRowLine)/13), s.FontWeight(600), s.MaxLines(1), s.Ellipsis("…"), s.TextColor(func() s.Color {
								if selected.Get() == r.Key {
									return tint
								}
								return txt
							}))
						})
						ui.Row().Style(at(probeTypeX, 0, 48, height-2), s.Align(s.Center), s.Justify(s.Center)).Children(func() { label(cat, 12, 600, color) })
						r.statusCell(height-2, offset)
						r.resultCells(height - 2)
					})
					ui.DynamicOn(func() bool { p.sitesChanged.Get(); return p.runs[""] != nil }, func(batch bool) {
						disabled := func() bool { return r.stopping || batch || header.Get()[0] != "running" }
						tip := "重新测试 " + r.Name
						if r.testing {
							if batch {
								tip = "正在测试 " + r.Name
							} else {
								tip = "取消测试 " + r.Name
							}
							ui.ButtonBase().Label(tip).Tooltip(tip).Disabled(disabled).OnClick(func() { h.siteTest(r.Key) }).FocusRing(false).Style(at(671, (height-25)/2+offset, 24, 24), s.Radius(6), s.FocusVisible(s.Background(netSoft))).Children(func() {
								turn := ui.Loop(820*time.Millisecond, ui.Linear)
								ui.Icon(probeProgress).Style(s.Size(14), s.FontSize(14), s.TextColor(tint), s.Rotate(func() float32 { return turn.Get() * 360 }))
								if !batch {
									ui.Box().Style(at(9.375, 9.375, 5.25, 5.25), s.Background(tint), s.Radius(1))
								}
							})
						} else {
							ui.ButtonBase().Label(tip).Tooltip(tip).OnClick(func() { copied.Set(false); selectRow(); h.siteTest(r.Key) }).Disabled(disabled).FocusRing(false).Style(at(671, (height-25)/2+offset, 24, 24), s.Radius(6), s.TextColor(dual("#847d90", "#958fa7")), s.Disabled(s.Opacity(.36)), s.Hover(s.TextColor(tint)), s.Pressed(s.Scale(.91)), s.FocusVisible(s.Background(focusFill))).Children(func() { ui.Icon(testRetry).Style(s.Size(14), s.FontSize(14)) })
						}
					})
				}).DrawOver(func(p *ui.Painter, box ui.Rect) {
					if row.Index()+1 >= len(rows.Get()) {
						return
					}
					bottom := box.Y + height
					box.Y = bottom - 1 + float32(row.Index()+1)*(pitch-height)
					box.H = 1
					testRowDivider(p, box, selected.Get() == r.Key, bottom)
				})
			}).RowHeight(height).Label("网站分流测试").Style(at(1, 59, 717, bodyHeight))
			ui.Dynamic(func() {
				if len(rows.Get()) == 0 {
					title := "该分类下暂无站点"
					if f == 4 {
						title = "当前没有受限或失败站点"
					}
					netEmpty(1, 59, 717, bodyHeight, title, "", "", nil)
				}
				ui.Box().Style(at(0, bodyHeight+66, 719, 40), s.Radius(8), s.Background(card), s.BorderWidth(1), s.BorderColor(edge), surfaceShadow.style()).Children(func() {
					for _, r := range rows.Get() {
						if r.Key != selected.Get() {
							continue
						}
						status := "-"
						if r.HTTPCode != nil {
							status = fmt.Sprint(*r.HTTPCode)
						}
						rule := strings.TrimSpace(r.Rule + " " + r.RulePayload)
						what := "规则"
						color := txt
						if r.Error != "" {
							what = "错误"
							color = netBad
						}
						for i, v := range [][2]string{{"选中", r.Name}, {"地址", cmp.Or(r.FinalURL, r.URL)}, {what, cmp.Or(r.Error, rule, "-")}, {"HTTP", status}} {
							const unit = float32(717-2*12-3*14-72-50) / 2.4
							x, w := []float32{12, 98, 98 + 1.4*unit + 14, 655}[i], []float32{72, 1.4 * unit, unit, 50}[i]
							ink := txt
							if i == 2 {
								ink = color
							}
							netCell(v[0], x, 4, w, 14, 600, dim)
							netCell(v[1], x, 19, w, 15, 600, ink)
						}
						break
					}
				})
			})
		})
	})
}
