// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"unicode"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

// The owning service creates this ID on a port collision and only keeps it
// in memory. Remember the acknowledgment across main-window recreation.
var acknowledgedPort atomic.Int64

type portNotice struct {
	id                int64
	previous, current int
}

func (h *home) portNotice(width, height float32) {
	ui.DynamicOn(func() portNotice {
		d := h.data.Get()
		n := d.Network
		if d.Status != "running" || n.PortChange == nil || n.MixedPort == 0 || h.portSeen.Get() == n.PortChange.ID || h.busy.Get() == "repair" || h.dialogs[0].Get() != nil {
			return portNotice{}
		}
		return portNotice{n.PortChange.ID, n.PortChange.Previous, n.MixedPort}
	}, func(info portNotice) {
		if info.id == 0 {
			return
		}
		msg := fmt.Sprintf("端口 %d 被占用，已改用 %d。请同步更新手动设置代理的应用。", info.previous, info.current)
		w := min(width-32, 460)
		style := s.Of(s.FontSize(13), s.FontWeight(400), s.LineHeight(1.45), s.TextColor(txt))
		line := ui.ShapeText(msg, s.Of(desktopTypography(), style), w-26-12-74)
		ht := 26 + max(float32(34), line.Height)
		ui.Row().Role(ui.RoleStatus).Style(at((width-w)/2, height-16-ht, w, ht), s.Align(s.Center), s.Padding(12), s.Gap(12), s.BorderWidth(1), s.BorderColor(strongLine), s.Radius(12), s.Background(card), s.Shadow([]s.BoxShadow{{Y: 4, Blur: 16, Color: s.RGBA(0, 0, 0, .12)}})).Children(func() {
			ui.Text(msg).Style(s.MinWidth(0), s.Grow(1), style)
			ui.ButtonBase().Label("知道了").Style(s.Width(74), s.Height(34), s.NoShrink(true), s.Radius(8), s.Background(controlFill), s.BorderWidth(1), s.BorderColor(controlEdge), controlShadow.style(), s.Hover(s.Background(controlHover)), s.FocusVisible(s.BorderColor(focusInk))).OnClick(func() {
				acknowledgedPort.Store(info.id)
				h.portSeen.Set(info.id)
			}).Children(func() { label("知道了", 13, 600, softInk) })
		})
	})
}

type easyMessage struct {
	title, detail    string
	info, repairable bool
}

func easyAction(method string) bool {
	switch method {
	case "start", "stop", "saveSettings", "updateSubscription", "selectStrategy", "selectBestAutoNode", "selectNode", "setMode", "setOpenAtLogin", "repair", "installUpdate", "checkForUpdates", "toggleFavoriteNode":
		return true
	}
	return false
}

var expectedCancel = regexp.MustCompile(`(?i)^context canceled$|app runtime .* (superseded|stopped)|app runtime coordinator disposed|proxy start canceled|operation (cancell?ed|replaced)|node testing cancell?ed|node health background check superseded by manual result|refresh superseded by manual refresh|\baborterror\b`)
var noticeHTTP = regexp.MustCompile(`(?i)HTTP\s+(\d{3})`)

func easyError(raw string, repairable bool) easyMessage {
	msg := strings.Join(strings.Fields(visibleDiagnostic(biz.RedactDiagnosticText(raw))), " ")
	m := easyMessage{title: msg, repairable: repairable}
	if !repairable {
		m.title = updateResultMessage(biz.AppUpdateSnapshot{Status: "failed", Message: msg})
		return m
	}
	lower := strings.ToLower(msg)
	has := func(parts ...string) bool {
		for _, v := range parts {
			if strings.Contains(lower, v) {
				return true
			}
		}
		return false
	}
	switch {
	case has("节点均不可用，已自动切换", "节点不可用，已切换到其他地区", "节点出口验证暂不可用"):
		return easyMessage{title: msg, info: true}
	case has("operation timed out"):
		m.title = "操作超时"
	case has("missing subscription url"):
		m.title = "先填写订阅地址"
	case has("no usable proxy node", "no proxy nodes", "mihomo selector missing", "mihomo node missing"):
		m.title = "没有可用节点"
	case has("fetch failed", "failed to fetch"):
		m.title = "网络连接失败"
	case has("econnreset", "econnrefused", "etimedout", "epipe"):
		m.title = "连接中断"
	case has("enotfound", "eai_again", "err_name_not_resolved"):
		m.title = "无法连接网络"
	case has("mihomo controller"):
		m.title = "启动失败"
	case !strings.ContainsFunc(msg, func(r rune) bool { return unicode.Is(unicode.Han, r) }) || has("failed", "exception", "error", "timeout", "undefined", "mihomo", "handshake"):
		m.title = "操作失败"
		if prefix, _, ok := strings.Cut(strings.ReplaceAll(msg, "：", ":"), ":"); ok && strings.ContainsFunc(prefix, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			m.title = prefix
		}
	}
	if code := noticeHTTP.FindStringSubmatch(msg); len(code) > 0 {
		switch code[1] {
		case "401", "403":
			m.detail = "订阅返回 HTTP " + code[1] + "，链接可能已过期或被停用，请前往「设置 → 订阅」核对或更换"
		case "404":
			m.detail = "订阅地址返回 HTTP 404，请确认链接是否复制完整"
		default:
			if code[1] >= "500" {
				m.detail = "订阅服务返回 HTTP " + code[1] + "，服务端暂时异常，请稍后重试"
			}
		}
	}
	if m.detail == "" {
		switch {
		case has("eaddrinuse") || has("端口") && has("已被占用"):
			m.detail = "本地监听端口与其他程序冲突，可在「设置 → 高级 → 监听端口」改用自动端口或更换端口号"
		case has("x509", "certificate", "tls handshake", "tls:"):
			m.detail = "HTTPS 证书校验失败，请检查系统时间是否准确，或确认网络未被中间人拦截"
		case has("enotfound", "eai_again", "err_name_not_resolved", "no such host", "无法解析订阅域名"):
			m.detail = "域名解析失败，内网用户可在「设置 → 高级」开启系统 DNS 回退"
		case has("订阅域名仅返回虚拟地址"):
			m.detail = "请暂停其他代理的 TUN 或增强 DNS 后重试，公网订阅无需开放内网访问"
		case has("订阅域名指向非公网地址"):
			m.detail = "请检查网络和 DNS 设置，确认订阅域名能解析到公网地址"
		case has("读取订阅失败"):
			m.detail = "订阅下载中断，请检查网络后重试。已保存的订阅不会被覆盖"
		case has("订阅配置校验失败"):
			m.detail = "内核无法加载生成的配置，请点击「修复」重新校验订阅和规则"
		case has("订阅内容无效"):
			m.detail = "订阅内容无法被代理内核解析，请确认链接返回有效 Clash YAML 或节点列表"
		case has("mihomo controller"):
			m.detail = "本地内核控制器未就绪，请检查安全软件拦截或点击「修复」重新拉起内核"
		case has("i/o timeout", "context deadline exceeded"):
			m.detail = "网络连接超时，请检查当前网络状态或切换可用节点后重试"
		case has("econnreset", "econnrefused", "etimedout", "epipe", "connection refused", "connection reset"):
			m.detail = "与目标服务连接中断，请检查网络状态后重试"
		}
	}
	return m
}
func (h *home) actionMessage(method string, result any, err error) {
	var m easyMessage
	if err != nil {
		if expectedCancel.MatchString(err.Error()) {
			h.notify("已取消")
			return
		}
		m = easyError(err.Error(), method != "installUpdate" && method != "checkForUpdates")
	} else if d, ok := result.(biz.AppSnapshot); ok {
		if method == "selectBestAutoNode" && d.NodeSelectionNotice != nil {
			m = easyMessage{title: d.NodeSelectionNotice.Message, info: true}
		}
		if (method == "repair" || d.Status == "failed") && d.Diagnostics.LastError != "" {
			m = easyError(d.Diagnostics.LastError, true)
		}
	}
	if m.title != "" {
		if h.dismissNotice != nil {
			h.dismissNotice()
			h.dismissNotice = nil
		}
		h.notice.Set("")
		h.message.Set(m)
	}
}
func (h *home) easyHasNotice() bool { return h.message.Get().title != "" }
func (h *home) easyNotice() {
	type noticeLayout struct {
		easyMessage
		width float32
	}
	ui.DynamicOn(func() noticeLayout {
		m := h.message.Get()
		if m.title == "" || h.data.Get().Status == "failed" {
			return noticeLayout{}
		}
		page, d := h.page.Get(), h.data.Get()
		w := float32(304)
		switch {
		case page == 6:
			w = 272
		case page == 1 || !hasNativeSource(d) && d.Status != "running":
			w = 348
		}
		return noticeLayout{m, w}
	}, func(m noticeLayout) {
		if m.title == "" {
			return
		}
		w := m.width
		ink, line, role := netBad, dual("#f1cbd9", "#825168"), ui.RoleAlert
		space := w - 22 - 31 - 9
		if m.info {
			ink, line, role = txt, strongLine, ui.RoleStatus
			space = w - 22
		} else if m.repairable {
			space -= 46
		}
		title := s.Of(s.FontSize(13), s.LineHeight(1.3), s.FontWeight(700), s.TextColor(ink))
		detail := s.Of(s.FontSize(12), s.LineHeight(16./12), s.FontWeight(500), s.TextColor(softInk))
		body := ui.ShapeText(m.title, s.Of(desktopTypography(), title), space).Height
		if m.detail != "" {
			body += 2 + ui.ShapeText(m.detail, s.Of(desktopTypography(), detail), space).Height
		}
		ht := 20 + min(124, max(float32(36), body))
		ui.Row().Role(role).Style(at(16, 404-ht, w, ht), s.Align(s.Center), s.Padding(9, 10), s.Gap(9), s.Background(card), s.Radius(16), s.BorderWidth(1), s.BorderColor(line), floatingShadow.style()).Children(func() {
			if !m.info {
				ui.ButtonBase().Label("关闭提示").OnClick(func() { h.message.Set(easyMessage{}) }).Style(s.Width(22), s.Height(34), s.NoShrink(true), s.Radius(8), s.Hover(s.Background(fill))).Children(func() { label("×", 18, 700, dim) })
			}
			ui.Column().Style(s.Width(space), s.Gap(2), s.MaxHeight(124), s.Overflow(s.Scroll)).Children(func() {
				ui.Text(m.title).Style(title, s.NoShrink(true))
				if m.detail != "" {
					ui.Text(m.detail).Style(detail, s.NoShrink(true))
				}
			})
			if m.repairable {
				ui.ButtonBase().Label("修复").Disabled(func() bool { return h.busy.Get() != "" }).OnClick(h.settingsRepair).Style(s.Width(46), s.Height(34), s.NoShrink(true), s.Radius(8), s.Background(dual("#b42857", "#9b3d60")), s.Disabled(s.Opacity(disabledOpacity))).Children(func() { label("修复", 14, 700, on) })
			}
		})
	})
}
func (h *home) easyRecovery() {
	disabled := func() bool { return h.powerAction() == "" }
	ui.ButtonBase().Label("连接开关").Disabled(disabled).Style(at(142.88, 74.56, 94.24, 104.88), s.Radius(8)).OnClick(h.power)
	ui.Column().Role(ui.RoleAlert).Style(at(36, 226.47, 308, 160), s.Align(s.Center), s.Gap(10)).Children(func() {
		label("系统网络待恢复", 16, 700, txt)
		ui.Column().Style(s.Width(s.Fill), s.MaxHeight(72), s.Overflow(s.Scroll)).Children(func() {
			ui.Text(func() string {
				if m := h.message.Get(); m.title != "" && !m.info {
					return m.title
				}
				return "请先恢复系统网络，完成后保持未连接"
			}).Style(s.FontSize(12), s.LineHeight(1.5), s.TextColor(dim), s.TextAlign(s.Center), s.NoShrink(true))
		})
		name := func() string {
			if h.busy.Get() == "stop" {
				return "恢复中"
			}
			return "重试恢复"
		}
		ui.ButtonBase().Label(name).Disabled(disabled).AutoFocus().OnClick(h.power).Style(s.Width(106), s.Height(34), s.Radius(8), s.Background(onTint), s.Disabled(s.Opacity(disabledOpacity)), s.Hover(s.Background(primaryHover)), primaryShadow.style()).Children(func() {
			ui.Text(name).Style(s.FontSize(14), s.FontWeight(600), s.TextColor(on))
		})
	})
}
