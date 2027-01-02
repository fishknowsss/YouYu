// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

var linkPolicyNames = []string{"直连", "代理", "拦截"}
var linkPolicies = []string{"DIRECT", "PROXY", "REJECT"}
var linkRuleTypes = []string{"DOMAIN-SUFFIX", "DOMAIN", "DOMAIN-KEYWORD", "IP-CIDR", "PROCESS-NAME", "PROCESS-PATH"}
var linkHelp = map[string][2]string{
	"DOMAIN-SUFFIX":  {"例如 example.com", "匹配这个域名及其所有子域名"},
	"DOMAIN":         {"例如 api.example.com", "只匹配这个域名，不包含子域名"},
	"DOMAIN-KEYWORD": {"例如 openai 或 internal", "匹配域名中包含此关键词的连接"},
	"IP-CIDR":        {"例如 10.0.0.0/8 或 1.1.1.1", "匹配单个 IP 地址或整个网段"},
	"PROCESS-NAME":   {"例如 Chrome 或 Steam.exe", "匹配所有同名进程，无需填写路径"},
	"PROCESS-PATH":   {"例如 /Applications/App.app/Contents/MacOS/App", "只匹配这个完整路径下的程序"},
}
var linkKinds = map[string]string{
	"MATCH": "默认", "DOMAIN": "精确域名", "DOMAINSUFFIX": "域名后缀", "DOMAINKEYWORD": "域名关键词", "DOMAINREGEX": "域名正则", "IPCIDR": "IP 网段", "IPCIDR6": "IPv6 网段", "RULESET": "规则集", "PROCESSNAME": "进程名", "PROCESSPATH": "进程路径", "NETWORK": "网络类型", "DSTPORT": "目标端口", "SRCPORT": "来源端口",
	"DIRECT": "直连", "PROXY": "代理", "REJECT": "拦截",
}

func matchLabel(name string) string {
	key := strings.ToUpper(strings.ReplaceAll(strings.ReplaceAll(name, "-", ""), "_", ""))
	return cmp.Or(linkKinds[key], name, "—")
}

func filterRules(rows []biz.UserRule, query string) []biz.UserRule {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return rows
	}
	var out []biz.UserRule
	for _, r := range rows {
		if strings.Contains(strings.ToLower(strings.Join([]string{r.Value, r.Type, matchLabel(r.Type), matchLabel(r.Action)}, " ")), q) {
			out = append(out, r)
		}
	}
	return out
}

func ruleAt(rules []biz.UserRule, in biz.UserRuleInput) *biz.UserRule {
	for i := range rules {
		if rules[i].Type == in.Type && strings.EqualFold(rules[i].Value, in.Value) {
			return &rules[i]
		}
	}
	return nil
}

func checkLinkRule(in biz.UserRuleInput) bool {
	body, err := json.Marshal([]biz.UserRuleInput{in})
	if err != nil {
		return false
	}
	_, err = biz.ParseWindowRequest("addUserRule", body)
	return err == nil
}

type linkScope struct {
	name  string
	input biz.UserRuleInput
}

func linkScopes(c liveLink, root string) []linkScope {
	choices := make([]linkScope, 0, 5)
	add := func(name, kind, value string) bool {
		in := biz.UserRuleInput{Type: kind, Value: value, Action: "DIRECT"}
		if value == "" || !checkLinkRule(in) {
			return false
		}
		choices = append(choices, linkScope{name, in})
		return true
	}
	host := strings.TrimRight(strings.ToLower(strings.TrimSpace(c.Host)), ".")
	if add("精确域名", "DOMAIN", host) {
		add("域名后缀", "DOMAIN-SUFFIX", host)
		if root != "" && strings.HasSuffix(host, "."+root) {
			add("根域名及子域", "DOMAIN-SUFFIX", root)
		}
	}
	if addr, err := netip.ParseAddr(strings.Trim(cmp.Or(c.DestinationIP, host), "[]")); err == nil {
		ip := addr.Unmap()
		add("目标 IP", "IP-CIDR", netip.PrefixFrom(ip, ip.BitLen()).String())
	}
	if c.Process != "" && !strings.EqualFold(c.Process, "mihomo") && !strings.EqualFold(c.Process, "mihomo.exe") {
		add("整个应用", "PROCESS-NAME", c.Process)
	}
	return choices
}

func scopeText(in biz.UserRuleInput) string {
	switch in.Type {
	case "DOMAIN":
		return "仅 " + in.Value
	case "DOMAIN-SUFFIX":
		return in.Value + " 及其所有子域"
	case "PROCESS-NAME":
		return "所有名为 " + in.Value + " 的进程"
	case "IP-CIDR":
		ip, _, _ := strings.Cut(in.Value, "/")
		return "仅目标 IP " + ip
	}
	return in.Value
}

func (m *linkModel) message(n *linkNotice) {
	m.flash.Set(n)
	ui.Current().After(5*time.Second, func() {
		if m.alive && m.flash.Peek() == n {
			m.flash.Set(nil)
		}
	})
}

func (m *linkModel) status() {
	ui.Dynamic(func() {
		n := m.flash.Get()
		msg := m.pollMsg.Get()
		col := netBad
		undo := false
		if msg == "" && n != nil {
			msg = n.text
			col = tint
			if n.changed.Type != "" {
				current := ruleAt(m.rules.Get(), n.changed)
				undo = current != nil && current.Action == n.changed.Action
			}
		}
		if msg == "" {
			return
		}
		x, y, width := float32(12), workspaceHeight()-29, float32(693)
		if m.tab.Get() == 1 {
			x, y, width = 268, 5, 347
			if len(m.rules.Get()) > 0 {
				width -= 186
			}
		} else {
			ui.Box().Style(at(0, y-4, 717, 31), s.Background(raised))
			ui.Box().Style(at(0, y-4, 717, 1), s.Background(edge))
		}
		ui.Row().Role(ui.RoleStatus).Style(at(x, y, width, 26), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(msg).Style(s.MinWidth(0), s.FontSize(12), s.FontWeight(600), s.TextColor(col), s.SingleLine(true), s.Ellipsis("…")).TooltipTruncated()
			if undo {
				ui.ButtonBase().Label("撤销").Disabled(m.pending.Get() != "").OnClick(func() {
					current := ruleAt(m.h.data.Peek().UserRules, n.changed)
					if current == nil || current.Action != n.changed.Action || m.flash.Peek() != n {
						return
					}
					if n.old == nil {
						m.remove(*current)
						return
					}
					m.persist(biz.UserRuleInput{Type: n.old.Type, Value: n.old.Value, Action: n.old.Action}, false, nil)
				}).Style(s.NoShrink(true), s.Size(54, 20), s.Radius(6), s.Background(controlFill), s.BorderWidth(1), s.BorderColor(controlEdge), s.Hover(s.Background(controlHover))).Children(func() { label("撤销", 12, 600, tint) })
			}
		})
	})
}

func (m *linkModel) persist(in biz.UserRuleInput, quick bool, done func()) {
	m.saveRule(in, quick, done, m.h.notify)
}

func (m *linkModel) saveRule(in biz.UserRuleInput, quick bool, done func(), fail func(string)) {
	if m.pending.Peek() != "" || !m.alive {
		return
	}
	in.Value = strings.TrimSpace(in.Value)
	if !checkLinkRule(in) {
		msg := map[string]string{"DOMAIN": "请输入有效的域名", "DOMAIN-SUFFIX": "请输入有效的域名后缀", "DOMAIN-KEYWORD": "域名关键词不能包含空格", "IP-CIDR": "请输入有效的 IP 或 CIDR 网段", "PROCESS-NAME": "请输入不含路径的进程名", "PROCESS-PATH": "请输入完整的进程路径"}[in.Type]
		if in.Value == "" {
			msg = "请输入规则匹配值"
		} else if strings.ContainsAny(in.Value, ",;") {
			msg = "匹配值不能包含逗号或分号"
		}
		fail(msg)
		return
	}
	old := ruleAt(m.h.data.Peek().UserRules, in)
	if quick && old != nil && old.Action == in.Action {
		return
	}
	m.pending.Set("saving")
	m.h.request("addUserRule", func(_ any, err error) {
		if !m.alive {
			return
		}
		m.pending.Set("")
		if err != nil {
			fail(err.Error())
			return
		}
		n := &linkNotice{text: "已设" + matchLabel(in.Action) + " " + in.Value}
		if quick {
			n.changed = in
			n.old = old
			n.text = scopeText(in) + " 已设为" + matchLabel(in.Action)
		}
		m.message(n)
		if done != nil {
			done()
		}
	}, in)
}

func (m *linkModel) remove(rule biz.UserRule) {
	if m.pending.Peek() != "" || !m.alive {
		return
	}
	m.pending.Set(rule.ID)
	m.h.request("removeUserRule", func(_ any, err error) {
		if !m.alive {
			return
		}
		m.pending.Set("")
		if err != nil {
			m.h.notify(err.Error())
			return
		}
		m.message(&linkNotice{text: "已删除规则 " + rule.Value})
	}, rule.ID)
}

var linkGlyphs = sync.OnceValue(func() []*ui.SVG {
	var icons []*ui.SVG
	for _, path := range []string{
		"<circle cx='3.2' cy='8' r='1.5' fill='currentColor' stroke='none'/><path d='M5 8h8.2M10.1 4.8 13.3 8l-3.2 3.2'/>",
		"<circle cx='8' cy='8' r='5.6'/><ellipse cx='8' cy='8' rx='2.5' ry='5.6'/><path d='M2.6 8h10.8'/>",
		"<circle cx='8' cy='8' r='5.5'/><path d='M4.2 4.2 11.8 11.8'/>",
		"<path d='M4.2 4.2 11.8 11.8M11.8 4.2 4.2 11.8'/>",
		"<path d='M13 8a5 5 0 1 1-1.2-3.2M11.8 2.3v2.5H9.3'/>",
	} {
		icons = append(icons, ui.MustParseSVG([]byte("<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 16 16' fill='none' stroke='currentColor' stroke-width='1.6' stroke-linecap='round' stroke-linejoin='round'>"+path+"</svg>")))
	}
	return icons
})

var (
	connOK           = dual("#e8f6ef", "#1f3b30")
	connOKBorder     = dual("#b7e2ce", "#346250")
	connReject       = dual("#fbe8ef", "#442838")
	connRejectBorder = s.LightDark(s.Hex("#e2dfe9").MixOklab(s.Hex("#b42857"), .32), s.RGBA(239, 162, 189, .3))
)

func linkActionColors(action string) (s.Color, s.Color, s.Color) {
	switch action {
	case "DIRECT":
		return netGood, connOK, connOKBorder
	case "PROXY":
		return tint, accentSoft, connectionProxyEdge
	default:
		return netBad, connReject, connRejectBorder
	}
}

func netIconButton(i int, title, tip, policy string, x float32, active bool, fn func()) ui.Element {
	fg, bg, rim := linkActionColors(policy)
	hi := s.Of(s.TextColor(fg), s.Background(bg), s.BorderColor(rim))
	b := ui.ButtonBase().Label(title).Tooltip(tip).FocusRing(false).OnClick(fn).Style(at(x, 9.5, 24, 24), s.Radius(6), s.BorderWidth(1), s.BorderColor(s.Transparent), s.TextColor(dim), s.Hover(hi), s.Pressed(s.Scale(.93)), s.FocusVisible(s.BorderColor(focusInk)))
	if active {
		b.Style(hi)
	}
	return b.Children(func() { ui.Icon(linkGlyphs()[i]).Style(s.Size(14), s.FontSize(14)) })
}

func (m *linkModel) shortcuts(c liveLink, open func()) {
	choices := linkScopes(c, "")
	if len(choices) > 0 && choices[0].input.Type != "PROCESS-NAME" {
		in := choices[0].input
		ui.DynamicOn(func() string {
			if match := ruleAt(m.rules.Get(), in); match != nil {
				return match.Action
			}
			return ""
		}, func(current string) {
			for i, policy := range linkPolicies {
				input := in
				input.Action = policy
				title := "将 " + input.Value + " 设为" + linkPolicyNames[i]
				b := netIconButton(i, title, scopeText(input)+" 设为"+linkPolicyNames[i]+"，右键选择范围", policy, 607+float32(i)*25, current == policy, func() { m.persist(input, true, nil) })
				b.ContextMenu(func(*ui.Menu) { ui.Current().Post(open) }).Disabled(func() bool { return m.pending.Get() != "" || current == policy })
			}
		})
	}
	netIconButton(3, "断开 "+c.target(), "断开连接", "CLOSE", 683, false, func() { m.disconnect(c.ID) }).Disabled(func() bool { return m.closing.Get() || m.pollMsg.Get() != "" })
}

func (m *linkModel) customRules(rules *ui.Memo[[]biz.UserRule]) {
	ui.Show(func() bool { return len(m.rules.Get()) > 0 }, func() { netSearch(m.ruleSearch, "筛选规则", "搜索域名、网段或进程", 441, 5, 180) })
	button("规则测试", 627, 5, 78, 32, 8, false, func() { m.h.kernelTools("rules") }).Children(func() { label("规则测试", 13, 600, softInk) })
	typ := ui.NewSignal(linkRuleTypes[0])
	draft := ui.NewSignal("")
	feedback := ui.NewSignal("")
	var field ui.Element
	saving := func() bool { return m.pending.Get() != "" }
	policy := ui.NewSignal(0)
	save := func() {
		value := draft.Peek()
		input := biz.UserRuleInput{Type: typ.Peek(), Value: value, Action: linkPolicies[policy.Peek()]}
		feedback.Set("")
		m.saveRule(input, false, func() {
			if draft.Peek() == value {
				draft.Set("")
			}
		}, func(msg string) {
			if field.Valid() {
				feedback.Set(msg)
				field.Focus()
			}
		})
	}
	clearFeedback := func() { feedback.Set("") }
	choiceMenu(typ, linkRuleTypes, matchLabel, 12, 53, 120, 32, 6).OnChange(clearFeedback).Label("规则类型").Disabled(saving)
	field = ui.TextInput(draft).Placeholder(func() string { return linkHelp[typ.Get()][0] }).OnSubmit(save).OnChange(clearFeedback).Label("规则匹配值").Disabled(saving).Style(at(140, 53, 345, 32), desktopField(), s.Padding(0, 10), s.FontSize(13), s.FontWeight(500), s.Radius(8), s.Background(card), s.BorderWidth(1), s.BorderColor(func() s.Color {
		if feedback.Get() != "" {
			return netBad
		}
		return controlEdge
	}), s.FocusVisible(s.BorderColor(focusInk)))
	ui.DynamicOn(saving, func(pending bool) {
		netTabsStyled(493, 53, 132, 32, linkPolicyNames, policy.Get, policy.Set, pending, []s.Color{netGood, tint, netBad})
		name := "添加"
		if pending && m.pending.Peek() == "saving" {
			name = "添加中"
		}
		button(name, 633, 53, 72, 32, 8, true, save).Disabled(pending).Children(func() { label(name, 13, 600, on) })
	})
	ui.Text(func() string { return cmp.Or(feedback.Get(), linkHelp[typ.Get()][1]) }).Style(at(140, 90, 565, 16), s.FontSize(12), s.FontWeight(500), s.LineHeight(16./12.), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(func() s.Color {
		if feedback.Get() != "" {
			return netBad
		}
		return dim
	})).TooltipTruncated()
	ui.Box().Style(at(0, 116, 717, 1), s.Background(edge))
	confirming := ui.NewSignal("")
	ui.DynamicOn(func() int {
		if len(m.rules.Get()) == 0 {
			return 1
		}
		if len(rules.Get()) == 0 {
			return 2
		}
		return 0
	}, func(state int) {
		switch state {
		case 1:
			connectionEmpty(117, "暂无自定义规则", "可在上方手动添加域名或进程规则，或切换到「活动连接」一键设置", "查看活动连接", func() { m.tab.Set(0) })
		case 2:
			connectionEmpty(117, "没有匹配的规则", "", "清除筛选", func() { m.ruleSearch.Set("") })
		case 0:
			connectionHeader(117)
			for i, name := range []string{"动作", "规则类型", "匹配值"} {
				netCell(name, []float32{12, 88, 236}[i], 117, 115, 29, 600, dim)
			}
			ui.List(rules.Get, func(v biz.UserRule) string { return v.ID }, func(rule biz.UserRule, row ui.ListRow) {
				ui.Box().Style(s.Height(44), s.Width(s.Fill), s.Hover(s.Background(inset))).Children(func() {
					ink, bg, rim := linkActionColors(rule.Action)
					ui.Row().Style(at(12, 10.5, 44, 22), s.Align(s.Center), s.Justify(s.Center), s.Radius(11), s.Background(bg), s.BorderWidth(1), s.BorderColor(rim)).Children(func() { label(matchLabel(rule.Action), 12, 600, ink) })
					netCell(matchLabel(rule.Type), 88, 6, 136, 15, 500, txt)
					netCell(rule.Type, 88, 22, 136, 15, 500, dim)
					settingsText(settingHint(rule.Value), 236, 12.5, 327, 18, 13, 600, txt).Tooltip(rule.Value)
					ui.Show(func() bool { return row.Index()+1 < len(rules.Get()) }, connectionDivider)
					ui.DynamicOn(func() bool { return confirming.Get() == rule.ID }, func(confirm bool) {
						if !confirm {
							ui.ButtonBase().Label("删除规则 "+rule.Value).OnClick(func() { confirming.Set(rule.ID) }).Disabled(func() bool { return m.pending.Get() != "" }).Style(at(647, 8.5, 60, 26), s.Gap(4), s.Radius(6), s.TextColor(dim), s.Hover(s.Background(dangerFill), s.TextColor(netBad))).Children(func() {
								ui.Icon(linkGlyphs()[3]).Style(s.Size(14), s.FontSize(14))
								ui.Text("删除").Style(s.FontSize(12), s.FontWeight(600))
							})
							return
						}
						group := ui.Box().Style(at(579, 8.5, 128, 26))
						group.Children(func() {
							cancel := netButton("取消", 70, 0, 58, 26, false, false, func() { confirming.Set("") }).Label("取消删除规则 " + rule.Value)
							button("确认删除规则 "+rule.Value, 0, 0, 66, 26, 6, false, func() { m.remove(rule); confirming.Set("") }).Style(s.Background(dangerFill), s.BorderColor(dangerEdge)).Children(func() { label("确认删除", 12, 600, dangerInk) }).Disabled(func() bool { return m.pending.Get() != "" })
							stop := ui.Current().After(0, func() { cancel.Focus() })
							ui.OnCleanup(stop)
							ui.Watch(group.FocusWithin, func(focused, prior bool) {
								if prior && !focused && confirming.Peek() == rule.ID {
									confirming.Set("")
								}
							})
						})
					})
				})
			}).RowHeight(44).Label("自定义规则列表").Style(at(0, 147, 717, workspaceHeight()-149))
		}
	})
}

func (m *linkModel) detail(initial liveLink) {
	m.h.modal("连接详情", 636, 404, func() {
		current := ui.NewMemo(func() liveLink {
			row, ok := m.frame.Get().find(initial.ID)
			if !ok || row.Start != initial.Start {
				return liveLink{}
			}
			return row
		})
		ui.DynamicOn(func() *linkInfo { return current.Get().linkInfo }, func(info *linkInfo) {
			if info == nil {
				stop := ui.Current().After(0, m.h.dismiss)
				ui.OnCleanup(stop)
				return
			}
			m.detailContent(current, info)
		})
	})
}
func (m *linkModel) detailContent(current *ui.Memo[liveLink], info *linkInfo) {
	c := liveLink{linkInfo: info}
	host := strings.TrimRight(strings.ToLower(strings.TrimSpace(c.Host)), ".")
	root, notice := ui.NewSignal(""), ui.NewSignal("")
	alive := true
	var clearNotice func()
	ui.OnCleanup(func() {
		alive = false
		if clearNotice != nil {
			clearNotice()
		}
	})
	if checkLinkRule(biz.UserRuleInput{Type: "DOMAIN", Value: host, Action: "DIRECT"}) {
		stop := ui.Current().After(0, func() {
			m.h.request("getRuleDomain", func(v any, err error) {
				if s, ok := v.(string); ok && err == nil && alive {
					root.Set(s)
				}
			}, host)
		})
		ui.OnCleanup(stop)
	}
	copyField := func(name, value string) {
		ui.Current().Clipboard().SetText(value)
		notice.Set("已复制" + name)
		if clearNotice != nil {
			clearNotice()
		}
		clearNotice = ui.Current().After(2*time.Second, func() { notice.Set("") })
	}
	rule := strings.TrimSpace(c.Rule + " " + c.RulePayload)
	chain := c.chain()
	if c.avoidsAI() {
		chain = "AI 避坑  " + chain
	}
	rows := [][2]string{{"完整目标", c.target()}, {"目标 IP", c.DestinationIP}, {"来源地址", c.SourceIP}, {"来源进程", c.Process}, {"命中规则", rule}, {"策略链", chain}}
	for i, row := range rows {
		y := float32(30 + 34*i)
		netLineAt(8, y, 620)
		netCell(row[0], 8, y, 90, 33, 600, dim)
		x, width := float32(109), float32(515)
		if i < 2 && row[1] != "" {
			width = 451
			val := row[1]
			if i == 0 && c.Host != "" {
				val = c.Host
			}
			netButton("复制", 570, y+4, 56, 26, false, false, func() { copyField(row[0], val) }).Label("复制" + row[0])
		}
		if i == 3 && c.Process != "" {
			ui.DynamicOn(func() string {
				if f := m.frame.Get(); f != nil {
					return f.icons[c.Process]
				}
				return ""
			}, func(icon string) { m.icons.show(c.Process, icon, 109, y+7, 19) })
			x += 25
			width -= 25
		}
		netCell(netDisplay(row[1]), x, y, width, 33, 540, txt)
	}
	netLineAt(8, 234, 620)
	netCell("流量 / 速率", 8, 234, 90, 33, 600, dim)
	ui.DynamicOn(current.Get, func(r liveLink) {
		if r.linkInfo == nil {
			return
		}
		netCell(strings.ToUpper(cmp.Or(r.Network, "TCP"))+"   "+r.Type+"     已持续 "+r.duration(), 8, 0, 615, 26, 600, dim)
		v := fmt.Sprintf("↓ %s    ↑ %s", netAmount(r.Download), netAmount(r.Upload))
		if r.downloadRate >= 0 && r.uploadRate >= 0 {
			v += fmt.Sprintf("       ↓ %s/s    ↑ %s/s", netAmount(r.downloadRate), netAmount(r.uploadRate))
		}
		netCell(v, 109, 234, 510, 33, 540, txt)
	})
	ui.DynamicOn(root.Get, func(root string) {
		choices := linkScopes(c, root)
		if len(choices) == 0 {
			return
		}
		labels := make([]string, len(choices))
		for i, item := range choices {
			labels[i] = item.name
		}
		selected := ui.NewSignal(labels[0])
		ui.Select(selected, labels).Label("规则范围").Style(at(104, 280, 145, 33), s.FontSize(12))
		netCell("规则范围", 8, 280, 88, 33, 600, dim)
		ui.DynamicOn(selected.Get, func(name string) {
			active := choices[max(0, slices.Index(labels, name))].input
			netCell(scopeText(active), 262, 280, 362, 33, 540, txt)
			for i, policy := range linkPolicies {
				input := active
				input.Action = policy
				netButton("设为"+linkPolicyNames[i], 218+float32(103*i), 353, 94, 34, false, false, func() {
					m.persist(input, true, func() {
						if alive {
							m.h.dismiss()
						}
					})
				}).Disabled(func() bool {
					old := ruleAt(m.h.data.Get().UserRules, input)
					return m.pending.Get() != "" || old != nil && old.Action == policy
				})
			}
		})
	})
	ui.DynamicOn(notice.Get, func(msg string) { netCell(msg, 107, 353, 108, 34, 550, netGood) })
	action("复制全部", 8, 353, 91, 34, 8, false, func() {
		copyField("连接摘要", fmt.Sprintf("目标: %s\n目标 IP: %s\n进程: %s\n规则: %s\n策略链: %s", c.target(), netDisplay(c.DestinationIP), netDisplay(c.Process), netDisplay(rule), chain))
	})
	netButton("断开", 539, 353, 87, 34, true, false, func() { m.h.dismiss(); m.disconnect(c.ID) }).Disabled(func() bool { return m.closing.Get() || m.pollMsg.Get() != "" })
}

func (h *home) ruleTester() {
	target, process := ui.NewSignal(""), ui.NewSignal("")
	busy := ui.NewSignal(false).OwnedWrite()
	failure := ui.NewSignal("").OwnedWrite()
	answer := ui.NewSignal[*biz.RuleMatchResult](nil).OwnedWrite()
	var revision int
	invalidate := func() { revision++; answer.Set(nil); failure.Set(""); busy.Set(false) }
	ui.OnCleanup(func() { revision++ })
	scope := ui.NewMemoFunc(h.data.Get, func(a, b *biz.AppSnapshot) bool {
		return netContextOf(a) == netContextOf(b) && a.Mode == b.Mode && a.Strategy == b.Strategy && a.CurrentNode == b.CurrentNode && a.RuleProfile == b.RuleProfile &&
			a.Features.AIExit == b.Features.AIExit && a.Features.AINode == b.Features.AINode && a.Features.SystemProxyEnabled == b.Features.SystemProxyEnabled && a.Features.AdBlockEnabled == b.Features.AdBlockEnabled &&
			slices.Equal(a.UserRules, b.UserRules) && slices.Equal(a.Network.Exits, b.Network.Exits)
	})
	ui.Watch(scope.Get, func(_, _ *biz.AppSnapshot) { invalidate() })
	submit := func() {
		if busy.Peek() {
			return
		}
		in := biz.RuleMatchInput{Target: strings.TrimSpace(target.Peek())}
		proc := strings.TrimSpace(process.Peek())
		if strings.ContainsAny(proc, "/\\") {
			in.ProcessPath = proc
		} else {
			in.Process = proc
		}
		invalidate()
		if in.Target == "" && proc == "" {
			failure.Set("请输入目标地址或进程")
			return
		}
		id := revision
		busy.Set(true)
		h.request("testRuleMatch", func(v any, err error) {
			if id != revision {
				return
			}
			busy.Set(false)
			if err != nil {
				failure.Set(err.Error())
				return
			}
			if result, ok := v.(biz.RuleMatchResult); ok {
				answer.Set(&result)
			} else {
				failure.Set("未收到规则结果")
			}
		}, in)
	}
	ui.TextInput(target).Placeholder("输入域名、URL 或 IP").OnSubmit(submit).OnChange(invalidate).Label("测试目标域名或 IP").Style(at(8, 16, 338, 34), desktopField(), s.FontSize(13))
	ui.TextInput(process).Placeholder("进程名或路径（可选）").OnSubmit(submit).OnChange(invalidate).Label("可选进程名或进程路径").Style(at(354, 16, 206, 34), desktopField(), s.FontSize(13))
	ui.Dynamic(func() {
		title := "测试命中"
		if busy.Get() {
			title = "测试中"
		}
		netButton(title, 568, 16, 104, 34, true, busy.Get(), submit)
		if failure.Get() != "" {
			netCell(failure.Get(), 14, 75, 650, 40, 600, netBad)
			return
		}
		if v := answer.Get(); v != nil {
			source := map[string]string{"user": "自定义规则", "ruleset": "智能规则", "builtin": "内置规则", "subscription": "机场规则", "mode": "代理模式"}[v.Source]
			rule := strings.TrimSpace(v.RuleType + " " + v.RulePayload)
			for i, row := range [][2]string{{"测试目标", v.Target}, {"命中规则", rule}, {"规则来源", cmp.Or(source, v.Source)}, {"策略链", strings.Join(v.Chain, " → ")}, {"实际出口", cmp.Or(v.ResolvedNode, v.Policy)}} {
				y := float32(75 + i*42)
				netCell(row[0], 15, y, 86, 41, 600, dim)
				netCell(netDisplay(row[1]), 111, y, 549, 41, 550, txt)
				netLineAt(15, y+41, 645)
			}
			if v.Inferred {
				netCell("推断结果，实际连接可能不同", 15, 290, 640, 35, 600, netWarning)
			}
			ui.Text(v.Note).Style(at(15, 325, 640, 62), s.TextColor(dim), s.FontSize(12))
			return
		}
		netCell("按当前策略离线匹配。需要联网解析或缺少规则集时，结果会标明推断范围。", 15, 111, 650, 41, 550, dim)
		for i, host := range []string{"chatgpt.com", "claude.ai", "github.com", "www.baidu.com"} {
			action(host, 15+float32(i*164), 166, 150, 32, 8, false, func() { target.Set(host) })
		}
	})
}
