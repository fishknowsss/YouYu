// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"math"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

type settingsUpdateState struct {
	label, detail, transfer string
	active, ready, known    bool
	progress                float32
}

func updateResultMessage(u biz.AppUpdateSnapshot) string {
	msg := strings.Join(strings.Fields(u.Message), " ")
	lower := strings.ToLower(msg)
	contains := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(lower, word) {
				return true
			}
		}
		return false
	}
	switch {
	case contains("canceled by the user", "cancelled by the user", "user canceled", "user cancelled", "1223", "elevation denied", "elevation was denied", "用户取消", "未允许安装"):
		return "未允许安装"
	case contains("elevated update installer", "installer launch", "handoff", "spawn failed", "did not start"):
		return "安装器未能启动，请重试"
	case contains("更新安装未完成", "已重新打开当前版本"):
		return "安装未完成，请重新检查"
	case u.Status == "downloaded":
		if msg != "" {
			return "安装未开始，请重试"
		}
		if u.AvailableVersion != "" {
			return "已下载 " + u.AvailableVersion
		}
		return "已下载新版本"
	case contains("context deadline exceeded"):
		return "更新超时，请稍后重试"
	case contains("context canceled"):
		return "更新已取消"
	case contains("enotfound", "eai_again", "err_name_not_resolved", "err_connection", "etimedout", "fetch failed", "failed to fetch", "net::err_"):
		return "下载失败，请检查网络后重试"
	case contains("404"):
		return "未找到更新文件，请稍后重试"
	case strings.ContainsFunc(msg, func(r rune) bool { return unicode.Is(unicode.Han, r) }) && !contains("error", "failed", "exception", "errno", "econn", "eai_", "spawn", "controller", "mihomo", "handshake", "timeout", "undefined", "null", "cannot find"):
		return msg
	}
	return "更新失败，请稍后重试"
}

func preferenceUpdate(u biz.AppUpdateSnapshot, busy string) settingsUpdateState {
	state := settingsUpdateState{label: "检查更新", detail: "尚未检查"}
	offered := u.Status == "available" || u.Status == "downloaded"
	switch {
	case u.Status == "installing":
		state.label, state.detail, state.active = "安装中", "已开始自动安装，无需操作", true
	case u.Status == "downloading":
		state.label, state.active = "下载中", true
		switch u.DownloadPhase {
		case "verifying":
			state.label, state.detail = "校验中", "正在校验更新包"
			return state
		case "full-download":
			state.label = "完整包"
		}
		ratio := u.Percent
		if u.Total > 0 {
			if !(ratio > 0) {
				ratio = 100 * float64(u.Transferred) / float64(u.Total)
			}
			state.transfer = bytesLabel(u.Transferred) + " / " + bytesLabel(u.Total)
		}
		state.known = u.Total > 0 || ratio > 0
		if state.known {
			percent := max(0, min(100, math.Round(ratio)))
			state.progress = float32(percent) / 100
			state.detail = strings.TrimSpace(fmt.Sprintf("%s %.0f%%", u.AvailableVersion, percent))
			if u.BytesPerSecond > 0 {
				state.transfer = strings.TrimSpace(state.transfer + "  " + bytesLabel(int64(u.BytesPerSecond)) + "/s")
			}
		} else {
			state.detail = "准备下载"
		}
		if u.Message != "" {
			state.detail = u.Message
		}
	case offered && busy == "installUpdate":
		state.label, state.detail, state.active = "确认中", "正在确认最新版", true
	case u.Status == "checking" || busy == "checkForUpdates":
		state.label, state.detail, state.active = "检查中", "正在检查更新", true
	case offered:
		state.label, state.detail, state.ready = "安装", "可更新至 "+u.AvailableVersion, true
		if u.CanResume {
			state.label, state.detail = "继续", "可继续更新至 "+u.AvailableVersion
		}
		if u.AvailableVersion == "" {
			state.detail = "发现更新"
		}
		if u.Status == "downloaded" {
			state.label, state.detail = "安装", updateResultMessage(u)
		}
	case u.Status == "failed":
		state.label, state.detail = "重新检查", updateResultMessage(u)
	case u.Status == "not-available":
		state.detail = "已是最新版本"
		if u.Message != "" {
			state.detail = u.Message
		}
	}
	return state
}
func (h *home) updateState() settingsUpdateState {
	return preferenceUpdate(h.data.Get().Update, h.preferences().update.Get())
}
func (h *home) updating() bool { return h.updateState().active }
func (h *home) runUpdate(ready bool) {
	pending := h.preferences().update
	if pending.Peek() != "" || h.busy.Peek() != "" {
		return
	}
	method := "checkForUpdates"
	if ready {
		method = "installUpdate"
	}
	pending.Set(method)
	h.request(method, func(_ any, err error) {
		pending.Set("")
		if err != nil {
			h.notify(err.Error())
		}
	})
}

func (h *home) settingsUpdate(spare float32) {
	state := ui.NewMemo(h.updateState)
	settingsStatus(365, func() {
		textAt("软件更新", 12, 0, 50, 32, 12, 500, dim)
		ui.Row().Role(ui.RoleStatus).Busy(func() bool { return state.Get().active }).Style(at(65, 0, 290, 32), s.Align(s.Center), s.Gap(6), s.Overflow(s.Clip)).Children(func() {
			ui.Text(func() string { return state.Get().detail }).Style(s.MinWidth(0), s.MaxLines(1), s.Ellipsis("…"), s.FontSize(13), s.FontWeight(600), s.TextColor(func() s.Color {
				if h.data.Get().Update.Status == "failed" {
					return settingsDanger
				}
				return txt
			})).TooltipTruncated()
			ui.Show(func() bool { return state.Get().transfer != "" }, func() {
				ui.Text(func() string { return state.Get().transfer }).Style(s.MinWidth(0), s.FontSize(12), s.MaxLines(1), s.Ellipsis("…"), s.TextColor(dim)).TooltipTruncated()
			})
		})
		ui.Show(func() bool { return state.Get().active }, func() {
			ui.ProgressBar(func() float64 {
				if state.Get().known {
					return float64(state.Get().progress)
				}
				if ui.Current().Preferences().ReduceMotion {
					return 0
				}
				return -1
			}).Label("软件更新进度").Style(at(4, 29, 353, 3), s.TextColor(tint))
		})
	})
	ui.DynamicOn(func() string { return state.Get().label }, func(name string) {
		b := settingsFooter(name, 395, 112, state.Peek().ready, func() {
			h.runUpdate(state.Peek().ready)
		}).Disabled(func() bool { return state.Get().active || h.busy.Get() != "" })
		if spare > 0 {
			b.Style(s.PaddingLeft(macLabelInset(2 * spare)))
		}
		if !state.Peek().ready {
			b.Style(s.TextColor(tintButtonText), s.Background(tintButton), s.BorderColor(tintButtonLine))
		}
	})
}

func (h *home) settingsBackup() {
	h.modal("配置备份与恢复", 490, 318, func() {
		mode := ui.NewSignal(0)
		password, again := ui.NewSignal(""), ui.NewSignal("")
		preview := ui.NewSignal[*biz.BackupPreview](nil)
		status := ui.NewSignal("")
		saving := ui.NewSignal(false)
		h.guardModal(func() bool { return !saving.Peek() })
		alive := true
		ui.OnCleanup(func() { alive = false })
		reset := func() { password.Set(""); again.Set(""); preview.Set(nil); status.Set("") }
		blocked := func() string {
			if h.updating() {
				return "请等待软件更新结束，再确认恢复"
			}
			if h.data.Get().Status != "stopped" {
				return "请先断开代理，再确认恢复"
			}
			return ""
		}
		disabled := func() bool { return saving.Get() || h.busy.Get() != "" || preview.Get() != nil && blocked() != "" }
		submit := func() {
			if disabled() {
				return
			}
			method := "exportBackup"
			args := []any{password.Peek()}
			if item := preview.Peek(); item != nil {
				if item.Token == "" {
					return
				}
				method = "restoreBackup"
				args = []any{item.Token}
			} else {
				n := utf8.RuneCountInString(password.Peek())
				if n < 10 || n > 256 || strings.TrimSpace(password.Peek()) == "" {
					status.Set("请使用 10 至 256 个字符的密码")
					return
				}
				if mode.Peek() != 0 {
					method = "previewBackup"
					args = append(args, mode.Peek() == 2)
				} else if password.Peek() != again.Peek() {
					status.Set("两次输入的密码不一致")
					return
				}
			}
			saving.Set(true)
			status.Set("")
			h.request(method, func(result any, err error) {
				if !alive {
					return
				}
				saving.Set(false)
				if err != nil {
					reset()
					status.Set(err.Error())
					return
				}
				switch method {
				case "restoreBackup":
					reset()
					status.Set("配置已恢复，原配置已保存到回退点")
				case "previewBackup":
					p, ok := result.(biz.BackupPreview)
					if !ok || p.Canceled {
						return
					}
					password.Set("")
					if p.Unchanged {
						status.Set("与当前配置相同，回退点未变")
						return
					}
					if p.Token == "" {
						status.Set("未取得有效的恢复预览")
						return
					}
					preview.Set(&p)
				case "exportBackup":
					if result == true {
						reset()
						status.Set("备份已加密保存")
					}
				}
			}, args...)
		}
		settingsSegments("备份操作", []string{"备份", "恢复", "回退"}, mode.Get, func(i int) { reset(); mode.Set(i) }, 0, 0, 300, 32, false).Disabled(saving)
		ui.DynamicOn(preview.Get, func(info *biz.BackupPreview) {
			if info != nil {
				created := info.CreatedAt
				if date, err := time.Parse(time.RFC3339, created); err == nil {
					created = date.Local().Format("2006-01-02 15:04:05")
				}
				textAt("备份时间 "+created, 0, 54, 490, 23, 13, 600, txt)
				textAt(fmt.Sprintf("%d 个订阅，%d 个收藏，%d 条自定义规则", info.Profiles, info.Favorites, info.Rules), 0, 85, 490, 22, 13, 500, txt)
				ui.Text("确认后会替换订阅、规则和偏好（含更新线路），并用本次密码保存恢复前的配置。流量历史保留在本机。").Style(at(0, 123, 485, 78), s.FontSize(13), s.TextColor(dim))
				return
			}
			ui.Text(func() string {
				return []string{"包含订阅原文、收藏、规则、节点偏好和应用及桌宠设置。请妥善保管密码，遗失后无法恢复。", "输入密码后选择备份文件。预览无误后再确认恢复。", "输入上次恢复时使用的密码，预览原配置。"}[mode.Get()]
			}).Style(at(0, 55, 485, 47), s.FontSize(13), s.TextColor(dim))
			ui.TextInput(password).Password(true).MaxLength(256).OnChange(func() { status.Set("") }).Placeholder("备份密码，至少 10 个字符").OnSubmit(submit).Label("备份密码").Style(settingsInput(0, 112, 490, 37)).Disabled(saving)
			ui.Show(func() bool { return mode.Get() == 0 }, func() {
				ui.TextInput(again).Password(true).MaxLength(256).OnChange(func() { status.Set("") }).Placeholder("再次输入密码").OnSubmit(submit).Label("确认密码").Style(settingsInput(0, 161, 490, 37)).Disabled(saving)
			})
		})
		ui.Text(func() string {
			if preview.Get() != nil && blocked() != "" {
				return blocked()
			}
			if status.Get() != "" {
				return status.Get()
			}
			if mode.Get() != 0 && blocked() != "" {
				return "可先预览。" + blocked()
			}
			return ""
		}).Style(at(0, 216, 490, 46), s.FontSize(13), s.TextColor(dim)).Role(ui.RoleStatus)

		ui.DynamicOn(func() string {
			if saving.Get() {
				return "处理中"
			}
			if preview.Get() != nil {
				return "确认恢复"
			}
			return []string{"加密保存", "选择文件", "预览回退"}[mode.Get()]
		}, func(text string) { settingsAction(text, 391, 280, 99, true, submit).Disabled(disabled) })
	})
}
