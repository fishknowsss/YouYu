// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"cmp"
	"crypto/rand"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

// WebKit exposes a cancel affordance in nonempty search inputs. Keep it
// outside the tab sequence and hand the insertion point back to the field.
var clearSearch = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 11 11"><circle cx="5.5" cy="5.5" r="5.5" fill="currentColor"/></svg>`))
var clearCross = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 11 11"><path d="m3.5 3.5 4 4m0-4-4 4" stroke="currentColor" stroke-width=".85" stroke-linecap="round"/></svg>`))

func nodeSearchCancel(value *ui.Signal[string], input ui.Element, x func() float32, y float32) {
	ui.Show(func() bool { return value.Get() != "" }, func() {
		ui.ButtonBase().TabStop(false).Label("清空节点搜索").FocusRing(false).OnClick(func() {
			value.Set("")
			input.Focus(ui.FocusOptions{PreventScroll: true})
		}).Style(at(0, y, 19, 19), s.Left(x), s.Radius(9.5), s.TextColor(s.LightDark(s.RGBA(0, 0, 0, .5), s.RGBA(255, 255, 255, .55))), s.Hover(s.TextColor(dim))).Children(func() {
			ui.Icon(clearSearch).Style(at(4, 4, 11, 11), s.FontSize(11))
			ui.Icon(clearCross).Style(at(4, 4, 11, 11), s.FontSize(11), s.TextColor(card))
		})
	})
}

var nodeLayouts = []*ui.SVG{ui.MustParseSVG([]byte(nodeListSVG)), ui.MustParseSVG([]byte(nodeGridSVG))}
var nodeSwap = ui.MustParseSVG([]byte(nodeSwapSVG))
var nodeStar = ui.MustParseSVG([]byte(nodeStarSVG))
var nodeFavorite = ui.MustParseSVG([]byte(nodeFavoriteSVG))

type nativeNodes struct {
	baseline      map[string]biz.ProxyNode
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
		if n.active != v.source || n.delays == nil {
			n.active = v.source
			stored := n.prefs.Filters[v.source]
			n.group.Set(stored.Region)
			n.favorites.Set(stored.Favorites)
			h.filter.Set("")
		}
		if n.epoch != v.epoch || n.delays == nil || !v.running {
			n.epoch = v.epoch
			n.batch = ""
			n.baseline = nil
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
					previous := n.batch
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
					if n.batch != previous {
						n.baseline = nil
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
	if n.sorted.Peek() {
		n.baseline = make(map[string]biz.ProxyNode, len(h.data.Peek().Nodes))
		for _, v := range h.data.Peek().Nodes {
			n.baseline[v.Name] = n.result(v)
		}
	}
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
		n.baseline = nil
		clear(n.delays)
		if err != nil {
			h.notify(err.Error())
		}
		n.changed()
	}, args...)
}
func (h *home) chooseNode(name string) { h.selectNodeThen(name, nil) }
func (h *home) selectNodeThen(name string, selected func()) {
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
		if selected != nil {
			selected()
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
		rank := func(v biz.ProxyNode) int {
			switch {
			case v.TestState == "failed":
				return 3
			case v.Delay <= 0:
				return 2
			case v.Unstable:
				return 1
			default:
				return 0
			}
		}
		slices.SortStableFunc(visible, func(a, b biz.ProxyNode) int {
			a, b = n.result(a), n.result(b)
			if n.batch != "" && n.baseline != nil {
				// Keep the order from the start of the batch as results arrive.
				a, b = n.baseline[a.Name], n.baseline[b.Name]
			}
			i, j := rank(a), rank(b)
			if i != j || i >= 2 {
				return cmp.Compare(i, j)
			}
			return cmp.Compare(a.Delay, b.Delay)
		})
	} else if slices.ContainsFunc(visible, func(v biz.ProxyNode) bool { return v.Favorite }) {
		slices.SortStableFunc(visible, func(a, b biz.ProxyNode) int {
			if a.Favorite == b.Favorite {
				return 0
			}
			if a.Favorite {
				return -1
			}
			return 1
		})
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
func (h *home) nodeList() {
	h.followDelays()
	h.followBandwidth()
	n := &h.nodes
	raw := ui.NewMemoFunc(func() []biz.ProxyNode { return h.data.Get().Nodes }, func(a, b []biz.ProxyNode) bool { return len(a) == len(b) && (len(a) == 0 || &a[0] == &b[0]) })
	h.nodeIndex(raw)
	filtered := ui.NewMemoFunc(func() []biz.ProxyNode { return n.filter(raw.Get(), h.filter.Get()) }, slices.Equal[[]biz.ProxyNode])
	reset := func() { n.group.Set(""); n.favorites.Set(false); h.filter.Set("") }
	search := func(x, y, w float32) {
		input := ui.TextInput(h.filter).Placeholder("筛选节点").OnSubmit(func() {
			if a := filtered.Get(); len(a) == 1 {
				h.chooseNode(a[0].Name)
			}
		}).Label("搜索节点").Style(at(x, y, w, 32), desktopField(), s.FontSize(13), s.FontWeight(400), s.Padding(0, 29, 0, 10), s.Background(card), s.Radius(8), s.BorderWidth(1), s.BorderColor(strongLine), s.Focused(s.BorderColor(focusInk)))
		nodeSearchCancel(h.filter, input, func() float32 { return x + w - 31 }, y+6)
	}
	canTest := func() bool { return h.data.Get().Status == "running" && h.busy.Get() == "" }
	batch := func(x, y, w float32) {
		ui.DynamicOn(func() string {
			n.revision.Get()
			if n.batch != "" {
				return "停止测速"
			}
			count := len(filtered.Get())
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
				width := w
				caption := strings.TrimPrefix(title, "筛选")
				if caption != title {
					button("全部测速", x+w-42, y, 42, 32, 8, false, func() { h.batchTest(raw.Get()) }).Disabled(func() bool { return !canTest() }).Children(func() { label("全部", 13, 600, softInk) })
					width -= 46
				}
				button(title, x, y, width, 32, 8, true, func() { h.batchTest(filtered.Get()) }).Disabled(func() bool { return !canTest() || len(filtered.Get()) == 0 }).Children(func() { label(caption, 13, 600, on) })
			}
		})
	}
	var locate func()
	x, y, width, height := float32(0), float32(46), float32(719), workspaceHeight()-46
	ui.ButtonBase().Label("定位当前").Tooltip("定位当前节点").OnClick(func() {
		reset()
		ui.AfterFrame(func() {
			if locate != nil {
				locate()
			}
		})
	}).Style(at(0, 2, 191, 32), s.Justify(s.Start), s.Gap(5), s.Radius(7), s.Hover(s.Background(fill))).Children(func() {
		ui.DynamicOn(func() string {
			d := h.data.Get()
			switch {
			case d.Status == "stopped" && len(d.Nodes) > 0:
				return "离线预选，下次连接生效"
			case d.Status != "running":
				return "未连接"
			case d.NodeListUnavailable || d.CurrentNode == "":
				return "暂时无法读取出口"
			}
			return ""
		}, func(status string) {
			if status != "" {
				label(status, 13, 600, softInk)
				return
			}
			label("当前出口", 13, 600, softInk)
			ui.DynamicOn(func() string { return nodeName(h.data.Get()) }, func(name string) {
				title, flag := petRoute(name)
				if flag != nil {
					mediumNodeFlag(flag)
				}
				ui.Text(title).Style(s.MinWidth(0), s.FontSize(13), s.FontWeight(600), s.TextColor(txt), s.MaxLines(1), s.Ellipsis("…"))
			})
		})
	})
	search(198, 2, 115)
	settingsSegments("排序", []string{"默认", "按延迟"}, func() int {
		if n.sorted.Get() {
			return 1
		}
		return 0
	}, func(i int) { n.sorted.Set(i == 1) }, 319, 2, 110, 32, false)
	settingsSegments("布局", []string{"列表", "网格"}, func() int {
		if n.grid.Get() {
			return 1
		}
		return 0
	}, func(i int) { n.grid.Set(i == 1) }, 435, 2, 64, 32, false)
	batch(505, 2, 122)
	ui.DynamicOn(func() string {
		switch h.busy.Get() {
		case "start":
			return "取消连接"
		case "updateSubscription":
			return "取消更新"
		}
		if h.data.Get().Status == "running" {
			return "更新订阅"
		}
		return "启动并更新"
	}, func(title string) {
		cancel := strings.HasPrefix(title, "取消")
		button(title, 633, 2, 86, 32, 8, false, func() {
			if cancel {
				h.cancelOperation()
				return
			}
			h.refreshSubscription(h.data.Peek().Status != "running")
		}).Disabled(func() bool { return !cancel && (h.busy.Get() != "" || h.data.Get().Status == "failed") }).Children(func() { label(title, 13, 600, softInk) })
	})
	surface(x, y, width, height, 16).Children(func() {
		listTop, rowHeight := float32(50), float32(nodeRowSize+nodeGap)
		ui.Dynamic(func() {
			n.regionVersion.Get()
			group, star := n.group.Get(), n.favorites.Get()
			region := func(name string, x, w float32, selected bool, run func()) {
				b := button(name, x, 11, w, 30, 6, false, run).Style(
					s.ClipInset(s.Inset{Top: -regionClipInset, Bottom: -regionClipInset, Left: -min(x-10, 4), Right: -4}))
				if selected {
					b.Style(s.Background(tintButton), s.BorderColor(tintButtonLine), s.TextColor(tintButtonText))
				}
				b.Children(func() { ui.Text(name).Style(s.FontSize(12), s.FontWeight(600)) })
			}
			// WebKit rounds intrinsic text width up to its 1/64px layout unit.
			regionWidth := func(name string) float32 {
				w := ui.ShapeText(name, s.Of(desktopTypography(), s.FontSize(12), s.FontWeight(600), s.SingleLine(true)), 0).Width
				return max(54, 22+float32(math.Ceil(float64(w)*64))/64)
			}
			favoritesWidth := regionWidth("已收藏")
			region("全部", 11, 54, group == "" && !star, reset)
			region("已收藏", 69, favoritesWidth, star, func() { n.favorites.Set(!star) })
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
			left := 69 + favoritesWidth + 4
			multi := len(h.data.Get().Subscriptions) > 1
			for i, g := range groups {
				w := regionWidth(g.Label)
				if i < len(groups)-1 && (left+w+62 > 617 || multi && left+w+62 > 510) {
					region("更多", left, 54, false, func() { h.regionPicker(raw.Get()) })
					break
				}
				region(g.Label, left, w, g.Key == group, func() { n.group.Set(g.Key) })
				left += w + 4
			}
			if multi {
				region("切换订阅", 516, 90, false, h.pickSource)
			}
		})
		ui.DynamicOn(func() bool { return h.data.Get().Strategy == "auto" }, func(auto bool) {
			action("自动节点", width-92, 11, 80, 30, 6, auto, func() { h.chooseNode("") })
		})
		ui.DynamicOn(n.grid.Get, func(grid bool) {
			step, pitch := 1, rowHeight
			if grid {
				step, pitch = 2, nodeTileSize+nodeGap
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
				w := width - 24
				if grid {
					w = (w - nodeGap) / 2
				}
				h.nodeCell(row.left, 1, w, pitch, grid)
				if row.right.Name != "" {
					h.nodeCell(row.right, 1+w+nodeGap, w, pitch, grid)
				}
			}).RowHeight(pitch).Overscan(3).OnActivate(func(row nodeRow) { h.chooseNode(row.left.Name) })
			overlayScroll(list.Element)
			list.Label("节点列表").Style(at(10, listTop, width-22, height-listTop-12))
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
func (h *home) nodeCell(node biz.ProxyNode, x, w, height float32, grid bool) {
	n := &h.nodes
	name, flag := petRoute(node.Name)
	controls := float32(nodeDelayWidth + nodeBandwidthWidth + 10)
	bg, bd := card, edge
	if node.Active {
		bg = activeNodeFill
		bd = activeNodeEdge
	}
	ht := height - nodeGap
	radius := float32(nodeRowRadius)
	if grid {
		radius = nodeCardRadius
	}
	hover := ui.NewSignal(false)
	row := ui.Box().OnHover(hover.Set).Style(at(x, 0, w, ht), s.Background(bg), s.BorderColor(bd), s.BorderWidth(1), s.Radius(radius), surfaceShadow.when(hover.Get, &nodeHoverShadow))
	if !node.Active {
		row.Style(s.Hover(s.Background(nodeHover), s.BorderColor(strongLine)))
	}
	if node.Active {
		row.Style(activeNodeShadow.style())
	}
	main := at(35, 0, w-controls-40, ht-2)
	starX, starY := float32(9), (ht-26)/2
	metricsX, metricsY, metricsW := w-controls-1, (ht-34)/2, controls-10
	delayWidth := min(metricsW, nodeDelayWidth)
	if grid {
		main = at(nodeGridInset-2, nodeGridTop, w-48, nodeGridLead)
		starX, starY = w-nodeGridInset-26, nodeGridTop+(nodeGridLead-24)/2
		metricsX, metricsY, metricsW = nodeGridInset, nodeGridTop+nodeGridLead+nodeGridGap, w-2*nodeGridInset-2
		delayWidth = metricsW / 2
	}
	row.Children(func() {
		ui.ButtonBase().Label(node.Name).Tooltip(node.Name).OnClick(func() { h.chooseNode(node.Name) }).Style(main, s.Padding(0, 4), s.Gap(nodeNameGap), s.Radius(nodeActionRadius), s.Justify(s.Start), s.Hover(s.Background(fill)), s.FocusVisible(s.BorderWidth(1), s.BorderColor(tint))).Children(func() {
			if flag != nil {
				smallNodeFlag(flag)
			}
			ui.Text(name).Style(s.FontSize(nodeNameSize), s.FontWeight(nodeNameWeight), s.LineHeight(nodeNameHeight), s.TextColor(txt), s.MaxLines(1), s.Ellipsis("…"), s.MinWidth(0))
			if node.Active {
				advance, slot := dashboardLabelWidth(name, nodeNameSize, nodeNameWeight)
				ui.Row().Style(s.MarginLeft(slot-advance), s.Padding(0, 7), s.Height(18), s.NoShrink(true), s.Radius(9), s.Align(s.Center), s.Justify(s.Center), s.Background(nodeAccent)).Children(func() {
					ui.Text(func() string {
						if h.data.Get().Status == "running" {
							return "当前"
						}
						return "预选"
					}).Style(s.FontWeight(600), s.FontSize(12), s.TextColor(on))
				})
			}
			ui.Text(func() string {
				if n.pending.Get() == node.Name {
					return "切换中"
				}
				return ""
			}).Style(s.FontSize(12), s.TextColor(dim))
		})
		star := nodeStar
		ink := dim
		if node.Favorite {
			star = nodeFavorite
			ink = dual("#ad700f", "#ebc060")
		}
		ui.ButtonBase().Label("收藏 "+node.Name).OnClick(func() { h.call("toggleFavoriteNode", node.Name) }).Style(at(starX, starY, 24, 24), s.Radius(nodeActionRadius), s.Hover(s.Background(fill))).Children(func() {
			ui.Icon(star).Style(s.Size(14), s.FontSize(14), s.TextColor(ink), s.Opacity(func() float32 {
				if node.Favorite || hover.Get() || row.FocusWithin() {
					return 1
				}
				if grid {
					return nodeStarAlpha
				}
				return 0
			}))
		})
		ui.Box().Style(at(metricsX, metricsY, metricsW, nodeMetricHeight), s.Background(nodeAccent.Alpha(nodeMetricAlpha)), s.Radius(8))
		ui.ButtonBase().Label("测速 "+node.Name).OnClick(func() { h.delayTest(node.Name) }).Disabled(func() bool { return h.data.Get().Status != "running" }).Style(at(metricsX, metricsY, delayWidth, nodeMetricHeight), s.Gap(nodeMetricGap), s.Disabled(s.Opacity(disabledOpacity)), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Hover(s.Background(controlHover), s.BorderColor(controlHoverEdge)), s.FocusVisible(s.BorderColor(focusInk))).Children(func() {
			ui.Show(func() bool {
				n.revision.Get()
				v := n.result(node)
				return v.Delay == 0 && v.TestState != "testing" && v.TestState != "tested"
			}, func() { ui.Icon(nodeSwap).Style(s.Size(14), s.FontSize(14), s.TextColor(softInk)) })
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
				return "延迟"
			}).Style(s.FontSize(nodeMetricSize), s.FontWeight(nodeMetricWeight), s.TextColor(func() s.Color {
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
				return softInk
			}))
		})
		ui.Box().Style(at(metricsX+delayWidth, metricsY+9, 1, nodeMetricHeight-18), s.Background(func() s.Color {
			if h.data.Get().Status == "running" {
				return strongLine
			}
			t := ui.Current().Theme()
			return desktopRuleColor(t.Resolve(strongLine), t.Resolve(bg).Mix(nodeAccent, nodeMetricAlpha), disabledOpacity, 1)
		}))
		ui.ButtonBase().Label("带宽 "+node.Name).OnClick(func() { h.nodeBandwidth(node.Name) }).Disabled(func() bool { _, _, disabled := h.bandwidthView(node.Name); return disabled }).Style(at(metricsX+delayWidth, metricsY, metricsW-delayWidth, nodeMetricHeight), s.Gap(nodeMetricGap), s.Disabled(s.Opacity(disabledOpacity)), s.Radius(8), s.BorderWidth(1), s.BorderColor(s.Transparent), s.Hover(s.Background(controlHover), s.BorderColor(controlHoverEdge)), s.FocusVisible(s.BorderColor(focusInk))).Children(func() {
			ui.Show(func() bool { return h.bandwidthLabel(node.Name) == "带宽" }, func() { ui.Icon(dashboardMeter).Style(s.Size(16), s.FontSize(16), s.TextColor(softInk)) })
			ui.Text(func() string { return h.bandwidthLabel(node.Name) }).Style(s.FontSize(14), s.LineHeight(1), s.FontWeight(600), s.TextColor(softInk))
		})
	})
}
