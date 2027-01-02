// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func settingsIssue(d biz.AppDiagnostics) string {
	if d.LastError == "" {
		return "维护与诊断"
	}
	if label := map[string]string{
		"system-proxy": "系统代理异常，点击修复", "dns": "DNS 异常，点击修复", "kernel": "内核异常，点击修复",
		"network": "网络连接异常，点击修复", "subscription": "订阅异常，检查后保存", "permission": "权限不足，请重试",
		"backend": "后台异常，稍后同步", "registration": "登记异常，重新登记",
	}[d.IssueKind]; label != "" {
		return label
	}
	return "运行异常，导出日志"
}
func (h *home) settingsDiagnostics() {
	const repairWidth, exportWidth = settingsRepairWidth, settingsExportWidth
	const exportX = 697 - exportWidth
	const repairX = exportX - settingsActionGap - repairWidth
	title := ui.ShapeText("日志与规则", s.Of(desktopTypography(), s.FontSize(13), s.FontWeight(500), s.SingleLine(true)), 0)
	toolsWidth := float32(math.Ceil(float64(title.Width)*64))/64 + 2*(settingsToolsInset+1)
	toolsX := repairX - settingsActionGap - toolsWidth
	settingsStatus(toolsX-20-10, func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Padding(0, 12), s.Gap(12)).Children(func() {
			ui.Text(func() string { return settingsIssue(h.data.Get().Diagnostics) }).Style(s.MinWidth(0), s.Grow(1), s.FontSize(13), s.FontWeight(500), s.TextColor(softInk), s.SingleLine(true), s.Ellipsis("…"))
			ui.Text(func() string {
				d := h.data.Get().Diagnostics
				if d.LastError != "" {
					return fmt.Sprintf("错误 %d 条", d.ErrorCount)
				}
				return fmt.Sprintf("历史错误 %d 条", d.ErrorCount)
			}).Style(s.NoShrink(true), s.FontSize(12), s.FontWeight(500), s.TextColor(dim))
		})
	})
	settingsFooter("日志与规则", toolsX, toolsWidth, false, func() { h.kernelTools("logs") }).Disabled(h.settingLocked)
	settingsFooter("修复", repairX, repairWidth, false, h.settingsRepair).Style(s.Background(dangerFill), s.TextColor(dangerInk), s.BorderColor(dangerEdge), s.Hover(s.Background(dangerHover))).Disabled(func() bool { return h.busy.Get() != "" })
	ui.DynamicOn(func() bool { return h.data.Get().Diagnostics.RecordingUntil > 0 }, func(recording bool) {
		name := "导出诊断"
		if recording {
			name = "记录中"
		}
		settingsFooter(name, exportX, exportWidth, false, h.diagnosticExport).Style(s.TextColor(txt)).Disabled(func() bool { return h.busy.Get() != "" })
	})
}

var failedRegistryCommand = regexp.MustCompile(`(?i)Command failed:\s*(?:"[^"]*[\\/])?reg\.exe\b`)

func visibleDiagnostic(value string) string {
	if m := failedRegistryCommand.FindStringIndex(value); m != nil {
		return strings.TrimSpace(value[:m[0]] + "系统代理设置读取失败")
	}
	if before, _, broken := strings.Cut(value, "��"); broken {
		if prefix := strings.TrimRight(strings.TrimSpace(before), " ↩:：;；-"); prefix != "" {
			return prefix + "：系统返回的错误信息无法识别"
		}
		return "系统返回的错误信息无法识别"
	}
	return value
}

func (h *home) diagnosticsPopover(anchor ui.Element) {
	open := ui.NewSignal(false)
	closePanel := func() { open.Set(false) }
	detail := ui.NewMemo(func() string { return visibleDiagnostic(h.data.Get().Diagnostics.LastError) })
	issue := func() bool { return h.data.Get().Status == "failed" || detail.Get() != "" }
	count := ui.NewMemo(func() string {
		n := h.data.Get().Diagnostics.ErrorCount
		if issue() {
			return fmt.Sprintf("错误 %d 条", n)
		}
		return fmt.Sprintf("历史错误 %d 条", n)
	})
	brief := ui.NewMemo(func() string {
		d := h.data.Get()
		switch {
		case detail.Get() != "":
			return detail.Get()
		case d.Status == "failed":
			return "连接失败"
		case d.Status == "running" && d.NodeHealth.RouteWarning != "":
			return d.NodeHealth.RouteWarning
		}
		return "运行正常"
	})
	anchor.OnClick(func() { open.Set(!open.Peek()) }).FocusRing(false).Checked(open).Style(s.Checked(s.Background(fill)), s.FocusVisible(s.BorderWidth(1), s.BorderColor(tint))).Children(func() {
		ui.Icon(diagnosis).Style(at(13, 11, 14, 14), s.FontSize(14), s.TextColor(func() s.Color {
			if open.Get() {
				return tint
			}
			if issue() {
				return settingsDanger
			}
			if data := h.data.Get(); data.Status == "running" && data.NodeHealth.RouteWarning != "" {
				return netWarning
			}
			return txt
		}))
		textAt("诊断", 34, 0, 32, 36, panelTitleSize, panelTitleWeight, txt)
		ui.DynamicOn(issue, func(warning bool) {
			color := dim
			if warning {
				color = settingsDanger
			}
			settingsText(brief.Get, 66, 0, 102, 36, 12, 500, color).Tooltip(brief.Get)
			ui.Row().Style(at(168, 0, 93, 36), s.Align(s.Center), s.Justify(s.End)).Children(func() {
				ui.Text(count).Style(s.TextColor(color), s.FontSize(12), s.FontWeight(500), s.MaxLines(1), s.Ellipsis("…"))
			})
		})
		ui.Icon(utilityChevron).Style(at(268, 12, 12, 12), s.FontSize(12), s.TextColor(dim), s.Rotate(func() float32 {
			if open.Get() {
				return 180
			}
			return 0
		}), ui.Animate(&ui.Transition{Pose: true, Animation: ui.Animation{Duration: 180 * time.Millisecond}}))
	})
	ui.Popover(anchor, open, func(panel ui.Element) {
		lines := ui.NewMemoFunc(func() []string {
			logs := h.data.Get().Diagnostics.Logs
			return logs[max(0, len(logs)-20):]
		}, slices.Equal)
		content := ui.NewMemo(func() string {
			if len(lines.Get()) == 0 {
				return "暂无日志"
			}
			var visible []string
			for _, line := range lines.Get() {
				visible = append(visible, visibleDiagnostic(line))
			}
			return strings.Join(visible, "\n")
		})
		header := func() float32 {
			if detail.Get() != "" {
				return 106
			}
			return 46
		}
		height := func() float32 { return min(184, float32(max(1, len(lines.Get()))*22)+8) }
		panel.Label("诊断").Style(s.Width(718), s.Height(func() float32 { return header() + height() + 10 }), s.Padding(0), s.Background(card), s.BorderColor(func() s.Color {
			if issue() {
				return settingsDanger.Alpha(.55)
			}
			return edge
		}), s.Radius(16), ui.Animate(&ui.Transition{Pose: true, Opacity: true, Animation: ui.Animation{Duration: 200 * time.Millisecond}, ExitDuration: 120 * time.Millisecond}), s.Enter(s.Opacity(0), s.Y(6), s.Scale(.985)), s.Exit(s.Opacity(0), s.Y(6), s.Scale(.985)))
		textAt("诊断", 14, 0, 45, 38, 14, 600, txt)
		settingsText(count.Get, 60, 0, 238, 38, 12, 500, dim)
		action("日志与规则", 482, 6, 96, 26, 8, false, func() {
			closePanel()
			h.kernelTools("logs")
		})
		button("一键修复", 586, 6, 76, 26, 8, false, h.settingsRepair).Disabled(func() bool { return h.busy.Get() != "" }).Children(func() { label("一键修复", 12, 600, txt) })
		button("关闭诊断", 671, 6, 32, 26, 8, false, closePanel).Children(func() { label("×", 16, 500, dim) })
		ui.Box().Style(at(0, 38, 718, 1), s.Background(edge))
		ui.Show(func() bool { return detail.Get() != "" }, func() {
			ui.Box().Style(at(12, 46, 691, 52), s.Background(settingsDanger.Alpha(.07)), s.BorderWidth(1), s.BorderColor(settingsDanger.Alpha(.25)), s.Radius(9)).Children(func() {
				ui.Text(detail).Selectable().Tooltip(detail.Get).Style(at(10, 7, 669, 39), s.FontSize(13), s.TextColor(settingsDanger), s.MaxLines(2), s.Ellipsis("…"))
			})
		})
		scroll := ui.NewScrollState()
		atTail := func() bool { return scroll.MaxY()-scroll.Y() <= 16 }
		jump := func() { scroll.ScrollTo(0, math.MaxFloat32) }
		ui.ScrollView().TrackScroll(scroll).Label("近期诊断日志").Style(at(12, 0, 691, 184), s.Y(header), s.Height(height), s.Padding(3)).Children(func() {
			ui.Text(content).Selectable().Style(s.Width(s.Fill), s.TextColor(txt), s.FontSize(13), s.LineHeight(1.55))
		})
		ui.Watch(content.Get, func(_, _ string) {
			if atTail() {
				jump()
			}
		})
		ui.Show(func() bool { return !atTail() }, func() {
			settingsAction("回到底部", 593, 0, 95, false, jump).Style(s.Y(func() float32 { return header() + height() - 37 }))
		})
	}, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: 8})
}

func (h *home) diagnosticExport() {
	h.modal("导出诊断", 490, 260, func() {
		recording := func() bool { return h.data.Get().Diagnostics.RecordingUntil != 0 }
		details := ui.NewSignal(true)
		changing := ui.NewSignal(false)
		message := ui.NewSignal("")
		live := true
		ui.OnCleanup(func() { live = false })
		ui.Text(func() string {
			if recording() {
				return "复现问题后，点击「完成并导出」。详细记录最迟在 " + time.UnixMilli(h.data.Get().Diagnostics.RecordingUntil).Local().Format("15:04:05") + " 停止。"
			}
			return "报告包含系统环境、网络设置和近期错误。\n\n排查刚才的问题可以直接导出。要记录下一次故障，先点「开始记录」，五分钟内重现后再导出。"
		}).Style(at(0, 6, 485, 82), s.FontSize(13), s.TextColor(txt))
		ui.Checkbox(details, "包含连接详情").Style(at(0, 102, 388, 28), s.FontSize(13))
		ui.Text(func() string {
			if message.Get() != "" {
				return message.Get()
			}
			if details.Get() {
				return "包括活动连接和近期日志中的域名、IP、进程和节点名。分享前请检查。"
			}
			return "隐藏连接地址和节点名。"
		}).Style(at(0, 136, 484, 65), s.TextColor(dim), s.FontSize(13))

		ui.DynamicOn(recording, func(active bool) {
			actionLabel, exportLabel := "开始记录", "导出"
			if active {
				actionLabel, exportLabel = "停止记录", "完成并导出"
			}
			disabled := func() bool { return h.busy.Get() != "" || changing.Get() }
			settingsAction(actionLabel, 263, 219, 103, false, func() {
				changing.Set(true)
				h.request("recordDiagnostics", func(_ any, err error) {
					if !live {
						return
					}
					changing.Set(false)
					if err != nil {
						message.Set(err.Error())
						return
					}
					h.dismiss()
					h.call("getSnapshot")
				}, !active)
			}).Disabled(disabled)
			settingsAction(exportLabel, 376, 219, 114, true, func() {
				var args []any
				if details.Peek() {
					args = []any{"connections"}
				}
				h.dismiss()
				h.request("exportDiagnostics", func(v any, err error) {
					if err != nil {
						h.notify(err.Error())
						return
					}
					if result, ok := v.(diagnosticResult); ok && !result.Canceled {
						h.notify("已导出")
					}
				}, args...)
			}).Disabled(disabled)
		})
	})
}

func (h *home) settingsRepair() {
	if h.busy.Peek() != "" {
		return
	}
	report := ui.NewSignal(&biz.RepairProgress{Stage: "检查代理状态"})
	complete := ui.NewSignal(false)
	h.operation("repair", func(_ any, err error) {
		summary := *report.Peek()
		d := h.data.Peek().Diagnostics
		if d.Repair != nil && err == nil {
			summary = *d.Repair
		}
		summary.Stage = ""
		switch {
		case err != nil:
			summary.Summary = err.Error()
		case d.LastError != "":
			summary.Summary = settingsIssue(d)
		case summary.Summary == "":
			summary.Summary = "已修复"
		}
		report.Set(&summary)
		complete.Set(true)
	})
	id := h.operationID
	width, height := float32(344), float32(330)
	if !h.pro.Peek() {
		width, height = 324, 248
	}
	h.modal("网络修复", width, height, func() {
		canceling := ui.NewSignal(false)
		cancel := func() {
			if !canceling.Peek() && !complete.Peek() && id != "" && h.operationID == id {
				canceling.Set(true)
				h.request("cancelOperation", func(_ any, err error) {
					if err != nil {
						canceling.Set(false)
						h.notify(err.Error())
					}
				}, id)
			}
		}
		h.guardModal(func() bool {
			if complete.Peek() {
				return true
			}
			cancel()
			return false
		})
		ui.DynamicOn(complete.Get, func(done bool) {
			if done {
				settingsAction("完成", width-78, height-42, 78, true, h.dismiss)
				return
			}
			pending := false
			h.every(250*time.Millisecond, func() {
				if complete.Peek() || pending || h.operationID != id {
					return
				}
				pending = true
				h.request("getRepairProgress", func(value any, err error) {
					pending = false
					if p, ok := value.(biz.RepairProgress); ok && err == nil && p.RequestID == id && !complete.Peek() {
						report.Set(&p)
					}
				})
			})
			ui.DynamicOn(canceling.Get, func(stopping bool) {
				name := "取消修复"
				if stopping {
					name = "取消中"
				}
				settingsAction(name, width-78, height-42, 78, false, cancel).Disabled(canceling)
			})
		})
		ui.Text(func() string {
			if complete.Get() {
				return report.Get().Summary
			}
			return report.Get().Stage
		}).Style(at(0, 0, width, 48), s.FontSize(14), s.FontWeight(600), s.TextColor(txt))
		ui.ScrollView().Style(at(0, 53, width, height-112)).Children(func() {
			ui.Text(func() string { return strings.Join(report.Get().Checks, "\n\n") }).Style(s.Width(s.Fill), s.TextColor(dim), s.FontSize(13))
		})
	})
}

type settingsLogLine struct{ key, at, level, category, message, detail string }

func (entry settingsLogLine) text() string {
	return strings.TrimSpace("[" + entry.at + "] [" + strings.ToUpper(entry.level) + "] " + entry.message + " " + entry.detail)
}
func settingsEvent(e biz.RuntimeEvent) settingsLogLine {
	at, stamp := e.At, e.At
	if t, err := time.Parse(time.RFC3339, e.At); err == nil {
		at = t.Local().Format("15:04:05")
		stamp = t.Local().Format("2006-01-02 15:04:05")
	}
	detail := []string{stamp, e.ID}
	if e.Before != "" {
		state := func(k string) string {
			if v := map[string]string{"stopped": "未连接", "starting": "连接中", "running": "已连接", "stopping": "断开中", "failed": "失败", "": "处理中"}[k]; v != "" {
				return v
			}
			return k
		}
		detail = append(detail, state(e.Before)+" → "+state(e.After))
	}
	if e.Reason != "" {
		detail = append(detail, e.Reason)
	}
	if e.DurationMs > 0 {
		detail = append(detail, fmt.Sprintf("%d ms", e.DurationMs))
	}
	if e.Attempt > 0 {
		detail = append(detail, fmt.Sprintf("第 %d 次", e.Attempt))
	}
	if e.Outcome != "" {
		detail = append(detail, e.Outcome)
	}
	fields := slices.DeleteFunc([]string{e.Category, e.Stage, e.Message, e.Error}, func(part string) bool { return part == "" })
	return settingsLogLine{e.ID + e.At + e.Stage, at, e.Level, e.Category, strings.Join(fields, " "), strings.Join(detail, "  ")}
}

var kernelLevels = []string{"warning", "info", "debug"}

type nativeLogSession struct {
	paused, follow             *ui.Signal[bool]
	search, category, severity *ui.Signal[string]
	kernel, runtime            *ui.Signal[[]settingsLogLine]
	capture, problem           *ui.Signal[string]
	rank                       *ui.Signal[int]
	latest, levelEpoch         uint64
	changing, reset            bool
	wanted                     string
}

func (h *home) kernelTools(tab string) {
	h.modal("日志与规则", 680, 450, func() {
		state := &nativeLogSession{
			paused: ui.NewSignal(false), follow: ui.NewSignal(true), search: ui.NewSignal(""), category: ui.NewSignal(""), severity: ui.NewSignal(""),
			kernel: ui.NewSignalFunc[[]settingsLogLine](nil, nil), runtime: ui.NewSignalFunc[[]settingsLogLine](nil, slices.Equal),
			capture: ui.NewSignal("warning"), problem: ui.NewSignal(""),
		}
		current := ui.NewSignal(max(0, slices.Index([]string{"rules", "logs", "runtime"}, tab)))
		settingsSegments("排障工具", []string{"规则命中", "内核日志", "运行日志"}, current.Get, current.Set, 0, 0, 328, 34, false)
		ui.DynamicOn(current.Get, func(i int) {
			ui.Box().Style(at(0, 50, 680, 400)).Children(func() {
				if i == 0 {
					h.ruleTester()
					return
				}
				state.show(h, i == 2)
			})
		})
	})
}
func (l *nativeLogSession) setLevel(h *home, level string) {
	l.wanted = level
	if l.changing {
		return
	}
	l.changing = true
	l.levelEpoch++
	h.request("setKernelLogLevel", func(value any, err error) {
		l.changing = false
		if level != l.wanted {
			l.setLevel(h, l.wanted)
			return
		}
		if err != nil {
			l.problem.Set("切换失败，已请求恢复 Warning")
			l.rank.Set(0)
			if level != "warning" {
				l.setLevel(h, "warning")
			}
			return
		}
		if applied, ok := value.(string); ok {
			l.capture.Set(applied)
		}
	}, level)
}
func (l *nativeLogSession) show(h *home, runtimeLog bool) {
	interval := time.Second
	title := "内核实时日志"
	lines := l.kernel
	if !runtimeLog {
		l.rank = ui.NewSignal(0)
	}
	if runtimeLog {
		interval *= 2
		title = "运行日志"
		lines = l.runtime
	}
	live, polling := true, false
	ui.OnCleanup(func() {
		live = false
		if !runtimeLog && l.reset {
			l.reset = false
			l.setLevel(h, "warning")
		}
	})
	poll := func() {
		if !live || !h.visible.Peek() || l.paused.Peek() || polling {
			return
		}
		polling = true
		epoch, switching := l.levelEpoch, l.changing
		method := "getRuntimeLogs"
		var args []any
		if !runtimeLog {
			method = "getKernelLogs"
			args = []any{l.latest}
		}
		h.request(method, func(data any, err error) {
			polling = false
			if !live || l.paused.Peek() {
				return
			}
			if err != nil {
				l.problem.Set("读取失败，正在重试")
				return
			}
			if l.problem.Peek() == "读取失败，正在重试" {
				l.problem.Set("")
			}
			switch result := data.(type) {
			case biz.KernelLogsSnapshot:
				if !switching && !l.changing && epoch == l.levelEpoch {
					l.capture.Set(result.Level)
				}
				if len(result.Entries) == 0 {
					return
				}
				rows := slices.Clone(l.kernel.Peek())
				for _, e := range result.Entries {
					if e.Seq <= l.latest {
						continue
					}
					l.latest = e.Seq
					rows = append(rows, settingsLogLine{key: fmt.Sprint(e.Seq), at: e.At, level: e.Level, message: e.Message})
				}
				l.kernel.Set(slices.Clone(rows[max(0, len(rows)-400):]))
			case []biz.RuntimeEvent:
				events := result[max(0, len(result)-400):]
				rows := make([]settingsLogLine, len(events))
				for i, e := range events {
					rows[i] = settingsEvent(e)
					rows[i].key = fmt.Sprintf("%d:%s", i, rows[i].key)
				}
				l.runtime.Set(rows)
			}
		}, args...)
	}
	c := ui.Current()
	ui.Show(func() bool { return !l.paused.Get() && h.visible.Get() }, func() {
		ui.OnCleanup(c.After(0, poll))
		h.every(interval, poll)
	})
	if runtimeLog {
		options := func() []string {
			names := []string{""}
			for _, line := range lines.Get() {
				if !slices.Contains(names, line.category) {
					names = append(names, line.category)
				}
			}
			return names
		}
		for i, n := range []string{"全部分类", "所有级别"} {
			sel, opts := l.category, options
			if i == 1 {
				sel = l.severity
				opts = func() []string { return []string{"", "error", "warning", "info", "debug"} }
			}
			ui.SelectNamed(sel, opts, func(v string) string {
				if v == "" {
					return n
				}
				return v
			}).Label(n).Style(settingsInput(float32(i)*126, 0, 119, 32), s.MinWidth(0))
		}
	} else {
		for i, name := range []string{"Warning", "Info", "Debug"} {
			settingsAction(name, float32(i)*77, 0, 72, false, func() {
				l.rank.Set(i)
				l.problem.Set("")
				d := h.data.Peek()
				if d.Status == "running" && d.Diagnostics.RecordingUntil == 0 {
					l.reset = true
					l.setLevel(h, kernelLevels[i])
				}
			}).Checked(func() bool { return l.rank.Get() == i }).Style(s.Checked(s.Background(fill), s.TextColor(tint), s.BorderColor(tint)))
		}
	}
	x := float32(232)
	if runtimeLog {
		x = 254
	}
	ui.TextInput(l.search).Label("搜索日志").Placeholder("搜索日志").Style(settingsInput(x, 0, 420-x, 32))
	ui.DynamicOn(l.paused.Get, func(paused bool) {
		name := "暂停"
		if paused {
			name = "继续"
		}
		settingsAction(name, 428, 0, 57, false, func() { l.paused.Set(!paused) })
	})
	ui.DynamicOn(l.follow.Get, func(follow bool) {
		name := "定位"
		if follow {
			name = "跟随"
		}
		settingsAction(name, 492, 0, 57, follow, func() { l.follow.Set(!follow) })
	})
	if !runtimeLog {
		settingsAction("清空", 556, 0, 57, false, func() { l.kernel.Set(nil) })
	}
	filtered := ui.NewMemoFunc(func() []settingsLogLine {
		key := strings.ToLower(strings.TrimSpace(l.search.Get()))
		var result []settingsLogLine
		for _, line := range lines.Get() {
			if runtimeLog {
				if l.category.Get() != "" && l.category.Get() != line.category || l.severity.Get() != "" && l.severity.Get() != line.level {
					continue
				}
			} else if slices.Index(kernelLevels, line.level) > l.rank.Get() {
				continue
			}
			if key != "" && !strings.Contains(strings.ToLower(line.text()), key) {
				continue
			}
			result = append(result, line)
		}
		return result
	}, slices.Equal)
	copied := ui.NewSignal("")
	var clear func()
	ui.OnCleanup(func() {
		if clear != nil {
			clear()
		}
	})
	settingsAction("复制", 620, 0, 60, false, func() {
		out := []string{}
		for _, line := range filtered.Peek() {
			out = append(out, line.text())
		}
		if len(out) == 0 {
			copied.Set("暂无可复制日志")
		} else {
			ui.Current().Clipboard().SetText(strings.Join(out, "\n"))
			copied.Set("已复制日志")
		}
		if clear != nil {
			clear()
		}
		clear = c.After(2*time.Second, func() { copied.Set("") })
	})
	settingsText(func() string {
		if copied.Get() != "" {
			return copied.Get()
		}
		if err := l.problem.Get(); err != "" {
			return err
		}
		if runtimeLog {
			return "本机保留七天，最多 30 MB。显示最近 400 条。"
		}
		text := fmt.Sprintf("%s，共 %d 条。", []string{"警告和错误", "信息、警告和错误", "全部级别"}[l.rank.Get()], len(filtered.Get()))
		d := h.data.Get()
		switch {
		case d.Diagnostics.RecordingUntil != 0:
			text += "深度记录中，筛选不影响记录"
		case d.Status != "running":
			text += "未连接，仅显示已有日志"
		case l.capture.Get() != kernelLevels[l.rank.Get()]:
			text += "当前采集 " + strings.ToUpper(l.capture.Get()) + "，点级别可重新启用"
		case l.rank.Get() > 0:
			text += "仅新增日志有更多细节，最长记录五分钟"
		}
		return text
	}, 0, 37, 680, 23, 12, 400, dim)
	expanded := ui.NewSet[string]()
	ui.WatchFunc(filtered.Get, func(current, _ []settingsLogLine) {
		if expanded.PeekLen() == 0 {
			return
		}
		keys := make(map[string]bool, len(current))
		for _, entry := range current {
			keys[entry.key] = true
		}
		for _, key := range expanded.PeekKeys() {
			if !keys[key] {
				expanded.Delete(key)
			}
		}
	}, slices.Equal)
	view := ui.List(filtered, func(line settingsLogLine) string { return line.key }, func(line settingsLogLine, _ ui.ListRow) {
		isOpen := func() bool { return expanded.Has(line.key) }
		ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
			btn := ui.ButtonBase().FocusRing(false).Style(s.Width(s.Fill), s.Height(33), s.Radius(5), s.FocusVisible(s.BorderWidth(1), s.BorderColor(tint)), s.Hover(s.Background(fill))).Label(line.message)
			btn.OnClick(func() { expanded.Toggle(line.key) }).Expanded(isOpen)
			btn.Children(func() {
				color := dim
				if line.level == "error" || line.level == "fatal" {
					color = settingsDanger
				}
				textAt(line.at, 7, 0, 75, 33, 12, 400, dim)
				textAt(strings.ToUpper(line.level), 86, 0, 75, 33, 12, 600, color)
				settingsText(func() string {
					if isOpen() {
						return "⌄"
					}
					return "›"
				}, 155, 0, 13, 33, 13, 500, dim)
				settingsText(settingHint(line.message), 172, 0, 488, 33, 12, 400, txt)
			})
			ui.Show(isOpen, func() {
				extra := line.detail
				if !runtimeLog {
					extra = line.message
				}
				ui.Column().Style(s.Width(s.Fill), s.Padding(0, 16, 9, 172)).Children(func() {
					ui.Text(extra).Selectable().Style(s.Width(s.Fill), s.FontSize(12), s.TextColor(dim), s.LineHeight(1.5))
				})
			})
		})
	}).EstimatedRowHeight(33).Style(at(0, 62, 680, 338), s.Background(inset), s.Radius(9)).Label(title)
	ui.Watch(func() string {
		entries := filtered.Get()
		if len(entries) == 0 || !l.follow.Get() || l.paused.Get() {
			return ""
		}
		return entries[len(entries)-1].key
	}, func(last, _ string) {
		if last != "" {
			view.ScrollToEnd()
		}
	})
	ui.Show(func() bool { return len(filtered.Get()) == 0 }, func() {
		settingsText(func() string {
			if runtimeLog {
				return "暂无匹配的运行日志"
			}
			if len(l.kernel.Get()) == 0 {
				return "暂无内核日志"
			}
			return "没有匹配的日志，试试切换级别或清空搜索"
		}, 18, 82, 626, 24, 13, 500, dim)
	})
}
