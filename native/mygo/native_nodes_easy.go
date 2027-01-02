// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

var easyFold = ui.MustParseSVG([]byte(easyFoldSVG))
var easySearch = ui.MustParseSVG([]byte(easySearchSVG))
var easyAuto = ui.MustParseSVG([]byte(easyAutoSVG))

var easyCheck = ui.MustParseSVG([]byte(easyCheckSVG))
var easySwap = ui.MustParseSVG([]byte(easySwapSVG))
var easyStar = ui.MustParseSVG([]byte(easyStarSVG))
var easyRegion = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 18" fill="none" stroke="currentColor"><rect x=".5" y=".5" width="23" height="17" rx="2.2" stroke-width=".9" opacity=".38"/><circle cx="12" cy="9" r="4.6" stroke-width="1.2" opacity=".72"/><ellipse cx="12" cy="9" rx="2.1" ry="4.6" opacity=".65"/><path d="M7.6 9h8.8" opacity=".65"/></svg>`))

type easyPicker struct {
	h             *home
	opened        time.Time
	panel, search ui.Element
	filter        *ui.Signal[string]
	items         *ui.Memo[[]biz.ProxyNode]
	list          *ui.ListElement[biz.ProxyNode, string]
	rows          map[string]ui.Element
	pending       string
	focusPending  bool
}

func easyChoices(nodes []biz.ProxyNode, q string) []biz.ProxyNode {
	// The zero-name row represents the automatic strategy and never becomes a test target.
	out := make([]biz.ProxyNode, 0, len(nodes)+1)
	if len(nodes) > 0 && strings.Contains("自动节点", q) {
		out = append(out, biz.ProxyNode{})
	}
	for _, fav := range []bool{true, false} {
		for _, v := range nodes {
			if v.Favorite == fav && v.Name != "" && !biz.IsStrategyGroupName(v.Name) && (q == "" || strings.Contains(strings.ToLower(v.Name), q)) {
				out = append(out, v)
			}
		}
	}
	return out
}
func (p *easyPicker) close() {
	if p.panel.Valid() && !p.h.pro.Peek() && p.h.page.Peek() == 1 {
		p.h.openPage(0)
	}
}
func (p *easyPicker) locked() bool {
	return p.h.busy.Get() != "" || p.h.nodes.pending.Get() != "" || p.h.data.Get().NodeListUnavailable
}
func (p *easyPicker) testing() bool {
	n := &p.h.nodes
	n.revision.Get()
	return n.batch != "" || len(n.singles) > 0 || slices.ContainsFunc(p.h.data.Get().Nodes, func(v biz.ProxyNode) bool { return v.TestState == "testing" })
}
func (p *easyPicker) choose(v biz.ProxyNode) {
	if p.locked() || v.Name == "" && p.testing() {
		return
	}
	if v.Active && p.h.data.Peek().Strategy != "auto" {
		p.close()
		return
	}
	p.h.selectNodeThen(v.Name, p.close)
}

func (p *easyPicker) move(i int) {
	if i < 0 {
		p.focusPending = false
		p.search.Focus()
		return
	}
	items := p.items.Peek()
	if len(items) == 0 {
		return
	}
	i = min(i, len(items)-1)
	p.list.ScrollTo(i, 0)
	p.pending, p.focusPending = items[i].Name, true
	p.focusRow()
}
func (p *easyPicker) focusRow() {
	if p.focusPending {
		if el := p.rows[p.pending]; el.Valid() {
			p.focusPending = false
			el.Focus(ui.FocusOptions{PreventScroll: true})
		}
	}
}
func (p *easyPicker) nav(key ui.Key, index int) bool {
	switch key {
	case ui.KeyEscape:
		if p.filter.Peek() == "" {
			return false
		}
		p.filter.Set("")
		p.focusPending = false
		p.search.Focus()
	case ui.KeyDown, ui.KeyUp:
		if len(p.items.Peek()) == 0 {
			return false
		}
		if key == ui.KeyDown {
			p.move(index + 1)
		} else if index < 0 {
			p.move(len(p.items.Peek()) - 1)
		} else {
			p.move(index - 1)
		}
	default:
		return false
	}
	return true
}

func (h *home) easyNodes() {
	h.followDelays()
	p := &easyPicker{h: h, opened: ui.Current().Now(), filter: ui.NewSignal(""), rows: map[string]ui.Element{}}
	query := ui.NewMemo(func() string { return strings.ToLower(strings.TrimSpace(p.filter.Get())) })
	source := ui.NewMemoFunc(func() []biz.ProxyNode {
		d := h.data.Get()
		if d.NodeListUnavailable {
			return nil
		}
		return d.Nodes
	}, func(a, b []biz.ProxyNode) bool { return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0]) })
	p.items = ui.NewMemoFunc(func() []biz.ProxyNode { return easyChoices(source.Get(), query.Get()) }, slices.Equal[[]biz.ProxyNode])
	start := 0
	if h.data.Peek().Strategy != "auto" {
		start = max(0, slices.IndexFunc(p.items.Peek(), func(v biz.ProxyNode) bool { return v.Active })-easyAnchorRow)
	}
	ui.Box().Style(at(0, titleBarHeight, 380, 420-titleBarHeight)).OnClick(p.close)
	p.panel = surface(14, 107, 352, 298, 18).Style(pickerShadow.style()).Label("选择节点").OnKey(func(k ui.KeyEvent) bool { return k.Mods == 0 && p.nav(k.Key, -1) })
	p.panel.Children(func() {
		input := ui.TextInput(p.filter).Placeholder("搜索节点").OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != 0 {
				return false
			}
			if k.Key == ui.KeyEnter && query.Peek() != "" && len(p.items.Peek()) > 0 {
				p.choose(p.items.Peek()[0])
				return true
			}
			return p.nav(k.Key, -1)
		})
		n := &h.nodes
		targets := func() []biz.ProxyNode {
			v := p.items.Get()
			if len(v) > 0 && v[0].Name == "" {
				v = v[1:]
			}
			return v
		}
		caption := ui.NewMemo(func() string {
			if h.data.Get().Status != "running" {
				return "历史延迟"
			}
			n.revision.Get()
			if n.batch != "" {
				return fmt.Sprintf("停止 %d/%d", n.completed, n.total)
			}
			return fmt.Sprintf("测速 %d", len(targets()))
		})
		actionWidth := ui.NewMemo(func() float32 {
			if h.data.Get().Status != "running" {
				return 46
			}
			w := ui.ShapeText(caption.Get(), s.Of(desktopTypography(), s.FontSize(12), s.FontWeight(600), s.SingleLine(true)), 0).Width
			return min(152, max(80, w+18))
		})
		p.search = input.Label("搜索节点").AutoFocus(ui.FocusOptions{PreventScroll: true}).Style(at(9, 8, 212, 30), s.Width(func() float32 { return 292 - actionWidth.Get() }), desktopField(), s.FontSize(12), s.FontWeight(500), s.Padding(0, 27, 0, 30), s.Background(card), s.Radius(8), s.BorderWidth(1), s.BorderColor(strongLine), s.Focused(s.BorderColor(focusInk)))
		nodeSearchCancel(p.filter, p.search, func() float32 { return 9 + 292 - actionWidth.Get() - 29 }, 13)
		ui.Icon(easySearch).PassThrough(true).Style(at(18, 15, 16, 16), s.FontSize(16), s.TextColor(dim))

		ui.DynamicOn(func() bool { return h.data.Get().Status == "running" }, func(online bool) {
			if !online {
				ui.Row().Style(at(254, 8, 61-easyToolGap, 30), s.Justify(s.End), s.Align(s.Center)).Children(func() {
					label(caption.Peek(), 12, 500, dim)
				})
				return
			}
			button("测速", 228, 8, 80, 30, 8, true, func() { h.batchTest(targets()) }).Style(s.Left(func() float32 { return 308 - actionWidth.Get() }), s.Width(actionWidth.Get)).Disabled(func() bool {
				n.revision.Get()
				return n.batch == "" && (p.locked() || p.testing() || len(targets()) == 0)
			}).Children(func() { ui.Text(caption.Get).Style(s.FontSize(12), s.FontWeight(600)) })
		})
		ui.ButtonBase().Label("收起节点").OnClick(p.close).Style(at(315, 8, 28, 30), s.Radius(8), s.Hover(s.Background(fill)), s.FocusVisible(s.BorderColor(focusInk), s.BorderWidth(1))).Children(func() { ui.Icon(easyFold).Style(s.Size(18), s.FontSize(18), s.TextColor(softInk)) })
		p.list = ui.List(p.items.Get, func(v biz.ProxyNode) string { return "route:" + v.Name }, p.row).RowHeight(easyPitch).Overscan(easyOverscan)
		p.list.Label("节点列表").Style(at(6-1./64, 46, 338, easyPitch*easyVisible))
		overlayScroll(p.list.Element)
		ui.AfterFrame(p.focusRow)
		ui.Effect(func() {
			p.focusPending = false
			i := 0
			if query.Get() == "" {
				i = start
			}
			p.list.ScrollTo(i, s.Start)
		})
		ui.DynamicOn(func() bool { return len(p.items.Get()) == 0 }, func(empty bool) {
			if !empty {
				return
			}
			ui.Column().Style(at(6, 46, 338, easyPitch*easyVisible), s.Align(s.Center), s.Justify(s.Center), s.Gap(12)).Children(func() {
				ui.Text(func() string {
					d := h.data.Get()
					switch {
					case d.NodeListUnavailable:
						return "暂时无法读取节点"
					case query.Get() != "":
						return "没有匹配的节点"
					case d.Status != "running":
						return "连接后可加载节点"
					}
					return "请先更新订阅"
				}).Style(s.FontSize(12), s.TextColor(dim))
				ui.Show(func() bool { return query.Get() == "" || h.data.Get().NodeListUnavailable }, func() {
					ui.ButtonBase().Label("更新订阅").Disabled(func() bool { return h.busy.Get() != "" && h.busy.Get() != "updateSubscription" }).OnClick(func() {
						if h.busy.Peek() == "updateSubscription" {
							h.cancelOperation()
						} else {
							h.updateSubscription()
						}
					}).Style(s.Width(82), s.Height(30), s.Radius(8), s.BorderWidth(1), s.BorderColor(edge), s.Background(controlFill)).Children(func() {
						ui.Text(func() string {
							if h.busy.Get() == "updateSubscription" {
								return "取消更新"
							}
							return "更新订阅"
						}).Style(s.FontSize(12), s.TextColor(txt))
					})
				})
			})
		})
	})
}

// Only pointer clicks near the original capsule can be the second click
// of a double click. Keyboard activation is intentional, even mid-reveal.
func (p *easyPicker) activate(b ui.Element, run func()) {
	block := false
	b.OnPointer(func(e ui.PointerEvent) {
		block = false
		if e.Kind == ui.PointerRelease && e.Button == 0 && ui.Current().Now().Sub(p.opened) < easyGuardMS*time.Millisecond {
			r := p.panel.Bounds()
			dy := e.Window.Y - (r.Y + r.H - easyGuardOffset)
			block = dy > -easyGuardRadius && dy < easyGuardRadius
		}
	}).OnKey(func(k ui.KeyEvent) bool { block = false; return false }).OnClick(func() {
		if block {
			block = false
			p.close()
			return
		}
		run()
	})
}
func (p *easyPicker) row(v biz.ProxyNode, row ui.ListRow) {
	h := p.h
	n := &h.nodes
	auto := v.Name == ""
	selected := func() bool {
		if h.data.Get().Strategy == "auto" {
			return auto
		}
		return v.Active
	}
	title, flag := petRoute(v.Name)
	name := v.Name
	width, gap := float32(252), float32(flagGap)
	if auto {
		name, title, flag, width, gap = "自动节点", "自动节点", easyAuto, 332, 9
	}
	var pick, delay ui.Element
	key := func(k ui.KeyEvent) bool {
		if k.Mods != 0 {
			return false
		}
		switch k.Key {
		case ui.KeyLeft:
			pick.Focus()
		case ui.KeyRight:
			if !auto {
				delay.Focus()
			}
		default:
			return p.nav(k.Key, row.Index())
		}
		return true
	}
	ui.Box().Style(at(0, 0, 338, easyPitch), s.Radius(10), s.BorderWidth(1), s.BorderColor(func() s.Color {
		if selected() {
			return activeNodeEdge
		}
		return s.Transparent
	}), s.Background(func() s.Color {
		if selected() {
			return activeNodeFill
		}
		return s.Transparent
	}), s.Hover(s.Background(nodeHover))).Children(func() {
		pick = ui.ButtonBase().Label(name).OnKey(key).Checked(selected).FocusRing(false).Style(at(-1, -1, width, easyPitch), s.Padding(0, 8, 0, 10), s.Gap(gap), s.Justify(s.Start), s.Radius(10), s.FocusVisible(s.BorderWidth(1), s.BorderColor(focusInk)))
		p.rows[v.Name] = pick
		ui.OnCleanup(func() {
			if p.rows[v.Name] == pick {
				delete(p.rows, v.Name)
			}
		})
		p.activate(pick, func() { p.choose(v) })
		pick.Children(func() {
			if auto {
				ui.Icon(flag).Style(s.Size(16), s.MarginBottom(1./32.), s.FontSize(16), s.TextColor(tint))
			} else if flag != nil {
				smallNodeFlag(flag).Style(s.MarginBottom(1. / 32.))
			} else {
				ui.Icon(easyRegion).Style(s.Size(16, 12), s.FontSize(16), s.NoShrink(true), s.TextColor(dim))
			}
			ui.Text(title).Tooltip(name).Style(s.FontSize(13), s.LineHeight(16./13.), s.FontWeight(func() s.Weight {
				if selected() {
					return 600
				}
				return 500
			}), s.TextColor(txt), s.MaxLines(1), s.Ellipsis("…"), s.MinWidth(0))
			if v.Favorite {
				adjust := directWriteAt1x(-.25)
				ui.Icon(easyStar).Style(s.Size(13), s.MarginLeft(func() float32 { return -1 + adjust() }), s.FontSize(13), s.TextColor(netWarning), s.NoShrink(true))
			}
			ui.Show(func() bool { return selected() || !auto && n.pending.Get() == v.Name }, func() {
				ui.Box().Style(s.Grow(1))
				ui.Show(func() bool { return selected() && (auto || n.pending.Get() != v.Name) }, func() {
					ui.Icon(easyCheck).Style(s.Size(14), s.MarginBottom(1./32.), s.MarginRight(-2), s.FontSize(14), s.TextColor(tint), s.NoShrink(true))
				})
				ui.Text(func() string {
					d := h.data.Get()
					if !auto && n.pending.Get() == v.Name {
						return "切换中"
					}
					if d.Status != "running" || d.Mode == "direct" {
						return "预选"
					}
					return "当前"
				}).Style(s.FontSize(12), s.LineHeight(16./12.), s.FontWeight(600), s.MarginBottom(1), s.TextColor(tint), s.NoShrink(true))
			})
		})
		if auto {
			return
		}
		result := func() biz.ProxyNode { n.revision.Get(); return n.result(v) }
		reading := func() string {
			a := result()
			switch a.TestState {
			case "testing":
				if n.batch != "" {
					return "测试中"
				}
				return "取消"
			case "failed":
				return "不可用"
			}
			if a.Delay > 0 {
				mark := ""
				if a.Unstable {
					mark = "~"
				}
				return fmt.Sprintf("%s%dms", mark, a.Delay)
			}
			if h.data.Get().Status != "running" {
				return "未测"
			}
			return "延迟"
		}
		delay = ui.ButtonBase().Label("测速 "+name).OnKey(key).Tooltip(func() string {
			a := result()
			if h.data.Get().Status != "running" {
				if a.Delay <= 0 && a.TestState != "failed" {
					return "连接后可测速"
				}
				label := "历史延迟 " + reading()
				if stamp, err := time.Parse(time.RFC3339, a.DelayCheckedAt); err == nil {
					label += stamp.Local().Format(" 01/02 15:04")
				}
				return label
			}
			if a.TestState == "testing" {
				if n.batch != "" {
					return "正在测速"
				}
				return "取消测速"
			}
			if a.Delay > 0 && a.Unstable && a.TestState != "failed" {
				return "部分测速源超时，线路可能抖动，点击重测"
			}
			return "测试延迟"
		}).Disabled(func() bool {
			return h.data.Get().Status != "running" || result().TestState != "testing" && p.locked() || n.batch != ""
		}).Style(at(331-easyDelayWidth, (33-easyDelayHeight)/2, easyDelayWidth, easyDelayHeight), s.Disabled(s.Opacity(1)), s.Radius(8), s.Gap(4), s.Hover(s.Background(fill)), s.FocusVisible(s.BorderWidth(1), s.BorderColor(focusInk)))
		p.activate(delay, func() { h.delayTest(name) })
		delay.Children(func() {
			ui.Show(func() bool { return h.data.Get().Status == "running" && result().TestState != "testing" }, func() { ui.Icon(easySwap).Style(s.Size(13), s.FontSize(13), s.TextColor(softInk)) })
			ui.Text(reading).Style(s.FontSize(12), s.FontWeight(500), s.LineHeight(1), s.MarginBottom(1), s.TextColor(func() s.Color {
				a := result()
				switch {
				case h.data.Get().Status != "running":
					return dim
				case a.TestState == "failed" || a.Delay > 260 && !a.Unstable:
					return netBad
				case a.Delay > 120 || a.Unstable:
					return netWarning
				case a.Delay > 0:
					return netGood
				}
				return softInk
			}))
		})
	})
}
