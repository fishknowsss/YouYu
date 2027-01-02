package main

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

const petMenuWidth = 278

type petMenuPage struct {
	title        string
	items        []*mygo.MenuItem
	scroll       ui.ScrollState
	focus        *mygo.MenuItem
	focused      bool
	width, scale float32
	height       int
	anchor       *mygo.MenuItem
	direction    float32
	exit         ui.Motion
}

// All navigation stays inside one native panel. The items are a snapshot,
// separate from the tray's live menu and never registered as web commands.
type petMenu struct {
	status, node, delay, theme string
	connected, tun             bool
	nodes                      *mygo.MenuItem
	loadNodes                  func() []*mygo.MenuItem
	pages                      []*petMenuPage
	details                    map[*mygo.MenuItem]trayNodeView
	done                       func(*mygo.MenuItem)
	fit                        func(int, float32)
	flag                       *ui.SVG
	labels                     map[*mygo.MenuItem]routeLabel
	modeFocus                  *mygo.MenuItem
	preview                    *mygo.MenuItem
	pending                    *mygo.MenuItem
	fastest                    string
}

func newPetMenu(d *Desktop, v traySnapshotView, theme string) *petMenu {
	m := &petMenu{theme: theme}
	m.setView(d, v)
	return m
}

func (m *petMenu) setView(d *Desktop, v traySnapshotView) {
	*m = petMenu{theme: m.theme, done: m.done, fit: m.fit, connected: v.Status == "running", fastest: v.FastestName}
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
	m.setView(d, v)
	root.items = m.pages[0].items
	root.anchor, root.focus = nil, nil
	root.direction = 0
	if fromList {
		root.direction = -1
		root.focus = m.nodes
	}
	m.pages[0] = root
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
			if choice != nil && m.pending != nil {
				return
			}
			if op, args := m.selection(choice); op != "" {
				if shownPet != w || d.stopping.Load() {
					return
				}
				m.pending = choice
				menu.Invalidate()
				go func() {
					refresh := d.runTrayCall(op, args...)
					var v traySnapshotView
					if refresh != nil {
						v = refresh.menuView()
					}
					mygo.RunOnMain(func() {
						if closing || w.quick != menu || d.stopping.Load() {
							return
						}
						if refresh != nil {
							m.applied(d, v)
						} else {
							m.pending = nil
						}
						menu.Invalidate()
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

func (m *petMenu) back() {
	if len(m.pages) == 1 {
		m.done(nil)
		return
	}
	m.pages = m.pages[:len(m.pages)-1]
	parent := m.pages[len(m.pages)-1]
	parent.direction = -1
	parent.focus, parent.anchor = parent.anchor, nil
}

func (m *petMenu) choose(item *mygo.MenuItem) {
	m.chooseFrom(m.pages[len(m.pages)-1], item)
}

func (m *petMenu) chooseFrom(page *petMenuPage, item *mygo.MenuItem) {
	if m.pending != nil || item.Disabled || page != m.pages[len(m.pages)-1] {
		return
	}
	if item == m.nodes && m.loadNodes != nil {
		item.Submenu = m.loadNodes()
		m.loadNodes = nil
	}
	if len(item.Submenu) > 0 {
		page.anchor = item
		// A nested list can leave in either direction. Its last frame owns
		// the exit motion until MyGo removes that page from the tree.
		if page.exit.X > 0 {
			page.exit.X = -page.exit.X
		}
		m.pages = append(m.pages, &petMenuPage{direction: 1, title: item.Label, items: petMenuGroups(item.Submenu)})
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

type petMenuColors struct{ fill, text, muted, hover, line, selected, ok, danger ui.Color }

func (m *petMenu) palette(c *ui.Context) petMenuColors {
	dark := m.theme == "dark" || m.theme != "light" && c.Theme().Dark
	h := ui.Hex
	p := petMenuColors{h("#ffffff"), h("#1e162a"), h("#5d556b"), h("#eeeaf7"), h("#dedbe6"), h("#6539a3"), h("#20bf91"), h("#a62f56")}
	if dark {
		p = petMenuColors{h("#252230"), h("#f3effa"), h("#cec6de"), h("#433953"), h("#514c5c"), h("#d2b4fc"), h("#73dbac"), h("#ff9cb4")}
	}
	if c.Preferences().HighContrast {
		p.muted = p.text
		p.line = p.text
	} else if c.Vibrancy() {
		p.fill = p.fill.Alpha(.9)
	}
	return p
}

func (m *petMenu) view(c *ui.Context) {
	page := m.pages[len(m.pages)-1]
	p := m.palette(c)
	scale := c.Preferences().TextScale
	c.OnShortcut(0, ui.KeyEscape, m.back)
	if len(m.pages) > 1 {
		c.OnShortcut(0, ui.KeyLeft, m.back)
	}
	if m.fit != nil {
		// Only the root sizes the panel. Every page shares its anchor and
		// viewport, including when the active row is on the last screenful.
		h := m.pages[0].height
		if h == 0 {
			h = m.initialHeight()
		}
		m.fit(h, scale)
	}
	c.Root().Radius(15).Clip().Background(p.fill).Role(ui.RoleMenu).Label("桌宠快捷菜单")
	m.column(c, page, p, scale)
}

func (m *petMenu) column(c *ui.Context, page *petMenuPage, p petMenuColors, scale float32) {
	parent := page == m.pages[0]
	col := ui.Column(c.Key(page)).Fill().MinWidth(0).Padding(7).Clip().FocusGroup(ui.Vertical)
	if !c.Preferences().ReduceMotion {
		width, _ := c.Size()
		page.exit = ui.Motion{X: float32(width), Opacity: 1}
		if parent || page.anchor != nil {
			page.exit.X = -page.exit.X
		}
		anim := ui.ElementTransition{Duration: 240 * time.Millisecond, Exit: &page.exit}
		if page.direction != 0 {
			anim.Enter = &ui.Motion{X: page.direction * float32(width), Opacity: 1}
		}
		col.Transition(anim)
	}
	col.Children(func() {
		if !parent {
			ui.Column(c).FillWidth().Shrink(0).Children(func() {
				btn := ui.ButtonBase(c).MinHeight(34).FillWidth().Justify(ui.Start).Padding(5, 10).Gap(9).Role(ui.RoleMenuItem).Label("返回" + page.title).OnClick(m.back)
				stylePetButton(btn, p)
				btn.Children(func() {
					petIcon(c, "back", p.selected)
					ui.Text(c, page.title).FontSize(14 * scale).FontWeight(600).TextColor(p.text).Grow(1).MinWidth(0)
					if m.pending != nil {
						ui.Text(c, "切换中…").FontSize(12 * scale).TextColor(p.muted).Shrink(0)
					} else if scale < 1.4 {
						ui.Text(c, "返回").Shrink(0).FontSize(12 * scale).TextColor(p.selected)
					}
				})
				petDivider(c, p)
			})
		}
		ui.Scroll(c).Fill().TrackScroll(&page.scroll).Children(func() {
			body := ui.Column(c).FillWidth().Shrink(0)
			if parent && m.fit != nil {
				width, _ := c.Size()
				if page.width != width || page.scale != scale {
					page.width, page.scale = width, scale
					c.Invalidate()
				} else if h := body.LayoutBounds().H; h > 0 {
					measured := 14 + int(math.Ceil(float64(h)))
					if page.height != measured {
						page.height = measured
						c.Invalidate()
					}
				}
			}
			body.Children(func() {
				if parent {
					m.header(c, p, scale)
					petDivider(c, p)
				}
				for _, item := range page.items {
					if item.Type == mygo.MenuItemSeparator {
						petDivider(c, p)
						continue
					}
					if item.ID == "mode" {
						m.modePicker(c, p, scale, item)
						continue
					}
					m.row(c, p, scale, page, item)
				}
			})
		})
	})
}

func (m *petMenu) modePicker(c *ui.Context, p petMenuColors, scale float32, item *mygo.MenuItem) {
	ui.Row(c.Key("mode")).Padding(4, 3).FillWidth().Shrink(0).Children(func() {
		track := ui.Row(c).Grow(1).MinWidth(0).Role(ui.RoleRadioGroup).Label(item.Label).FocusGroup(ui.Horizontal).Radius(9).Background(p.hover).Padding(3)
		x, _, inside := track.PointerPosition()
		cell := (track.LayoutBounds().W - 6) / float32(len(item.Submenu))
		hit := -1
		if inside && cell > 0 {
			hit = max(0, min(len(item.Submenu)-1, int((x-3)/cell)))
		}
		active := 0
		target := m.preview
		if target == nil && m.pending != nil && m.pending.ID != "" {
			target = m.pending
		}
		for i, option := range item.Submenu {
			if option == target || target == nil && option.Checked {
				active = i
			}
		}
		pos := track.Animate("mode", float32(active), 110*time.Millisecond)
		choose := func(v *mygo.MenuItem) {
			if m.pending == nil && !v.Checked && !v.Disabled {
				m.done(v)
			}
		}
		track.Draw(func(painter *ui.Painter, r ui.Rect) {
			width := (r.W - 6) / float32(len(item.Submenu))
			thumb := ui.Rect{X: r.X + 3 + pos*width, Y: r.Y + 3, W: width, H: r.H - 6}
			painter.Shadow(thumb, 6, 0, 1, 2, 0, p.text.Alpha(.12))
			painter.Fill(thumb, p.fill, 6)
		})
		var preview *mygo.MenuItem
		track.Children(func() {
			for i, option := range item.Submenu {
				btn := ui.ButtonBase(c.Key(option)).Width(0).Grow(1).MinWidth(0).MinHeight(28).Padding(3, 0).Center().Radius(6).Role(ui.RoleRadio).Checked(option.Checked).Label(option.Label).FocusRing(false)
				btn.OnClick(func() { choose(option) })
				if m.modeFocus == option {
					btn.Focus()
					m.modeFocus = nil
				}
				btn.OnShortcut(0, ui.KeyRight, func() { m.modeFocus = item.Submenu[(i+1)%len(item.Submenu)] })
				btn.OnShortcut(0, ui.KeyLeft, func() { m.modeFocus = item.Submenu[(i+len(item.Submenu)-1)%len(item.Submenu)] })
				if _, _, held := btn.Dragged(); held && hit >= 0 {
					preview = item.Submenu[hit]
				}
				if _, _, ended := btn.DragEnded(); ended && hit >= 0 && hit != i {
					choose(item.Submenu[hit])
				}
				ink := p.muted
				if active == i {
					ink = p.selected
				}
				if btn.Hovered() && i != active {
					btn.Background(p.fill.Alpha(.45))
				}
				if btn.FocusVisible() {
					btn.Border(1, p.muted)
				}
				btn.Children(func() {
					ui.Text(c, option.Label).FontSize(13 * scale).FontWeight(600).TextColor(ink)
				})
			}
		})
		if preview != m.preview {
			m.preview = preview
			c.Invalidate()
		}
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

func (m *petMenu) header(c *ui.Context, p petMenuColors, s float32) {
	head := ui.Column(c).FillWidth().Padding(5, 10).Gap(3)
	head.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).MinHeight(24).Children(func() {
			dot := p.muted
			if m.connected {
				dot = p.ok
			}
			ui.Row(c).Width(20).Shrink(0).Center().Children(func() { ui.Box(c).Size(8, 8).Radius(4).Background(dot) })
			ui.Text(c, m.status).FontWeight(600).FontSize(14 * s).TextColor(p.text).Grow(1)
			if m.tun {
				ui.Text(c, "TUN").FontSize(12 * s).TextColor(p.muted).Shrink(0)
			}
		})
		if m.node != "" {
			ui.Row(c).AlignItems(ui.Center).Gap(7).Children(func() {
				if m.flag != nil {
					ui.Image(c, m.flag).Size(20, 15).Radius(2).Clip().Shrink(0)
				}
				ui.Text(c, m.node).Grow(1).MinWidth(0).FontSize(13 * s).TextColor(p.text)
				if m.delay != "" {
					ui.Text(c, m.delay).Shrink(0).FontSize(12 * s).TextColor(p.muted)
				}
			})
		}
	})
}

func petDivider(c *ui.Context, p petMenuColors) {
	ui.Column(c).Padding(5, 9).Shrink(0).Children(func() { ui.Box(c).FillWidth().Height(1).Background(p.line) })
}

func stylePetButton(btn ui.Element, p petMenuColors) {
	btn.Radius(9).FocusRing(false)
	if btn.Pressed() {
		btn.Background(p.selected.Alpha(.23))
	} else if btn.Hovered() || btn.FocusVisible() {
		btn.Background(p.hover)
	}
	if btn.FocusVisible() {
		btn.Border(1, p.muted)
	}
}

func (m *petMenu) row(c *ui.Context, p petMenuColors, s float32, page *petMenuPage, item *mygo.MenuItem) {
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
	btn := ui.ButtonBase(c.Key(item)).MinHeight(34).FillWidth().Padding(6, 10).Gap(10).Justify(ui.Start).
		Role(ui.RoleMenuItem).Label(label).Disabled(item.Disabled).OnClick(func() { m.chooseFrom(page, item) })
	if item.Type == mygo.MenuItemRadio {
		btn.Role(ui.RoleMenuItemRadio).Checked(item.Checked)
	}
	submenu := item == m.nodes || len(item.Submenu) > 0
	if submenu {
		btn.OnShortcut(0, ui.KeyRight, func() { m.chooseFrom(page, item) })
	}
	if page.focus == item || !page.focused && item == page.items[0] {
		btn.Focus()
		page.focus = nil
		page.focused = true
	}
	stylePetButton(btn, p)
	btn.Children(func() {
		icon, ink, tone := item.ID, p.muted, p.text
		if item.Type == mygo.MenuItemRadio && route.text == "自动节点" {
			icon = "auto"
		}
		if item.ID == "power" && m.connected {
			ink, tone = p.danger, p.danger
			if btn.Hovered() || btn.Pressed() {
				btn.Background(p.danger.Alpha(.13))
			}
		}
		if item.Checked {
			if !isNode {
				icon = "check"
			}
			ink, tone = p.selected, p.selected
		}
		if route.flag != nil {
			ui.Image(c, route.flag).Size(20, 15).Radius(2).Clip().Shrink(0)
		} else {
			petIcon(c, icon, ink)
		}
		ui.Text(c, route.text).Grow(1).MinWidth(0).FontSize(14 * s).TextColor(tone)
		if isNode {
			if fastest {
				ui.Text(c, "最快").Shrink(0).FontSize(12 * s).TextColor(p.muted)
			}
			if delay != "" {
				ui.Text(c, delay).Shrink(0).FontSize(12 * s).TextColor(p.muted)
			}
			if item.Checked {
				petIcon(c, "check", ink)
			} else {
				ui.Box(c).Size(16, 16).Shrink(0)
			}
		}
		if submenu {
			petIcon(c, "next", p.muted)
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

func petIcon(c *ui.Context, name string, ink ui.Color) {
	if icon := petIcons[name]; icon != nil {
		ui.Icon(c, icon).FontSize(16).Size(16, 16).Shrink(0).TextColor(ink)
	} else {
		ui.Box(c).Size(16, 16).Shrink(0)
	}
}
