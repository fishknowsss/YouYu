// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

type nativeSubscriptionDraft struct {
	id                                  string
	yaml                                bool
	kind                                *ui.Signal[int]
	name, address, links, file, problem *ui.Signal[string]
	yamlText                            string
	local                               *ui.Signal[bool]
}

func subscriptionProfiles(d *biz.AppSnapshot) ([]biz.SubscriptionProfile, string) {
	if len(d.Subscriptions) > 0 || d.SubscriptionURL == "" {
		return d.Subscriptions, d.ActiveSubscriptionID
	}
	id := d.ActiveSubscriptionID
	if id == "" {
		id = "legacy-local"
	}
	return []biz.SubscriptionProfile{{ID: id, Kind: "url", Name: "本机订阅", URL: d.SubscriptionURL, Userinfo: d.SubscriptionUserinfo}}, id
}
func nativeProfileDraft(p biz.SubscriptionProfile) *nativeSubscriptionDraft {
	if p.ID == "legacy-local" {
		p.ID = ""
	}
	return &nativeSubscriptionDraft{
		id: p.ID, yaml: p.Kind == "yaml" && p.ID != "",
		kind: ui.NewSignal(max(0, slices.Index([]string{"url", "manual", "yaml"}, p.Kind))),
		name: ui.NewSignal(p.Name), address: ui.NewSignal(p.URL), links: ui.NewSignal(p.NodeLinks),
		local: ui.NewSignal(p.AllowLocal), file: ui.NewSignal(""), problem: ui.NewSignal(""),
	}
}
func (h *home) openSubscriptionDraft(profile biz.SubscriptionProfile) {
	h.preferences().editor.Set(nativeProfileDraft(profile))
	h.settingsTab("subscription")
	if !h.pro.Peek() || h.page.Peek() != 6 {
		h.openPro(6)
	}
}
func (h *home) editSubscription(id string) {
	if id == "" {
		h.openSubscriptionDraft(biz.SubscriptionProfile{Kind: "url"})
		return
	}
	profiles, _ := subscriptionProfiles(h.data.Peek())
	for _, profile := range profiles {
		if profile.ID == id {
			h.openSubscriptionDraft(profile)
			return
		}
	}
	h.notify("未找到订阅")
}
func (h *home) addSubscriptionText(value string, connect bool) {
	text := strings.TrimSpace(value)
	current := h.data.Peek()
	if text != "" && len(text) <= 200*1024 {
		if links, n, err := biz.NormalizeNodeLinks(text); err == nil && n > 0 {
			h.openSubscriptionDraft(biz.SubscriptionProfile{Name: "剪贴板节点", Kind: "manual", NodeLinks: links})
			return
		}
	}
	if text != "" && biz.ValidateSubscriptionAddress(text, false) != nil {
		if biz.ValidateSubscriptionAddress(text, true) == nil {
			h.openSubscriptionDraft(biz.SubscriptionProfile{Kind: "url", URL: text})
		} else {
			h.notify("未识别到有效的订阅地址或节点链接")
		}
		return
	}
	if !connect {
		h.openSubscriptionDraft(biz.SubscriptionProfile{Kind: "url", URL: text})
		return
	}
	if text == "" && !hasNativeSource(current) {
		h.editSubscription("")
		return
	}
	input := map[string]any{}
	if text != "" && text != current.SubscriptionURL {
		input["subscriptionUrl"] = text
	}
	h.operation("saveSettings", h.settingsResult("已启动"), input, "easy-start")
}
func hasNativeSource(d *biz.AppSnapshot) bool {
	if strings.TrimSpace(d.SubscriptionURL) != "" {
		return true
	}
	for _, p := range d.Subscriptions {
		if p.ID != "" && p.ID == d.ActiveSubscriptionID && (p.Kind == "yaml" || p.Kind == "manual" && strings.TrimSpace(p.NodeLinks) != "") {
			return true
		}
	}
	return false
}
func (h *home) updateSubscription() { h.refreshSubscription(false) }
func (h *home) refreshSubscription(connect bool) {
	var args []any
	if connect {
		args = []any{"start"}
	}
	if !hasNativeSource(h.data.Peek()) {
		h.editSubscription("")
		return
	}
	prev := h.data.Peek().SubscriptionDiff
	h.operation("updateSubscription", func(_ any, err error) {
		if err != nil {
			h.notify(err.Error())
			return
		}
		diff := h.data.Peek().SubscriptionDiff
		message := "已更新"
		if diff != nil {
			if diff.Pending {
				message = "已更新，连接后核对节点"
			} else if prev == nil || diff.UpdatedAt != prev.UpdatedAt {
				message = fmt.Sprintf("新增 %d 个，移除 %d 个", len(diff.Added), len(diff.Removed))
				if diff.PreviousNode != diff.CurrentNode {
					message += "，当前节点已变更"
				}
			}
		}
		h.notify(message)
	}, args...)
}
func (h *home) settingsSubscriptions() {
	editor := h.preferences().editor
	ui.DynamicOn(editor.Get, func(draft *nativeSubscriptionDraft) {
		if draft != nil {
			h.subscriptionForm(draft)
			return
		}
		settingsText(func() string {
			profiles, _ := subscriptionProfiles(h.data.Get())
			return fmt.Sprintf("订阅配置（%d）", len(profiles))
		}, 20, 60, 264, 32, 13, 500, dim)
		for i, name := range []string{"导入 YAML", "粘贴节点", "新增订阅"} {
			kind := []string{"yaml", "manual", "url"}[i]
			button(name, []float32{426, 525, 615}[i], 60, []float32{91, 82, 82}[i], 32, 8, i == 2, func() { h.openSubscriptionDraft(biz.SubscriptionProfile{Kind: kind}) }).Disabled(h.settingLocked).Children(func() {
				if i == 2 {
					label(name, 13, 600, on)
				} else {
					label(name, 13, 500, softInk)
				}
			})
		}
		ui.DynamicOnFunc(h.data.Get, func(d *biz.AppSnapshot) {
			profiles, active := subscriptionProfiles(d)
			if len(profiles) == 0 {
				surface(20, 105, 679, 329, 12).Children(func() {
					ui.Column().Style(s.Size(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
						label("尚未配置订阅或节点链接", 14, 600, txt)
						label("添加 URL 订阅或直接粘贴单节点链接后即可连接", 12, 400, dim)
					})
				})
				return
			}
			pendingDelete := ui.NewSignal("")
			deleting := ui.NewSignal(false)
			ui.List(profiles, func(p biz.SubscriptionProfile) string { return p.ID }, func(p biz.SubscriptionProfile, _ ui.ListRow) {
				current := p.ID == active
				confirming := func() bool { return pendingDelete.Get() == p.ID }
				box := ui.Box().Style(at(0, 0, 677, 59), s.Radius(12), s.BorderWidth(1), s.Overflow(s.Clip), s.Background(func() s.Color {
					if confirming() {
						return dual("#fff1f3", "#432331")
					}
					if current {
						return activeNodeFill
					}
					return raised
				}), s.BorderColor(func() s.Color {
					if confirming() {
						return settingsDanger.Alpha(.45)
					}
					if current {
						return activeNodeEdge
					}
					return edge
				}))
				box.OnShortcut(0, ui.KeyEscape, func() {
					if confirming() {
						pendingDelete.Set("")
					}
				})
				box.Children(func() {
					ui.Row().Style(at(14, 10, 418, 18), s.Align(s.Center), s.Gap(6)).Children(func() {
						ui.Text(p.Name).Style(s.FontSize(13), s.FontWeight(600), s.TextColor(txt), s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…")).TooltipTruncated()
						tag := func(name string, active bool) {
							bg, ink, border := card, dim, float32(1)
							if active {
								bg, ink, border = nodeAccent, on, 0
							}
							ui.Row().Style(s.NoShrink(true), s.Padding(0, 6), s.Height(18), s.Background(bg), s.BorderColor(edge), s.BorderWidth(border), s.Radius(9), s.Align(s.Center)).Children(func() { label(name, 12, 600, ink) })
						}
						tag(map[string]string{"url": "订阅", "manual": "节点", "yaml": "YAML"}[p.Kind], false)
						if p.AllowLocal {
							tag("本地/HTTP", false)
						}
						if current {
							tag("当前", true)
						}
					})
					info := p.Userinfo
					if current && d.SubscriptionUserinfo != nil {
						info = d.SubscriptionUserinfo
					}
					meta := subscriptionMeta(p, info)
					settingsText(settingHint(meta), 14, 31, 424, 16, 12, 500, dim).Tooltip(meta)
					if info != nil && info.Total != nil && *info.Total > 0 {
						left := max(0, *info.Total-subscriptionBytesUsed(info))
						ratio := float32(left) / float32(*info.Total)
						ink := dual("#2b8464", "#8adbbb")
						switch {
						case ratio <= .15:
							ink = settingsDanger
						case ratio < .5:
							ink = dual("#996321", "#edbf73")
						}
						ui.Box().Style(at(14, 50, 220, 4), s.Background(ink.Alpha(.18)), s.Radius(2)).Children(func() {
							if left > 0 {
								ui.Box().Style(at(0, 0, max(2, 220*ratio), 4), s.Background(ink), s.Radius(2))
							}
						})
					}
					locked := func() bool { return h.settingLocked() || deleting.Get() }
					ui.DynamicOn(confirming, func(confirm bool) {
						if confirm {
							textAt("确认删除？", 433, 16, 75, 32, 12, 500, settingsDanger)
							settingsAction("取消", 508, 16, 60, false, func() { pendingDelete.Set("") }).AutoFocus()
							settingsAction("确认删除", 576, 16, 84, false, func() {
								pendingDelete.Set("")
								deleting.Set(true)
								h.request("deleteSubscriptionProfile", func(v any, err error) {
									deleting.Set(false)
									h.settingsResult("已删除")(v, err)
								}, p.ID)
							}).Label("确认删除 " + p.Name).Style(s.TextColor(settingsDanger)).Disabled(func() bool { return h.busy.Get() != "" || deleting.Get() })
							return
						}
						if current && d.SubscriptionDiff != nil {
							change := "变更"
							if d.SubscriptionDiff.Pending {
								change = "待验证"
							}
							settingsAction(change, 443, 16, 80, false, func() { pendingDelete.Set(""); h.subscriptionChanges(p.ID, d.SubscriptionDiff) })
						} else if !current && p.ID != "legacy-local" {
							settingsAction("启用", 452, 16, 71, false, func() {
								pendingDelete.Set("")
								h.operation("selectSubscriptionProfile", h.settingsResult("已切换"), p.ID)
							}).Label("启用 " + p.Name).Disabled(func() bool { return h.busy.Get() != "" || deleting.Get() })
						}
						button("编辑 "+p.Name, 569, 15.5, 43, 26, 6, false, func() { h.editSubscription(p.ID) }).Disabled(locked).Children(func() { label("编辑", 12, 500, softInk) })
						if p.ID != "legacy-local" {
							button("删除 "+p.Name, 618, 15.5, 43, 26, 6, false, func() { pendingDelete.Set(p.ID) }).Disabled(locked).Children(func() { label("删除", 12, 500, settingsDanger) })
						}
					})
				})
			}).RowHeight(67).Style(at(20, 100, 677, workspaceHeight()-180))
		}, func(left, right *biz.AppSnapshot) bool {
			return left.ActiveSubscriptionID == right.ActiveSubscriptionID && left.SubscriptionURL == right.SubscriptionURL &&
				reflect.DeepEqual(left.Subscriptions, right.Subscriptions) && reflect.DeepEqual(left.SubscriptionDiff, right.SubscriptionDiff) &&
				reflect.DeepEqual(left.SubscriptionUserinfo, right.SubscriptionUserinfo)
		})
	})
	textAt("后台刷新", 20, workspaceHeight()-70, 360, 14, 12, 600, dim)
	h.settingsChoices("subscriptionRefreshIntervalHours", "后台刷新", []string{"关闭", "6h", "12h", "24h"}, []any{0, 6, 12, 24}, 20, workspaceHeight()-52, 417)
	settingsText(func() string {
		if h.setting("mode") == "rule" {
			return "规则来源（广告拦截和 AI 分流需智能规则）"
		}
		return "规则来源（切到规则模式后生效）"
	}, 449, workspaceHeight()-70, 248, 14, 12, 600, dim)
	h.settingsChoices("ruleProfile", "规则来源", []string{"智能规则", "机场规则"}, []any{"ruleset", "subscription"}, 449, workspaceHeight()-52, 248)
}

func subscriptionBytesUsed(info *biz.SubscriptionUserinfo) int64 {
	var used int64
	for _, value := range []*int64{info.Upload, info.Download} {
		if value != nil {
			used += min(math.MaxInt64-used, max(0, *value))
		}
	}
	return used
}

func subscriptionMeta(p biz.SubscriptionProfile, info *biz.SubscriptionUserinfo) string {
	var parts []string
	if p.NodeCount > 0 {
		parts = append(parts, fmt.Sprintf("%d 节点", p.NodeCount))
	}
	if info != nil && (info.Total != nil || info.Upload != nil || info.Download != nil) {
		used := subscriptionBytesUsed(info)
		str := "已用 " + bytesLabel(used)
		if info.Total != nil && *info.Total > 0 {
			if p.ID != "" {
				str = "剩余 " + bytesLabel(max(0, *info.Total-used))
			}
			str += " / " + bytesLabel(*info.Total)
		}
		parts = append(parts, str)
	} else if u, err := url.Parse(p.URL); err == nil && u.Host != "" {
		parts = append(parts, u.Host)
	}
	if info != nil && info.Expire != nil && *info.Expire > 0 {
		expiry := time.Unix(*info.Expire, 0)
		if *info.Expire > 1e12 {
			expiry = time.UnixMilli(*info.Expire)
		}
		left := time.Until(expiry)
		date := expiry.Format("2006-01-02") + " 到期"
		switch {
		case left <= 0:
			date = "已过期"
		case left <= 90*24*time.Hour:
			date = fmt.Sprintf("剩余 %d 天", (left-1)/(24*time.Hour)+1)
		}
		parts = append(parts, date)
	}
	return strings.Join(parts, "   ")
}

func (d *nativeSubscriptionDraft) input(snapshot *biz.AppSnapshot) (biz.SubscriptionProfileInput, error) {
	name := strings.TrimSpace(d.name.Peek())
	input := biz.SubscriptionProfileInput{ID: d.id, Name: name}
	if name == "" || utf8.RuneCountInString(name) > 60 {
		return input, errors.New("订阅名称须为 1 至 60 个字符")
	}
	profiles, active := subscriptionProfiles(snapshot)
	input.Activate = input.ID == "" || input.ID == active || !slices.ContainsFunc(profiles, func(p biz.SubscriptionProfile) bool { return p.ID == active })
	switch d.kind.Peek() {
	case 0:
		input.Kind = "url"
		input.URL = strings.TrimSpace(d.address.Peek())
		if biz.ValidateSubscriptionAddress(input.URL, false) != nil {
			if err := biz.ValidateSubscriptionAddress(input.URL, true); err != nil {
				return input, err
			}
			if !d.local.Peek() {
				return input, errors.New("本地、内网或 HTTP 订阅需先确认")
			}
			input.AllowLocal = true
		}
	case 1:
		input.Kind = "manual"
		input.NodeLinks = strings.TrimSpace(d.links.Peek())
		if input.NodeLinks == "" {
			return input, errors.New("请粘贴至少一条节点链接")
		}
	case 2:
		input.Kind = "yaml"
		input.YamlContent = strings.TrimSpace(d.yamlText)
		if input.YamlContent == "" && !d.yaml {
			return input, errors.New("请选择本地 Clash YAML 配置文件")
		}
	}
	return input, nil
}
func (h *home) subscriptionForm(d *nativeSubscriptionDraft) {
	save := func() {
		if h.busy.Peek() != "" {
			return
		}
		input, err := d.input(h.data.Peek())
		if err != nil {
			d.problem.Set(err.Error())
			return
		}
		d.problem.Set("")
		h.operation("saveSubscriptionProfile", func(_ any, err error) {
			if h.prefs.editor.Peek() != d {
				return
			}
			if err != nil {
				d.problem.Set(err.Error())
				return
			}
			h.prefs.editor.Set(nil)
		}, input)
	}
	title := "新增订阅"
	if d.id != "" {
		title = "编辑订阅"
	}
	textAt(title, 20, 64, 220, 32, 14, 600, txt)
	settingsSegments("订阅来源类型", []string{"URL 订阅", "粘贴节点", "本地 YAML"}, d.kind.Get, func(next int) { d.problem.Set(""); d.kind.Set(next) }, 375, 64, 324, 32, false).Disabled(h.settingLocked)
	textAt("名称", 20, 110, 120, 20, 13, 600, txt)
	ui.TextInput(d.name).MaxLength(60).OnChange(func() { d.problem.Set("") }).Placeholder("订阅名称").OnSubmit(save).Label("名称").AutoFocus().Style(settingsInput(20, 135, 679, 36)).Disabled(h.settingLocked)
	ui.DynamicOn(d.kind.Get, func(kind int) {
		switch kind {
		case 0:
			textAt("订阅地址", 20, 184, 250, 20, 13, 600, txt)
			ui.TextInput(d.address).OnChange(func() { d.problem.Set(""); d.local.Set(false) }).Placeholder("https://... 或本机、局域网订阅地址").OnSubmit(save).Label("订阅地址").Style(settingsInput(20, 211, 679, 36)).Disabled(h.settingLocked)
			ui.Show(func() bool {
				address := strings.TrimSpace(d.address.Get())
				return address != "" && biz.ValidateSubscriptionAddress(address, false) != nil && biz.ValidateSubscriptionAddress(address, true) == nil
			}, func() {
				ui.Checkbox(d.local, "我确认信任此本地、内网或 HTTP 订阅地址").OnChange(func() { d.problem.Set("") }).Style(at(20, 262, 658, 32), s.FontSize(13)).Disabled(h.settingLocked)
				textAt("HTTP 内容可能被读取或篡改，仅使用可信来源。", 20, 300, 650, 21, 12, 400, dim)
			})
		case 1:
			textAt("节点链接", 20, 184, 240, 20, 13, 600, txt)
			ui.TextArea(d.links).OnChange(func() { d.problem.Set("") }).Label("节点链接").Placeholder("每行一条链接，支持 Base64 订阅内容").Style(settingsInput(20, 211, 679, 159), s.Padding(10)).Disabled(h.settingLocked)
		case 2:
			textAt("Clash / Mihomo 配置文件", 20, 184, 342, 20, 13, 600, txt)
			settingsAction("选择本地 YAML 文件", 20, 215, 181, false, func() { h.importYAML(d) }).Disabled(h.settingLocked)
			settingsText(func() string {
				if d.file.Get() != "" {
					return fmt.Sprintf("已载入 %s，%d KB", d.file.Get(), max(1, len(d.yamlText)/1024))
				}
				if d.yaml {
					return "已保留现有本地 YAML 配置，不重新选择可直接修改名称"
				}
				return "支持标准 Clash 和 Mihomo 配置，离线导入"
			}, 20, 263, 658, 28, 12, 400, dim)
		}
	})
	ui.Text(d.problem).Style(at(20, 387, 443, 42), s.FontSize(12), s.TextColor(settingsDanger), s.MaxLines(2)).Role(ui.RoleAlert)
	ui.DynamicOn(func() bool { return h.busy.Get() == "saveSubscriptionProfile" }, func(saving bool) {
		name := "取消"
		if saving {
			name = "取消保存"
		}
		settingsAction(name, 482, 391, 104, false, func() {
			if saving {
				h.cancelOperation()
			} else {
				h.preferences().editor.Set(nil)
			}
		}).Disabled(func() bool { return !saving && h.settingLocked() })
		settingsAction("保存", 595, 391, 104, true, save).Disabled(func() bool { return h.busy.Get() != "" })
	})
}

func readSubscriptionYAML(path string) (string, error) {
	meta, err := os.Stat(path)
	if err != nil || !meta.Mode().IsRegular() {
		return "", errors.New("请选择本地 YAML 文件")
	}
	if meta.Size() > 1500000 {
		return "", errors.New("YAML 配置文件不能超过 1.5 MB")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", errors.New("无法读取所选 YAML 文件")
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 1500001))
	if err != nil || !utf8.Valid(data) {
		return "", errors.New("无法读取所选 YAML 文件")
	}
	if len(data) > 1500000 {
		return "", errors.New("YAML 配置文件不能超过 1.5 MB")
	}
	text := strings.TrimSpace(strings.TrimPrefix(string(data), "\uFEFF"))
	if text == "" {
		return "", errors.New("所选 YAML 文件为空")
	}
	return text, nil
}
func (h *home) importYAML(d *nativeSubscriptionDraft) {
	w := h.win.Load()
	if w == nil {
		return
	}
	go func() {
		files, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: w, Title: "选择本地 YAML 配置文件", Filters: []mygo.FileFilter{{Name: "Clash / Mihomo", Extensions: []string{"yaml", "yml", "txt"}}}})
		var text string
		if err == nil {
			if len(files) != 1 {
				return
			}
			text, err = readSubscriptionYAML(files[0])
		}
		w.Update(func() {
			if h.win.Load() != w || h.prefs.editor.Peek() != d || d.kind.Peek() != 2 {
				return
			}
			if err != nil {
				d.problem.Set(err.Error())
				return
			}
			name := filepath.Base(files[0])
			d.problem.Set("")
			d.yamlText = text
			d.file.Set(name)
			if strings.TrimSpace(d.name.Peek()) == "" {
				runes := []rune(strings.TrimSuffix(name, filepath.Ext(name)))
				d.name.Set(string(runes[:min(60, len(runes))]))
			}
		})
	}()
}
func (h *home) subscriptionChanges(id string, diff *biz.SubscriptionDiff) {
	h.modal("订阅变更", 530, 337, func() {
		lines := []string{}
		if t, err := time.Parse(time.RFC3339, diff.UpdatedAt); err == nil {
			lines = append(lines, t.Local().Format("2006-01-02 15:04"))
		}
		if diff.Pending {
			lines = append(lines, "连接后将核对新节点，离线列表仍显示上次验证成功的节点。")
		} else {
			current := "当前节点未变"
			if diff.PreviousNode != diff.CurrentNode {
				before, after := diff.PreviousNode, diff.CurrentNode
				if before == "" {
					before = "未选择"
				}
				if after == "" {
					after = "自动节点"
				}
				current = "当前节点从「" + before + "」更改为「" + after + "」"
			}
			lines = append(lines, current, fmt.Sprintf("新增 %d 个", len(diff.Added)))
			lines = append(lines, diff.Added...)
			lines = append(lines, fmt.Sprintf("移除 %d 个", len(diff.Removed)))
			lines = append(lines, diff.Removed...)
		}
		confirm := ui.NewSignal(false)
		indices := make([]int, len(lines))
		for i := range indices {
			indices[i] = i
		}
		ui.List(indices, func(i int) int { return i }, func(i int, _ ui.ListRow) {
			v := lines[i]
			ui.Text(v).Style(s.FontSize(13), s.TextColor(txt), s.MaxLines(1), s.Ellipsis("…")).Tooltip(v)
		}).Style(at(0, 0, 530, 280), s.Height(func() float32 {
			if confirm.Get() {
				return 234
			}
			return 280
		})).RowHeight(27)
		if diff.CanRestore {
			stale := func() bool {
				d := h.data.Get()
				_, current := subscriptionProfiles(d)
				return current != id || !reflect.DeepEqual(d.SubscriptionDiff, diff)
			}
			ui.DynamicOn(confirm.Get, func(restore bool) {
				if restore {
					description := "将恢复上一个验证成功的版本，保留收藏和手选偏好。"
					if diff.Pending {
						description = "将放弃本次修改，恢复上次验证成功的版本。收藏和手选偏好会保留。"
					}
					ui.Text(description).Style(at(0, 245, 530, 45), s.TextColor(dim), s.FontSize(13)).Role(ui.RoleStatus)
				}
				cancel, action := "关闭", "恢复上版"
				if restore {
					cancel, action = "取消", "确认恢复"
				}
				settingsAction(cancel, 320, 299, 88, false, h.dismiss)
				settingsAction(action, 417, 299, 113, true, func() {
					if !restore {
						confirm.Set(true)
						return
					}
					h.dismiss()
					if stale() {
						h.notify("订阅有新变更，请重新查看")
						return
					}
					h.operation("restoreSubscription", h.settingsResult("已恢复上版"), id)
				}).Disabled(func() bool { return h.busy.Get() != "" || stale() })
			})
			ui.Show(stale, func() { textAt("订阅有新变更，请重新查看", 0, 299, 303, 32, 12, 500, settingsDanger) })
		}
	})
}
