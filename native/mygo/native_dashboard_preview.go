// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"

	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

type previewFrame struct {
	rows    []biz.ActiveConnection
	total   int
	problem string
}

type previewRead struct {
	deadline time.Time
	accept   func(any, error)
}

// The preview shares the node scope of useConnections. A route change alone
// refreshes the rows in place and must not reset the list or its scroll.
type previewScope struct {
	netContext
	key string
}

func (h *home) observePreview(open *ui.Signal[bool]) *ui.Signal[*previewFrame] {
	ctx := ui.Current()
	frame := ui.NewSignal[*previewFrame](nil).OwnedWrite()
	var pending *previewRead
	ui.DynamicOn(func() previewScope {
		if !open.Get() {
			return previewScope{}
		}
		d := h.data.Get()
		if d.Status != "running" {
			return previewScope{}
		}
		scope := netContextOf(d)
		scope.route = 0
		source := biz.AppSettings{Subscriptions: d.Subscriptions, ActiveSubscriptionID: d.ActiveSubscriptionID, SubscriptionURL: d.SubscriptionURL}
		return previewScope{scope, source.EffectiveSourceKey()}
	}, func(scope previewScope) {
		frame.Set(nil)
		if !scope.running {
			return
		}
		ui.Effect(func() {
			if !h.visible.Get() {
				return
			}
			var stop func()
			var poll func()
			poll = func() {
				// A previous opening may have left a request in flight. Wait
				// for its reply or deadline, then read anew without using it.
				if pending != nil {
					resume := func(any, error) { stop(); pending = nil; poll() }
					pending.accept = resume
					stop = ctx.After(max(0, pending.deadline.Sub(ctx.Now())), func() { resume(nil, nil) })
					return
				}
				const timeout = previewTimeoutMS * time.Millisecond
				req := &previewRead{deadline: ctx.Now().Add(timeout)}
				pending = req
				req.accept = func(v any, err error) {
					stop()
					req.accept = nil
					pending = nil
					snap, ok := v.(biz.ConnectionsSnapshot)
					next := &previewFrame{}
					if err != nil || !ok || ctx.Now().After(req.deadline) {
						if last := frame.Peek(); last != nil && len(last.rows) > 0 {
							*next = *last
						}
						switch {
						case !ctx.Now().Before(req.deadline):
							next.problem = "连接列表刷新超时"
						case err != nil:
							next.problem = visibleDiagnostic(err.Error())
						default:
							next.problem = "读取连接失败"
						}
					} else {
						next.rows = snap.Connections
						next.total = max(snap.TotalCount, len(snap.Connections))
					}
					frame.Set(next)
					stop = ctx.After(previewIntervalMS*time.Millisecond, poll)
				}
				stop = ctx.After(timeout, func() { req.accept(nil, nil) })
				h.request("getConnections", func(v any, err error) {
					if pending != req {
						return
					}
					if req.accept != nil {
						req.accept(v, err)
					} else {
						pending = nil
					}
				}, "preview")
			}
			stop = ctx.After(0, poll)
			ui.OnCleanup(func() {
				stop()
				if pending != nil {
					pending.accept = nil
				}
			})
		})
	})
	return frame
}

var previewClose = ui.MustParseSVG([]byte(previewCloseSVG))

func previewCount(d *biz.AppSnapshot, f *previewFrame) int {
	if d.Status != "running" {
		return 0
	}
	if f != nil && (f.problem == "" || len(f.rows) > 0) {
		return f.total
	}
	return d.Runtime.ActiveConnections
}

func (h *home) connectionPreview() {
	open := ui.NewSignal(false)
	frame := h.observePreview(open)
	count := func() int {
		d := h.data.Get()
		if d.Status != "running" {
			return 0
		}
		return previewCount(d, frame.Get())
	}
	anchor := ui.ButtonBase().Label("活动连接").FocusRing(false).Checked(open).OnClick(func() { open.Set(!open.Peek()) }).Style(
		at(0, 0, 414, 36), s.Hover(s.Background(txt.Alpha(.038))), s.Checked(s.Background(nodeHover)), s.FocusVisible(s.Background(focusFill)),
		ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 140 * time.Millisecond}}))
	iconInk := func() s.Color {
		if open.Get() {
			return tint
		}
		return dim
	}
	anchor.Children(func() {
		ui.Icon(nodeSwap).Style(at(13, 11, 14, 14), s.FontSize(14), s.TextColor(iconInk))
		textAt("活动连接", 34, 0, 54, 36, panelTitleSize, panelTitleWeight, txt)
		ui.Show(func() bool { return h.data.Get().Status != "running" }, func() { textAt("未连接", 91, 0, 160, 36, 12, 500, dim) })
		ui.Row().Style(s.Position(s.Absolute), s.Right(32), s.Top(9), s.MinWidth(22), s.Height(18), s.Padding(0, 6), s.Background(func() s.Color {
			if count() > 0 {
				return accentSoft
			}
			return raised
		}), s.Radius(9), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			ui.Text(func() string { return fmt.Sprint(count()) }).Style(s.NoShrink(true), s.FontSize(12), s.FontWeight(600), s.TextColor(func() s.Color {
				if count() > 0 {
					return tint
				}
				return dim
			}))
		})
		ui.Icon(utilityChevron).Style(at(389, 12, 12, 12), s.FontSize(12), s.TextColor(iconInk), s.Rotate(func() float32 {
			if open.Get() {
				return 180
			}
			return 0
		}), slideHighlight(180))
	})
	ui.PopoverBase(anchor, open, func(panel ui.Element) {
		rows := min(6, max(3, ui.Untrack(count)))
		height := float32(52 + 42*rows)
		panel.Label("活动连接抽屉").Style(s.Width(719), s.Height(height), s.X(-1), s.Origin(.29, 1),
			// The WebView clips the floating sheet at the inner edge of main-surface.
			s.ClipInset(s.Inset{Left: -18, Right: -18, Top: -height, Bottom: -62}))
		fade := 95 * time.Millisecond
		exit := 120 * time.Millisecond
		if !ui.Current().Preferences().ReduceMotion {
			panel.Style(ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.CubicBezier(.22, 1, .36, 1)}, ExitDuration: exit, ExitEase: ui.EaseOut}),
				s.Enter(s.Y(6), s.ScaleX(.99), s.ScaleY(.965)), s.Exit(s.Y(6), s.ScaleX(.99), s.ScaleY(.965)))
		} else {
			fade, exit = 90*time.Millisecond, 90*time.Millisecond
		}
		ui.Box().Style(s.Size(s.Fill), desktopTypography(), s.BorderWidth(1), s.BorderColor(s.LightDark(strongLine, on.Alpha(.14))), s.Radius(16), floatingShadow.style(), s.Overflow(s.Clip),
			ui.Animate(&ui.Transition{Opacity: true, Animation: ui.Animation{Duration: fade, Ease: ui.EaseOut}, ExitDuration: exit}), s.Enter(s.Opacity(0)), s.Exit(s.Opacity(0))).Children(func() {
			ui.Box().PassThrough(true).Style(at(0, 0, 717, height-2), s.Background(floatingSurface), s.Radius(16), previewRim.style())
			// DirectWrite advances these two 12px labels one row at the
			// half-pixel center of the 37px content box.
			lift := directWriteAt1x(-1)
			ui.Row().Style(at(14, 0, 405, 37), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text("活动连接").Style(s.FontSize(panelTitleSize), s.FontWeight(panelTitleWeight), s.LineHeight(float32(popoverHeadingLine)/panelTitleSize), s.TextColor(txt))
				ui.Text(func() string {
					if h.data.Get().Status != "running" {
						return "代理未启动"
					}
					if f := frame.Get(); f != nil && f.problem != "" && len(f.rows) > 0 {
						return "刷新失败，保留上次结果"
					}
					return fmt.Sprintf("%d 条", count())
				}).Style(s.FontSize(12), s.FontWeight(500), s.Y(lift), s.TextColor(dim))
			})
			button("查看全部", 605, 5.5, 68, previewActionHeight, 8, false, func() { open.Set(false); h.openPage(4) }).Style(s.Padding(0, previewActionPad), s.NoWrap(true)).Children(func() {
				ui.Text("查看全部").Style(s.NoShrink(true), s.FontSize(12), s.FontWeight(600), s.Y(lift))
			})
			ui.ButtonBase().Label("关闭活动连接").FocusRing(false).OnClick(func() { open.Set(false); anchor.Focus() }).Style(at(679, 6, 26, 26), s.Align(s.Center), s.Justify(s.Center), s.Radius(8), s.Hover(s.Background(fill)), s.FocusVisible(s.Background(focusFill))).Children(func() {
				ui.Icon(previewClose).Style(s.Size(12), s.FontSize(12), s.TextColor(dim))
			})
			ui.Box().Style(at(0, 37, 717, 1), s.Background(edge))
			ui.DynamicOn(func() [2]string {
				if h.data.Get().Status != "running" {
					return [2]string{"代理未启动", "启动代理后可实时查看当前活动连接"}
				}
				f := frame.Get()
				switch {
				case f == nil:
					return [2]string{"正在加载连接…", ""}
				case len(f.rows) > 0:
					return [2]string{}
				case f.problem != "":
					return [2]string{"无法读取连接列表", f.problem}
				default:
					return [2]string{"暂无活动连接", "有网络请求经过代理时会在此实时显示"}
				}
			}, func(msg [2]string) {
				if msg[0] != "" {
					color := txt
					if msg[0] == "无法读取连接列表" {
						color = netBad
					}
					ui.Box().Style(at(14, 38, 689, height-40), s.Align(s.Center), s.Justify(s.Center), s.Gap(4)).Children(func() {
						ui.Text(msg[0]).Style(s.FontSize(13), s.FontWeight(500), s.LineHeight(18.0/13), s.TextColor(color))
						if msg[1] != "" {
							ui.Text(msg[1]).Style(s.FontSize(12), s.FontWeight(400), s.LineHeight(17.0/12), s.TextColor(dim), s.MaxLines(3), s.Ellipsis("…"))
						}
					})
					return
				}
				list := ui.ScrollView().Label("活动连接预览").Style(at(0, 38, 717, height-40), s.Padding(7, 14), s.Gap(2))
				overlayScroll(list)
				list.Children(func() {
					ui.For(func() []biz.ActiveConnection {
						if f := frame.Get(); f != nil {
							return f.rows
						}
						return nil
					}, func(c biz.ActiveConnection) string { return c.ID }, previewRow)
				})
			})
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.Start, Offset: 9})
}

func previewRow(c biz.ActiveConnection) {
	link := liveLink{linkInfo: describeLink(c)}
	target := link.target()
	rule := strings.TrimSpace(c.Rule)
	if rule == "" {
		rule = "—"
	} else if v := strings.TrimSpace(c.RulePayload); v != "" {
		rule += " " + v
	}
	caption := rule
	if c.Process != "" {
		caption = c.Process + " " + rule
	}
	exit, ink, bg, rim := "—", softInk, raised, edge
	for _, name := range c.Chains {
		if v := strings.TrimSpace(name); v != "" {
			exit = v
			break
		}
	}
	if link.direct() {
		exit, ink, bg, rim = "直连", netGood, card.MixOklab(netGood, .09), edge.MixOklab(netGood, .32)
	}
	ui.Box().Style(s.Width(s.Fill), s.Height(40), s.NoShrink(true), s.Radius(8), s.Hover(s.Background(s.LightDark(nodeAccent.Alpha(.05), on.Alpha(.035)))), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: 120 * time.Millisecond}})).Children(func() {
		settingsText(settingHint(target), 8, 3.5, 415, 17, 13, 600, txt).Tooltip(target)
		settingsText(settingHint(caption), 8, 21.5, 415, 15, 12, 500, dim).Tooltip(rule)
		ui.Row().Style(at(433, 0, 148, 40), s.Align(s.Center), s.Justify(s.End)).Children(func() {
			ui.Row().Style(s.MaxWidth(148), s.MinWidth(0), s.Height(22), s.Padding(0, 7), s.Gap(flagGap), s.Align(s.Center), s.Radius(6), s.BorderWidth(1), s.BorderColor(rim), s.Background(bg), s.Overflow(s.Clip)).Tooltip(link.chain()).Children(func() {
				title, flag := petRoute(exit)
				if flag != nil {
					smallNodeFlag(flag)
				}
				ui.Text(title).Style(s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"), s.FontSize(12), s.FontWeight(500), s.TextColor(ink))
			})
		})
		down, up := netAmount(c.Download), netAmount(c.Upload)
		ui.Box().Style(at(591, 0, 90, 40)).Tooltip("下载 " + down + " / 上传 " + up).Children(func() {
			rightText("↓ "+down, 0, 5.5, 90, 14, 12, 500, downloadInk)
			rightText("↑ "+up, 0, 20.5, 90, 14, 12, 500, uploadInk)
		})
	})
}
