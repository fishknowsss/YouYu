// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"math"
	"runtime"
	"slices"
	"strings"
	"time"
)

var easyGear = ui.MustParseSVG([]byte(gearSVG))
var capsuleShadow = controlShadow.raisedBy(s.BoxShadow{Y: 3, Blur: 7, Color: s.RGBA(20, 16, 30, .06)})
var capsuleHoverShadow = controlHoverShadow.raisedBy(s.BoxShadow{Y: 5, Blur: 10, Color: s.RGBA(20, 16, 30, .07)})
var easyDown = ui.MustParseSVG([]byte(downSVG))

func (h *home) view() {
	if css, ok := any(ui.Current()).(interface{ UseDesktopCSS() }); ok {
		css.UseDesktopCSS()
	}
	ui.OnCleanup(func() { h.marks = marks{} })
	h.data = ui.NewSignal(h.initial)
	h.initial = nil
	h.rates = ui.NewSignalFunc([]biz.RateSample(nil), slices.Equal[[]biz.RateSample])
	h.draft = ui.NewSignal("")
	h.filter = ui.NewSignal("")
	h.busy = ui.NewSignal("")
	h.notice = ui.NewSignal("")
	h.message = ui.NewSignal(easyMessage{})
	h.portSeen = ui.NewSignal(acknowledgedPort.Load())
	for i := range h.dialogs {
		h.dialogs[i] = ui.NewSignal[*nativeDialog](nil)
	}
	h.visible = ui.NewSignal(true)
	h.page = ui.NewSignal(0)
	h.pro = ui.NewSignal(h.aim)
	h.all = ui.NewSignal(false)
	h.initMotion()
	h.hovered = ui.NewSignal(false)
	h.press = ui.NewAnimated(1, ui.Animation{Duration: 100 * time.Millisecond})
	h.picker = ui.NewAnimated(0, ui.Animation{Duration: 300 * time.Millisecond, Ease: ui.CubicBezier(.2, .78, .18, 1)})
	ui.Effect(func() {
		if !h.pro.Get() && h.page.Get() == 1 {
			h.picker.Set(1)
		} else {
			h.picker.Set(0)
		}
	})
	ui.Effect(func() {
		if !h.pro.Get() && h.data.Get().Status == "failed" && h.page.Get() != 0 {
			h.page.Set(0)
		}
	})
	h.colorMix = ui.NewAnimated(0, ui.Animation{Duration: 120 * time.Millisecond})
	h.preferences()

	c := ui.Current()
	h.connected = ui.NewSignal(false)
	running := h.data.Peek().Status == "running"
	ui.Watch(func() bool { return h.data.Get().Status == "running" }, func(active, _ bool) {
		if active && !running {
			h.connected.Set(true)
			ui.OnCleanup(c.After(powerHoldMS*time.Millisecond, func() { h.connected.Set(false) }))
		} else {
			h.connected.Set(false)
		}
		running = active
	})
	theme := ui.NewMemo(func() string { return h.setting("themePreference").(string) })
	ui.Effect(func() {
		switch theme.Get() {
		case "light":
			c.SetTheme(ui.LightTheme())
		case "dark":
			c.SetTheme(ui.DarkTheme())
		default:
			c.SetTheme(nil)
		}
	})
	ui.Effect(func() {
		mix := float32(0)
		switch h.phase() {
		case "running":
			mix = 1
		case "starting":
			mix = .74
		case "stopping":
			mix = .48
		case "failed":
			mix = .38
		}
		if h.hovered.Get() {
			mix = max(.84, mix)
		}
		h.colorMix.Set(mix)
	})
	ui.Effect(func() {
		if h.moving.Get() >= 0 {
			return
		}
		sz, z := c.Size().Get(), c.Zoom()
		if sz.Width <= 0 || sz.Height <= 0 {
			return
		}
		width, height := float32(380), float32(420)
		if h.pro.Get() {
			width, height = 900, 600
		}
		target := min(1, sz.Width*z/width, sz.Height*z/height)
		if math.Abs(float64(z-target)) > .0001 {
			c.SetZoom(target)
		}
	})
	ui.Box().Style(desktopTypography(), s.Size(s.Fill), s.Background(paper), s.Overflow(s.Clip)).Children(func() {
		ui.DynamicOn(h.pro.Get, func(pro bool) {
			width, height := float32(380), float32(420)
			if pro {
				width, height = 900, 600
			}
			ui.Box().Style(s.Position(s.Absolute), s.Left(func() float32 { return max(0, (c.Size().Get().Width-width)/2) }), s.Top(func() float32 { return max(0, (c.Size().Get().Height-height)/2) }), s.Width(width), s.Height(height)).Children(func() {
				if pro {
					h.professional()
				} else {
					h.easy()
				}
				var layer ui.Element
				ui.Box().Ref(&layer).Style(s.Position(s.Absolute), s.Size(s.Fill)).PassThrough(true).Draw(h.paint)
				appearance := ui.NewMemo(func() [3]bool {
					d := h.data.Get()
					return [3]bool{d.Status == "running", hasNativeSource(d), d.Status == "failed"}
				})
				ui.Effect(func() {
					h.moving.Get()
					h.page.Get()
					appearance.Get()
					h.picker.Get()
					h.busy.Get()
					h.press.Get()
					h.colorMix.Get()
					layer.Repaint()
				})
				ui.DynamicOn(func() string {
					if !pro && (h.easyHasNotice() || h.data.Get().Status == "failed") {
						return ""
					}
					return h.notice.Get()
				}, func(msg string) {
					if msg != "" {
						x, y, w, ht := float32(18), height-58, float32(344), float32(44)
						if pro {
							x, y, w, ht = 304, 7, 374, 39
						} else if h.page.Peek() != 0 {
							x, y, w, ht = 112, 51, 159, 29
						}
						ui.Row().PassThrough(true).Style(at(x, y, w, ht), s.Align(s.Center), s.Justify(s.Center), s.Padding(0, 8), s.Background(card), s.Radius(10), s.BorderColor(edge), s.BorderWidth(1), controlShadow.style()).Children(func() {
							ui.Text(msg).PassThrough(true).Style(s.FontSize(12), s.MaxLines(2), s.Ellipsis("…"), s.TextColor(txt))
						})
					}
				})
				if !pro {
					h.easyNotice()
				}
				h.portNotice(width, height)
			})
		})
		h.modeButton(c)
	})
	h.dialogLayers()
	if runtime.GOOS != "darwin" {
		for i, key := range []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.KeyR, ui.KeyComma, ui.KeyW} {
			ui.Shortcut(ui.Cmd, key, func() {
				h.shortcut([]string{"page:1", "page:2", "page:3", "page:4", "page:5", "page:6", "page:7", "refresh", "settings", "hide"}[i])
			})
		}
	}
	sequence := [...]ui.Key{ui.KeyUp, ui.KeyUp, ui.KeyDown, ui.KeyDown, ui.KeyLeft, ui.KeyRight, ui.KeyLeft, ui.KeyRight, ui.KeyB, ui.KeyA}
	pos := 0
	ui.Watch(func() ui.Key {
		keys := c.KeysDown()
		if len(keys) != 1 {
			return ui.KeyUnknown
		}
		return keys[0]
	}, func(k, _ ui.Key) {
		if k == ui.KeyUnknown {
			return
		}
		if c.FocusTakesText() || c.FocusInOverlay() {
			pos = 0
			return
		}
		if k == sequence[pos] {
			pos++
			if pos == len(sequence) {
				pos = 0
				h.toggle()
			}
		} else {
			pos = 0
			if k == sequence[0] {
				pos++
			}
		}
	})
	ui.Shortcut(0, ui.KeyEscape, func() {
		if !h.pro.Peek() && h.dialogs[0].Peek() == nil {
			h.page.Set(0)
		}
	})
}

func (h *home) easy() {
	previousPanel := 0
	ui.Box().DragWindow().Style(at(0, 0, 380, titleBarHeight))
	ui.Box().Style(at(0, 0, 380, 420), ui.LiveOpacity(h.fading(205))).Children(func() {
		ui.DynamicOn(func() int {
			if h.data.Get().Status == "failed" {
				return -1
			}
			return h.page.Get()
		}, func(page int) {
			returnTo := previousPanel
			previousPanel = page
			switch page {
			case -1:
				h.easyRecovery()
			case 1, 6:
				ease := ui.CubicBezier(.2, .78, .18, 1)
				reveal := ui.NewAnimated(0, ui.Animation{Duration: 300 * time.Millisecond, Ease: ease})
				reveal.Set(1)
				ui.Box().Style(at(0, 0, 380, 420), ui.LiveOpacity(reveal)).Children(func() {
					if page == 1 {
						h.easyNodes()
					} else {
						h.easySettings()
					}
				})
			default:
				ui.ButtonBase().Label("进入专业视图").TabStop(false).OnClick(func() {
					h.unlockClicks++
					if h.unlockClicks == 7 {
						h.toggle()
					}
				}).Style(at(0, 368, 52, 52))
				ui.DynamicOn(func() bool {
					d := h.data.Get()
					return !hasNativeSource(d) && d.Status != "failed" && d.Status != "running"
				}, func(empty bool) {
					if empty {
						h.onboarding()
						return
					}
					h.easyPower()
					ui.DynamicOn(h.easyHasNotice, func(shown bool) {
						if !shown {
							h.easyUpdate()
						}
					})
					width := ui.NewMemo(func() float32 {
						d := h.data.Get()
						name, flag := petRoute(nodeName(d))
						measure := func(text string, size, weight int) float32 {
							return ui.ShapeText(text, s.Of(desktopTypography(), s.FontSize(size), s.LineHeight(float32(easyLine)/float32(size)), s.FontWeight(weight), s.SingleLine(true)), 0).Width
						}
						w := float32(15+13+14+easyGap) + measure(name, easyNodeSize, 600)
						if flag != nil {
							w += flagSmallWidth + flagGap
						}
						if delay := h.easyDelay(); delay != "" {
							w += easyGap + measure(delay, easySmallSize, 600)
						}
						if mode := easyMode(d); mode != "" {
							w += easyGap + measure(mode, easySmallSize, easyModeWeight)
						}
						return min(324, float32(math.Ceil(float64(w))))
					})
					capsuleHover := ui.NewSignal(false)
					capsule := button("选择节点", 71, 298, 238, easyHeight, easyRadius, false, func() { h.openPage(1) })
					if returnTo == 1 {
						capsule.AutoFocus(ui.FocusOptions{PreventScroll: true})
						returnTo = 0
					}
					capsule.OnHover(capsuleHover.Set).
						Disabled(func() bool { return h.phase() == "starting" || h.phase() == "stopping" }).
						Style(s.Width(width.Get), s.Left(func() float32 { return (380 - width.Get()) / 2 }), s.Padding(0, 10, 0, 14), s.Gap(easyGap), s.Justify(s.Start), s.TextColor(txt), s.BorderColor(dual("#c8c3d1", "#51495f")), capsuleShadow.when(capsuleHover.Get, &capsuleHoverShadow), s.Hover(s.Background(controlFill), s.BorderColor(dim))).Children(func() {
						ui.DynamicOn(func() string { return nodeName(h.data.Get()) }, func(name string) {
							name, flag := petRoute(name)
							ui.Row().Style(s.Gap(flagGap), s.Align(s.Center), s.MinWidth(0)).Children(func() {
								if flag != nil {
									smallNodeFlag(flag)
								}
								ui.Text(name).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(easyNodeSize), s.LineHeight(float32(easyLine)/easyNodeSize), s.FontWeight(600), s.TextColor(txt))
							})
						})
						ui.DynamicOn(h.easyDelay, func(delay string) {
							if delay != "" {
								ui.Text(delay).Style(s.FontSize(easySmallSize), s.LineHeight(float32(easyLine)/easySmallSize), s.FontWeight(600), s.TextColor(netGood), s.NoShrink(true))
							}
						})
						ui.DynamicOn(func() string { return easyMode(h.data.Get()) }, func(mode string) {
							if mode != "" {
								ui.Text(mode).Style(s.FontSize(easySmallSize), s.LineHeight(float32(easyLine)/easySmallSize), s.FontWeight(easyModeWeight), s.TextColor(dim), s.NoShrink(true))
							}
						})
						ui.Icon(easyDown).Style(s.Size(14), s.FontSize(14), s.NoShrink(true), s.TextColor(txt))
					})
					gear := ui.ButtonBase().Label("设置")
					if returnTo == 6 {
						gear.AutoFocus(ui.FocusOptions{PreventScroll: true})
						returnTo = 0
					}
					gear.Style(at(330, 370, 36, 36), s.Radius(12), s.Hover(s.Background(fill))).OnClick(func() { h.openPage(6) }).Children(func() { ui.Icon(easyGear).Style(s.Size(20), s.FontSize(20), s.TextColor(dim)) })
				})
			}
		})
	})
}
func (h *home) onboarding() {
	save := func() {
		if h.busy.Peek() == "" {
			if strings.TrimSpace(h.draft.Peek()) == "" {
				h.notify("请粘贴订阅地址")
				return
			}
			h.addSubscriptionText(h.draft.Peek(), true)
		}
	}
	surface(34, 213, 312, 129, 12)
	ui.Row().Style(at(34, 223, 312, 24), s.Justify(s.Center), s.Align(s.Center)).Children(func() { label("添加订阅后即可连接", 13, 600, txt) })
	ui.TextInput(h.draft).Placeholder("粘贴订阅地址 https://...").OnSubmit(save).Label("订阅链接").Style(at(47, 252, 202, 35), s.Radius(7), s.Background(inset), s.FontSize(13), s.TextColor(txt), s.Padding(0, 9), s.BorderWidth(1), s.BorderColor(edge), s.Focused(s.BorderColor(focusInk)))
	action("识别剪贴板", 255, 252, 78, 35, 7, false, func() {
		text := strings.TrimSpace(ui.Current().Clipboard().Text())
		if text == "" {
			h.notify("剪贴板为空")
			return
		}
		line, _, _ := strings.Cut(text, "\n")
		line = strings.TrimSpace(line)
		if biz.ValidateSubscriptionAddress(line, false) == nil {
			h.draft.Set(line)
			save()
			return
		}
		if biz.ValidateSubscriptionAddress(line, true) == nil {
			h.draft.Set(line)
			h.notify("内网或 HTTP 地址请在设置中确认")
			return
		}
		h.addSubscriptionText(text, false)
	})
	ui.DynamicOn(h.busy.Get, func(busy string) {
		if busy != "" {
			action("取消", 47, 296, 202, 34, 7, true, h.cancelOperation)
		} else {
			action("保存并连接", 47, 296, 202, 34, 7, true, save)
		}
	})
	action("粘贴节点", 257, 296, 76, 34, 7, false, func() { h.openSubscriptionDraft(biz.SubscriptionProfile{Kind: "manual"}) })
}
func nodeName(d *biz.AppSnapshot) string {
	if d.Status == "running" && (d.Mode == "direct" || d.Strategy == "direct" || d.CurrentNode == "DIRECT") {
		return "直连"
	}
	if d.Status != "running" && d.Strategy == "auto" {
		return "自动节点"
	}
	if d.CurrentNode != "" {
		return d.CurrentNode
	}
	for _, n := range d.Nodes {
		if n.Active {
			return n.Name
		}
	}
	return "自动节点"
}

// Both layouts use the 2.5.8 Mac content origin. The Windows caption
// buttons still have their own native hit area at the opposite edge.
const (
	titleBarHeight  float32 = 54
	modeTargetWidth         = modeButtonWidth + 2*modeButtonInset
)

func modeLeft(width float32) float32 {
	if runtime.GOOS == "windows" {
		return 0
	}
	return width - modeTargetWidth
}

// Keep one input target while the window and both view trees change size.
// A resize can move the title bar away from a stationary pointer before up.
func (h *home) modeButton(c *ui.Context) {
	title := func() string {
		if h.pro.Get() {
			return "简洁视图"
		}
		return "专业视图"
	}
	side := func() float32 { return modeLeft(c.Size().Get().Width) }
	top := (titleBarHeight - modeButtonHeight) / 2
	interrupted := false
	hovered := ui.NewSignal(false)
	pressed := ui.NewSignal(false)
	var target ui.Element
	ui.ButtonBase().Ref(&target).Label(title).FocusRing(false).Style(s.Position(s.Absolute), s.Left(side), s.Top(0), s.Width(modeTargetWidth), s.Height(titleBarHeight)).
		HitTest(func(x, y float32, r ui.Rect) bool {
			return h.moving.Peek() >= 0 || (x >= r.X+modeButtonInset && x < r.X+modeButtonInset+modeButtonWidth && y >= r.Y+top && y < r.Y+top+modeButtonHeight)
		}).OnHover(hovered.Set).OnPress(pressed.Set).OnPointer(func(e ui.PointerEvent) {
		if e.Button != 0 {
			return
		}
		switch e.Kind {
		case ui.PointerPress:
			interrupted = h.moving.Peek() >= 0
			if interrupted {
				h.toggle()
			}
		case ui.PointerCancel:
			interrupted = false
		}
	}).OnKey(func(key ui.KeyEvent) bool {
		if key.Key == ui.KeyEnter || key.Key == ui.KeySpace {
			interrupted = false
		}
		return false
	}).OnClick(func() {
		if interrupted {
			interrupted = false
			return
		}
		h.toggle()
	}).Children(func() {
		ui.Row().PassThrough(true).Style(at(modeButtonInset, top, modeButtonWidth, modeButtonHeight), s.Align(s.Center), s.Justify(s.Center), s.Background(controlFill), s.BorderWidth(1), s.BorderColor(func() s.Color {
			if target.FocusVisible() {
				return focusInk
			}
			if hovered.Get() {
				return controlHoverEdge
			}
			return controlEdge
		}), s.Radius(14), controlShadow.when(hovered.Get, &controlHoverShadow)).Children(func() {
			ui.Box().PassThrough(true).Style(at(0, 0, modeButtonWidth-2, modeButtonHeight-2), s.Radius(13), s.Background(focusFill), s.Opacity(func() float32 {
				if pressed.Get() || h.moving.Get() >= 0 {
					return .28
				}
				if hovered.Get() {
					return .48
				}
				return 0
			}))
			ui.Text(title).PassThrough(true).Style(s.FontSize(modeButtonSize), s.FontWeight(modeButtonWeight), s.TextColor(func() s.Color {
				if hovered.Get() {
					return txt
				}
				return softInk
			}))
		})
	})
}
