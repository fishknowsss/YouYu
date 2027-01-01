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

var testRetry = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.55" stroke-linecap="round" stroke-linejoin="round"><path d="M13 8a5 5 0 1 1-1.2-3.2M11.8 2.3v2.5H9.3"/></svg>`))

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

		if running {
			netCell("当前线路", 0, 0, 59, 28, 530, dim)
			netRoute(line[1], 62, 0, 240, 28, 620, txt)
		} else {
			netCell("开启代理后可测各站点连通状态", 0, 0, 325, 28, 600, softInk)
		}
		batch := p.runs[""]
		caption := "测全部"
		if batch != nil {
			caption = "停止"
			if batch.stopping {
				caption = "停止中"
			}
			netCell(fmt.Sprintf("已测 %d/%d", sum.tested, len(probeCatalog())), 309, 0, 99, 29, 600, tint)
		}
		title := "复制摘要"
		if copied.Get() {
			title = "已复制"
		}
		netButton(title, 557, 0, 80, 28, false, sum.tested == 0, func() {
			h.copyText(p.summaryText(h.data.Peek()))
			copied.Set(true)
			ui.Current().After(1800*time.Millisecond, func() { copied.Set(false) })
		})
		netButton(caption, 645, 0, 74, 28, true, !running || batch == nil && len(p.runs) > 0 || batch != nil && batch.stopping, func() { copied.Set(false); h.siteTest("") }).Tooltip(fmt.Sprintf("测试全部 %d 个站点", len(probeCatalog())))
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
				ui.Icon(dashboardMeter).Style(s.Size(14), s.FontSize(14), s.TextColor(softInk))
			}
			ui.Text(func() string { return h.bandwidthLabel("") }).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(txt))
		})
	})
	bodyHeight := workspaceHeight() - 140
	ui.Box().Style(at(0, 34, 719, workspaceHeight()-34)).Children(func() {
		ui.Box().Style(at(0, 0, 497, 28), s.Background(raised), s.Radius(8))
		ui.Dynamic(func() {
			p.sitesChanged.Get()
			_, sum := p.probes(0)
			avg := "-"
			if sum.average > 0 {
				avg = fmt.Sprint(sum.average, " ms")
			}
			values := []string{fmt.Sprint(sum.available), fmt.Sprint(sum.blocked), fmt.Sprint(sum.timeout), fmt.Sprint(sum.failed), fmt.Sprint(sum.ips), avg}
			for i, title := range []string{"可用", "受限", "超时", "失败", "出口", "平均"} {
				x := float32(i) * 74.75
				col := txt
				if i == 0 {
					col = netGood
				} else if i < 4 {
					col = netBad
				}
				netCell(title, x+10, 0, 28, 28, 500, dim)
				right := x + 65
				if i == 5 {
					right = 485
				}
				ui.Row().Style(at(x+36, 0, right-x-36, 28), s.Justify(s.End), s.Align(s.Center)).Children(func() { label(values[i], 12, 600, col) })
				if i < 5 {
					ui.Box().Style(at(x+74, 7, 1, 14), s.Background(edge))
				}
			}
		})
		netTabs(503, 0, 216, 28, []string{"全部", "AI", "专项", "国际", "异常"}, filter.Get, filter.Set, false)
		surface(0, 34, 719, bodyHeight+26, 16).Children(func() {
			ui.Box().Style(at(0, 0, 717, 24), s.Background(raised))
		})
		for i, name := range []string{"网站", "类型", "状态", "出口 IP", "归属地", "耗时", "策略链"} {
			netCell(name, []float32{11, 159, 216, 260, 386, 483, 520}[i], 35, 86, 24, 600, dim)
		}
		netLineAt(1, 58, 717)
		ui.DynamicOn(filter.Get, func(f int) {
			height := float32(32)
			if f == 0 {
				height = bodyHeight / float32(len(probeCatalog()))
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
				selectRow := func() { active.Set(r.Key) }
				ui.Box().Style(s.Width(s.Fill), s.Height(height), s.Background(func() s.Color {
					if selected.Get() == r.Key {
						return onTint.Alpha(.09)
					}
					return s.Transparent
				})).Children(func() {
					ui.ButtonBase().Label("查看 "+r.Name).FocusRing(false).Role(ui.RoleRadio).Checked(func() bool { return selected.Get() == r.Key }).OnClick(selectRow).Style(at(0, 0, 658, height), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Hover(s.Background(fill)), s.FocusVisible(s.BorderColor(tint))).Children(func() {
						color := dual("#305bb0", "#a7c5ff")
						cat := "国际"
						switch r.Category {
						case "ai":
							cat = "AI"
							color = tint
						case "special":
							cat = "专项"
							color = dual("#9a4a13", "#ffc383")
						case "domestic":
							cat = "国内"
							color = netGood
						}
						ui.Row().Style(at(9, 0, 129, height-2), s.Align(s.Center)).Children(func() {
							ui.Text(r.Name).Style(s.FontSize(13), s.FontWeight(600), s.MaxLines(1), s.Ellipsis("…"), s.TextColor(func() s.Color {
								if selected.Get() == r.Key {
									return tint
								}
								return txt
							}))
						})
						ui.Row().Style(at(144, 0, 48, height-2), s.Align(s.Center), s.Justify(s.Center)).Children(func() { label(cat, 12, 600, color) })
						status, col := r.status()
						ui.Row().Style(at(200, 0, 50, height-2), s.Align(s.Center), s.Justify(s.Center), s.Overflow(s.Clip)).Children(func() { ui.Text(status).Style(s.FontSize(12), s.FontWeight(500), s.MaxLines(1), s.TextColor(col)) })
						netCell(cmp.Or(r.IP, "-"), 258, 0, 120, height-2, 500, dim)
						netCell(cmp.Or(r.Region, "-"), 384, 0, 62, height-2, 520, dim)
						rightText(r.duration(), 452, 0, 50, height-2, 12, 500, dim)
						netRoute(cmp.Or(strings.Join(r.Chains, " / "), "-"), 518, 0, 134, height-2, 520, dim)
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
							ui.ButtonBase().Label(tip).Tooltip(tip).Disabled(disabled).OnClick(func() { h.siteTest(r.Key) }).FocusRing(false).Style(at(669, (height-22)/2, 29, 22), s.Radius(6), s.FocusVisible(s.Background(netSoft))).Children(func() {
								ui.Spinner().Style(s.Size(14), s.TextColor(tint))
								if !batch {
									ui.Box().Style(at(12, 8, 5, 5), s.Background(tint), s.Radius(1))
								}
							})
						} else {
							ui.ButtonBase().Label(tip).Tooltip(tip).OnClick(func() { copied.Set(false); selectRow(); h.siteTest(r.Key) }).Disabled(disabled).FocusRing(false).Style(at(671, (height-25)/2, 24, 24), s.Radius(6), s.TextColor(dual("#847d90", "#958fa7")), s.Disabled(s.Opacity(.36)), s.Hover(s.TextColor(tint)), s.Pressed(s.Scale(.91)), s.FocusVisible(s.Background(focusFill))).Children(func() { ui.Icon(testRetry).Style(s.Size(14), s.FontSize(14)) })
						}
					})
					ui.Box().Style(at(0, height-1, 717, 1), s.Background(func() s.Color {
						if row.Index()+1 >= len(rows.Get()) {
							return s.Transparent
						}
						return edge.Alpha(testDivider)
					}))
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
				ui.Box().Style(at(0, bodyHeight+66, 719, 40), s.Radius(8), s.Background(card), s.BorderWidth(1), s.BorderColor(edge)).Children(func() {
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
							x, w := []float32{12, 98, 421, 655}[i], []float32{76, 312, 225, 58}[i]
							ink := txt
							if i == 2 {
								ink = color
							}
							netCell(v[0], x, 1, w, 17, 500, dim)
							netCell(v[1], x, 18, w, 18, 620, ink)
						}
						break
					}
				})
			})
		})
	})
}
