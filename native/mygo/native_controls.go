// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"time"
)

func dual(l, d string) s.Color { return s.LightDark(s.Hex(l), s.Hex(d)) }

//go:generate node product/native-theme.mjs

var on = s.Hex("#ffffff")

// The same elevation changes with both display density and appearance.
type desktopShadows [4][]s.BoxShadow

func (sh *desktopShadows) style() s.Attr {
	return sh.when(nil, nil)
}
func (sh *desktopShadows) when(hovered func() bool, hover *desktopShadows) s.Attr {
	return sh.states(hovered, hover, nil, nil)
}
func (sh *desktopShadows) states(hovered func() bool, hover *desktopShadows, selected func() bool, active *desktopShadows) s.Attr {
	c := ui.Current()
	return s.Shadow(func() []s.BoxShadow {
		n := 0
		if c.Scale().Get() >= 1.5 {
			n += 2
		}
		if c.Theme().Dark {
			n++
		}
		if selected != nil && selected() {
			return active[n]
		}
		if hovered != nil && hovered() {
			return hover[n]
		}
		return sh[n]
	})
}

func desktopField() s.Attr {
	return s.Of(s.TextColor(txt), s.PlaceholderColor(dim), trackShadow.style())
}

func at(x, y, w, h float32) s.Attr {
	return s.Of(s.Position(s.Absolute), s.Left(x), s.Top(y), s.Width(w), s.Height(h))
}
func textAt(value string, x, y, w, height, size float32, weight int, c s.Color) {
	ui.Row().Style(at(x, y, w, height), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
		ui.Text(value).Style(s.FontWeight(weight), s.FontSize(size), s.TextColor(c), s.NoShrink(true))
	})
}
func label(str string, size float32, weight int, col s.Color) {
	ui.Text(str).Style(s.FontSize(size), s.FontWeight(weight), s.TextColor(col), s.NoShrink(true))
}
func surface(x, y, w, h, r float32) ui.Element {
	return ui.Box().Style(at(x, y, w, h), s.Background(card), s.Radius(r), s.BorderWidth(1), s.BorderColor(edge), surfaceShadow.style(), s.Overflow(s.Clip))
}
func button(name string, x, y, w, h, r float32, active bool, fn func()) ui.Element {
	bg, bd, ink, hover := controlFill, controlEdge, softInk, controlHover
	elevation := &controlShadow
	if active {
		bg, bd, ink, hover = onTint, primaryEdge, on, primaryHover
		elevation = &primaryShadow
	}
	return ui.ButtonBase().FocusRing(false).Label(name).OnClick(fn).Style(
		at(x, y, w, h), s.BorderWidth(1), s.Background(bg), s.Radius(r), s.BorderColor(bd), s.TextColor(ink), elevation.style(), s.Disabled(s.Opacity(disabledOpacity)),
		s.Hover(s.Background(hover), s.BorderColor(controlHoverEdge)),
		s.FocusVisible(s.BorderColor(focusInk)), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 150 * time.Millisecond}}))
}
func action(name string, x, y, w, h, r float32, active bool, fn func()) {
	button(name, x, y, w, h, r, active, fn).Children(func() { ui.Text(name).Style(s.FontWeight(600), s.FontSize(12)) })
}

type nativeDialog struct {
	title         string
	width, height float32
	body          func()
	shouldClose   func() bool
}

func (h *home) modal(title string, w, height float32, body func()) {
	for _, item := range h.dialogs {
		if item.Peek() == nil {
			item.Set(&nativeDialog{title: title, width: w, height: height, body: body})
			return
		}
	}
}
func (h *home) guardModal(shouldClose func() bool) {
	for i := len(h.dialogs) - 1; i >= 0; i-- {
		if d := h.dialogs[i].Peek(); d != nil {
			d.shouldClose = shouldClose
			return
		}
	}
}
func (h *home) dismiss() {
	for i := len(h.dialogs) - 1; i >= 0; i-- {
		if d := h.dialogs[i].Peek(); d != nil {
			if d.shouldClose != nil && !d.shouldClose() {
				return
			}
			d.shouldClose = nil
			h.dialogs[i].Set(nil)
			return
		}
	}
}
func (h *home) confirm(title, detail, actionName string, run func()) {
	h.modal(title, 320, 145, func() {
		ui.Text(detail).Style(at(5, 6, 310, 88), s.FontSize(13), s.TextColor(txt))
		action("取消", 121, 105, 82, 32, 8, false, h.dismiss)
		action(actionName, 213, 105, 102, 32, 8, true, func() { h.dismiss(); run() })
	})
}
func (h *home) dialogLayers() {
	for i := range h.dialogs {
		item := h.dialogs[i]
		ui.Watch(item.Get, func(current, previous *nativeDialog) {
			if current == nil && previous != nil && previous.shouldClose != nil && !previous.shouldClose() {
				item.Set(previous)
			}
		})
		ui.DialogFor(item, func(d *nativeDialog, panel ui.Element) {
			panel.Label(d.title).Style(desktopTypography(), s.Width(d.width+24), s.Height(d.height+60), s.Padding(0), s.Background(card), s.Radius(16), s.BorderWidth(1), s.BorderColor(edge)).Children(func() {
				textAt(d.title, 16, 6, d.width-42, 34, 15, 650, txt)
				action("关闭", d.width-40, 9, 52, 26, 7, false, h.dismiss)
				ui.Box().Style(at(11, 45, d.width, d.height)).Children(d.body)
			})
		})
	}
}
func (h *home) notify(msg string) {
	if h.dismissNotice != nil {
		h.dismissNotice()
	}
	h.notice.Set(msg)
	h.dismissNotice = ui.Current().After(3500*time.Millisecond, func() { h.notice.Set("") })
}
func (h *home) copyText(v string) { ui.Current().Clipboard().SetText(v); h.notify("已复制") }

func rightText(value string, x, y, w, height, size float32, weight int, color s.Color) {
	ui.Row().Style(at(x, y, w, height), s.Justify(s.End), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
		label(value, size, weight, color)
	})
}

// Keep the native thumb and its pointer capture. Flash it only while the
// viewport is moving, with the same fade and hold as desktop/scrollbar.ts.
func overlayScroll(el ui.Element) {
	c := ui.Current()
	state := ui.NewScrollState()
	el.TrackScroll(state).ScrollbarInsets(s.Pad(9, 0))
	alpha := ui.NewAnimated(0, ui.Animation{Duration: railFadeInMS * time.Millisecond})
	ui.Watch(state.Y, func(float32, float32) {
		el.KeepScrollbars(true)
		alpha.Set(railShown)
		ui.OnCleanup(c.After(railHoldMS*time.Millisecond, func() {
			alpha.Animate(0, ui.Animation{Duration: railFadeOutMS * time.Millisecond})
		}))
	})
	ui.Effect(func() {
		a := alpha.Get()
		if a == 0 && alpha.Settled() {
			el.KeepScrollbars(false)
		}
		el.ScrollbarStyle(ui.ScrollbarStyle{TrackWidth: railWidth, ThumbWidth: railThumbWidth, MinLength: 26, Flush: true, Thumb: scrollInk.Alpha(a), Hover: scrollInk.Alpha(railHovered), Active: scrollInk.Alpha(railPressed)})
	})
}

func (sh desktopShadows) raisedBy(extra s.BoxShadow) desktopShadows {
	for i, layers := range sh {
		sh[i] = append(layers[:len(layers):len(layers)], extra)
	}
	return sh
}
