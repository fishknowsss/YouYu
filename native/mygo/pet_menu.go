package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const petMenuWidth = 278

type petMenuPage struct {
	title        string
	items        []*mygo.MenuItem
	scroll       *ui.ScrollState
	focus        *mygo.MenuItem
	anchor       *mygo.MenuItem
	direction    float32
	focusVisible bool
}

// All navigation stays inside one native panel. The items are a snapshot,
// separate from the tray's live menu and never registered as web commands.
type petMenu struct {
	petMenuSnapshot
	theme            string
	done             func(*mygo.MenuItem)
	fit              func(int, float32)
	current          *ui.Signal[*petMenuPage]
	revision         *ui.Signal[int]
	preview, pending *ui.Signal[*mygo.MenuItem]
	active           *ui.Memo[int]
	position         *ui.Animated
}

type petMenuSnapshot struct {
	status, node, delay string
	connected, tun      bool
	nodes               *mygo.MenuItem
	loadNodes           func() []*mygo.MenuItem
	pages               []*petMenuPage
	details             map[*mygo.MenuItem]trayNodeView
	flag                *ui.SVG
	labels              map[*mygo.MenuItem]routeLabel
	fastest             string
}

func newPetMenu(d *Desktop, v traySnapshotView, theme string) *petMenu {
	m := &petMenu{theme: theme}
	m.setView(d, v)
	m.current = ui.NewSignal(m.pages[0])
	m.revision = ui.NewSignal(0)
	m.pending = ui.NewSignal[*mygo.MenuItem](nil)
	m.preview = ui.NewSignal[*mygo.MenuItem](nil)
	return m
}

func (m *petMenu) setView(d *Desktop, v traySnapshotView) {
	m.petMenuSnapshot = petMenuSnapshot{connected: v.Status == "running", fastest: v.FastestName}
	items := quickMenuActions(d, v, true, true)
	for _, item := range items {
		if item.ID == "nodes" {
			m.nodes = item
			m.loadNodes = func() []*mygo.MenuItem {
				m.details = make(map[*mygo.MenuItem]trayNodeView)
				m.labels = make(map[*mygo.MenuItem]routeLabel)
				return nodeMenuItems(d, v, m.details)
			}
		}
	}
	if m.connected {
		m.status = "已连接"
		m.tun = v.TUN
		if v.Mode != "direct" && v.CurrentNode != "未连接" {
			m.node, m.flag = petRoute(strings.TrimSpace(v.CurrentNode))
			if m.flag == nil {
				code := resolveExitRegionCode(v)
				if code == "UK" {
					code = "GB"
				}
				m.flag = petFlags()[code]
			}
			if m.node != "" && v.CurrentDelay > 0 {
				m.delay = fmt.Sprintf("%d ms", v.CurrentDelay)
			}
		}
	} else {
		m.status = formatTrayStatusLine(v)
	}
	m.pages = []*petMenuPage{{items: items}}
}

// Only an acknowledged snapshot replaces the menu. Keep the same native
// window and the same root identity so the mode thumb can travel in place.
func (m *petMenu) applied(d *Desktop, v traySnapshotView) {
	root := m.pages[0]
	fromList := len(m.pages) > 1
	focus := root.focus
	m.setView(d, v)
	root.items = m.pages[0].items
	root.anchor, root.focus = nil, nil
	root.direction = 0
	if fromList {
		root.direction = -1
		root.focus = m.nodes
	} else if focus != nil && focus.ID != "" {
		for _, item := range root.items {
			if item.ID == focus.ID {
				root.focus = item
			}
			if item.ID == "mode" {
				for _, option := range item.Submenu {
					if option.ID == focus.ID {
						root.focus = option
					}
				}
			}
		}
	}
	m.pages[0] = root
	m.preview.Set(nil)
	m.pending.Set(nil)
	m.revision.Set(m.revision.Peek() + 1)
	m.current.Set(root)
}

func (m *petMenu) selection(choice *mygo.MenuItem) (string, []any) {
	if choice == nil || choice.Type != mygo.MenuItemRadio {
		return "", nil
	}
	if node, ok := m.details[choice]; ok {
		return "selectNode", []any{node.Name}
	}
	if m.nodes != nil && len(m.nodes.Submenu) > 0 && choice == m.nodes.Submenu[0] {
		return "selectBestAutoNode", nil
	}
	switch choice.ID {
	case "rule", "global", "direct":
		return "setMode", []any{choice.ID}
	}
	return "", nil
}

func petMenuBounds(work mygo.Rectangle, at mygo.Point, height int, textScale float32) mygo.Rectangle {
	// DPI is already handled by the platform. A separate accessibility text
	// size needs extra room in logical units, even at the same DPI.
	factor := math.Sqrt(max(1, float64(textScale)))
	width := int(math.Round(petMenuWidth * factor))
	maxHeight := int(math.Round(380 * factor))

	const margin = 6
	axis := func(p, origin, size, want, capacity int) (int, int) {
		length := max(1, min(want, size-2*margin))
		v := p + margin
		if v+capacity > origin+size-margin && p-origin > size/2 {
			v = p - margin - length
		}
		return max(origin+margin, min(v, origin+size-margin-length)), length
	}
	// On a narrow work area reserve space beside the pointer when a
	// readable single column still fits. At smaller sizes the Y gap wins.
	if available := max(at.X-work.X, work.X+work.Width-at.X) - 2*margin; available >= 180 {
		width = min(width, available)
	}
	x, width := axis(at.X, work.X, work.Width, width, width)
	y, height := axis(at.Y, work.Y, work.Height, min(height, maxHeight), maxHeight)
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}

func (w *petWindow) closeMenu() {
	if menu := w.quick; menu != nil {
		w.quick = nil
		w.menuVisible.Store(false)
		queuePetInput(petInput{owner: w, op: "resume"})
		menu.Destroy()
	}
}

func (d *Desktop) openPetMenu(at mygo.Point) {
	w, screen := d.pet, d.petDisplay
	if w == nil || !d.petVisible {
		return
	}
	if b := w.bounds; at.X < b.X-1 || at.X > b.X+b.Width+1 || at.Y < b.Y-1 || at.Y > b.Y+b.Height+1 {
		at = mygo.Point{X: b.X + b.Width/2, Y: b.Y + b.Height/2}
	}
	m := newPetMenu(d, d.renderedTray, currentThemePreference())
	mygo.RunOnMain(func() {
		if d.stopping.Load() {
			return
		}
		w.closeMenu()
		b := petMenuBounds(screen.WorkArea, at, m.initialHeight(), 1)
		menu := mygo.NewWindow(mygo.WindowOptions{
			Title: "YouYu 桌宠快捷菜单", Panel: true, Hidden: true, Frameless: true, Transparent: true,
			DisableResize: true, DisableMove: true, Vibrancy: mygo.VibrancyMenu,
			X: b.X, Y: b.Y, Width: b.Width, Height: b.Height, Content: ui.View(m.view),
		})
		w.quick = menu
		w.menuVisible.Store(true)
		menu.OnClosed(func() {
			if w.quick == menu {
				w.quick = nil
				w.menuVisible.Store(false)
				queuePetInput(petInput{owner: w, op: "resume"})
			}
		})
		var closing bool
		m.done = func(choice *mygo.MenuItem) {
			if closing || w.quick != menu {
				return
			}
			if choice != nil && m.pending.Peek() != nil {
				return
			}
			if op, args := m.selection(choice); op != "" {
				if shownPet != w || d.stopping.Load() {
					return
				}
				m.pending.Set(choice)
				go func() {
					refresh := d.runTrayCall(op, args...)
					var v traySnapshotView
					if refresh != nil {
						v = refresh.menuView()
					}
					menu.Update(func() {
						if closing || w.quick != menu || d.stopping.Load() {
							return
						}
						if refresh != nil {
							m.applied(d, v)
						} else {
							m.pending.Set(nil)
						}
					})
				}()
				return
			}
			closing = true
			// AppKit and Win32 can send blur while dispatching an input frame.
			menu.Update(func() {
				if w.quick != menu {
					return
				}
				w.closeMenu()
				if choice != nil && shownPet == w && !d.stopping.Load() {
					choice.Click(choice, nil)
				}
			})
		}
		menu.OnBlur(func() { m.done(nil) })
		configurePetMenu(menu, m.theme)
		positionWindow(menu, b, screen.ScaleFactor)
		m.fit = func(height int, scale float32) {
			next := petMenuBounds(screen.WorkArea, at, height, scale)
			if next == b {
				return
			}
			b = next
			menu.Update(func() {
				if w.quick == menu && !closing && next == b {
					positionWindow(menu, next, screen.ScaleFactor)
				}
			})
		}
		menu.Show()
		menu.Invalidate()
	})
}

func (m *petMenu) initialHeight() int {
	h := 14 + 34 + 11
	if m.node != "" {
		h += 20
	}
	for _, it := range m.pages[0].items {
		if it.ID == "mode" {
			h += 42
		} else if it.Type == mygo.MenuItemSeparator {
			h += 11
		} else {
			h += 34
		}
	}
	return h
}

func (m *petMenu) back(keyboard bool) {
	if len(m.pages) == 1 {
		m.done(nil)
		return
	}
	m.pages = m.pages[:len(m.pages)-1]
	parent := m.pages[len(m.pages)-1]
	parent.direction = -1
	parent.focusVisible = keyboard
	parent.focus, parent.anchor = parent.anchor, nil
	m.current.Set(parent)
}

func (m *petMenu) choose(item *mygo.MenuItem) {
	m.chooseFrom(m.pages[len(m.pages)-1], item)
}

func (m *petMenu) chooseFrom(page *petMenuPage, item *mygo.MenuItem) {
	if m.pending.Peek() != nil || item.Disabled || page != m.pages[len(m.pages)-1] {
		return
	}
	if item == m.nodes && m.loadNodes != nil {
		item.Submenu = m.loadNodes()
		m.loadNodes = nil
	}
	if len(item.Submenu) > 0 {
		page.anchor = item
		m.pages = append(m.pages, &petMenuPage{direction: 1, focusVisible: page.focusVisible, title: item.Label, items: petMenuGroups(item.Submenu)})
		m.current.Set(m.pages[len(m.pages)-1])
	} else if item.Click != nil && !item.Disabled {
		m.done(item)
	}
}

// A subscription may contain thousands of favorites. Only one bounded
// group needs to be shaped and laid out, even at large accessibility sizes.
func petMenuGroups(items []*mygo.MenuItem) []*mygo.MenuItem {
	const limit = 40
	if len(items) <= limit {
		return items
	}
	var groups []*mygo.MenuItem
	for len(items) > 0 {
		n := 0
		for n < len(items) && items[n].Type == mygo.MenuItemRadio {
			n++
		}
		if n <= limit {
			n = max(1, n)
			groups = append(groups, items[:n]...)
			items = items[n:]
			continue
		}
		for start := 0; start < n; start += limit {
			end := min(n, start+limit)
			list := items[start:end]
			label := fmt.Sprintf("节点 %d–%d", start+1, end)
			for _, node := range list {
				if node.Checked {
					label += "（当前）"
					break
				}
			}
			groups = append(groups, &mygo.MenuItem{Label: label, Submenu: list})
		}
		items = items[n:]
	}
	return groups
}

type petMenuColors struct{ fill, text, muted, hover, line, selected, ok, danger s.Color }

func (m *petMenu) palette(c *ui.Context) petMenuColors {
	dark := m.theme == "dark" || m.theme != "light" && c.Theme().Dark
	h := s.Hex
	p := petMenuColors{h("#ffffff"), h("#1e162a"), h("#5d556b"), h("#eeeaf7"), h("#dedbe6"), h("#6539a3"), h("#20bf91"), h("#a62f56")}
	if dark {
		p = petMenuColors{h("#252230"), h("#f3effa"), h("#cec6de"), h("#433953"), h("#514c5c"), h("#d2b4fc"), h("#73dbac"), h("#ff9cb4")}
	}
	if c.Preferences().HighContrast {
		p.muted = p.text
		p.line = p.text
	} else if c.Vibrancy().Get() {
		p.fill = p.fill.Alpha(.9)
	}
	return p
}

func (m *petMenu) view() {
	c := ui.Current()
	m.active = ui.NewMemo(func() int {
		m.revision.Get()
		target := m.preview.Get()
		if pending := m.pending.Get(); target == nil && pending != nil && pending.ID != "" {
			target = pending
		}
		for _, item := range m.pages[0].items {
			if item.ID != "mode" {
				continue
			}
			for i, option := range item.Submenu {
				if option == target || target == nil && option.Checked {
					return i
				}
			}
		}
		return 0
	})
	m.position = ui.AnimateTo(func() float32 { return float32(m.active.Get()) }, ui.Animation{Duration: 110 * time.Millisecond})
	ui.Shortcut(0, ui.KeyEscape, func() { m.back(true) })
	root := c.Root().Style(s.Radius(15), s.Overflow(s.Clip), s.Background(func() s.Color { return m.palette(c).fill })).Role(ui.RoleMenu).Label("桌宠快捷菜单")
	root.ChildExit(s.Dynamic(func() s.Attr {
		return s.X(-m.current.Get().direction * c.Size().Get().Width)
	}))
	ui.For(func() []*petMenuPage { return []*petMenuPage{m.current.Get()} }, func(p *petMenuPage) *petMenuPage { return p }, func(page *petMenuPage) {
		if page.scroll == nil {
			page.scroll = ui.NewScrollState()
		}
		x := page.direction * c.Size().Peek().Width
		col := ui.Column().Style(s.Size(s.Fill), s.MinWidth(0), s.Padding(7), s.Overflow(s.Clip),
			ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 240 * time.Millisecond}, Pose: true}),
			s.Enter(s.X(x)), s.Exit(s.X(-x))).FocusGroup(ui.Vertical)
		col.Children(func() {
			if page != m.pages[0] {
				col.OnShortcut(0, ui.KeyLeft, func() { m.back(true) })
			}
			ui.Dynamic(func() {
				if page == m.pages[0] {
					m.revision.Get()
				}
				m.column(page, m.palette(c), c.Preferences().TextScale)
			})
		})
	})
}

func (m *petMenu) column(page *petMenuPage, p petMenuColors, scale float32) {
	parent := page == m.pages[0]
	if !parent {
		ui.Column().Style(s.Width(s.Fill), s.NoShrink(true)).Children(func() {
			btn := ui.ButtonBase().Style(s.MinHeight(34), s.Width(s.Fill), s.Justify(s.Start), s.Padding(5, 10), s.Gap(9)).Role(ui.RoleMenuItem).Label("返回" + page.title)
			btn.OnClick(func() { m.back(btn.FocusVisible()) })
			stylePetButton(btn, p)
			btn.Children(func() {
				petIcon("back", p.selected)
				ui.Text(page.title).Style(s.FontSize(14*scale), s.FontWeight(600), s.TextColor(p.text), s.Grow(1), s.MinWidth(0))
				ui.Dynamic(func() {
					if m.pending.Get() != nil {
						ui.Text("切换中…").Style(s.FontSize(12*scale), s.TextColor(p.muted), s.NoShrink(true))
					} else if scale < 1.4 {
						ui.Text("返回").Style(s.FontSize(12*scale), s.TextColor(p.selected), s.NoShrink(true))
					}
				})
			})
			petDivider(p)
		})
	}
	ui.ScrollView().Style(s.Size(s.Fill)).TrackScroll(page.scroll).Children(func() {
		body := ui.Column().Style(s.Width(s.Fill), s.NoShrink(true))
		if parent {
			// Only the root sizes the panel. Submenus share its viewport.
			ui.Effect(func() {
				h := body.Size().Get().Height
				if m.current.Get() == page && h > 0 && m.fit != nil {
					m.fit(14+int(math.Ceil(float64(h))), scale)
				}
			})
		}
		body.Children(func() {
			if parent {
				m.header(p, scale)
				petDivider(p)
			}
			for _, item := range page.items {
				switch {
				case item.Type == mygo.MenuItemSeparator:
					petDivider(p)
				case item.ID == "mode":
					m.modePicker(p, scale, item)
				default:
					m.row(p, scale, page, item)
				}
			}
		})
	})
}

func (m *petMenu) modePicker(p petMenuColors, scale float32, item *mygo.MenuItem) {
	ui.Row().Style(s.Padding(4, 3), s.Width(s.Fill), s.NoShrink(true)).Children(func() {
		track := ui.Row().Style(s.Grow(1), s.MinWidth(0), s.Radius(9), s.Background(p.hover), s.Padding(3)).Role(ui.RoleRadioGroup).Label(item.Label).FocusGroup(ui.Horizontal)
		options := item.Submenu
		choose := func(v *mygo.MenuItem) {
			if m.pending.Peek() == nil && !v.Checked && !v.Disabled {
				m.done(v)
			}
		}
		ui.Watch(m.position.Get, func(_, _ float32) { track.Repaint() })
		track.Draw(func(painter *ui.Painter, r ui.Rect) {
			width := (r.W - 6) / float32(len(options))
			thumb := ui.Rect{X: r.X + 3 + m.position.Peek()*width, Y: r.Y + 3, W: width, H: r.H - 6}
			painter.Shadow(thumb, 6, 0, 1, 2, 0, p.text.Alpha(.12))
			painter.Fill(thumb, p.fill, 6)
		})
		track.Children(func() {
			buttons := make([]ui.Element, len(options))
			for i, option := range options {
				btn := ui.ButtonBase().Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.MinHeight(28), s.Padding(3, 0), s.Radius(6),
					s.When(func() bool { return m.active.Get() != i }, s.Hover(s.Background(p.fill.Alpha(.45)))),
					s.FocusVisible(s.BorderWidth(1), s.BorderColor(p.muted))).Role(ui.RoleRadio).Checked(option.Checked).Label(option.Label).FocusRing(false)
				buttons[i] = btn
				m.pages[0].remember(btn, option)
				btn.OnClick(func() { choose(option) })
				btn.OnShortcut(0, ui.KeyRight, func() { buttons[(i+1)%len(buttons)].Focus() })
				btn.OnShortcut(0, ui.KeyLeft, func() { buttons[(i+len(buttons)-1)%len(buttons)].Focus() })
				btn.OnPointer(func(ev ui.PointerEvent) {
					if ev.Button != 0 {
						return
					}
					r := track.Bounds()
					var hit *mygo.MenuItem
					if r.Contains(ev.Window) && r.W > 6 {
						cell := (r.W - 6) / float32(len(options))
						hit = options[max(0, min(len(options)-1, int((ev.Window.X-r.X-3)/cell)))]
					}
					switch ev.Kind {
					case ui.PointerMove:
						m.preview.Set(hit)
					case ui.PointerRelease, ui.PointerCancel:
						m.preview.Set(nil)
						if ev.Kind == ui.PointerRelease && hit != nil && hit != option {
							choose(hit)
						}
					}
				})
				btn.Children(func() {
					ui.Text(option.Label).Style(s.FontSize(13*scale), s.FontWeight(600), s.TextColor(func() s.Color {
						if m.active.Get() == i {
							return p.selected
						}
						return p.muted
					}))
				})
			}
		})
	})
}

type routeLabel struct {
	text string
	flag *ui.SVG
}

func (m *petMenu) route(item *mygo.MenuItem) routeLabel {
	if m.labels == nil || item.Type != mygo.MenuItemRadio || item.Label == "自动节点" {
		return routeLabel{text: item.Label}
	}
	if v, ok := m.labels[item]; ok {
		return v
	}
	name, flag := petRoute(item.Label)
	v := routeLabel{name, flag}
	m.labels[item] = v
	return v
}

func (m *petMenu) header(p petMenuColors, scale float32) {
	ui.Column().Style(s.Width(s.Fill), s.Padding(5, 10), s.Gap(3)).Children(func() {
		ui.Row().Style(s.Align(s.Center), s.Gap(8), s.MinHeight(24)).Children(func() {
			dot := p.muted
			if m.connected {
				dot = p.ok
			}
			ui.Row().Style(s.Width(20), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Box().Style(s.Size(8), s.Radius(4), s.Background(dot)) })
			ui.Text(m.status).Style(s.FontWeight(600), s.FontSize(14*scale), s.TextColor(p.text), s.Grow(1))
			if m.tun {
				ui.Text("TUN").Style(s.FontSize(12*scale), s.TextColor(p.muted), s.NoShrink(true))
			}
		})
		if m.node != "" {
			ui.Row().Style(s.Align(s.Center), s.Gap(7)).Children(func() {
				if m.flag != nil {
					petMenuFlag(m.flag)
				}
				ui.Text(m.node).Style(s.Grow(1), s.MinWidth(0), s.FontSize(13*scale), s.TextColor(p.text))
				if m.delay != "" {
					ui.Text(m.delay).Style(s.NoShrink(true), s.FontSize(12*scale), s.TextColor(p.muted))
				}
			})
		}
	})
}

func petMenuFlag(flag *ui.SVG) {
	ui.Image(flag).Style(s.Size(20, 15), s.Radius(2), s.Overflow(s.Clip), s.NoShrink(true))
}

func petDivider(p petMenuColors) {
	ui.Column().Style(s.Padding(5, 9), s.NoShrink(true)).Children(func() { ui.Box().Style(s.Width(s.Fill), s.Height(1), s.Background(p.line)) })
}

func stylePetButton(btn ui.Element, p petMenuColors) {
	btn.FocusRing(false).Style(s.Radius(9), s.Hover(s.Background(p.hover)), s.FocusVisible(s.Background(p.hover), s.BorderWidth(1), s.BorderColor(p.muted)), s.Pressed(s.Background(p.selected.Alpha(.23))))
}

func (page *petMenuPage) remember(btn ui.Element, item *mygo.MenuItem) {
	if page.focus == item || page.focus == nil && item == page.items[0] {
		btn.AutoFocus(ui.FocusOptions{FocusVisible: page.focusVisible})
	}
	btn.OnFocus(func(on bool) {
		if on {
			page.focus = item
			page.focusVisible = btn.FocusVisible()
		}
	})
}

func (m *petMenu) row(p petMenuColors, scale float32, page *petMenuPage, item *mygo.MenuItem) {
	node, isNode := m.details[item]
	route := m.route(item)
	label := route.text
	delay := ""
	fastest := isNode && node.Name == m.fastest
	if node.Delay > 0 {
		delay = fmt.Sprintf("%d ms", node.Delay)
		label += " " + delay
	}
	if fastest {
		label += " 最快"
	}
	btn := ui.ButtonBase().Style(s.MinHeight(34), s.Width(s.Fill), s.Padding(6, 10), s.Gap(10), s.Justify(s.Start)).
		Role(ui.RoleMenuItem).Label(label).Disabled(item.Disabled).OnClick(func() { m.chooseFrom(page, item) })
	if item.Type == mygo.MenuItemRadio {
		btn.Role(ui.RoleMenuItemRadio).Checked(item.Checked)
	}
	submenu := item == m.nodes || len(item.Submenu) > 0
	if submenu {
		// MyGo clears hover and focus when the exiting page stops accepting input.
		btn.Style(s.Dynamic(func() s.Attr {
			if m.current.Get() == page || page.anchor != item {
				return s.Attr{}
			}
			bg := s.Background(p.selected.Alpha(.23))
			if page.focusVisible {
				return s.Of(bg, s.BorderWidth(1), s.BorderColor(p.muted))
			}
			return bg
		}))
		btn.OnShortcut(0, ui.KeyRight, func() { page.focusVisible = true; m.chooseFrom(page, item) })
		ui.Watch(m.current.Get, func(active, prev *petMenuPage) {
			if prev != nil && page == active && page.focus == item {
				btn.AutoFocus(ui.FocusOptions{FocusVisible: page.focusVisible})
			}
		})
	}
	page.remember(btn, item)
	stylePetButton(btn, p)
	btn.Children(func() {
		icon, ink, tone := item.ID, p.muted, p.text
		if item.Type == mygo.MenuItemRadio && route.text == "自动节点" {
			icon = "auto"
		}
		if item.ID == "power" && m.connected {
			ink, tone = p.danger, p.danger
			btn.Style(s.Hover(s.Background(p.danger.Alpha(.13))), s.Pressed(s.Background(p.danger.Alpha(.13))))
		}
		if item.Checked {
			if !isNode {
				icon = "check"
			}
			ink, tone = p.selected, p.selected
		}
		if route.flag != nil {
			petMenuFlag(route.flag)
		} else {
			petIcon(icon, ink)
		}
		ui.Text(route.text).Style(s.Grow(1), s.MinWidth(0), s.FontSize(14*scale), s.TextColor(tone))
		if isNode {
			if fastest {
				ui.Text("最快").Style(s.NoShrink(true), s.FontSize(12*scale), s.TextColor(p.muted))
			}
			if delay != "" {
				ui.Text(delay).Style(s.NoShrink(true), s.FontSize(12*scale), s.TextColor(p.muted))
			}
			if item.Checked {
				petIcon("check", ink)
			} else {
				ui.Box().Style(s.Size(16), s.NoShrink(true))
			}
		}
		if submenu {
			petIcon("next", p.muted)
		}
	})
}

var petIcons = map[string]*ui.SVG{
	"auto":  menuSymbol("M12 2l2.3 7.7L22 12l-7.7 2.3L12 22l-2.3-7.7L2 12l7.7-2.3Z"),
	"nodes": menuSymbol("M4 8h16l-4-4 M20 16H4l4 4"),
	"power": menuSymbol("M12 3v8 M6 6a9 9 0 1 0 12 0"),
	"open":  menuSymbol("M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2 M3 9h18M9 9v11"),
	"hide":  menuSymbol("M3 3l18 18 M9 5.5a11 11 0 0 1 13 6.5 17 17 0 0 1-3.2 4.1 M15.4 18.4A11.1 11.1 0 0 1 2 12a19 19 0 0 1 3.5-4.8 M10 10a3 3 0 0 0 4 4"),
	"next":  menuSymbol("M9 5l7 7-7 7"),
	"back":  menuSymbol("M15 5l-7 7 7 7"),
	"check": menuSymbol("M4 12l5 5L20 6"),
	"test":  menuSymbol("M2 12h5l3-8 4 16 3-8h5"),
}

func menuSymbol(path string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-linecap="round" stroke-linejoin="round" stroke-width="1.75"><path d="` + path + `"/></svg>`))
}

func petIcon(name string, ink s.Color) {
	if icon := petIcons[name]; icon != nil {
		ui.Icon(icon).Style(s.FontSize(16), s.Size(16), s.NoShrink(true), s.TextColor(ink))
	} else {
		ui.Box().Style(s.Size(16), s.NoShrink(true))
	}
}
