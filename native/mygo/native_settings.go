// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"math"
	"runtime"
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type preferenceEdit struct {
	key    string
	values map[string]any
}

type nativePreferences struct {
	update  *ui.Signal[string]
	tab     *ui.Signal[int]
	pending *ui.Signal[map[string]any]
	edits   []preferenceEdit
	editor  *ui.Signal[*nativeSubscriptionDraft]
	port    *ui.Signal[string]
	custom  *ui.Signal[bool]
}

var settingTabs = []string{"general", "subscription", "network", "advanced"}
var settingsDanger = netBad

func (h *home) preferences() *nativePreferences {
	p := &h.prefs
	if p.tab == nil {
		p.tab = ui.NewSignal(0)
		p.update = ui.NewSignal("")
		p.pending = ui.NewSignalFunc[map[string]any](nil, nil)
		p.editor = ui.NewSignal[*nativeSubscriptionDraft](nil)
	}
	return p
}

func (h *home) settingsTab(name string) {
	h.preferences().tab.Set(max(0, slices.Index(settingTabs, name)))
}

func (h *home) savePreference(key string, value any) {
	h.queuePreference(key, map[string]any{key: value})
}

// Keep the in-flight edit. Multiple changes to the same control coalesce
// only while waiting, so an old reply cannot undo a newer choice.
func (p *nativePreferences) enqueue(edit preferenceEdit) {
	for i := 1; i < len(p.edits); i++ {
		if p.edits[i].key == edit.key {
			p.edits = slices.Delete(p.edits, i, i+1)
			break
		}
	}
	p.edits = append(p.edits, edit)
	p.publish()
}
func (p *nativePreferences) publish() {
	next := make(map[string]any, len(p.edits))
	for _, e := range p.edits {
		for k, v := range e.values {
			next[k] = v
		}
		if e.key == "aiExit" && e.values["aiNode"] == nil {
			next["aiNode"] = ""
		}
	}
	p.pending.Set(next)
}
func (h *home) queuePreference(key string, values map[string]any) {
	p := h.preferences()
	p.enqueue(preferenceEdit{key, values})
	if len(p.edits) == 1 {
		h.applyPreference()
	}
}
func (h *home) applyPreference() {
	p := &h.prefs
	e := p.edits[0]
	done := func(_ any, err error) {
		p.edits = slices.Delete(p.edits, 0, 1)
		p.publish()
		if err != nil && p.pending.Peek()[e.key] == nil {
			if e.key == "customMixedPort" && p.custom != nil && e.values["customMixedPort"] == 0 {
				p.custom.Set(h.data.Peek().Features.CustomMixedPort != 0)
			}
			h.notify(err.Error())
		}
		if len(p.edits) > 0 {
			h.applyPreference()
		}
	}
	switch e.key {
	case "mode":
		h.request("setMode", done, e.values[e.key])
	case "openAtLogin":
		h.request("setOpenAtLogin", done, e.values[e.key])
	default:
		h.operation("saveSettings", done, e.values, "advanced-save")
	}
}
func (h *home) setting(key string) any {
	if value, ok := h.preferences().pending.Get()[key]; ok {
		return value
	}
	d := h.data.Get()
	f := d.Features
	switch key {
	case "mode":
		return d.Mode
	case "openAtLogin":
		return d.OpenAtLogin != nil && *d.OpenAtLogin
	case "ruleProfile":
		return d.RuleProfile
	case "autoConnectOnLaunch":
		return f.AutoConnectOnLaunch
	case "desktopPetEnabled":
		return f.DesktopPetEnabled
	case "themePreference":
		return f.ThemePreference
	case "closeBehavior":
		return f.CloseBehavior
	case "menuBarDisplay":
		return f.MenuBarDisplay
	case "updateProxyOnly":
		return f.UpdateProxyOnly
	case "subscriptionRefreshIntervalHours":
		return f.SubscriptionRefreshIntervalHours
	case "systemProxyEnabled":
		return f.SystemProxyEnabled
	case "tunEnabled":
		return f.TUNEnabled
	case "ipv6Enabled":
		return f.IPv6Enabled
	case "dnsEnhanced":
		return f.DNSEnhanced
	case "adBlockEnabled":
		return f.AdBlockEnabled
	case "allowLan":
		return f.AllowLan
	case "closeConnectionsOnNodeSwitch":
		return f.CloseConnectionsOnNodeSwitch
	case "autoRegion":
		return f.AutoRegion
	case "autoFavoritesOnly":
		return f.AutoFavoritesOnly
	case "autoFailover":
		return f.AutoFailover
	case "aiExit":
		return f.AIExit
	case "aiNode":
		return f.AINode
	case "snifferEnabled":
		return f.SnifferEnabled
	case "dnsSystemFallback":
		return f.DNSSystemFallback
	case "delayTestTarget":
		return f.DelayTestTarget
	case "delayTestTimeoutMs":
		return f.DelayTestTimeoutMs
	case "customMixedPort":
		return f.CustomMixedPort
	}
	panic("unknown setting " + key)
}
func (h *home) settingLocked() bool {
	return h.busy.Get() != "" && len(h.preferences().pending.Get()) == 0
}
func settingsText(value func() string, x, y, w, height, size float32, weight int, color s.Color) ui.Element {
	return ui.Row().Style(at(x, y, w, height), s.Align(s.Center), s.Overflow(s.Clip)).Children(func() {
		ui.Text(value).Style(s.FontSize(size), s.FontWeight(weight), s.TextColor(color), s.MaxLines(1), s.Ellipsis("…"), s.MinWidth(0))
	})
}
func settingsAction(name string, x, y, w float32, active bool, run func()) ui.Element {
	btn := button(name, x, y, w, 32, 9, active, run)
	btn.Children(func() { ui.Text(name).Style(s.FontSize(12), s.FontWeight(600)) })
	return btn
}

// WebKit centers the rounded intrinsic width in 1/64px units.
// An odd amount of free space leaves one more unit on the right.
func centeredLabelInset(name string, w, size float32, weight int) s.Attr {
	if runtime.GOOS != "darwin" {
		return s.Attr{}
	}
	_, width := dashboardLabelWidth(name, size, weight)
	if int(math.Round(float64(w-width)*64))&1 == 0 {
		return s.Attr{}
	}
	return s.PaddingRight(macLabelInset(1. / 64))
}
func macLabelInset(delta float32) func() float32 {
	c := ui.Current()
	return func() float32 {
		if c.Scale().Get()*c.Zoom() == 1 {
			return delta
		}
		return 0
	}
}

func settingsFooter(name string, x, w float32, active bool, run func()) ui.Element {
	// The tab body clips the row at its bottom and right edges. Keep
	// the top shadow and the room between adjacent footer actions.
	btn := button(name, x, 517-titleBarHeight, w, 34, 8, active, run).Style(
		centeredLabelInset(name, w, 13, 500), s.ClipInset(s.Inset{Top: -4, Left: -4, Right: min(0, x+w-697)}))
	btn.Children(func() { ui.Text(name).Style(s.FontSize(13), s.FontWeight(500)) })
	return btn
}
func settingsStatus(width float32, body func()) {
	ui.Row().Style(at(20, workspaceHeight()-52, width, 34), s.Background(fill), s.Radius(8), s.BorderWidth(1), s.BorderColor(trackLine), trackShadow.style()).Children(body)
}
func settingsInput(x, y, w, height float32) s.Attr {
	return s.Of(at(x, y, w, height), s.Radius(8), s.Background(card), desktopField(), s.FontSize(13), s.Padding(0, 10), s.BorderWidth(1), s.BorderColor(edge), s.Focused(s.BorderColor(focusInk)))
}

// WebKit resolves percentage transforms against the snapped border box.
// A third 80.66px tab starts 2 × 81 device pixels from the first at 1x.
func thumbTarget(unit float32, selected func() int) func() float32 {
	c := ui.Current()
	return func() float32 {
		scale := c.Scale().Get() * c.Zoom()
		width := unit
		if scale > 0 {
			width = float32(math.Round(float64(unit*scale))) / scale
		}
		return float32(selected()) * width
	}
}

func settingsSegments(name string, names []string, selected func() int, choose func(int), x, y, w, height float32, accent bool) ui.Element {
	groupRole, itemRole := ui.RoleRadioGroup, ui.RoleRadio
	if name == "设置分类" {
		groupRole, itemRole = ui.RoleTabList, ui.RoleTab
	}
	compact := name == "布局" || name == "排序"
	group := ui.Row().Style(at(x, y, w, height), s.Radius(8), s.Padding(2), s.Background(fill), s.BorderWidth(1), s.BorderColor(trackLine), trackShadow.style()).Role(groupRole).Label(name).FocusGroup(ui.Horizontal)
	group.Children(func() {
		width := (w - 6) / float32(len(names))
		highlight := func() bool { return accent || name == "后台刷新" && selected() != 0 }
		bg := func() s.Color {
			if name == "后台刷新" && selected() != 0 {
				return dual("#4662c4", "#4f6cd0")
			}
			if highlight() {
				return onTint
			}
			return activePill
		}
		ink := func() s.Color {
			if highlight() {
				return on
			}
			if name == "设置分类" || compact {
				return tint
			}
			return txt
		}
		rim := func() s.Color {
			if name == "后台刷新" && selected() != 0 {
				return dual("#2c449c3d", "#ffffff1f")
			}
			if highlight() {
				return primaryEdge
			}
			return controlEdge
		}
		shadow := &controlShadow
		if itemRole == ui.RoleTab {
			shadow = &pillShadow
		}
		ui.Box().PassThrough(true).Style(at(2, 2, width, height-6), s.X(thumbTarget(width, selected)), s.Radius(5), s.Background(bg), s.BorderWidth(1), s.BorderColor(rim), shadow.states(nil, nil, highlight, &segmentShadow), slideHighlight(210))
		buttons := make([]ui.Element, len(names))
		for i, caption := range names {
			isSelected := func() bool { return selected() == i }
			btn := ui.ButtonBase().FocusRing(false).Label(caption).Role(itemRole).Checked(isSelected).Style(s.Width(0), s.Grow(1), s.MinWidth(0), s.Height(s.Fill), s.Radius(5), s.FocusVisible(s.BorderWidth(1), s.BorderColor(txt)), s.Hover(s.Background(tint.Alpha(.065))))
			buttons[i] = btn
			move := func(index int) {
				buttons[index].Focus()
				if selected() != index {
					choose(index)
				}
			}
			btn.OnClick(func() {
				if !isSelected() {
					choose(i)
				}
			})
			btn.OnShortcut(0, ui.KeyLeft, func() { move((i + len(names) - 1) % len(names)) })
			btn.OnShortcut(0, ui.KeyRight, func() { move((i + 1) % len(names)) })
			if itemRole == ui.RoleRadio {
				btn.OnShortcut(0, ui.KeyUp, func() { move((i + len(names) - 1) % len(names)) })
				btn.OnShortcut(0, ui.KeyDown, func() { move((i + 1) % len(names)) })
			}
			btn.OnShortcut(0, ui.KeyHome, func() { move(0) })
			btn.OnShortcut(0, ui.KeyEnd, func() { move(len(names) - 1) })
			btn.Children(func() {
				color := func() s.Color {
					if isSelected() {
						return ink()
					}
					return softInk
				}
				if name == "布局" {
					ui.Icon(nodeLayouts[i]).Style(s.Size(14), s.FontSize(14), s.TextColor(color))
				} else if name == "后台刷新" || name == "规则来源" {
					ui.Text(caption).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(color))
				} else if w == 180 {
					ui.Text(caption).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(color))
				} else if compact {
					ui.Text(caption).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(color))
				} else {
					ui.Text(caption).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(color))
				}
			})
		}
	})
	return group
}
func settingsSwitch(name string, get func() bool, set func(bool), x, y float32) ui.Element {
	const inset = (switchHeight-switchThumb)/2 - 1
	btn := ui.ButtonBase().Role(ui.RoleSwitch).Checked(get).Label(name).FocusRing(false).OnClick(func() { set(!get()) }).Style(at(x, y, switchWidth, switchHeight), s.Radius(switchHeight/2), s.BorderWidth(1), s.BorderColor(trackLine), trackShadow.style(), s.Checked(s.BorderColor(primaryEdge)), s.Background(func() s.Color {
		if get() {
			return nodeAccent
		}
		return fill
	}), s.FocusVisible(s.BorderWidth(1), s.BorderColor(txt)), ui.Animate(&ui.Transition{Colors: true, Animation: ui.Animation{Duration: switchTintMS * time.Millisecond, Ease: ui.CubicBezier(.25, .1, .25, 1)}}))
	btn.Children(func() {
		ui.Box().PassThrough(true).Style(at(inset, inset, switchThumb, switchThumb), s.X(func() float32 {
			if get() {
				return switchWidth - switchHeight
			}
			return 0
		}), s.Radius(switchThumb/2), s.Background(s.Hex("#ffffff")), s.Shadow(thumbShadow), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: switchSlideMS * time.Millisecond, Ease: connectionEase}}))
	})
	return btn
}
func (h *home) pendingControl(el ui.Element, key, name string, position s.Attr) {
	waiting := func() bool { return h.preferences().pending.Get()[key] != nil }
	el.Busy(waiting)
	ui.Show(func() bool { return waiting() && h.visible.Get() }, func() {
		delayed := ui.NewSignal(false)
		ui.OnCleanup(ui.Current().After(350*time.Millisecond, func() { delayed.Set(true) }))
		ui.Show(delayed, func() {
			if ui.Current().Preferences().ReduceMotion {
				ui.Box().PassThrough(true).Style(position, s.BorderWidth(1), s.BorderColor(tint), s.Radius(5))
				return
			}
			ui.Spinner().PassThrough(true).Label(name+"保存中").Style(position, s.TextColor(tint))
		})
	})
}
func (h *home) settingsToggle(key, name string, x, y float32, disable ...func() bool) {
	get := func() bool { return h.setting(key) == true }
	el := settingsSwitch(name, get, func(next bool) { h.savePreference(key, next) }, x, y).Disabled(func() bool { return h.settingLocked() || len(disable) > 0 && disable[0]() })
	h.pendingControl(el, key, name, s.Of(at(x+7, y+7, 10, 10), s.X(func() float32 {
		if get() {
			return 18
		}
		return 0
	})))
}
func (h *home) settingsChoices(key, name string, names []string, values []any, x, y, w float32, disable ...func() bool) {
	height := float32(32)
	if key == "ruleProfile" || key == "subscriptionRefreshIntervalHours" {
		height = 34
	}
	el := settingsSegments(name, names, func() int { return max(0, slices.Index(values, h.setting(key))) }, func(i int) { h.savePreference(key, values[i]) }, x, y, w, height, key == "themePreference" || key == "mode" || key == "ruleProfile").Disabled(func() bool { return h.settingLocked() || len(disable) > 0 && disable[0]() })
	if key == "ruleProfile" || key == "subscriptionRefreshIntervalHours" {
		h.pendingControl(el, key, name, at(x+w-12, y-15, 10, 10))
	} else {
		h.pendingControl(el, key, name, at(x-15, y+11, 10, 10))
	}
}
func settingsGroup(y, height float32, body func()) {
	ui.Column().Style(at(20, y, 677, height), s.Background(raised), s.BorderWidth(1), s.BorderColor(edge), s.Radius(12), s.Overflow(s.Clip)).Children(body)
}
func settingsRow(y, height float32, name string, detail func() string, controls func()) {
	ui.Box().Style(at(0, y, 675, height)).Children(func() {
		if y > 0 {
			ui.Box().Style(at(0, -1, 675, 1), s.Background(func() s.Color {
				t := ui.Current().Theme()
				return desktopRuleColor(t.Resolve(edge), t.Resolve(raised), settingsDivider, 1)
			}))
		}
		textAt(name, 14, (height-38)/2, 380, 18, 13, 600, txt)
		if detail != nil {
			settingsText(detail, 14, (height-38)/2+20, 397, 16, 12, 500, dim)
		}
		ui.Box().Style(at(413, (height-32)/2, 248, 32)).Children(controls)
	})
}
func settingHint(value string) func() string { return func() string { return value } }
func (h *home) settingsPage() {
	p := h.preferences()
	surface(0, 0, 719, workspaceHeight(), 16).Children(func() {
		settingsSegments("设置分类", []string{"常规", "订阅", "网络", "高级"}, p.tab.Get, p.tab.Set, 20, 16, 350, 34, false)
		ui.DynamicOn(p.tab.Get, func(tab int) {
			switch tab {
			case 0:
				h.settingsGeneral()
			case 1:
				h.settingsSubscriptions()
			case 2:
				h.settingsNetwork()
			case 3:
				h.settingsAdvanced()
			}
		})
	})
}

func (h *home) settingsGeneral() {
	type row struct {
		key, name, hint string
		choices         []string
		values          []any
	}
	closeLabel := "最小化到托盘"
	if runtime.GOOS == "darwin" {
		closeLabel = "隐藏到菜单栏"
	}
	rows := []row{
		{key: "openAtLogin", name: "开机自启", hint: "登录系统后自动启动"},
		{key: "autoConnectOnLaunch", name: "启动时自动连接", hint: "打开应用后自动启动代理"},
		{key: "desktopPetEnabled", name: "桌面宠物", hint: "默认在桌面显示桌宠"},
		{"closeBehavior", "关闭主窗", "点击关闭按钮时的默认行为", []string{closeLabel, "退出应用"}, []any{"tray", "quit"}},
	}
	trayLabel, trayHint := "菜单栏显示", "顶部菜单栏图标旁的附加信息"
	if runtime.GOOS == "windows" {
		trayLabel, trayHint = "托盘栏显示", "悬停在托盘图标上时的附加信息"
	}
	rows = append(rows, row{"menuBarDisplay", trayLabel, trayHint, []string{"仅图标", "实时速率", "地区短标"}, []any{"icon", "speed", "region"}})
	rows = append(rows, row{"themePreference", "外观", "界面明暗主题风格", []string{"跟随系统", "浅色", "深色"}, []any{"system", "light", "dark"}}, row{"updateProxyOnly", "更新线路", "仅对官方更新自动选择直连或代理", []string{"自动", "仅代理"}, []any{false, true}})
	settingsGroup(60, float32(len(rows))*48+2, func() {
		const height float32 = 48
		for i, r := range rows {
			settingsRow(float32(i)*height, height, r.name, func() string {
				if r.key == "updateProxyOnly" && h.setting(r.key) == true {
					return "检查和下载官方更新前需连接代理"
				}
				return r.hint
			}, func() {
				if r.choices == nil {
					h.settingsToggle(r.key, r.name, 206, 4)
					return
				}
				h.settingsChoices(r.key, r.name, r.choices, r.values, 0, 0, 248, func() bool { return r.key == "updateProxyOnly" && h.updating() })
			})
		}
	})
	const backup = "配置备份"
	// The backup button hugs its caption. Keep both snapped hit boxes
	// while aligning their labels against the original fractional edge.
	var spare float32
	if runtime.GOOS == "darwin" {
		_, width := dashboardLabelWidth(backup, 13, 500)
		spare = 72 - width - 2*(settingsToolsInset+1)
	}
	h.settingsUpdate(spare)
	b := settingsFooter(backup, 515, 72, false, h.settingsBackup).Disabled(func() bool { return h.busy.Get() != "" })
	if spare > 0 {
		b.Style(s.PaddingLeft(macLabelInset(spare)), s.PaddingRight(0))
	}
	settingsFooter("恢复推荐默认", 595, 102, false, func() {
		h.confirm("恢复推荐默认设置？", "将恢复常规、外观、网络和桌宠设置。保留订阅、收藏、自定义规则、已选节点、策略和流量历史。", "恢复默认", func() {
			if h.updating() {
				return
			}
			h.operation("resetSettings", h.settingsResult("已恢复推荐默认设置"))
		})
	}).Disabled(func() bool { return h.busy.Get() != "" || h.updating() })
}
func (h *home) settingsResult(ok string) func(any, error) {
	return func(_ any, err error) {
		if err != nil {
			h.notify(err.Error())
		} else if ok != "" {
			h.notify(ok)
		}
	}
}
func (h *home) easySettings() {
	ui.Box().Style(at(0, 0, 380, 420), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: 220 * time.Millisecond, Delay: 85 * time.Millisecond}, ExitDuration: 160 * time.Millisecond, Pose: true, Opacity: true}), s.Enter(s.Y(12), s.Opacity(0)), s.Exit(s.Y(12), s.Opacity(0))).Children(h.easyControls)
}

var easyFull = ui.MustParseSVG([]byte(easyFullSVG))

func (h *home) easyControls() {
	d := h.data
	x, y := float32(94), float32(13)
	ctx := ui.Current()
	ui.Image(func() ui.ImageSource {
		if ctx.Scale().Get()*ctx.Zoom() == 1 {
			return h.marks.rest(ctx.Theme().Dark, quickMark)
		}
		return h.logos().idle
	}).Style(at(x, y, 24, 24))
	textAt("设置", x+30, 0, 56, titleBarHeight, 14, 700, txt)
	// Both flexible rows share the space left by the two bordered groups.
	const line = (420 - titleBarHeight - 16 - 6*easyRowHeight - 4 - 3*easySettingsGap + 4) / 2
	ui.Row().Style(at(23, titleBarHeight-.5, 338, line), s.Align(s.Center), s.Gap(easySummaryGap)).Children(func() {
		ui.DynamicOn(func() string { return nodeName(d.Get()) }, func(node string) {
			name, flag := petRoute(node)
			ui.Row().Style(s.MinWidth(0), s.Align(s.Center), s.Gap(flagGap)).Children(func() {
				if flag != nil {
					smallNodeFlag(flag)
				}
				ui.Text(name).Style(s.MinWidth(0), s.FontWeight(600), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(txt), s.FontSize(easyNodeSize), s.LineHeight(float32(easyLine)/easyNodeSize)).TooltipTruncated()
			})
		})
		ui.Text(func() string {
			d := h.data.Get()
			switch h.phase() {
			case "starting":
				return "正在连接"
			case "stopping":
				return "正在关闭"
			case "failed":
				return "待恢复网络"
			case "running":
				if !d.Features.SystemProxyEnabled && !d.Features.TUNEnabled {
					return "仅本地端口"
				}
				if d.Mode == "direct" || d.Strategy == "direct" || d.CurrentNode == "DIRECT" {
					return "直连模式"
				}
				return "已连接"
			}
			return "未连接"
		}).Style(s.TextColor(dim), s.FontSize(easySmallSize), s.LineHeight(float32(easyLine)/easySmallSize), s.FontWeight(500), s.NoShrink(true))
		ui.Box().Style(s.Grow(1))
		ui.DynamicOn(func() string {
			switch h.powerAction() {
			case "start":
				return "连接"
			case "stop":
				return "断开"
			case "cancel":
				return "取消连接"
			case "recover":
				return "重试恢复"
			}
			if h.data.Get().Status == "failed" && h.phase() == "stopping" {
				return "恢复中"
			}
			return "处理中"
		}, func(name string) {
			ui.ButtonBase().Label(name).FocusRing(false).OnClick(h.power).Disabled(func() bool { return h.powerAction() == "" }).Style(s.Height(28), s.NoShrink(true), s.Padding(0, 12), s.Radius(8), s.BorderColor(controlEdge), s.BorderWidth(1), s.Background(controlFill), controlShadow.style(), s.Hover(s.Background(controlHover)), s.FocusVisible(s.BorderColor(focusInk))).Children(func() { label(name, 12, 600, softInk) })
		})
	})
	y = titleBarHeight + line + easySettingsGap + 1
	for i, r := range []struct{ key, name string }{{"mode", "代理模式"}, {"refresh", "当前订阅"}, {"openAtLogin", "开机自启"}, {"autoConnectOnLaunch", "启动时自动连接"}, {"desktopPetEnabled", "桌面宠物"}, {"themePreference", "外观"}} {
		if i == 2 {
			y += easySettingsGap + 2
		}
		switch i {
		case 0:
			surface(16, y-1, 348, 2*easyRowHeight+2, 13)
		case 2:
			surface(16, y-1, 348, 4*easyRowHeight+2, 13)
		default:
			ui.Box().Style(at(29, y, 322, 1), s.Background(edge.MixOklab(card, 1-easyDivider)))
		}
		textAt(r.name, 29, y, 117, easyRowHeight, 13, 500, txt)
		switch r.key {
		case "mode":
			h.settingsChoices(r.key, r.name, []string{"规则", "全局", "直连"}, []any{"rule", "global", "direct"}, 171, y+5, 180)
		case "themePreference":
			h.settingsChoices(r.key, r.name, []string{"跟随系统", "浅色", "深色"}, []any{"system", "light", "dark"}, 171, y+5, 180)
		case "refresh":
			top := y + 7
			ui.DynamicOn(func() bool { return h.busy.Get() == "updateSubscription" }, func(refreshing bool) {
				name, run := "更新订阅", h.updateSubscription
				if refreshing {
					name, run = "取消更新", h.cancelOperation
				}
				button(name, 279, top, 72, 28, 8, false, run).Style(s.Justify(s.End), s.PaddingRight(easyActionInset)).Disabled(func() bool { return !refreshing && h.busy.Get() != "" }).Children(func() { label(name, 12, 600, softInk) })
			})
		default:
			h.settingsToggle(r.key, r.name, 309, y+9)
		}
		y += easyRowHeight
	}
	action("完成", 299, 369, 65, 32, 8, true, func() { h.openPage(0) })
	ui.ButtonBase().FocusRing(false).Label("完整设置").OnClick(func() { h.settingsTab("general"); h.openPro(6) }).Style(at(16, 403.5-line, 78, line), s.Justify(s.Start), s.PaddingLeft(easyFullInset), s.Gap(easyFullGap), s.Radius(9), s.Hover(s.Background(fill)), s.FocusVisible(s.BorderColor(focusInk), s.BorderWidth(1))).Children(func() {
		ui.Text("完整设置").Style(s.FontSize(12), s.FontWeight(600), s.LineHeight(float32(easyLine)/12), s.TextColor(softInk))
		ui.Icon(easyFull).Style(s.Size(14), s.FontSize(14), s.TextColor(softInk))
	})
}
