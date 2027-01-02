// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func settingsTerminalCommand(port int, windows bool) string {
	http := fmt.Sprintf("http://127.0.0.1:%d", port)
	pairs := []string{"HTTP_PROXY=" + http, "HTTPS_PROXY=" + http, fmt.Sprintf("ALL_PROXY=socks5://127.0.0.1:%d", port), "NO_PROXY=127.0.0.1,localhost,::1"}
	for i, pair := range pairs {
		key, v, _ := strings.Cut(pair, "=")
		if windows {
			pairs[i] = "$env:" + key + "=" + strconv.Quote(v)
		} else {
			pairs[i] = strings.ToLower(key) + "=" + v + " " + pair
		}
	}
	if windows {
		return strings.Join(pairs, "; ")
	}
	return "export " + strings.Join(pairs, " ")
}
func (h *home) ruleRouting() bool {
	return h.setting("mode") == "rule" && h.setting("ruleProfile") == "ruleset"
}
func (h *home) settingsNetwork() {
	const rowHeight = 48
	settingsGroup(60, 8*rowHeight+2, func() {
		toggle := func(i float32, key, name string, detail func() string, disabled ...func() bool) {
			settingsRow(i*rowHeight, rowHeight, name, detail, func() { h.settingsToggle(key, name, 206, 4, disabled...) })
		}
		toggle(0, "systemProxyEnabled", "系统代理", func() string {
			if h.setting("systemProxyEnabled") == true {
				return "自动写入系统代理，关闭后可仅用 TUN 或本地端口"
			}
			if h.setting("tunEnabled") == true {
				return "已关闭，当前仅通过 TUN 接管流量"
			}
			return "已关闭，当前仅监听本地端口供手动配置"
		})
		tunHint := "通过虚拟网卡接管流量，Mac 首次使用需授权安装服务"
		if runtime.GOOS == "windows" {
			tunHint = "通过虚拟网卡接管流量，管理员授权仅在本次运行期间有效"
		}
		toggle(1, "tunEnabled", "TUN 模式", settingHint(tunHint))
		toggle(2, "ipv6Enabled", "IPv6 支持", settingHint("解析并转发 IPv6 流量，适用于双栈网络"))
		toggle(3, "dnsEnhanced", "增强 DNS", func() string {
			if h.setting("tunEnabled") == true && h.setting("dnsEnhanced") == false {
				return "已改用真实 IP，TUN 模式下部分域名分流可能受影响"
			}
			return "与 VPN 或游戏冲突时，可关闭并改用真实 IP"
		})
		toggle(4, "adBlockEnabled", "广告与追踪拦截", func() string {
			if !h.ruleRouting() {
				return "切到规则模式并选择智能规则后生效"
			}
			return "拦截常见广告与追踪域名"
		}, func() bool { return !h.ruleRouting() })
		lan := func() string {
			d := h.data.Get()
			if h.setting("allowLan") == true && d.Status == "running" && len(d.Network.LANAddresses) > 0 && d.Network.MixedPort > 0 {
				return fmt.Sprintf("%s:%d", d.Network.LANAddresses[0], d.Network.MixedPort)
			}
			return ""
		}
		toggle(5, "allowLan", "局域网共享", func() string {
			if h.setting("allowLan") != true {
				return "允许局域网内其他设备使用本机代理"
			}
			if h.data.Get().Status != "running" {
				return "启动代理后显示局域网地址"
			}
			if address := lan(); address != "" {
				if n := len(h.data.Get().Network.LANAddresses); n > 1 {
					return fmt.Sprintf("%s  +%d", address, n-1)
				}
				return address
			}
			return "未检测到可用局域网地址"
		})
		ui.Show(func() bool { return lan() != "" }, func() {
			ui.ButtonBase().Label("复制局域网地址").OnClick(func() { h.copyText(lan()) }).Style(at(231, 5*rowHeight+19, 52, 24), s.Radius(6), s.FocusVisible(s.BorderWidth(1), s.BorderColor(tint)), s.Hover(s.Background(fill))).Children(func() { label("复制", 12, 600, tint) })
		})
		port := func() int {
			d := h.data.Get()
			if d.Status == "running" && d.Network.MixedPort > 0 {
				return d.Network.MixedPort
			}
			return d.Features.CustomMixedPort
		}
		settingsRow(6*rowHeight, rowHeight, "本地代理", func() string {
			if port() == 0 {
				return "连接后自动分配端口，可在「高级」中修改"
			}
			if h.data.Get().Status == "running" {
				return fmt.Sprintf("当前端口 %d", port())
			}
			return fmt.Sprintf("固定端口 %d", port())
		}, func() {
			button("复制终端命令", 248-settingsTerminalWidth, 0, settingsTerminalWidth, 32, 8, false, func() {
				h.copyText(settingsTerminalCommand(port(), runtime.GOOS == "windows"))
			}).Disabled(func() bool { return port() == 0 }).Children(func() { label("复制终端命令", 13, 500, softInk) })
		})
		settingsRow(7*rowHeight, rowHeight, "节点切换", func() string {
			if h.setting("closeConnectionsOnNodeSwitch") == true {
				return "断开受影响的旧连接，其他连接保持不变"
			}
			return "已有连接保持原线路，新连接使用新节点"
		}, func() {
			h.settingsChoices("closeConnectionsOnNodeSwitch", "节点切换", []string{"平滑", "立即"}, []any{false, true}, 136, 0, 112)
		})
	})
	h.settingsDiagnostics()
}

var choiceArrow = ui.MustParseSVG([]byte(choiceArrowSVG))
var choiceCheck = ui.MustParseSVG([]byte(choiceCheckSVG))

func choiceFace(value func() string, w, height, right float32) {
	settingsText(value, 8, 0, w-8-right-20, height-2, choiceSize, choiceWeight, txt)
	ui.Icon(choiceArrow).Style(at(w-right-14, (height-14)/2, 12, 12), s.FontSize(12), s.TextColor(softInk))
}

func choicePanel() s.Attr {
	return s.Of(s.Background(card), s.BorderWidth(1), s.BorderColor(strongLine), s.Radius(12), floatingShadow.style(),
		ui.Animate(&ui.Transition{Pose: true, Opacity: true, Animation: ui.Animation{Duration: 190 * time.Millisecond, Ease: ui.CubicBezier(.18, .82, .23, 1)}}), s.Enter(s.Y(4), s.Opacity(0)))
}

func choiceMenu(selected *ui.Signal[string], options []string, name func(string) string, x, y, w, h, right float32) ui.Element {
	parts := ui.SelectBase(selected)
	value := func() string { return name(selected.Get()) }
	trigger := parts.Trigger.Value(value).FocusRing(false).Style(at(x, y, w, h), s.Background(controlFill), s.BorderWidth(1), s.BorderColor(controlEdge), s.Radius(8), controlShadow.style(), s.Hover(s.Background(controlHover), s.BorderColor(controlHoverEdge)), s.FocusVisible(s.BorderColor(focusInk))).Children(func() { choiceFace(value, w, h, right) })
	parts.Popup(func(panel ui.Element) {
		panel.Style(choicePanel(), s.Width(w), s.Padding(5), s.Direction(s.Vertical), s.Overflow(s.Scroll), s.MaxHeight(236))
		for _, v := range options {
			active := func() bool { return selected.Get() == v }
			item := parts.Item(v).Label(name(v)).FocusRing(false).Style(s.Width(s.Fill), s.NoShrink(true), s.Height(32), s.Padding(0, 7), s.Radius(8), s.Direction(s.Horizontal), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6), s.TextColor(txt), s.Focused(s.Background(accentSoft)), s.Checked(s.TextColor(tint)))
			item.Children(func() {
				ui.Text(name(v)).Style(s.MinWidth(0), s.FontSize(choiceSize), s.FontWeight(func() s.Weight {
					if active() {
						return 600
					}
					return choiceWeight
				}), s.SingleLine(true), s.Ellipsis("…"))
				ui.Show(active, func() { ui.Icon(choiceCheck).Style(s.Size(13), s.FontSize(13), s.TextColor(tint)) })
			})
		}
	}, ui.Placement{Offset: 5, EdgeMargin: 10})
	return trigger
}

func (h *home) settingsAdvanced() {
	busy := func() bool { return h.busy.Get() != "" }
	const top = 60
	const middle = top + 4*advancedRow + 2 + advancedGap
	const bottom = middle + 2*advancedRow + 2 + advancedGap
	settingsGroup(top, 4*advancedRow+2, func() {
		aiName := func() string {
			switch h.setting("aiExit") {
			case "fixed":
				return h.setting("aiNode").(string)
			case "follow":
				return "跟随主节点"
			}
			return "自动"
		}
		settingsRow(0, advancedRow, "AI 服务出口", func() string {
			if !h.ruleRouting() {
				return "切到规则模式并选择智能规则后生效"
			}
			switch h.setting("aiExit") {
			case "follow":
				return "与主线路同步"
			case "fixed":
				for _, n := range h.data.Get().Nodes {
					if n.Name == aiName() && !biz.IsStrategyGroupName(n.Name) {
						return "主节点切换时保持指定出口"
					}
				}
				return "指定节点不可用，暂用自动"
			}
			return "根据线路情况选择出口"
		}, func() {
			open := ui.NewSignal(false)
			anchor := button("AI 服务出口", 248-advancedWidth, 1, advancedWidth, 30, 8, false, func() { open.Set(!open.Peek()) }).Disabled(func() bool { return busy() || !h.ruleRouting() }).Children(func() {
				choiceFace(aiName, advancedWidth, 30, 8)
			})
			h.settingsAI(anchor, open)
		})
		settingsRow(advancedRow, advancedRow, "优先地区", settingHint("自动选点时优先考虑此地区"), func() {
			options := []string{"", "hk", "tw", "jp", "sg", "kr", "us"}
			labels := map[string]string{"": "不限"}
			for _, group := range biz.RegionGroups() {
				labels[group.Key] = group.Label
			}
			ui.DynamicOn(func() string { return h.setting("autoRegion").(string) }, func(current string) {
				sel := ui.NewSignal(current)
				choiceMenu(sel, options, func(k string) string { return labels[k] }, 248-advancedWidth, 1, advancedWidth, 30, 8).Label("优先地区").Disabled(busy).OnChange(func() { h.savePreference("autoRegion", sel.Peek()) })
			})
		})
		favorites := func() bool {
			for _, n := range h.data.Get().Nodes {
				if n.Favorite && !biz.IsStrategyGroupName(n.Name) {
					return true
				}
			}
			return false
		}
		settingsRow(2*advancedRow, advancedRow, "仅使用收藏节点", func() string {
			if favorites() {
				return "自动选点时只从收藏中选择"
			}
			return "请先在节点页收藏可用节点"
		}, func() {
			h.settingsToggle("autoFavoritesOnly", "仅使用收藏节点", 206, 4, func() bool { return h.setting("autoFavoritesOnly") != true && !favorites() })
		})
		settingsRow(3*advancedRow, advancedRow, "自动故障切换", settingHint("自动节点复测失败时，换一条可用线路"), func() { h.settingsToggle("autoFailover", "自动故障切换", 206, 4) })
	})
	settingsGroup(middle, 2*advancedRow+2, func() {
		settingsRow(0, advancedRow, "测速目标", settingHint("双源会同时测试 Google 和 Cloudflare"), func() {
			h.settingsChoices("delayTestTarget", "测速目标", []string{"双源", "Google", "Cloudflare"}, []any{"auto", "gstatic", "cloudflare"}, 0, 0, 248)
		})
		settingsRow(advancedRow, advancedRow, "测速超时", settingHint("单次延迟测试的最长等待时间"), func() {
			h.settingsChoices("delayTestTimeoutMs", "测速超时", []string{"1.5 秒", "2 秒", "3 秒", "5 秒"}, []any{1500, 2000, 3000, 5000}, 0, 0, 248)
		})
	})
	settingsGroup(bottom, 3*advancedRow+2, func() {
		settingsRow(0, advancedRow, "流量嗅探", settingHint("从流量中识别域名，以便按域名分流"), func() { h.settingsToggle("snifferEnabled", "流量嗅探", 206, 4) })
		settingsRow(advancedRow, advancedRow, "系统 DNS 回退", settingHint("直连时优先使用系统 DNS，适合校园网和公司内网"), func() { h.settingsToggle("dnsSystemFallback", "系统 DNS 回退", 206, 4) })
		h.settingsPort()
	})
}

func (h *home) settingsAI(anchor ui.Element, open *ui.Signal[bool]) {
	type choice struct {
		mode, name string
		missing    bool
	}
	for _, key := range []ui.Key{ui.KeyUp, ui.KeyDown} {
		anchor.OnShortcut(0, key, func() { open.Set(true) })
	}
	ui.Popover(anchor, open, func(panel ui.Element) {
		q := ui.NewSignal("")
		active := ui.NewSignal(0)
		options := ui.NewMemoFunc(func() []choice {
			d := h.data.Get()
			items := []choice{{mode: "auto", name: "自动"}, {mode: "follow", name: "跟随主节点"}}
			missing := d.Features.AIExit == "fixed"
			for _, node := range d.Nodes {
				if !biz.IsStrategyGroupName(node.Name) {
					items = append(items, choice{mode: "fixed", name: node.Name})
					missing = missing && node.Name != d.Features.AINode
				}
			}
			if missing {
				items = slices.Insert(items, 2, choice{mode: "fixed", name: d.Features.AINode + "（不可用）", missing: true})
			}
			return items
		}, slices.Equal)
		selected := func(c choice) bool {
			f := h.data.Get().Features
			return c.mode == f.AIExit && (c.mode != "fixed" || c.name == f.AINode)
		}
		filtered := ui.NewMemoFunc(func() []choice {
			key := strings.ToLower(strings.TrimSpace(q.Get()))
			if key == "" {
				return options.Get()
			}
			var result []choice
			for _, c := range options.Get() {
				if strings.Contains(strings.ToLower(c.name), key) {
					result = append(result, c)
				}
			}
			return result
		}, slices.Equal)
		pick := func(c choice) {
			if c.missing {
				return
			}
			open.Set(false)
			if h.busy.Peek() != "" || !h.ruleRouting() || selected(c) {
				return
			}
			values := map[string]any{"aiExit": c.mode}
			if c.mode == "fixed" {
				values["aiNode"] = c.name
			}
			h.queuePreference("aiExit", values)
		}
		apply := func() {
			if i := active.Peek(); i >= 0 && i < len(filtered.Peek()) {
				pick(filtered.Peek()[i])
			}
		}
		head := float32(0)
		focus := panel
		if len(options.Peek()) > 12 {
			head = 37
			focus = ui.TextInput(q).OnSubmit(apply).Placeholder("搜索").Label("搜索AI 服务出口").Style(settingsInput(7, 7, advancedWidth-16, 30), s.Padding(0, 8))
		} else {
			focus.Focusable().OnShortcut(0, ui.KeyEnter, apply).OnShortcut(0, ui.KeySpace, apply)
		}
		focus.AutoFocus()
		rows := func() float32 { return float32(min(7, max(1, len(filtered.Get())))) * 32 }
		panel.Label("AI 服务出口菜单").Style(choicePanel(), s.Padding(0), s.Width(advancedWidth), s.Height(func() float32 { return head + rows() + 12 }))
		list := ui.List(filtered, func(c choice) choice { return c }, func(c choice, row ui.ListRow) {
			ui.ButtonBase().Label(c.name).Checked(func() bool { return selected(c) }).OnClick(func() { pick(c) }).Disabled(c.missing).FocusRing(false).Style(s.Width(s.Fill), s.Height(32), s.Padding(0, 7), s.Radius(8), s.Gap(6), s.Justify(s.Start), s.Background(func() s.Color {
				if active.Get() == row.Index() {
					return accentSoft
				}
				return card
			}), s.Hover(s.Background(accentSoft)), s.FocusVisible(s.BorderWidth(1), s.BorderColor(tint))).Children(func() {
				name := c.name
				if c.mode == "fixed" {
					node, flag := petRoute(c.name)
					if flag != nil {
						mediumNodeFlag(flag)
					}
					name = node
				}
				ui.Text(name).Style(s.Grow(1), s.FontSize(13), s.FontWeight(func() s.Weight {
					if selected(c) {
						return 600
					}
					return 500
				}), s.TextColor(func() s.Color {
					if selected(c) {
						return tint
					}
					return txt
				}), s.MaxLines(1), s.MinWidth(0), s.Ellipsis("…")).TooltipTruncated()
				ui.Show(func() bool { return selected(c) }, func() { ui.Icon(choiceCheck).Style(s.Size(13), s.FontSize(13), s.TextColor(tint)) })
			})
		}).Style(at(5, 5+head, advancedWidth-12, 224), s.Height(rows)).RowHeight(32)
		ui.Show(func() bool { return len(filtered.Get()) == 0 }, func() { textAt("没有匹配的节点", 12, 4+head, 183, 31, 12, 500, dim) })
		move := func(index, step int) {
			items := filtered.Peek()
			for ; index >= 0 && index < len(items); index += step {
				if !items[index].missing {
					active.Set(index)
					list.ScrollTo(index, s.Center)
					return
				}
			}
		}
		ui.WatchFunc(filtered.Get, func(items, _ []choice) {
			i := 0
			if q.Peek() == "" {
				i = max(0, slices.IndexFunc(items, selected))
			}
			move(i, 1)
		}, slices.Equal)
		focus.OnShortcut(0, ui.KeyDown, func() { move(active.Peek()+1, 1) })
		focus.OnShortcut(0, ui.KeyUp, func() { move(active.Peek()-1, -1) })
		focus.OnShortcut(0, ui.KeyHome, func() { move(0, 1) })
		focus.OnShortcut(0, ui.KeyEnd, func() { move(len(filtered.Peek())-1, -1) })
		focus.OnShortcut(0, ui.KeyPageUp, func() { move(max(0, active.Peek()-6), -1) })
		focus.OnShortcut(0, ui.KeyPageDown, func() { move(min(len(filtered.Peek())-1, active.Peek()+6), 1) })
		focus.OnShortcut(0, ui.KeyTab, func() { open.Set(false) })
	}, ui.Placement{Offset: 5})
}

func (h *home) settingsPort() {
	p := h.preferences()
	actual := func() int { return h.data.Get().Features.CustomMixedPort }
	live := func() int {
		d := h.data.Get()
		if d.Status == "running" {
			return d.Network.MixedPort
		}
		return 0
	}
	suggested := func() string {
		if n := actual(); n > 0 {
			return strconv.Itoa(n)
		}
		if n := live(); n > 0 {
			return strconv.Itoa(n)
		}
		return "7890"
	}
	if p.port == nil {
		p.port = ui.NewSignal(ui.Untrack(suggested))
		p.custom = ui.NewSignal(ui.Untrack(actual) != 0)
	}
	message := ui.NewSignal("")
	ui.Watch(actual, func(value, old int) {
		if value == old {
			return
		}
		if value == 0 || p.port.Peek() == strconv.Itoa(old) || !p.custom.Peek() {
			p.custom.Set(value != 0)
			p.port.Set(suggested())
		}
	})
	apply := func() {
		raw := strings.TrimSpace(p.port.Peek())
		n, err := strconv.ParseUint(raw, 10, 16)
		if err != nil || n < 1024 {
			message.Set("端口范围为 1024–65535")
			return
		}
		if h.busy.Peek() != "" {
			return
		}
		message.Set("")
		p.port.Set(strconv.Itoa(int(n)))
		if int(n) != actual() {
			h.savePreference("customMixedPort", int(n))
		}
	}
	settingsRow(2*advancedRow, advancedRow, "监听端口", func() string {
		if message.Get() != "" {
			return message.Get()
		}
		if n := live(); n > 0 {
			return fmt.Sprintf("当前端口 %d", n)
		}
		if p.custom.Get() {
			if actual() > 0 {
				return fmt.Sprintf("固定端口 %d", actual())
			}
			return "应用后使用固定端口"
		}
		return "自动分配可用端口"
	}, func() {
		settingsSegments("监听端口", []string{"自动", "自定义"}, func() int {
			if p.custom.Get() {
				return 1
			}
			return 0
		}, func(i int) {
			message.Set("")
			p.custom.Set(i == 1)
			p.port.Set(suggested())
			if i == 0 && actual() != 0 {
				h.savePreference("customMixedPort", 0)
			}
		}, 0, 0, 128, 32, false).Style(s.Left(func() float32 {
			if p.custom.Get() {
				return 0
			}
			return 120
		})).Disabled(func() bool { return h.busy.Get() != "" })
		ui.Show(p.custom, func() {
			ui.TextInput(p.port).MaxLength(5).OnChange(func() { message.Set("") }).OnSubmit(apply).Label("自定义端口").Style(settingsInput(133, 0, 58, 32)).Disabled(func() bool { return h.busy.Get() != "" })
			settingsAction("应用", 196, 0, 52, true, apply).Disabled(func() bool { return h.busy.Get() != "" || p.port.Get() == "" || p.port.Get() == strconv.Itoa(actual()) })
		})
		ui.Show(func() bool { return !p.custom.Get() && live() > 0 }, func() {
			settingsAction("固定当前端口", 127, 0, 121, false, func() { h.savePreference("customMixedPort", live()) }).Disabled(func() bool { return h.busy.Get() != "" })
		})
	})
}
