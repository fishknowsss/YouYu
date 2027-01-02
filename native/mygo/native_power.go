// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func (h *home) phase() string {
	status := h.data.Get().Status
	switch h.busy.Get() {
	case "start":
		if status != "running" {
			return "starting"
		}
	case "stop":
		return "stopping"
	}
	return status
}
func (h *home) powerAction() string {
	busy, status := h.busy.Get(), h.data.Get().Status
	if status == "running" && (busy == "" || busy == "start" || busy == "saveSubscriptionProfile" || busy == "updateSubscription" || busy == "selectBestAutoNode") {
		return "stop"
	}
	if busy == "start" {
		return "cancel"
	}
	if busy != "" {
		return ""
	}
	if status == "failed" {
		return "recover"
	}
	return "start"
}
func (h *home) power() {
	switch h.powerAction() {
	case "stop", "recover":
		if h.busy.Peek() != "" {
			h.cancelOperation()
			h.request("stop", nil)
			return
		}
		h.operation("stop", nil)
	case "cancel":
		h.cancelOperation()
	case "start":
		if !hasNativeSource(h.data.Peek()) {
			h.editSubscription("")
			return
		}
		h.operation("start", nil)
	}
}
func easyMode(d *biz.AppSnapshot) string {
	direct := d.Mode == "direct" || d.Strategy == "direct" || d.CurrentNode == "DIRECT"
	if d.Status != "running" {
		if direct {
			return "直连模式"
		}
		if len(d.Nodes) > 0 {
			return "下次连接"
		}
		return ""
	}
	if !d.Features.SystemProxyEnabled && !d.Features.TUNEnabled {
		return "仅本地端口"
	}
	if direct {
		return "本机网络"
	}
	if d.Mode == "global" {
		return "全局"
	}
	return "规则"
}

var easyOff = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><path d="M12 2.75v8.5"/><path d="M6.4 6.7a8 8 0 1 0 11.2 0"/></svg>`))

func (h *home) easyPower() {
	ui.ButtonBase().Label("连接开关").Disabled(func() bool { return h.powerAction() == "" }).OnHover(func(v bool) { h.hovered.Set(v) }).OnPress(func(v bool) {
		if v {
			h.press.Set(.975)
		} else {
			h.press.Set(1)
		}
	}).OnClick(h.power).Style(at(128, 101, 124, 138), s.Radius(8), s.FocusVisible(s.BorderWidth(1), s.BorderColor(dim))).Children(func() {
		ui.DynamicOn(h.phase, func(phase string) {
			start := ui.Current().Now()
			ui.Box().Style(at(50, 165, 24, 24)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
				ms := float32(p.Now().Sub(start)) / float32(time.Millisecond)
				animate := !p.Preferences().ReduceMotion && h.visible.Peek()
				progress := func(duration float32) float32 {
					if !animate {
						return 1
					}
					if ms < duration {
						p.RepaintNext()
					}
					return ui.CubicBezier(.16, 1, .3, 1)(norm(ms / duration))
				}
				arc := func(begin, span float64, c s.Color) {
					var path ui.Path
					for i := range 33 {
						angle := math.Pi * (begin + span*float64(i)/32)
						x, y := r.X+12+8.5*float32(math.Cos(angle)), r.Y+12+8.5*float32(math.Sin(angle))
						if i == 0 {
							path.MoveTo(x, y)
						} else {
							path.LineTo(x, y)
						}
					}
					p.StrokePath(&path, 2, c)
				}
				if phase == "stopped" {
					p.Icon(easyOff, ui.Rect{X: r.X - 1.44, Y: r.Y - 1.44, W: 26.88, H: 26.88}, dual("#5d556b", "#afa8be"))
					return
				}
				switch phase {
				case "starting":
					a := -.5
					if animate {
						a += float64(ms) * 2 / 820
						p.RepaintNext()
					}
					arc(a, .52, tint)
				case "running":
					u := progress(280)
					var check ui.Path
					check.MoveTo(r.X+5.5, r.Y+12.5).LineTo(r.X+5.5+4.25*norm(u*3), r.Y+12.5+4.25*norm(u*3))
					if u > 1.0/3 {
						k := (3*u - 1) / 2
						check.LineTo(r.X+9.75+8.75*k, r.Y+16.75-9.25*k)
					}
					p.StrokePath(&check, 2.25, tint)
				case "failed":
					u := 10 * progress(220)
					var cross ui.Path
					cross.MoveTo(r.X+7, r.Y+7).LineTo(r.X+7+u, r.Y+7+u)
					cross.MoveTo(r.X+17, r.Y+7).LineTo(r.X+17-u, r.Y+7+u)
					p.StrokePath(&cross, 2, settingsDanger)
				default:
					k := float32(1)
					if phase == "stopping" && animate {
						k = .65 + .35*float32(math.Cos(math.Pi*float64(ms)/640))
						p.RepaintNext()
					}
					arc(-.32, 1.64*float64(k), dim)
					p.Line(r.X+12, r.Y+2.5, r.X+12, r.Y+2.5+9*k, 2, dim)
				}
			})
		})
	})
	ui.OnCleanup(func() { h.hovered.Set(false); h.press.Set(1) })
	ui.DynamicOn(func() string {
		if !h.hovered.Get() || h.easyHasNotice() {
			return ""
		}
		switch h.powerAction() {
		case "stop":
			return "点击断开"
		case "start":
			return "点击连接"
		case "cancel":
			return "取消连接"
		}
		return ""
	}, func(hint string) {
		if hint != "" {
			ui.Row().Style(at(94, 342, 192, 24), s.Align(s.Center), s.Justify(s.Center)).Children(func() { label(hint, 12, 500, dim) })
		}
	})
}
func (h *home) easyDelay() string {
	d := h.data.Get()
	if d.Status != "running" || d.NodeListUnavailable || nodeName(d) == "直连" {
		return ""
	}
	delay := d.NodeHealth.Delay
	if d.NodeHealth.DelayStatus != "measured" {
		delay = 0
		for _, node := range d.Nodes {
			if node.Active || node.Name == d.CurrentNode {
				delay = node.Delay
				break
			}
		}
	}
	if delay <= 0 {
		return ""
	}
	return fmt.Sprintf("%d ms", delay)
}
func (h *home) easyUpdate() {
	ui.DynamicOn(func() settingsUpdateState { return h.updateState() }, func(v settingsUpdateState) {
		if !v.ready && !v.active && h.data.Peek().Update.Status != "failed" {
			return
		}
		surface(15, 365, 313, 42, 10).Children(func() {
			textAt(v.detail, 10, 1, 209, 38, 12, 500, txt)
			button(v.label, 223, 6, 80, 28, 7, v.ready, func() {
				h.runUpdate(v.ready)
			}).Disabled(func() bool { return v.active || h.busy.Get() != "" }).Children(func() {
				label(v.label, 12, 600, func() s.Color {
					if v.ready {
						return on
					}
					return txt
				}())
			})
		})
	})
}

var connectionEase = ui.CubicBezier(powerEase[0], powerEase[1], powerEase[2], powerEase[3])

func (h *home) dashboardPower(d *biz.AppSnapshot) {
	action := ui.Untrack(h.powerAction)
	running := d.Status == "running"
	stopping := h.busy.Peek() == "stop" && d.Status != "stopped"
	pending := stopping || h.busy.Peek() == "start" && !running
	name := "启动代理"
	switch {
	case stopping && d.Status == "failed":
		name = "恢复中"
	case d.Status == "failed":
		name = "重试恢复"
	case action == "cancel":
		name = "取消连接"
	case stopping:
		name = "停止中"
	case running:
		name = "停止代理"
	}
	ui.DynamicOn(func() bool { return running && !pending && h.connected.Get() }, func(feedback bool) {
		title := name
		if feedback {
			title = "已连接"
			if !d.Features.TUNEnabled && !d.Features.SystemProxyEnabled {
				title = "仅本地端口"
			} else if d.Mode == "direct" || d.Strategy == "direct" || d.CurrentNode == "DIRECT" {
				title = "直连模式"
			}
		}
		b := button(name, 753, 77, 114, 38, 8, true, h.power).Disabled(func() bool { return h.powerAction() == "" }).Style(s.Gap(powerGap), s.Overflow(s.Clip), s.Disabled(s.Opacity(1)))
		ctx := ui.Current()
		switch {
		case feedback:
			b.Style(s.Background(s.LightDark(netGood, s.Hex("#23885d"))), s.BorderColor(dual("#0c4f30", "#50a07b")))
			if !ctx.Preferences().ReduceMotion {
				scale := ui.NewAnimated(.975, ui.Animation{})
				const duration = powerFeedbackMS * time.Millisecond
				scale.Play([]ui.Keyframe{{Value: .975}, {At: duration * 55 / 100, Value: 1.015, Ease: connectionEase}, {At: duration, Value: 1, Ease: connectionEase}})
				b.Style(s.Scale(scale.Get))
			}
		case pending:
			b.Style(s.Background(primaryHover))
		case running:
			b.Style(s.Background(powerRunning), s.BorderColor(powerRunningLine), s.Hover(s.Background(powerRunningHover)))
		}
		b.Children(func() {
			start := ctx.Now()
			if pending {
				ui.Box().PassThrough(true).Style(at(0, 0, 112, 36)).Draw(func(p *ui.Painter, r ui.Rect) {
					if p.Preferences().ReduceMotion || !h.visible.Peek() {
						return
					}
					const loop = powerSweepMS * time.Millisecond
					t := ui.EaseInOut(float32((p.Now().Sub(start))%loop) / float32(loop))
					g := ui.LinearGradient{Angle: 108, Stops: []ui.GradientStop{{Color: on.Alpha(0), At: .22}, {Color: on.Alpha(.20), At: .5}, {Color: on.Alpha(0), At: .78}}}
					p.Clip(r, 7, func() { r.X += r.W * (2*t - 1.4); r.W *= 2; p.FillGradient(r, g, 0) })
					p.RepaintNext()
				})
			}
			if !pending && !running {
				ui.Icon(proStart).Style(s.Size(14), s.FontSize(14), s.TextColor(on))
			} else {
				var icon ui.Path
				if feedback {
					path, err := ui.ParsePath(powerOK)
					if err != nil {
						panic(err)
					}
					icon = *path
				}
				ui.Box().Style(s.Size(14)).Draw(func(p *ui.Painter, r ui.Rect) {
					elapsed := max(0, p.Now().Sub(start))
					motion := !p.Preferences().ReduceMotion && h.visible.Peek()
					const scale = 14. / 16.
					switch {
					case pending:
						const loop = powerSpinMS * time.Millisecond
						angle, alpha := 0., float32(.88)
						if motion {
							angle = 2 * math.Pi * float64(elapsed%loop) / float64(loop)
							alpha = 1
							p.RepaintNext()
						}
						sin, cos := math.Sincos(angle)
						var track, arc ui.Path
						const radius = 5.5 * scale
						p.StrokePath(track.Circle(r.X+7, r.Y+7, radius), 1.75*scale, on.Alpha(powerTrack))
						p.Transform(ui.Matrix{X: r.X + 7, Y: r.Y + 7, A: float32(cos), B: float32(sin), C: -float32(sin), D: float32(cos)}, func() {
							p.StrokePath(arc.Circle(0, 0, radius).Trim(0, powerArcLength/(11*math.Pi)), powerArcWidth*scale, on.Alpha(alpha))
						})
					case feedback:
						const duration = powerCheckMS * time.Millisecond
						k := float32(1)
						if motion && elapsed < duration {
							k = connectionEase(float32(elapsed) / float32(duration))
							p.RepaintNext()
						}
						p.Transform(ui.Matrix{X: r.X, Y: r.Y, A: scale, D: scale}, func() {
							p.StrokePath(icon.Trim(0, k), powerCheckWidth, on.Alpha(.4+.6*k))
						})
					default:
						const side = 9. * 13 / 16
						p.Fill(ui.Rect{X: r.X + (14-side)/2, Y: r.Y + (14-side)/2, W: side, H: side}, on, 2.1*13/16)
					}
				})
			}
			label(title, 13, 600, on)
		})
	})
}
