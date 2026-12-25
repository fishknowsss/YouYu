package main

import (
	"fmt"
	"math"
	"strings"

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
}

// All navigation stays inside one native panel. The items are a snapshot,
// separate from the tray's live menu and never registered as web commands.
type petMenu struct {
	status, node, delay, mode, theme string
	connected, tun                   bool
	nodes                            *mygo.MenuItem
	loadNodes                        func() []*mygo.MenuItem
	pages                            []*petMenuPage
	details                          map[*mygo.MenuItem]string
	done                             func(*mygo.MenuItem)
	fit                              func(int, float32)
}

func newPetMenu(d *Desktop, v traySnapshotView, theme string) *petMenu {
	m := &petMenu{theme: theme, mode: modeDisplayLabel(v.Mode), connected: v.Status == "running"}
	items := quickMenuActions(d, v, true, true)
	for _, item := range items {
		if item.ID == "nodes" {
			m.nodes = item
			m.loadNodes = func() []*mygo.MenuItem {
				m.details = make(map[*mygo.MenuItem]string)
				return nodeMenuItems(d, v, m.details)
			}
		}
	}
	if m.connected {
		m.status = "已连接"
		m.tun = v.TUN
		if v.Mode != "direct" && v.CurrentNode != "未连接" {
			m.node = strings.TrimSpace(v.CurrentNode)
			if m.node != "" && v.CurrentDelay > 0 {
				m.delay = fmt.Sprintf("%d ms", v.CurrentDelay)
			}
		}
	} else {
		m.status = formatTrayStatusLine(v)
	}
	m.pages = []*petMenuPage{{items: items}}
	return m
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
	x, width := axis(at.X, work.X, work.Width, width, width)
	y, height := axis(at.Y, work.Y, work.Height, min(height, maxHeight), maxHeight)
	return mygo.Rectangle{X: x, Y: y, Width: width, Height: height}
}

func (w *petWindow) closeMenu() {
	if menu := w.quick; menu != nil {
		w.quick = nil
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
		w.closeMenu()
		b := petMenuBounds(screen.WorkArea, at, m.initialHeight(), 1)
		menu := mygo.NewWindow(mygo.WindowOptions{
			Title: "YouYu 桌宠快捷菜单", Panel: true, Hidden: true, Frameless: true, Transparent: true,
			DisableResize: true, DisableMove: true, Vibrancy: mygo.VibrancyMenu,
			X: b.X, Y: b.Y, Width: b.Width, Height: b.Height, Content: ui.View(m.view),
		})
		w.quick = menu
		menu.OnClosed(func() {
			if w.quick == menu {
				w.quick = nil
			}
		})
		var closing bool
		m.done = func(choice *mygo.MenuItem) {
			if closing || w.quick != menu {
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
		if it.Type == mygo.MenuItemSeparator {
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
	m.pages[len(m.pages)-1].width = 0
}

func (m *petMenu) choose(item *mygo.MenuItem) {
	if item == m.nodes && m.loadNodes != nil {
		item.Submenu = m.loadNodes()
		m.loadNodes = nil
	}
	if len(item.Submenu) > 0 {
		m.pages[len(m.pages)-1].focus = item
		m.pages = append(m.pages, &petMenuPage{title: item.Label, items: petMenuGroups(item.Submenu)})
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

type petMenuColors struct{ fill, text, muted, hover, line, selected, ok ui.Color }

func (m *petMenu) palette(c *ui.Context) petMenuColors {
	dark := m.theme == "dark" || m.theme != "light" && c.Theme().Dark
	h := ui.Hex
	p := petMenuColors{h("#ffffff"), h("#1e162a"), h("#5d556b"), h("#ebe8f2"), h("#dedbe6"), h("#6539a3"), h("#116b44")}
	if dark {
		p = petMenuColors{h("#252230"), h("#f3effa"), h("#cec6de"), h("#3d364f"), h("#514c5c"), h("#d2b4fc"), h("#93e4c1")}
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
	root := c.Root().Background(p.fill).Padding(7).Role(ui.RoleMenu).Label("桌宠快捷菜单")
	root.FocusGroup(ui.Vertical)
	scroll := ui.Scroll(c.Key(page)).Fill().TrackScroll(&page.scroll)
	scroll.Children(func() {
		body := ui.Column(c.Key(page)).FillWidth().Shrink(0)
		if m.fit != nil {
			width, _ := c.Size()
			// LayoutBounds describes the previous frame. Request one more
			// measurement on entry or reflow, never a continuous resize loop.
			if page.width != width || page.scale != scale {
				page.width, page.scale = width, scale
				c.Invalidate()
			} else if h := body.LayoutBounds().H; h > 0 {
				m.fit(14+int(math.Ceil(float64(h))), scale)
			}
		}
		body.Children(func() {
			if len(m.pages) == 1 {
				m.header(c, p, scale)
			} else {
				back := ui.ButtonBase(c).MinHeight(34).FillWidth().Justify(ui.Start).Padding(5, 10).Gap(10).Role(ui.RoleMenuItem).Label("返回" + page.title).OnClick(m.back)
				stylePetButton(back, p)
				back.Children(func() {
					petIcon(c, "back", p.muted)
					ui.Text(c, page.title).FontSize(14 * scale).FontWeight(600).TextColor(p.text).Grow(1)
				})
			}
			petDivider(c, p)
			for _, item := range page.items {
				if item.Type == mygo.MenuItemSeparator {
					petDivider(c, p)
					continue
				}
				m.row(c, p, scale, page, item)
			}
		})
	})
}

func (m *petMenu) header(c *ui.Context, p petMenuColors, s float32) {
	ui.Column(c).FillWidth().Padding(5, 10).Gap(3).Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(8).MinHeight(24).Children(func() {
			dot := p.muted
			if m.connected {
				dot = p.ok
			}
			ui.Box(c).Size(8, 8).Shrink(0).Radius(4).Background(dot)
			ui.Text(c, m.status).FontWeight(600).FontSize(14 * s).TextColor(p.text).Grow(1)
			if m.tun {
				ui.Text(c, "TUN").FontSize(12 * s).TextColor(p.muted).Shrink(0)
			}
		})
		if m.node != "" {
			var row ui.Element
			if m.nodes != nil {
				row = ui.ButtonBase(c).Role(ui.RoleMenuItem).Label("切换节点 "+m.node).OnClick(func() { m.choose(m.nodes) }).OnShortcut(0, ui.KeyRight, func() { m.choose(m.nodes) })
				stylePetButton(row, p)
			} else {
				row = ui.Row(c)
			}
			row.AlignItems(ui.Start).Gap(8).Children(func() {
				ui.Text(c, m.node).Grow(1).MinWidth(0).FontSize(12 * s).TextColor(p.muted)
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
	if btn.Hovered() || btn.FocusVisible() {
		btn.Background(p.hover)
	}
	if btn.FocusVisible() {
		btn.Border(1, p.muted)
	}
}

func (m *petMenu) row(c *ui.Context, p petMenuColors, s float32, page *petMenuPage, item *mygo.MenuItem) {
	detail := m.details[item]
	if item.ID == "mode" {
		detail = m.mode
	}
	label := item.Label
	if detail != "" {
		label += " " + detail
	}
	btn := ui.ButtonBase(c.Key(item)).MinHeight(34).FillWidth().Padding(6, 10).Gap(10).Justify(ui.Start).
		Role(ui.RoleMenuItem).Label(label).Disabled(item.Disabled).OnClick(func() { m.choose(item) })
	if item.Type == mygo.MenuItemRadio {
		btn.Role(ui.RoleMenuItemRadio).Checked(item.Checked)
	}
	submenu := item == m.nodes || len(item.Submenu) > 0
	if submenu {
		btn.OnShortcut(0, ui.KeyRight, func() { m.choose(item) })
	}
	if page.focus == item || !page.focused && item == page.items[0] {
		btn.Focus()
		page.focus = nil
		page.focused = true
	}
	stylePetButton(btn, p)
	btn.Children(func() {
		icon, ink, tone := item.ID, p.muted, p.text
		if item.Checked {
			icon, ink, tone = "check", p.selected, p.selected
		}
		petIcon(c, icon, ink)
		if detail != "" && s > 1.3 && !submenu {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, item.Label).FontSize(14 * s).TextColor(tone)
				ui.Text(c, detail).FontSize(12 * s).TextColor(p.muted)
			})
		} else {
			ui.Text(c, item.Label).Grow(1).MinWidth(0).FontSize(14 * s).TextColor(tone)
			if detail != "" {
				ui.Text(c, detail).Shrink(0).FontSize(12 * s).TextColor(p.muted)
			}
		}
		if submenu {
			petIcon(c, "next", p.muted)
		}
	})
}

var petIcons = map[string]*ui.SVG{
	"nodes": menuSymbol("M4 8h16l-4-4 M20 16H4l4 4"),
	"mode":  menuSymbol("M4 7h7m4 0h5M4 17h3m4 0h9 M15 7a2 2 0 1 1-4 0 2 2 0 1 1 4 0M11 17a2 2 0 1 1-4 0 2 2 0 1 1 4 0"),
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
