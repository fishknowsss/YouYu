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
func (r probeRow) duration() string {
	if ms := r.Timings.TotalMs; ms != nil && *ms > 0 {
		return fmt.Sprint(*ms, " ms")
	}
	return "—"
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
	return "—", dim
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
		textAt("测试", 1, 0, 47, 29, 16, 680, txt)
		if running {
			netCell("当前线路", 49, 0, 59, 29, 530, dim)
			netRoute(line[1], 111, 0, 187, 29, 620, txt)
		} else {
			netCell("开启代理后可测各站点连通状态", 52, 0, 325, 29, 500, dim)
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
		netButton(title, 546, 0, 85, 29, false, sum.tested == 0, func() {
			h.copyText(p.summaryText(h.data.Peek()))
			copied.Set(true)
			ui.Current().After(1800*time.Millisecond, func() { copied.Set(false) })
		})
		netButton(caption, 638, 0, 81, 29, true, !running || batch == nil && len(p.runs) > 0 || batch != nil && batch.stopping, func() { copied.Set(false); h.siteTest("") }).Tooltip(fmt.Sprintf("测试全部 %d 个站点", len(probeCatalog())))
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
		b := button(title, 424, 0, 115, 29, 8, false, func() { h.nodeBandwidth("") }).Disabled(disabled).Tooltip(tip)
		b.Style(s.Gap(5)).Children(func() {
			if p.bandwidth != nil {
				ui.Spinner().Style(s.Size(13), s.TextColor(tint))
			}
			ui.Text(func() string { return h.bandwidthLabel("") }).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(txt))
		})
	})
	surface(0, 36, 719, 479, 15).Children(func() {
		ui.Box().Style(at(10, 8, 438, 30), s.Background(inset), s.Radius(8))
		ui.Dynamic(func() {
			p.sitesChanged.Get()
			_, sum := p.probes(0)
			avg := "—"
			if sum.average > 0 {
				avg = fmt.Sprint(sum.average, " ms")
			}
			values := []string{fmt.Sprint(sum.available), fmt.Sprint(sum.blocked), fmt.Sprint(sum.timeout), fmt.Sprint(sum.failed), fmt.Sprint(sum.ips), avg}
			for i, title := range []string{"可用", "受限", "超时", "失败", "出口", "平均"} {
				x := float32(20 + i*65)
				col := txt
				if i == 0 {
					col = netGood
				} else if i < 4 {
					col = netBad
				}
				netCell(title, x, 8, 28, 30, 520, dim)
				netCell(values[i], x+31, 8, 68, 30, 670, col)
				if i < 5 {
					ui.Box().Style(at(x+54, 16, 1, 14), s.Background(edge))
				}
			}
		})
		netTabs(456, 8, 251, 30, []string{"全部", "AI", "专项", "国际", "异常"}, filter.Get, filter.Set, false)
		ui.Box().Style(at(1, 45, 715, 26), s.Background(inset))
		for i, name := range []string{"网站", "类型", "状态", "出口 IP", "归属地", "耗时", "策略链"} {
			netCell(name, []float32{14, 141, 198, 267, 401, 467, 535}[i], 45, 86, 26, 610, dim)
		}
		netLineAt(1, 44, 715)
		netLineAt(1, 71, 715)
		ui.DynamicOn(filter.Get, func(f int) {
			height := float32(32)
			if f == 0 {
				height = 354 / float32(len(probeCatalog()))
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
			ui.List(rows.Get, func(r probeRow) string { return r.Key }, func(r probeRow, _ ui.ListRow) {
				selectRow := func() { active.Set(r.Key) }
				ui.Box().Style(s.Width(s.Fill), s.Height(height)).Children(func() {
					ui.ButtonBase().Label("查看 "+r.Name).FocusRing(false).Role(ui.RoleRadio).Checked(func() bool { return selected.Get() == r.Key }).OnClick(selectRow).Style(at(6, 0, 665, height), s.Background(func() s.Color {
						if selected.Get() == r.Key {
							return netSoft
						}
						return s.Transparent
					}), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Radius(5), s.Hover(s.Background(fill)), s.FocusVisible(s.BorderColor(tint))).Children(func() {
						color := netBlue
						cat := "国际"
						switch r.Category {
						case "ai":
							cat = "AI"
							color = tint
						case "special":
							cat = "专项"
							color = netWarning
						case "domestic":
							cat = "国内"
							color = netGood
						}
						netCell(r.Name, 7, 0, 117, height-2, 640, txt)
						netCell(cat, 134, 0, 47, height-2, 600, color)
						status, col := r.status()
						netCell(status, 191, 0, 64, height-2, 620, col)
						netCell(netDisplay(r.IP), 260, 0, 127, height-2, 540, dim)
						netCell(netDisplay(r.Region), 394, 0, 60, height-2, 520, dim)
						netCell(r.duration(), 460, 0, 61, height-2, 540, dim)
						netRoute(netDisplay(strings.Join(r.Chains, " / ")), 528, 0, 133, height-2, 520, dim)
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
							ui.ButtonBase().Label(tip).Tooltip(tip).Disabled(disabled).OnClick(func() { h.siteTest(r.Key) }).FocusRing(false).Style(at(676, (height-22)/2, 29, 22), s.Radius(6), s.FocusVisible(s.Background(netSoft))).Children(func() {
								ui.Spinner().Style(s.Size(14), s.TextColor(tint))
								if !batch {
									ui.Box().Style(at(12, 8, 5, 5), s.Background(tint), s.Radius(1))
								}
							})
						} else {
							netIconButton(4, tip, tip, 679, (height-22)/2, 22, tint, func() { copied.Set(false); selectRow(); h.siteTest(r.Key) }).Disabled(disabled)
						}
					})
					netLineAt(13, height-1, 690)
				})
			}).RowHeight(height).Label("网站分流测试").Style(at(0, 72, 716, 355))
			ui.Dynamic(func() {
				if len(rows.Get()) == 0 {
					title := "该分类下暂无站点"
					if f == 4 {
						title = "当前没有受限或失败站点"
					}
					netEmpty(0, 72, 715, 354, title, "", "", nil)
				}
				ui.Box().Style(at(10, 431, 697, 40), s.Radius(8), s.Background(inset), s.BorderWidth(1), s.BorderColor(edge)).Children(func() {
					for _, r := range rows.Get() {
						if r.Key != selected.Get() {
							continue
						}
						status := "—"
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
						for i, v := range [][2]string{{"选中", r.Name}, {"地址", cmp.Or(r.FinalURL, r.URL)}, {what, netDisplay(cmp.Or(r.Error, rule))}, {"HTTP", status}} {
							x, w := []float32{10, 119, 395, 626}[i], []float32{98, 265, 222, 58}[i]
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
