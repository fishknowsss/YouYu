// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"net"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

// A delta reuses the immutable description and changes counters only. List
// rows bind to the description so polling never replaces their controls.
type linkInfo struct {
	ID, Host, DestinationIP, DestinationPort, SourceIP string
	Network, Type, Process, Rule, RulePayload, Start   string
	Chains                                             []string
	started                                            time.Time
	address, sortKey, search                           string
}

func describeLink(c biz.ActiveConnection) *linkInfo {
	start, _ := time.Parse(time.RFC3339Nano, c.Start)
	address := cmp.Or(strings.TrimSpace(c.Host), strings.TrimSpace(c.DestinationIP), "未知目标")
	if c.DestinationPort != "" {
		address = net.JoinHostPort(strings.Trim(address, "[]"), c.DestinationPort)
	}
	var key strings.Builder
	for _, v := range []string{c.Host, c.DestinationIP, c.DestinationPort, c.Process, c.Rule, c.RulePayload} {
		key.WriteString(v)
		key.WriteByte(' ')
	}
	key.WriteString(strings.Join(c.Chains, " "))
	for _, v := range []string{c.SourceIP, c.Network, matchLabel(c.Rule)} {
		key.WriteByte(0)
		key.WriteString(v)
	}
	return &linkInfo{
		ID: c.ID, Host: c.Host, DestinationIP: c.DestinationIP, DestinationPort: c.DestinationPort, SourceIP: c.SourceIP,
		Network: c.Network, Type: c.Type, Process: c.Process, Rule: c.Rule, RulePayload: c.RulePayload, Start: c.Start, Chains: c.Chains,
		started: start, address: address, sortKey: strings.ToLower(address), search: strings.ToLower(key.String()),
	}
}

type liveLink struct {
	*linkInfo
	Upload, Download         int64
	age                      time.Duration
	downloadRate, uploadRate int64
}
type linkFrame struct {
	sampled  time.Time
	cursor   string
	down, up int64
	rows     []liveLink
	byID     map[string]int
	icons    map[string]string
}

func (f *linkFrame) find(id string) (liveLink, bool) {
	if f != nil {
		if index, ok := f.byID[id]; ok {
			return f.rows[index], true
		}
	}
	return liveLink{}, false
}
func (f *linkFrame) index() {
	f.byID = make(map[string]int, len(f.rows))
	for i := range f.rows {
		f.byID[f.rows[i].ID] = i
	}
}
func measureLinks(next biz.ConnectionsSnapshot, at time.Time, last *linkFrame) (*linkFrame, error) {
	delta := next.BasedOn != ""
	if delta && (last == nil || last.cursor != next.BasedOn) {
		return nil, errors.New("连接批次已变化")
	}
	frame := &linkFrame{sampled: at, cursor: next.Cursor, up: next.UploadTotal, down: next.DownloadTotal, icons: next.AppIcons, rows: make([]liveLink, 0, len(next.Connections)+len(next.Counters))}
	var gap time.Duration
	if last != nil && last.up <= frame.up && last.down <= frame.down {
		gap = at.Sub(last.sampled)
	}
	continuous := gap >= 200*time.Millisecond && gap <= 3600*time.Millisecond
	if delta && len(last.icons) > 0 {
		if len(next.AppIcons) == 0 {
			frame.icons = last.icons
		} else {
			icons := maps.Clone(last.icons)
			maps.Copy(icons, next.AppIcons)
			if len(icons) <= 96 {
				frame.icons = icons
			}
		}
	}
	appendLink := func(description *linkInfo, up, down int64, old liveLink) {
		row := liveLink{linkInfo: description, Upload: up, Download: down, downloadRate: -1, uploadRate: -1, age: -1}
		if !row.started.IsZero() {
			row.age = max(0, at.Sub(row.started))
		}
		if continuous && old.linkInfo != nil && old.Start == row.Start && up >= old.Upload && down >= old.Download {
			row.downloadRate = int64(float64(down-old.Download) / gap.Seconds())
			row.uploadRate = int64(float64(up-old.Upload) / gap.Seconds())
		}
		frame.rows = append(frame.rows, row)
	}
	for _, c := range next.Connections {
		old, _ := last.find(c.ID)
		description := old.linkInfo
		if !description.same(c) {
			description = describeLink(c)
		}
		appendLink(description, c.Upload, c.Download, old)
	}
	if delta {
		for _, cnt := range next.Counters {
			old, ok := last.find(cnt.ID)
			if !ok {
				return nil, errors.New("连接信息已失效")
			}
			appendLink(old.linkInfo, cnt.Upload, cnt.Download, old)
		}
		if len(frame.rows) != next.TotalCount {
			return nil, errors.New("连接列表不完整")
		}
	}
	slices.SortFunc(frame.rows, func(a, b liveLink) int {
		return cmp.Or(cmp.Compare(b.Upload+b.Download, a.Upload+a.Download), cmp.Compare(a.ID, b.ID))
	})
	frame.index()
	if len(frame.byID) != len(frame.rows) {
		return nil, errors.New("连接标识重复")
	}
	return frame, nil
}

func (c *linkInfo) same(row biz.ActiveConnection) bool {
	return c != nil && c.ID == row.ID && c.Host == row.Host && c.Start == row.Start && c.Process == row.Process &&
		c.DestinationIP == row.DestinationIP && c.DestinationPort == row.DestinationPort && c.SourceIP == row.SourceIP &&
		c.Network == row.Network && c.Type == row.Type && c.Rule == row.Rule && c.RulePayload == row.RulePayload && slices.Equal(c.Chains, row.Chains)
}
func (r liveLink) direct() bool {
	if len(r.Chains) > 0 {
		return r.Chains[0] == "DIRECT"
	}
	return strings.EqualFold(strings.TrimSpace(r.Rule), "DIRECT")
}
func (r liveLink) avoidsAI() bool {
	for i := 1; i+1 < len(r.Chains); i++ {
		a, b := strings.TrimSpace(r.Chains[i]), strings.TrimSpace(r.Chains[i+1])
		if (a == "AI 自动避坑" || a == "YouYu AI 自动避坑") && (b == "AI" || b == "YouYu AI") {
			return true
		}
	}
	return false
}
func (r liveLink) target() string { return r.address }
func (r liveLink) chain() string {
	chain := make([]string, 0, len(r.Chains))
	for _, v := range slices.Backward(r.Chains) {
		if t := strings.TrimSpace(v); t != "" {
			chain = append(chain, t)
		}
	}
	return cmp.Or(strings.Join(chain, " → "), "暂无出口信息")
}
func (r liveLink) duration() string {
	if r.age < 0 {
		return "—"
	}
	sec := int(r.age / time.Second)
	switch {
	case sec < 60:
		return fmt.Sprintf("%ds", sec)
	case sec < 3600:
		return fmt.Sprintf("%dm %02ds", sec/60, sec%60)
	case sec < 360000:
		return fmt.Sprintf("%dh %02dm", sec/3600, sec/60%60)
	default:
		return fmt.Sprintf("%dd %dh", sec/86400, sec/3600%24)
	}
}
func (r liveLink) match(filter int, q string) bool {
	if filter != 0 && (filter == 2) != r.direct() {
		return false
	}
	if q == "" || q == "直连" && r.direct() {
		return true
	}
	return strings.Contains(r.search, q)
}

type linkSort struct {
	field      string
	descending bool
}

func filterLinks(f *linkFrame, filter int, query string, order linkSort) []liveLink {
	if f == nil {
		return nil
	}
	query = strings.ToLower(strings.TrimSpace(query))
	rows := f.rows
	if filter != 0 || query != "" {
		rows = make([]liveLink, 0)
		for i := range f.rows {
			if f.rows[i].match(filter, query) {
				rows = append(rows, f.rows[i])
			}
		}
	} else if order.field != "" {
		rows = slices.Clone(rows)
	}
	if order.field != "" {
		slices.SortStableFunc(rows, func(a, b liveLink) int {
			if order.descending {
				a, b = b, a
			}
			switch order.field {
			case "目标":
				return cmp.Compare(a.sortKey, b.sortKey)
			case "速率":
				return cmp.Compare(a.downloadRate+a.uploadRate, b.downloadRate+b.uploadRate)
			case "协议 / 时长":
				return cmp.Compare(a.age, b.age)
			default:
				return cmp.Compare(a.Upload+a.Download, b.Upload+b.Download)
			}
		})
	}
	return rows
}

type linkNotice struct {
	text    string
	old     *biz.UserRule
	changed biz.UserRuleInput
}

type linkModel struct {
	h                  *home
	tab, filter        *ui.Signal[int]
	search, ruleSearch *ui.Signal[string]
	order              *ui.Signal[linkSort]
	rules              *ui.Memo[[]biz.UserRule]
	frame              *ui.Signal[*linkFrame]
	pollMsg            *ui.Signal[string]
	flash              *ui.Signal[*linkNotice]
	pending            *ui.Signal[string]
	closing            *ui.Signal[bool]
	icons              netIcons
	seq                uint64
	reading, stale     bool
	alive              bool
}

func newLinkModel(h *home) *linkModel {
	return &linkModel{h: h, tab: ui.NewSignal(0), filter: ui.NewSignal(0), search: ui.NewSignal(""), ruleSearch: ui.NewSignal(""), order: ui.NewSignal(linkSort{}), frame: ui.NewSignal[*linkFrame](nil).OwnedWrite(), pollMsg: ui.NewSignal("").OwnedWrite(), flash: ui.NewSignal[*linkNotice](nil), pending: ui.NewSignal(""), closing: ui.NewSignal(false).OwnedWrite(), icons: make(netIcons), alive: true}
}

func (m *linkModel) retainRows() {
	m.stale = true
	last := m.frame.Peek()
	if last == nil || len(last.rows) == 0 {
		return
	}
	next := *last
	next.rows = slices.Clone(last.rows)
	for i := range next.rows {
		next.rows[i].downloadRate = -1
		next.rows[i].uploadRate = -1
	}
	m.frame.Set(&next)
}
func (m *linkModel) poll() {
	ctx := ui.Current()
	ui.Effect(func() {
		if !m.h.visible.Get() {
			if m.reading {
				m.seq++
				m.reading = false
			}
			m.retainRows()
			return
		}
		var tick, stop func()
		tick = func() { stop = ctx.After(1200*time.Millisecond, tick); m.refresh() }
		stop = ctx.After(0, tick)
		ui.OnCleanup(func() { stop() })
	})
}
func (m *linkModel) refresh() {
	if !m.alive || !m.h.visible.Peek() || m.tab.Peek() != 0 || m.h.data.Peek().Status != "running" || m.reading || m.closing.Peek() {
		return
	}
	prev := m.frame.Peek()
	if m.stale || m.pollMsg.Peek() != "" {
		prev = nil
	}
	var args []any
	if prev != nil && prev.cursor != "" {
		args = []any{prev.cursor}
	}
	seq := m.seq
	m.reading = true
	start := time.Now()
	m.h.request("getConnections", func(v any, err error) {
		if seq != m.seq || !m.alive {
			return
		}
		m.reading = false
		elapsed := time.Since(start)
		if elapsed > 3600*time.Millisecond {
			err = errors.New("刷新超时")
		}
		var next *linkFrame
		if err == nil {
			if snap, ok := v.(biz.ConnectionsSnapshot); ok {
				next, err = measureLinks(snap, start.Add(elapsed/2), prev)
			} else {
				err = errors.New("读取连接失败")
			}
		}
		if err != nil {
			msg := err.Error()
			if last := m.frame.Peek(); last != nil && len(last.rows) > 0 {
				msg += "，已保留上次结果"
				m.retainRows()
			}
			m.pollMsg.Set(msg)
			return
		}
		m.pollMsg.Set("")
		m.frame.Set(next)
		m.stale = false
	}, args...)
}

func (m *linkModel) disconnect(id string) {
	if !m.alive || m.closing.Peek() || m.h.data.Peek().Status != "running" {
		return
	}
	old := m.frame.Peek()
	if old == nil || len(old.rows) == 0 {
		return
	}
	method := "closeConnections"
	var args []any
	if id != "" {
		if m.pollMsg.Peek() != "" {
			return
		}
		pos, ok := old.byID[id]
		if !ok {
			return
		}
		next := *old
		next.cursor = ""
		next.rows = slices.Delete(slices.Clone(old.rows), pos, pos+1)
		next.index()
		m.frame.Set(&next)
		method = "closeConnection"
		args = []any{id}
	}
	m.seq++
	seq := m.seq
	m.reading = false
	m.closing.Set(true)
	m.h.request(method, func(v any, err error) {
		if !m.alive || m.seq != seq {
			return
		}
		m.closing.Set(false)
		if err != nil {
			m.h.notify(err.Error())
			m.frame.Set(old)
		} else if id == "" {
			m.pollMsg.Set("")
			m.frame.Set(&linkFrame{sampled: time.Now()})
		}
		m.refresh()
	}, args...)
}

func (m *linkModel) count() int {
	d := m.h.data.Get()
	if d.Status != "running" {
		return 0
	}
	if f := m.frame.Get(); f != nil && m.tab.Get() == 0 {
		return len(f.rows)
	}
	return d.Runtime.ActiveConnections
}

func (h *home) openRules() {
	p := h.routesUI()
	if p.links != nil {
		p.links.tab.Set(1)
	} else {
		p.nextRules = true
	}
	h.openPage(4)
}
func (h *home) connectionsPage() {
	m := newLinkModel(h)
	p := h.routesUI()
	if p.nextRules {
		m.tab = ui.NewSignal(1)
		p.nextRules = false
	}
	p.links = m
	ui.OnCleanup(func() {
		m.alive = false
		m.frame.Set(nil)
		if p.links == m {
			p.links = nil
		}
	})
	ui.DynamicOn(func() netContext {
		if m.tab.Get() != 0 {
			return netContext{}
		}
		return netContextOf(h.data.Get())
	}, func(scope netContext) {
		m.seq++
		m.frame.Set(nil)
		m.pollMsg.Set("")
		m.closing.Set(false)
		m.reading = false
		clear(m.icons)
		if scope.running {
			m.poll()
		}
	})
	surface(0, 0, 719, workspaceHeight(), 16).Children(func() {
		ui.Box().Style(at(0, 0, 717, 43), s.Background(raised))
		ui.Box().Style(at(0, 42, 717, 1), s.Background(edge))
		rows := ui.NewMemoFunc(func() []liveLink { return filterLinks(m.frame.Get(), m.filter.Get(), m.search.Get(), m.order.Get()) }, nil)
		m.rules = ui.NewMemoFunc(func() []biz.UserRule { return h.data.Get().UserRules }, slices.Equal[[]biz.UserRule])
		rules := ui.NewMemoFunc(func() []biz.UserRule { return filterRules(m.rules.Get(), m.ruleSearch.Get()) }, slices.Equal[[]biz.UserRule])
		netTabs(12, 5, 244, 32, []string{"活动连接", "自定义规则"}, m.tab.Get, m.tab.Set, false, func(i int) string {
			var matched, total int
			var filtered bool
			if i == 0 {
				matched, total = len(rows.Get()), m.count()
				filtered = m.filter.Get() != 0 || m.search.Get() != ""
			} else {
				matched, total = len(rules.Get()), len(m.rules.Get())
				filtered = m.ruleSearch.Get() != ""
			}
			if filtered && matched != total {
				return fmt.Sprintf("%d/%d", matched, total)
			}
			return fmt.Sprint(total)
		})
		ui.DynamicOn(m.tab.Get, func(tab int) {
			if tab == 1 {
				m.customRules(rules)
				return
			}
			netSearch(m.search, "筛选连接", "域名、规则、节点或进程", 301, 5, 180)
			netTabs(487, 5, 132, 32, []string{"全部", "代理", "直连"}, m.filter.Get, m.filter.Set, false)
			ui.DynamicOn(m.closing.Get, func(closing bool) {
				title := "全部断开"
				if closing {
					title = "断开中"
				}
				button(title, 625, 5, 80, 32, 8, false, func() {
					f := m.frame.Peek()
					if f == nil || len(f.rows) == 0 {
						return
					}
					note := fmt.Sprintf("当前有 %d 条连接。", len(f.rows))
					if m.filter.Peek() != 0 || strings.TrimSpace(m.search.Peek()) != "" {
						note += "筛选之外的连接也会断开。"
					}
					h.confirm("断开全部连接？", note+"正在进行的下载或通话可能中断，代理会继续运行。", "全部断开", func() { m.disconnect("") })
				}).Style(s.Background(dangerFill), s.BorderColor(dangerEdge), s.Hover(s.Background(dangerHover))).Children(func() { label(title, 13, 600, dangerInk) }).Disabled(func() bool { f := m.frame.Get(); return closing || f == nil || len(f.rows) == 0 })
			})
			m.table(rows)
		})
		m.status()
	})
}

func connectionHeader(top float32) {
	ui.Box().Style(at(0, top, 717, 29), s.Background(raised))
	ui.Box().Style(at(0, top+29, 717, 1), s.Background(edge))
}

func connectionDivider() {
	ui.Box().PassThrough(true).Style(at(0, 43, 717, 1), s.Background(func() s.Color {
		theme := ui.Current().Theme()
		return desktopRuleColor(theme.Resolve(edge), theme.Resolve(card), .7, 1)
	}))
}

func (m *linkModel) sortArrow(name string) {
	ui.DynamicOn(m.order.Get, func(order linkSort) {
		ui.Box().Style(s.Size(10), s.NoShrink(true)).Draw(func(p *ui.Painter, r ui.Rect) {
			for _, down := range []bool{false, true} {
				y := float32(2.5)
				if down {
					y = 9.5
				}
				col := dim.Alpha(.36)
				if order.field == name {
					col = tint
					if down != order.descending {
						col = col.Alpha(.24)
					}
				}
				var path ui.Path
				path.MoveTo(r.X+5, r.Y+y*10/12).LineTo(r.X+2.5, r.Y+5).LineTo(r.X+7.5, r.Y+5).Close()
				p.FillPath(&path, col)
			}
		})
	})
}

func (m *linkModel) table(rows *ui.Memo[[]liveLink]) {
	ui.DynamicOn(func() int {
		if m.h.data.Get().Status != "running" {
			return 1
		}
		if len(rows.Get()) > 0 {
			return 0
		}
		if f := m.frame.Get(); f != nil && len(f.rows) > 0 {
			return 2
		}
		if m.pollMsg.Get() != "" {
			return 3
		}
		if m.frame.Get() == nil {
			return 4
		}
		return 5
	}, func(state int) {
		switch state {
		case 1:
			ui.ButtonBase().Label("前往首页").FocusRing(false).OnClick(func() { m.h.openPage(0) }).Style(at(208, (workspaceHeight()+41)/2-25, 301, 50), s.Direction(s.Vertical), s.Gap(6), s.Radius(8), s.FocusVisible(s.BorderWidth(1), s.BorderColor(focusInk))).Children(func() {
				label("代理未启动", 14, 600, dim)
				label("前往首页启动代理后，可实时查看与管理活动连接", 13, 500, dim)
			})
		case 2:
			connectionEmpty(43, "没有匹配的连接", "", "清除筛选", func() { m.filter.Set(0); m.search.Set("") })
		case 3:
			connectionEmpty(43, "读取连接失败", "将自动重试", "重试", m.refresh)
		case 4:
			connectionEmpty(43, "正在读取连接", "", "", nil)
		case 5:
			connectionEmpty(43, "暂无活动连接", "有网络请求经过代理时会在此实时显示", "", nil)
		case 0:
			connectionHeader(43)
			netCell("规则", 181, 43, 64, 29, 600, dim)
			netCell("出口", 254, 43, 94, 29, 600, dim)
			for i, v := range []struct {
				name string
				x, w float32
			}{
				{"目标", 6, 169}, {"速率", 351, 88}, {"流量", 439, 82}, {"协议 / 时长", 521, 80},
			} {
				ui.ButtonBase().FocusRing(false).Label("按"+v.name+"排序").OnClick(func() {
					prev := m.order.Peek()
					descending := prev.field == v.name && !prev.descending
					m.order.Set(linkSort{v.name, descending})
					direction := "升序"
					if descending {
						direction = "降序"
					}
					ui.Current().Announce(fmt.Sprintf("已按%s%s排列，共 %d 条", v.name, direction, len(rows.Peek())))
				}).Style(at(v.x, 43.5, v.w, 28), s.Justify([]s.Alignment{s.Start, s.End, s.End, s.Center}[i]), s.Gap(4), s.Padding(0, 6), s.Radius(6), s.Hover(s.Background(fill)), s.FocusVisible(s.Background(netSoft))).Children(func() {
					first := i == 1 || i == 2
					if first {
						m.sortArrow(v.name)
					}
					ui.Text(v.name).Style(s.NoShrink(true), s.FontSize(12), s.FontWeight(600), s.TextColor(func() s.Color {
						if m.order.Get().field == v.name {
							return tint
						}
						return dim
					}))
					if !first {
						m.sortArrow(v.name)
					}
				})
			}
			visible := ui.NewMemoFunc(func() []*linkInfo {
				filtered := rows.Get()
				items := make([]*linkInfo, len(filtered))
				for i := range filtered {
					items[i] = filtered[i].linkInfo
				}
				return items
			}, slices.Equal[[]*linkInfo])
			list := ui.List(visible.Get, func(v *linkInfo) string { return v.ID }, func(v *linkInfo, row ui.ListRow) {
				m.linkRow(liveLink{linkInfo: v})
				ui.Show(func() bool { return row.Index()+1 < len(visible.Get()) }, connectionDivider)
			}).RowHeight(44).Style(at(0, 73, 717, workspaceHeight()-75), s.Height(func() float32 {
				if m.flash.Get() != nil || m.pollMsg.Get() != "" {
					return workspaceHeight() - 106
				}
				return workspaceHeight() - 75
			}))
			list.Label("活动连接列表")
			ui.Watch(func() string { return fmt.Sprint(m.filter.Get(), m.search.Get(), m.order.Get()) }, func(_, prev string) {
				if prev != "" {
					list.ScrollTo(0, s.Start)
				}
			})
		}
	})
}

func (m *linkModel) linkRow(c liveLink) {
	ui.Box().Style(s.Width(s.Fill), s.Height(44), s.Hover(s.Background(inset))).Children(func() {
		target := c.target()
		open := func() {
			if row, ok := m.frame.Peek().find(c.ID); ok && row.linkInfo == c.linkInfo && m.alive {
				m.detail(row)
			}
		}
		ui.ButtonBase().Label("查看 "+target+" 连接详情").OnClick(open).ContextMenu(func(*ui.Menu) { ui.Current().Post(open) }).FocusRing(false).Style(at(12, 0, 157, 43), s.Radius(4), s.FocusVisible(s.Background(focusFill)), s.Hover(s.Background(fill))).Children(func() {
			y := float32(13.5)
			if c.Process != "" {
				y = 6
			}
			settingsText(settingHint(target), 0, y, 157, 16, 13, 600, txt).Tooltip(target)
			if c.Process != "" {
				ui.DynamicOn(func() string {
					if f := m.frame.Get(); f != nil {
						return f.icons[c.Process]
					}
					return ""
				}, func(icon string) {
					x := float32(0)
					if bmp := m.icons.bitmap(icon); bmp != nil {
						ui.Image(bmp).Style(at(0, 21, 17, 17))
						x = 21
					}
					netCell(c.Process, x, 23, 157-x, 14, 500, dim)
				})
			}
		})
		kind := matchLabel(c.Rule)
		if c.RulePayload != "" {
			netCell(c.RulePayload, 181, 6, 64, 15, 500, txt)
			netCell(kind, 181, 22, 64, 15, 500, dim)
		} else {
			netCell(kind, 181, 0, 64, 43, 500, txt)
		}
		c.exitBadge()
		ui.DynamicOn(func() liveLink {
			r, _ := m.frame.Get().find(c.ID)
			return r
		}, func(c liveLink) {
			if c.linkInfo == nil {
				return
			}
			for i, amount := range []int64{c.downloadRate, c.uploadRate, c.Download, c.Upload} {
				arrow, col := "↓ ", downloadInk
				if i%2 == 1 {
					arrow, col = "↑ ", uploadInk
				}
				value := netAmount(amount)
				if i < 2 && amount >= 0 {
					value += "/s"
				}
				x, w := float32(357), float32(76)
				if i >= 2 {
					x, w = 445, 70
				}
				ui.Row().Style(at(x, 6+float32(i%2)*16, w, 15), s.Justify(s.End), s.Align(s.Center)).Children(func() {
					ui.Text(arrow+value).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12), s.FontWeight(500), s.TextColor(col)).TooltipTruncated()
				})
			}
			for i, v := range []string{strings.ToUpper(cmp.Or(c.Network, c.Type, "tcp")), c.duration()} {
				ui.Row().Style(at(527, 6.5+float32(i)*15, 68, 15), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					ui.Text(v).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12), s.FontWeight(600-i*100), s.TextColor([]s.Color{txt, dim}[i])).TooltipTruncated()
				})
			}
		})
		m.shortcuts(c, open)
	})
}

var linkExitEdge = edge.MixOklab(nodeAccent, .24)
var linkAIEdge = edge.MixOklab(nodeAccent, .36)
var linkAIFill = card.MixOklab(nodeAccent, .14)

func (c liveLink) exitBadge() {
	exit := "—"
	if len(c.Chains) > 0 {
		exit = c.Chains[0]
	}
	ai := c.avoidsAI()
	ink, bg, rim := tint, accentSoft, linkExitEdge
	if ai {
		rim = linkAIEdge
	}
	if c.direct() {
		exit = "直连"
		ink, bg, rim = softInk, fill, edge
	}
	ui.Row().Style(at(254, 0, 94, 43), s.Align(s.Center)).Children(func() {
		ui.Row().Style(s.MinWidth(0), s.MaxWidth(94), s.Height(22), s.Gap(4), s.Padding(0, 5), s.Align(s.Center), s.Radius(11), s.Background(bg), s.BorderWidth(1), s.BorderColor(rim), s.Overflow(s.Clip)).Tooltip(c.chain()).Children(func() {
			if ai {
				ui.Row().Style(s.NoShrink(true), s.Height(18), s.Padding(0, 4), s.Align(s.Center), s.Radius(4), s.Background(linkAIFill), s.BorderWidth(1), s.BorderColor(nodeAccent.Alpha(.3))).Children(func() { label("AI避坑", 12, 600, tint) })
			}
			title, flag := petRoute(exit)
			ui.Row().Style(s.MinWidth(0), s.Gap(flagGap), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
				if flag != nil {
					smallNodeFlag(flag)
				}
				ui.Text(title).Style(s.MinWidth(0), s.FontSize(12), s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(ink))
			})
		})
	})
}
