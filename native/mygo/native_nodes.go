// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"cmp"
	"crypto/rand"
	"fmt"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

type nativeNodes struct {
	prefs         biz.NodeViewPreferences
	regions       map[string]string
	names         map[string]string
	regionVersion *ui.Signal[int]

	group                   *ui.Signal[string]
	favorites, sorted, grid *ui.Signal[bool]
	pending                 *ui.Signal[string]
	delays                  map[string]biz.NodeDelayResult
	singles                 map[string]string
	total, completed        int
	epoch                   uint64
	active, batch           string
	revision                *ui.Signal[int]
}

func (n *nativeNodes) changed() { n.revision.Set(n.revision.Peek() + 1) }
func (h *home) nodeProgress(p biz.NodeTestProgress) {
	n := &h.nodes
	if p.RequestID == "" || p.RequestID != n.batch || n.epoch != h.data.Peek().TestEpoch {
		return
	}
	for _, c := range p.Changes {
		if old := n.delays[c.Name].TestState; old != "tested" && old != "failed" && (c.TestState == "tested" || c.TestState == "failed") {
			n.completed++
		}
		n.delays[c.Name] = biz.NodeDelayResult{Name: c.Name, TestState: c.TestState, Delay: c.Delay, Unstable: c.Unstable}
	}
	n.changed()
}
func (h *home) followDelays() {
	n := &h.nodes
	if n.group == nil {
		if h.win.Load() != nil {
			n.prefs = biz.LoadNodeViewPreferences(dataDir)
		}
		n.group = ui.NewSignal("")
		n.regionVersion = ui.NewSignal(0)
		n.favorites = ui.NewSignal(false)
		n.sorted = ui.NewSignal(n.prefs.SortByDelay)
		n.grid = ui.NewSignal(n.prefs.Grid)
		n.pending = ui.NewSignal("")
		n.revision = ui.NewSignal(0)
	}
	type scope struct {
		visible, running bool
		epoch            uint64
		source           string
	}
	ui.DynamicOn(func() scope {
		d := h.data.Get()
		return scope{h.visible.Get(), d.Status == "running", d.TestEpoch, d.ActiveSubscriptionID}
	}, func(v scope) {
		if n.active != v.source {
			n.active = v.source
			stored := n.prefs.Filters[v.source]
			n.group.Set(stored.Region)
			n.favorites.Set(stored.Favorites)
			h.filter.Set("")
		}
		if n.epoch != v.epoch || n.delays == nil || !v.running {
			n.epoch = v.epoch
			n.batch = ""
			n.delays = map[string]biz.NodeDelayResult{}
			n.singles = map[string]string{}
			n.changed()
		}
		if !v.running || !v.visible {
			return
		}
		c := ui.Current()
		alive := true
		var cancel func()
		var load func()
		load = func() {
			seq := n.revision.Peek()
			h.request("getTestSession", func(value any, err error) {
				if !alive || n.epoch != v.epoch {
					return
				}
				state, ok := value.(biz.TestSession)
				if !ok || err != nil || state.TestEpoch != v.epoch {
					return
				}
				if seq == n.revision.Peek() {
					n.batch = ""
					clear(n.singles)
					clear(n.delays)
					for _, t := range state.Running {
						if t.Target == "" {
							n.batch = t.RequestID
							n.total = len(t.Targets)
							if n.total == 0 {
								n.total = len(h.data.Peek().Nodes)
							}
							n.completed = len(state.Delays)
						} else {
							n.singles[t.Target] = t.RequestID
						}
					}
					for _, d := range state.Delays {
						n.delays[d.Name] = d
					}
					n.changed()
				}
				if len(state.Running) > 0 {
					cancel = c.After(time.Second, load)
				}
			}, "delays")
		}
		cancel = c.After(0, load)
		ui.OnCleanup(func() { alive = false; cancel() })
	})
}
func (h *home) delayTest(name string) {
	n := &h.nodes
	if h.data.Peek().Status != "running" {
		h.notify("连接后可测速")
		return
	}
	if id := n.singles[name]; id != "" {
		h.call("cancelOperation", id)
		return
	}
	if n.batch != "" {
		h.notify("批量测速中")
		return
	}
	id := rand.Text()
	n.singles[name] = id
	n.changed()
	h.request("testNode", func(v any, err error) {
		if n.singles[name] != id {
			return
		}
		delete(n.singles, name)
		if r, ok := v.(biz.NodeDelayResult); ok && err == nil {
			n.delays[name] = r
		} else if err != nil {
			h.notify(err.Error())
		}
		n.changed()
	}, name, biz.OperationRequest{RequestID: id})
}
func (h *home) batchTest(nodes []biz.ProxyNode) {
	n := &h.nodes
	if n.batch != "" {
		h.call("cancelNodeTests")
		return
	}
	if len(n.singles) > 0 {
		h.notify("请等待单节点测速完成")
		return
	}
	if len(nodes) == 0 {
		h.notify("没有匹配的节点")
		return
	}
	if h.data.Peek().Status != "running" {
		h.notify("连接后可测速")
		return
	}
	id := rand.Text()
	n.batch = id
	n.total, n.completed = len(nodes), 0
	clear(n.delays)
	n.changed()
	args := []any{biz.OperationRequest{RequestID: id}}
	if len(nodes) < len(h.data.Peek().Nodes) {
		targets := make([]string, len(nodes))
		for i, item := range nodes {
			targets[i] = item.Name
		}
		args = append(args, targets)
	}
	h.request("testAllNodes", func(v any, err error) {
		if n.batch != id {
			return
		}
		n.batch = ""
		clear(n.delays)
		if err != nil {
			h.notify(err.Error())
		}
		n.changed()
	}, args...)
}
func (h *home) chooseNode(name string) {
	n := &h.nodes
	if n.pending.Peek() != "" || h.busy.Peek() != "" {
		return
	}
	method, target := "selectNode", name
	if name == "" {
		method, target = "selectStrategy", "auto"
		if h.data.Peek().Status == "running" {
			method = "selectBestAutoNode"
		}
	}
	n.pending.Set(target)
	done := func(_ any, err error) {
		n.pending.Set("")
		if err != nil {
			h.notify(err.Error())
			return
		}
		if !h.pro.Peek() && h.page.Peek() == 1 {
			h.openPage(0)
		}
	}
	if method == "selectBestAutoNode" {
		h.operation(method, done)
	} else {
		h.request(method, done, target)
	}
}
func (h *home) pickSource() {
	profiles, current := subscriptionProfiles(h.data.Peek())
	if len(profiles) == 0 {
		h.editSubscription("")
		return
	}
	h.modal("选择订阅", 318, 276, func() {
		ui.List(func() []biz.SubscriptionProfile { return profiles }, func(p biz.SubscriptionProfile) string { return p.ID }, func(p biz.SubscriptionProfile, _ ui.ListRow) {
			button(p.Name, 3, 2, 309, 36, 8, p.ID == current, func() {
				h.dismiss()
				if p.ID != current {
					h.operation("selectSubscriptionProfile", nil, p.ID)
				}
			}).Children(func() { ui.Text(p.Name).Style(s.MaxLines(1), s.Ellipsis("…"), s.FontSize(13)) })
		}).RowHeight(40).Label("订阅列表").Style(at(0, 0, 318, 222))
		action("添加订阅", 6, 234, 110, 34, 8, false, func() { h.dismiss(); h.editSubscription("") })
		action("订阅管理", 186, 234, 120, 34, 8, true, func() { h.dismiss(); h.settingsTab("subscription"); h.openPro(6) })
	})
}
func (h *home) regionPicker(nodes []biz.ProxyNode) {
	n := &h.nodes
	counts := map[string]int{}
	for _, node := range nodes {
		counts[n.regions[node.Name]]++
	}
	groups := []biz.RegionGroup{{Label: "全部地区"}}
	for _, g := range biz.RegionGroups() {
		if counts[g.Key] > 0 {
			groups = append(groups, g)
		}
	}
	h.modal("按地区筛选", 310, 276, func() {
		ui.List(func() []biz.RegionGroup { return groups }, func(g biz.RegionGroup) string { return "group:" + g.Key }, func(g biz.RegionGroup, _ ui.ListRow) {
			count := counts[g.Key]
			if g.Key == "" {
				count = len(nodes)
			}
			action(fmt.Sprintf("%s   %d", g.Label, count), 4, 2, 296, 33, 8, g.Key == n.group.Peek(), func() { n.group.Set(g.Key); h.dismiss() })
		}).RowHeight(37).Label("节点地区").Style(at(0, 0, 310, 276))
	})
}
func (n *nativeNodes) result(node biz.ProxyNode) biz.ProxyNode {
	if v, ok := n.delays[node.Name]; ok {
		node.Delay, node.TestState, node.Unstable = v.Delay, v.TestState, v.Unstable
	}
	if n.singles[node.Name] != "" {
		node.TestState = "testing"
	}
	return node
}
func (n *nativeNodes) filter(nodes []biz.ProxyNode, q string) []biz.ProxyNode {
	group, star, sort := n.group.Get(), n.favorites.Get(), n.sorted.Get()
	q = strings.TrimSpace(strings.ToLower(q))
	if group != "" {
		n.regionVersion.Get()
	}
	visible := make([]biz.ProxyNode, 0, len(nodes))
	for _, node := range nodes {
		if star && !node.Favorite || q != "" && !strings.Contains(n.names[node.Name], q) || group != "" && n.regions[node.Name] != group || biz.IsStrategyGroupName(node.Name) {
			continue
		}
		visible = append(visible, node)
	}
	if sort {
		n.revision.Get()
		if n.batch != "" {
			return visible
		}
		score := func(node biz.ProxyNode) int {
			node = n.result(node)
			if node.TestState == "failed" {
				return 1 << 30
			}
			if node.Delay <= 0 && node.TestState != "tested" {
				return 1 << 29
			}
			return node.Delay
		}
		slices.SortStableFunc(visible, func(a, b biz.ProxyNode) int { return cmp.Compare(score(a), score(b)) })
	}
	return visible
}

type nodeRow struct{ left, right biz.ProxyNode }

func (h *home) nodeIndex(raw *ui.Memo[[]biz.ProxyNode]) {
	n := &h.nodes
	ui.Effect(func() {
		nodes := raw.Get()
		names := make(map[string]string, len(nodes))
		for _, item := range nodes {
			names[item.Name] = strings.ToLower(item.Name)
		}
		n.names = names
		old := n.regions
		alive := true
		ui.OnCleanup(func() { alive = false })
		index := func() map[string]string {
			m := make(map[string]string, len(nodes))
			for _, item := range nodes {
				group, ok := old[item.Name]
				if !ok {
					group = biz.MatchNodeRegion(item.Name).Group
				}
				m[item.Name] = group
			}
			return m
		}
		publish := func(m map[string]string) {
			if alive {
				n.regions = m
				n.regionVersion.Set(n.regionVersion.Peek() + 1)
			}
		}
		if len(nodes) <= 128 || h.win.Load() == nil {
			publish(index())
			return
		}
		go func() { m := index(); h.post(func() { publish(m) }) }()
	})
	ui.Effect(func() {
		state := biz.NodeViewFilter{Region: n.group.Get(), Favorites: n.favorites.Get()}
		sorted, grid := n.sorted.Get(), n.grid.Get()
		if h.win.Load() == nil || sorted == n.prefs.SortByDelay && grid == n.prefs.Grid && state == n.prefs.Filters[n.active] {
			return
		}
		n.prefs.SortByDelay, n.prefs.Grid = sorted, grid
		if state == (biz.NodeViewFilter{}) {
			delete(n.prefs.Filters, n.active)
		} else {
			n.prefs.Filters[n.active] = state
		}
		if err := n.prefs.Save(dataDir); err != nil {
			h.notify("未能保存节点显示偏好")
		}
	})
}
func (h *home) nodeList(pro bool) {
	h.followDelays()
	h.followBandwidth()
	n := &h.nodes
	raw := ui.NewMemoFunc(func() []biz.ProxyNode { return h.data.Get().Nodes }, func(a, b []biz.ProxyNode) bool { return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0]) })
	h.nodeIndex(raw)
	filtered := ui.NewMemoFunc(func() []biz.ProxyNode { return n.filter(raw.Get(), h.filter.Get()) }, slices.Equal[[]biz.ProxyNode])
	reset := func() { n.group.Set(""); n.favorites.Set(false); h.filter.Set("") }
	search := func(x, y, w float32) {
		ui.TextInput(h.filter).Placeholder("筛选节点").OnSubmit(func() {
			if a := filtered.Get(); len(a) == 1 {
				h.chooseNode(a[0].Name)
			}
		}).Label("搜索节点").Style(at(x, y, w, 32), s.FontSize(13), s.Padding(0, 9), s.Background(card), s.Radius(8), s.BorderWidth(1), s.BorderColor(edge), s.Focused(s.BorderColor(tint)))
	}
	batch := func(x, y, w float32) {
		ui.DynamicOn(func() string {
			n.revision.Get()
			if n.batch != "" {
				return "停止测速"
			}
			count := len(filtered.Get())
			if !pro {
				return "批量测速"
			}
			if count < len(raw.Get()) {
				return fmt.Sprintf("筛选测速 %d", count)
			}
			return fmt.Sprintf("全部测速 %d", count)
		}, func(title string) {
			if title == "停止测速" {
				button(title, x, y, w, 32, 8, false, func() { h.batchTest(nil) }).Children(func() {
					ui.Text(func() string { n.revision.Get(); return fmt.Sprintf("停止 %d/%d", n.completed, n.total) }).Style(s.FontSize(12), s.TextColor(txt))
				})
			} else {
				action(title, x, y, w, 32, 8, true, func() { h.batchTest(filtered.Get()) })
			}
		})
	}
	var locate func()
	x, y, width, height := float32(0), float32(44), float32(719), float32(471)
	if pro {
		ui.ButtonBase().Label("定位当前").Tooltip("定位当前节点").OnClick(func() {
			reset()
			ui.AfterFrame(func() {
				if locate != nil {
					locate()
				}
			})
		}).Style(at(0, 0, 191, 32), s.Justify(s.Start), s.Gap(5), s.Radius(7), s.Hover(s.Background(fill))).Children(func() {
			ui.Text(func() string {
				if h.data.Get().Status == "running" {
					return "当前出口"
				}
				return "下次连接"
			}).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(dim), s.NoShrink(true))
			ui.DynamicOn(func() string { return nodeName(h.data.Get()) }, func(name string) {
				title, flag := petRoute(name)
				if flag != nil {
					petMenuFlag(flag)
				}
				ui.Text(title).Style(s.MinWidth(0), s.FontSize(13), s.FontWeight(650), s.TextColor(txt), s.MaxLines(1), s.Ellipsis("…"))
			})
		})
		search(198, 0, 115)
		settingsSegments("排序", []string{"默认", "按延迟"}, func() int {
			if n.sorted.Get() {
				return 1
			}
			return 0
		}, func(i int) { n.sorted.Set(i == 1) }, 319, 0, 110, 32, false)
		settingsSegments("布局", []string{"列表", "网格"}, func() int {
			if n.grid.Get() {
				return 1
			}
			return 0
		}, func(i int) { n.grid.Set(i == 1) }, 435, 0, 76, 32, false)
		batch(517, 0, 112)
		ui.DynamicOn(func() bool { return h.busy.Get() == "updateSubscription" }, func(pending bool) {
			if pending {
				action("取消更新", 635, 0, 84, 32, 8, false, h.cancelOperation)
			} else {
				action("更新订阅", 635, 0, 84, 32, 8, false, h.updateSubscription)
			}
		})
	} else {
		x, y, width, height = 18, 87, 344, 314
		textAt("选择节点", 24, 54, 170, 24, 16, 650, txt)
	}
	surface(x, y, width, height, 15).Children(func() {
		listTop, rowHeight := float32(48), float32(62)
		if pro {
			ui.Dynamic(func() {
				n.regionVersion.Get()
				group, star := n.group.Get(), n.favorites.Get()
				action("全部", 11, 11, 54, 30, 8, group == "" && !star, reset)
				action("已收藏", 70, 11, 59, 30, 8, star, func() { n.favorites.Set(!star) })
				counts := map[string]int{}
				for _, v := range n.regions {
					counts[v]++
				}
				groups := []biz.RegionGroup{}
				for _, g := range biz.RegionGroups() {
					if counts[g.Key] > 0 {
						groups = append(groups, g)
					}
				}
				for i, g := range groups {
					x := float32(134 + i*62)
					if i == 5 && len(groups) > 6 {
						action("更多", x, 11, 58, 30, 8, false, func() { h.regionPicker(raw.Get()) })
						break
					}
					action(g.Label, x, 11, 58, 30, 8, g.Key == group, func() { n.group.Set(g.Key) })
				}
			})
			ui.DynamicOn(func() bool { return len(raw.Get()) != len(filtered.Get()) }, func(narrow bool) {
				if narrow {
					action("全部测速", 516, 11, 90, 30, 8, false, func() { h.batchTest(raw.Get()) })
				} else {
					action("切换订阅", 516, 11, 90, 30, 8, false, h.pickSource)
				}
			})
		} else {
			listTop, rowHeight = 92, 46
			search(12, 12, 154)
			action("订阅", 173, 12, 55, 32, 8, false, h.pickSource)
			batch(width-102, 12, 88)
			ui.DynamicOn(n.favorites.Get, func(star bool) { action("收藏", 12, 53, 59, 29, 8, star, func() { n.favorites.Set(!star) }) })
			ui.DynamicOn(n.group.Get, func(group string) {
				title := "地区"
				for _, g := range biz.RegionGroups() {
					if g.Key == group {
						title = g.Label
					}
				}
				action(title, 78, 53, 72, 29, 8, group != "", func() { h.regionPicker(raw.Get()) })
			})
			ui.DynamicOn(n.sorted.Get, func(sorted bool) { action("延迟", 157, 53, 66, 29, 8, sorted, func() { n.sorted.Set(!sorted) }) })
		}
		ui.DynamicOn(func() bool { return h.data.Get().Strategy == "auto" }, func(auto bool) {
			action("自动节点", width-102, listTop-37, 88, 30, 8, auto, func() { h.chooseNode("") })
		})
		ui.DynamicOn(func() bool { return pro && n.grid.Get() }, func(grid bool) {
			step := 1
			if grid {
				step = 2
			}
			rows := func() []nodeRow {
				items := filtered.Get()
				out := make([]nodeRow, (len(items)+step-1)/step)
				for i := range out {
					j := i * step
					out[i].left = items[j]
					if grid && j+1 < len(items) {
						out[i].right = items[j+1]
					}
				}
				return out
			}
			list := ui.List(rows, func(row nodeRow) string { return row.left.Name }, func(row nodeRow, _ ui.ListRow) {
				w := width - 26
				if grid {
					w = (w - 7) / 2
				}
				h.nodeCell(row.left, 0, w, rowHeight, pro && !grid)
				if row.right.Name != "" {
					h.nodeCell(row.right, w+7, w, rowHeight, false)
				}
			}).RowHeight(rowHeight).Overscan(3).OnActivate(func(row nodeRow) { h.chooseNode(row.left.Name) })
			list.Label("节点列表").Style(at(11, listTop, width-18, height-listTop-10))
			locate = func() {
				for i, item := range filtered.Get() {
					if item.Active || item.Name == h.data.Peek().CurrentNode {
						list.ScrollTo(i/step, s.Center)
						return
					}
				}
			}
			ui.AfterFrame(locate)
		})
		ui.DynamicOn(func() bool { return len(filtered.Get()) == 0 }, func(empty bool) {
			if !empty {
				return
			}
			if len(raw.Get()) == 0 {
				if hasNativeSource(h.data.Peek()) {
					action("更新订阅", width/2-60, 150, 120, 34, 8, true, h.updateSubscription)
				} else {
					action("添加订阅", width/2-60, 150, 120, 34, 8, true, func() { h.editSubscription("") })
				}
			} else {
				action("清除筛选", width/2-60, 150, 120, 34, 8, false, reset)
			}
		})
	})
}
func (h *home) nodeCell(node biz.ProxyNode, x, w, height float32, wide bool) {
	n := &h.nodes
	name, flag := petRoute(node.Name)
	controls := float32(80)
	if wide {
		controls = 184
	}
	bg, bd := card, edge
	if node.Active {
		bg = dual("#f5f1fa", "#3a2e49")
		bd = dual("#cbbbe6", "#8669a5")
	}
	ht := height - 8
	ui.Box().Style(at(x, 3, w, ht), s.Background(bg), s.BorderColor(bd), s.BorderWidth(1), s.Radius(9), s.Shadow(shadow)).Children(func() {
		ui.ButtonBase().Label(node.Name).Tooltip(node.Name).OnClick(func() { h.chooseNode(node.Name) }).Style(at(35, 0, w-controls-40, ht-2), s.Padding(0, 4), s.Gap(6), s.Radius(8), s.Justify(s.Start), s.Hover(s.Background(fill)), s.FocusVisible(s.BorderWidth(1), s.BorderColor(tint))).Children(func() {
			if flag != nil {
				petMenuFlag(flag)
			}
			ui.Text(name).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(txt), s.MaxLines(1), s.Ellipsis("…"), s.MinWidth(0))
			if node.Active {
				ui.Row().Style(s.Width(38), s.Height(19), s.NoShrink(true), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.Background(tint)).Children(func() { label("当前", 12, 550, on) })
			}
			ui.Text(func() string {
				if n.pending.Get() == node.Name {
					return "切换中"
				}
				return ""
			}).Style(s.FontSize(12), s.TextColor(dim))
		})
		star := "☆"
		ink := dim
		if node.Favorite {
			star = "★"
			ink = dual("#9c6506", "#efd36f")
		}
		ui.ButtonBase().Label("收藏 "+node.Name).OnClick(func() { h.call("toggleFavoriteNode", node.Name) }).Style(at(4, (ht-32)/2, 31, 30), s.Radius(8), s.Hover(s.Background(fill))).Children(func() { label(star, 16, 600, ink) })
		y := (ht - 34) / 2
		ui.Box().Style(at(w-controls, y, controls-10, 32), s.Background(inset), s.Radius(8))
		ui.ButtonBase().Label("测速 "+node.Name).OnClick(func() { h.delayTest(node.Name) }).Style(at(w-controls, y, 72, 32), s.Radius(8), s.Hover(s.Background(fill))).Children(func() {
			ui.Text(func() string {
				n.revision.Get()
				v := n.result(node)
				switch v.TestState {
				case "testing":
					return "测速中"
				case "failed":
					return "超时"
				}
				if v.TestState == "tested" || v.Delay > 0 {
					mark := ""
					if v.Unstable {
						mark = "~"
					}
					return fmt.Sprintf("%s%d ms", mark, v.Delay)
				}
				return "测速"
			}).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(func() s.Color {
				n.revision.Get()
				v := n.result(node)
				if v.TestState == "failed" {
					return settingsDanger
				}
				if v.Delay > 150 {
					return dual("#875c0c", "#f0c377")
				}
				if v.Delay > 0 {
					return dual("#157453", "#68d5ab")
				}
				return dim
			}))
		})
		if wide {
			ui.Box().Style(at(w-110, y+8, 1, 16), s.Background(edge))
			ui.ButtonBase().Label("带宽 "+node.Name).OnClick(func() { h.nodeBandwidth(node.Name) }).Disabled(func() bool { _, _, disabled := h.bandwidthView(node.Name); return disabled }).Style(at(w-108, y, 98, 32), s.Radius(8), s.Hover(s.Background(fill))).Children(func() {
				ui.Text(func() string { return h.bandwidthLabel(node.Name) }).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(dim))
			})
		}
	})
}
