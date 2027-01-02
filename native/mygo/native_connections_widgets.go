// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"encoding/base64"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

var (
	connectionProxyEdge = s.LightDark(s.Hex("#e2dfe9").MixOklab(nodeAccent, .3), s.RGBA(203, 166, 255, .3))
	netSoft             = dual("#eee6fc", "#463459")
	netLine             = dual("#ebe8f2", "#433d4e")
)

// WebKit rounds premultiplied components and opacity independently before
// applying the coverage mask. Resolve both colors against the current theme.
func desktopRuleColor(ink, bg s.Color, opacity, coverage float32) s.Color {
	mask := int(255 * max(0, min(coverage, 1)))
	mul := func(x, y int) int { return (x*y + 127) / 255 }
	source := func(v uint8) int { return mul(int(float32(v)*opacity+.5), mask) }
	inv := 255 - source(255)
	channel := func(fg, base uint8) uint8 { return uint8(min(255, source(fg)+mul(int(base), inv))) }
	return s.RGB(channel(ink.R, bg.R), channel(ink.G, bg.G), channel(ink.B, bg.B))
}

func netLineAt(x, y, w float32) { ui.Box().Style(at(x, y, w, 1), s.Background(netLine)) }

func netButton(title string, x, y, w, height float32, active, disabled bool, fn func()) ui.Element {
	b := button(title, x, y, w, height, 8, active, fn).Disabled(disabled)
	b.Children(func() {
		label(title, 12, 600, func() s.Color {
			if active {
				return on
			}
			return txt
		}())
	})
	return b
}

func netCell(v string, x, y, w, height float32, weight int, c s.Color) {
	ui.Row().Style(at(x, y, w, height), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
		ui.Text(v).Style(s.Width(s.Fill), s.FontSize(12), s.FontWeight(weight), s.TextColor(c), s.SingleLine(true), s.Ellipsis("…")).TooltipTruncated()
	})
}

func netSearch(signal *ui.Signal[string], name, placeholder string, x, y, w float32) {
	ui.TextInput(signal).Placeholder(placeholder).Label(name).Style(at(x, y, w, 32), desktopField(), s.FontSize(13), s.FontWeight(400), s.Padding(0, 27, 0, 10), s.Radius(8), s.Background(card), s.BorderWidth(1), s.BorderColor(strongLine), s.Focused(s.BorderColor(focusInk)))
	ui.DynamicOn(func() bool { return signal.Get() != "" }, func(show bool) {
		if show {
			ui.ButtonBase().Label("清除"+name).OnClick(func() { signal.Set("") }).FocusRing(false).Style(at(x+w-26, y+4, 23, 24), s.Radius(6), s.Hover(s.Background(fill)), s.FocusVisible(s.Background(netSoft))).Children(func() { label("×", 15, 600, dim) })
		}
	})
}

func netTabs(x, y, w, height float32, labels []string, selected func() int, pick func(int), disabled bool, count ...func(int) string) {
	netTabsStyled(x, y, w, height, labels, selected, pick, disabled, nil, count...)
}
func netTabsStyled(x, y, w, height float32, labels []string, selected func() int, pick func(int), disabled bool, activeInk []s.Color, count ...func(int) string) {
	unit := (w - 6) / float32(len(labels))
	group, item := ui.RoleRadioGroup, ui.RoleRadio
	if len(count) > 0 {
		group, item = ui.RoleTabList, ui.RoleTab
	}
	ui.Box().Role(group).FocusGroup(ui.Horizontal).Style(at(x, y, w, height), s.Background(fill), s.Radius(8), s.BorderWidth(1), s.BorderColor(trackLine), trackShadow.style(), s.Overflow(s.Clip)).Children(func() {
		target := thumbTarget(unit, selected)
		pos := ui.AnimateTo(func() float32 { return 2 + target() }, ui.Animation{Duration: 210 * time.Millisecond, Ease: ui.CubicBezier(.22, 1, .36, 1)})
		ui.Box().Style(at(2, 2, unit, height-6), s.Left(pos.Get), s.Background(activePill), s.Radius(5), s.BorderWidth(1), s.BorderColor(controlEdge), controlShadow.style())
		items := make([]ui.Element, len(labels))
		for i, title := range labels {
			items[i] = ui.ButtonBase().Label(title).Role(item).Checked(func() bool { return selected() == i }).Disabled(disabled).FocusRing(false).OnClick(func() { pick(i) }).OnKey(func(k ui.KeyEvent) bool {
				j := i
				switch k.Key {
				case ui.KeyHome:
					j = 0
				case ui.KeyEnd:
					j = len(labels) - 1
				case ui.KeyLeft:
					j = (i + len(labels) - 1) % len(labels)
				case ui.KeyRight:
					j = (i + 1) % len(labels)
				default:
					return false
				}
				items[j].Focus()
				pick(j)
				return true
			}).Style(at(2+float32(i)*unit, 2, unit, height-6), s.BorderWidth(1), s.BorderColor(s.Transparent), s.FocusVisible(s.BorderColor(tint)), s.Radius(6), s.Pressed(s.Scale(.975)))
			items[i].Children(func() {
				color := func() s.Color {
					if selected() == i && i < len(activeInk) {
						return activeInk[i]
					}
					if selected() == i {
						return tint
					}
					return softInk
				}
				if len(count) == 0 {
					if w == 228 || w == 124 {
						ui.Text(title).Style(s.FontSize(13), s.FontWeight(func() s.Weight {
							if selected() == i {
								return 650
							}
							return 550
						}), s.TextColor(color))
					} else {
						ui.Text(title).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(color))
					}
					return
				}
				ui.Row().Style(s.MaxWidth(unit-6), s.Align(s.Center), s.Gap(6)).Children(func() {
					ui.Text(title).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(13), s.FontWeight(600), s.TextColor(color))
					ui.Row().Style(s.MinWidth(26), s.Height(18), s.Padding(0, 2), s.Radius(9), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color {
						if selected() == i {
							return accentSoft
						}
						return raised
					}), s.BorderWidth(1), s.BorderColor(func() s.Color {
						if selected() == i {
							return connectionProxyEdge
						}
						return edge
					})).Children(func() {
						ui.Text(func() string { return count[0](i) }).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(func() s.Color {
							if selected() == i {
								return tint
							}
							return dim
						}), s.SingleLine(true), s.Ellipsis("…"))
					})
				})
			})
		}
	})
}

func connectionEmpty(top float32, title, note, actionName string, fn func()) {
	ui.Column().Style(at(0, top, 717, workspaceHeight()-2-top), s.Justify(s.Center), s.Align(s.Center), s.Gap(6)).Children(func() {
		label(title, 14, 600, dim)
		if note != "" {
			label(note, 13, 500, dim)
		}
		if fn != nil {
			ui.Row().Style(s.Padding(6, 0, 0, 0)).Children(func() {
				ui.ButtonBase().Label(actionName).FocusRing(false).OnClick(fn).Style(s.Padding(0, 12), s.Height(30), s.Radius(8), s.Background(controlFill), s.BorderWidth(1), s.BorderColor(controlEdge), controlShadow.style(), s.Hover(s.Background(controlHover)), s.FocusVisible(s.BorderColor(focusInk))).Children(func() { label(actionName, 13, 600, softInk) })
			})
		}
	})
}

func netEmpty(x, y, w, height float32, title, note, actionName string, fn func()) {
	base := height/2 - 24
	if fn != nil {
		base -= 18
	}
	ui.Box().Style(at(x, y, w, height), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(at(0, base, w, 26), s.Align(s.Center), s.Justify(s.Center)).Children(func() { label(title, 15, 650, txt) })
		ui.Row().Style(at(0, base+29, w, 21), s.Align(s.Center), s.Justify(s.Center)).Children(func() { label(note, 12, 500, dim) })
		if fn != nil {
			action(actionName, (w-126)/2, base+64, 126, 32, 8, false, fn)
		}
	})
}

type netIcons map[string]*ui.Bitmap

func (icons netIcons) bitmap(data string) *ui.Bitmap {
	const prefix = "data:image/png;base64,"
	if strings.HasPrefix(data, prefix) && len(data) < 512<<10 {
		bmp, loaded := icons[data]
		if !loaded {
			if raw, err := base64.StdEncoding.DecodeString(data[len(prefix):]); err == nil {
				bmp, _ = ui.DecodeBitmap(raw)
			}
			if len(icons) >= 96 {
				clear(icons)
			}
			icons[data] = bmp
		}
		return bmp
	}
	return nil
}

func initialForApp(name string) string {
	first := "?"
	if name != "" && name != "未识别应用" {
		first = strings.ToUpper(string([]rune(name)[0]))
	}
	return first
}
func (icons netIcons) show(name, data string, x, y, size float32) {
	if bmp := icons.bitmap(data); bmp != nil {
		ui.Image(bmp).Style(at(x, y, size, size))
		return
	}
	ui.Row().Style(at(x, y, size, size), s.Radius(size*.29), s.Background(netSoft), s.Align(s.Center), s.Justify(s.Center)).Children(func() { label(initialForApp(name), 12, 600, tint) })
}

func netAmount(v int64) string {
	if v < 0 {
		return "—"
	}
	return dashboardBytes(v)
}

func netDisplay(v string) string {
	if v == "" {
		return "—"
	}
	return v
}

func netRoute(name string, x, y, w, height float32, weight int, col s.Color) {
	route, flag := petRoute(name)
	if flag != nil {
		ui.Image(flag).Style(at(x, y+(height-flagSmallHeight)/2, flagSmallWidth, flagSmallHeight), s.Radius(flagRadius), s.Overflow(s.Clip))
		x += flagSmallWidth + flagGap
		w -= flagSmallWidth + flagGap
	}
	netCell(route, x, y, w, height, weight, col)
}
