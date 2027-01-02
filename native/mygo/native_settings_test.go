// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func settingsTester(t *testing.T, d biz.AppSnapshot, dispatch func(string, []any, func(any, error))) (*home, *ui.Tester, func(string)) {
	t.Helper()
	h := newNativeHome(&d, true)
	h.dispatch = func(method string, args []any, done func(any, error)) {
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = biz.ParseWindowRequest(method, raw); err != nil {
			t.Fatalf("%s failed the main-window contract: %v", method, err)
		}
		dispatch(method, args, done)
	}
	t.Cleanup(h.cancel)
	tt := ui.NewTester(h.view, 900, 600)
	t.Cleanup(tt.Close)
	tt.Frame()
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatalf("click %s: %v", name, err)
		}
		tt.Advance(210 * time.Millisecond)
	}
	click("设置")
	return h, tt, click
}

func TestNativeSettingsQueue(t *testing.T) {
	var writes []string
	var finish func(any, error)
	snapshot := biz.AppSnapshot{Features: biz.FeatureSettings{ThemePreference: "system"}}
	h, tt, click := settingsTester(t, snapshot, func(method string, args []any, done func(any, error)) {
		if method != "saveSettings" {
			done(nil, nil)
			return
		}
		if args[1] != "advanced-save" {
			t.Fatal("wrong save mode", args[1])
		}
		input := args[0].(map[string]any)
		if v, ok := input["themePreference"]; ok {
			writes = append(writes, v.(string))
		} else if input["desktopPetEnabled"] == true {
			writes = append(writes, "pet")
		}
		finish = done
	})
	click("深色")
	click("浅色")
	click("桌面宠物")
	click("跟随系统")
	if !slices.Equal(writes, []string{"dark"}) || len(h.prefs.edits) != 3 || !tt.Checked("跟随系统") {
		t.Fatal(writes, h.prefs.edits)
	}
	tt.Advance(400 * time.Millisecond)
	if pet, ok := tt.AccessByRole(ui.RoleSwitch, "桌面宠物"); !ok || !pet.Checked || !pet.Busy {
		t.Fatal("pending change should preserve optimistic state and announce its progress")
	}
	snapshot.Features.ThemePreference = "dark"
	finish(snapshot, nil)
	tt.Frame()
	if !tt.Checked("跟随系统") {
		t.Fatal("in-flight reply replaced a newer theme")
	}
	snapshot.Features.DesktopPetEnabled = true
	finish(snapshot, nil)
	snapshot.Features.ThemePreference = "system"
	finish(snapshot, nil)
	tt.Advance(time.Second)
	pet, ok := tt.AccessByRole(ui.RoleSwitch, "桌面宠物")
	if !slices.Equal(writes, []string{"dark", "pet", "system"}) || len(h.prefs.edits) != 0 || !ok || !pet.Checked {
		t.Fatal(writes)
	}
}

func TestNativeSettingsPortAndRouting(t *testing.T) {
	snap := biz.AppSnapshot{Mode: "rule", RuleProfile: "ruleset", Nodes: []biz.ProxyNode{{Name: "日本 家庭宽带", Favorite: true}}}
	var writes []map[string]any
	h, tt, click := settingsTester(t, snap, func(method string, args []any, done func(any, error)) {
		if method == "saveSettings" {
			input := args[0].(map[string]any)
			writes = append(writes, input)
			if port, ok := input["customMixedPort"].(int); ok {
				snap.Features.CustomMixedPort = port
			}
			done(snap, nil)
			return
		}
		done(nil, nil)
	})
	click("高级")
	click("自定义")
	click("自定义端口")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("1023")
	tt.Key(0, ui.KeyEnter)
	if len(writes) != 0 {
		t.Fatal("invalid port accepted")
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("18888")
	changed := *h.data.Peek()
	changed.Runtime.SampledAt++
	h.data.Set(&changed)
	tt.Frame()
	click("应用")
	if len(writes) != 1 || writes[0]["customMixedPort"] != 18888 {
		t.Fatalf("draft was lost: %v", writes)
	}
	click("网络")
	click("复制终端命令")
	cmd := tt.Clipboard()
	for _, part := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "socks5://127.0.0.1:18888"} {
		if !strings.Contains(cmd, part) {
			t.Fatal("missing", part)
		}
	}
	click("高级")
	click("AI 服务出口")
	click("日本 家庭宽带")
	if len(writes) != 2 || writes[1]["aiExit"] != "fixed" || writes[1]["aiNode"] != "日本 家庭宽带" {
		t.Fatal("invalid paired AI exit", writes)
	}
}
func TestNativeSettingsSubscriptions(t *testing.T) {
	d := biz.AppSnapshot{Subscriptions: []biz.SubscriptionProfile{{Name: "本机", ID: "test", Kind: "manual"}}, ActiveSubscriptionID: "test"}
	var saved []biz.SubscriptionProfileInput
	var op, cancel string
	h, tt, click := settingsTester(t, d, func(method string, args []any, done func(any, error)) {
		switch method {
		case "saveSubscriptionProfile":
			saved = append(saved, args[0].(biz.SubscriptionProfileInput))
			op = args[1].(biz.OperationRequest).RequestID
			return
		case "cancelOperation":
			cancel = args[0].(string)
		}
		done(nil, nil)
	})
	click("订阅")
	click("新增订阅")
	tt.Type("离线夹具")
	click("订阅地址")
	tt.Type("http://127.0.0.1:7788/profile")
	click("保存")
	if len(saved) > 0 {
		t.Fatal("accepted local URL without consent")
	}
	click("我确认信任此本地、内网或 HTTP 订阅地址")
	click("订阅地址")
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("http://127.0.0.1:7789/other")
	click("保存")
	if len(saved) > 0 {
		t.Fatal("local trust silently transferred to another address")
	}
	click("我确认信任此本地、内网或 HTTP 订阅地址")
	changed := *h.data.Peek()
	changed.Runtime.SampledAt++
	h.data.Set(&changed)
	tt.Frame()
	click("保存")
	if len(saved) != 1 || !saved[0].AllowLocal || !saved[0].Activate || saved[0].Name != "离线夹具" {
		t.Fatal("subscription form lost state")
	}
	click("取消保存")
	if op == "" || op != cancel {
		t.Fatal("wrong cancellation target")
	}
}
func TestNativeSettingsYAMLAndSelection(t *testing.T) {
	path := filepath.Join(t.TempDir(), "fixture.yaml")
	if err := os.WriteFile(path, []byte(strings.Repeat("x", 1500001)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readSubscriptionYAML(path); err == nil {
		t.Fatal("oversized file accepted")
	}
	if err := os.WriteFile(path, []byte("\uFEFFproxies: []\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if raw, err := readSubscriptionYAML(path); err != nil || raw != "proxies: []" {
		t.Fatal("YAML was not preserved")
	}
	profile := biz.SubscriptionProfile{ID: "other", Name: "离线配置", Kind: "yaml"}
	form := nativeProfileDraft(profile)
	d := biz.AppSnapshot{Subscriptions: []biz.SubscriptionProfile{{ID: "active"}, profile}, ActiveSubscriptionID: "active"}
	input, err := form.input(&d)
	if err != nil || input.Activate || input.YamlContent != "" || input.ID != "other" {
		t.Fatal("renaming another YAML profile changed its source or activation")
	}
}
func TestNativeSettingsBackup(t *testing.T) {
	snap := biz.AppSnapshot{Status: "running"}
	var calls []string
	const previewToken = "preview-id-0001"
	h, tt, click := settingsTester(t, snap, func(method string, args []any, done func(any, error)) {
		switch method {
		case "previewBackup":
			calls = append(calls, method)
			if args[1] != true {
				t.Fatal("undo did not request the restore point")
			}
			done(biz.BackupPreview{Token: previewToken, Profiles: 2, Rules: 3}, nil)
			return
		case "restoreBackup":
			calls = append(calls, method)
			if len(args) != 1 || args[0] != previewToken {
				t.Fatal("restored something other than the confirmed preview")
			}
		}
		done(nil, nil)
	})
	click("配置备份")
	click("回退")
	click("备份密码")
	tt.Type("offline-test")
	click("预览回退")
	if len(calls) != 1 {
		t.Fatal(calls)
	}
	_ = tt.Click("确认恢复")
	if len(calls) != 1 {
		t.Fatal("restored while connected")
	}
	snap.Status = "stopped"
	snap.Update.Status = "downloading"
	h.data.Set(&snap)
	tt.Frame()
	_ = tt.Click("确认恢复")
	if len(calls) != 1 {
		t.Fatal("restored while updating")
	}
	idle := snap
	idle.Update.Status = "not-available"
	h.data.Set(&idle)
	tt.Frame()
	click("确认恢复")
	if !slices.Equal(calls, []string{"previewBackup", "restoreBackup"}) {
		t.Fatal(calls)
	}
}
func TestNativeSettingsLogs(t *testing.T) {
	var levels []string
	var reads int
	_, tt, click := settingsTester(t, biz.AppSnapshot{Status: "running"}, func(method string, args []any, done func(any, error)) {
		switch method {
		case "getKernelLogs":
			reads++
			entries := []biz.KernelLogEntry{}
			if args[0] == uint64(0) {
				entries = append(entries, biz.KernelLogEntry{Seq: 2, Message: "fixture warning", Level: "warning", At: "10:00:00"})
			}
			done(biz.KernelLogsSnapshot{Level: "warning", Entries: entries}, nil)
			return
		case "setKernelLogLevel":
			levels = append(levels, args[0].(string))
			done(args[0], nil)
			return
		case "getRuntimeLogs":
			done([]biz.RuntimeEvent{{ID: "test", Level: "error", Message: "sample", Category: "网络", Attempt: 3}}, nil)
			return
		}
		done(nil, nil)
	})
	click("网络")
	click("日志与规则")
	click("Debug")
	click("暂停")
	before := reads
	tt.Advance(3 * time.Second)
	if before == 0 || reads != before {
		t.Fatal("log polling survived pause", reads)
	}
	click("复制")
	if !strings.Contains(tt.Clipboard(), "fixture warning") {
		t.Fatal("failed to copy current visible logs")
	}
	click("继续")
	tt.Advance(time.Second)
	click("运行日志")
	if !slices.Equal(levels, []string{"debug", "warning"}) {
		t.Fatal("temporary logging level did not revert", levels)
	}
	click("网络 sample")
	if !tt.HasText("第 3 次") {
		t.Fatal("missing inline event details", tt.Texts())
	}
	click("网络 sample")
	if tt.HasText("第 3 次") {
		t.Fatal("event details did not collapse")
	}
	click("复制")
	if !strings.Contains(tt.Clipboard(), "第 3 次") {
		t.Fatal("runtime detail was dropped")
	}
	click("关闭")
	before = reads
	tt.Advance(3 * time.Second)
	if reads != before {
		t.Fatal("closed dialog still polling")
	}
}

func TestNativeSettingsUpdateAndReset(t *testing.T) {
	d := biz.AppSnapshot{Status: "stopped", Mode: "rule"}
	var calls []string
	_, _, click := settingsTester(t, d, func(method string, args []any, done func(any, error)) {
		switch method {
		case "checkForUpdates":
			d.Update = biz.AppUpdateSnapshot{Revision: 2, Status: "available", CanResume: true, AvailableVersion: "2.6.0"}
		case "installUpdate":
			d.Update = biz.AppUpdateSnapshot{Revision: 3, Status: "not-available"}
		case "resetSettings":
			if len(args) != 1 {
				t.Fatal("reset must use the existing operation contract")
			}
		default:
			done(nil, nil)
			return
		}
		calls = append(calls, method)
		done(d, nil)
	})
	click("检查更新")
	click("继续")
	click("恢复推荐默认")
	click("取消")
	if !slices.Equal(calls, []string{"checkForUpdates", "installUpdate"}) {
		t.Fatal(calls)
	}
	click("恢复推荐默认")
	click("恢复默认")
	if !slices.Equal(calls, []string{"checkForUpdates", "installUpdate", "resetSettings"}) {
		t.Fatal(calls)
	}
}
func TestNativeSettingsRepairAndExport(t *testing.T) {
	var exported, canceled bool
	var request string
	var reply func(any, error)
	d := biz.AppSnapshot{Status: "stopped"}
	_, tt, click := settingsTester(t, d, func(method string, args []any, done func(any, error)) {
		switch method {
		case "exportDiagnostics":
			exported = len(args) == 0
			done(diagnosticResult{Canceled: true}, nil)
			return
		case "repair":
			request = args[0].(biz.OperationRequest).RequestID
			reply = done
			return
		case "getRepairProgress":
			done(biz.RepairProgress{RequestID: request, Checks: []string{"测试检查完成"}, Stage: "测试阶段"}, nil)
			return
		case "cancelOperation":
			canceled = request != "" && request == args[0].(string)
			reply(d, nil)
		}
		done(nil, nil)
	})
	click("网络")
	click("导出诊断")
	click("包含连接详情")
	click("导出")
	if !exported {
		t.Fatal("connection details included despite opt-out")
	}
	click("修复")
	tt.Advance(300 * time.Millisecond)
	if !tt.HasExactText("测试检查完成") {
		t.Fatal("did not receive this repair's progress")
	}
	click("取消修复")
	if !canceled {
		t.Fatal("cancellation missed the active repair")
	}
}
func TestNativeSettingsEasy(t *testing.T) {
	d := biz.AppSnapshot{Mode: "rule", Status: "running", SubscriptionURL: "https://offline.invalid/sub", ActiveSubscriptionID: "test"}
	h := newNativeHome(&d, false)
	defer h.cancel()
	h.spring = func(bool, bool) {}
	var updated bool
	var connection []string
	h.dispatch = func(method string, args []any, done func(any, error)) {
		switch method {
		case "stop", "start":
			connection = append(connection, method)
			d.Status = "stopped"
			if method == "start" {
				d.Status = "running"
			}
		case "setMode":
			d.Mode = args[0].(string)
		case "updateSubscription":
			updated = len(args) == 1
		default:
			done(nil, nil)
			return
		}
		done(d, nil)
	}
	tt := ui.NewTester(h.view, 380, 420)
	defer tt.Close()
	tt.Frame()
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
	}
	click("设置")
	click("全局")
	click("更新订阅")
	if !updated || !tt.Checked("全局") {
		t.Fatal("easy controls did not apply")
	}
	click("断开")
	click("连接")
	if !slices.Equal(connection, []string{"stop", "start"}) || !tt.HasText("仅本地端口") {
		t.Fatal("power in easy settings did not preserve local-only mode", connection, tt.Texts())
	}
	click("完整设置")
	tt.Resize(900, 600)
	tt.Advance(time.Second)
	if !h.pro.Peek() || !tt.HasExactText("配置备份") {
		t.Fatal("did not open full settings")
	}
}

func TestNativeSettingsRecentDiagnostics(t *testing.T) {
	d := biz.AppSnapshot{Status: "failed"}
	d.Diagnostics.LastError = `Command failed: "C:\Windows\System32\reg.exe" query sample`
	d.Diagnostics.Logs = append([]string{"expired item"}, strings.Split(strings.Repeat("line ", 19)+"latest��", " ")...)
	h, tt, click := settingsTester(t, d, func(_ string, _ []any, done func(any, error)) { done(nil, nil) })
	click("首页")
	click("诊断")
	if tt.HasText("expired item") || !tt.HasText("latest：系统返回的错误信息无法识别") || !tt.HasExactText("系统代理设置读取失败") || tt.HasExactText("回到底部") {
		t.Fatal("expected sanitized and tailed last 20 lines", tt.Texts())
	}
	r, ok := tt.Find("近期诊断日志")
	if !ok {
		t.Fatal("missing log view")
	}
	tt.Scroll(ui.Point{X: r.X + 20, Y: r.Y + 40}, 0, -130)
	tt.Advance(time.Second)
	updated := d
	updated.Diagnostics.Logs = append(slices.Clone(d.Diagnostics.Logs), "next")
	h.data.Set(&updated)
	tt.Advance(time.Second)
	if !tt.HasExactText("回到底部") || !tt.HasText("next") {
		t.Fatal("lost position when reading logs", tt.Texts())
	}
	click("回到底部")
	if tt.HasExactText("回到底部") {
		t.Fatal("did not resume following logs")
	}
	click("日志与规则")
	if !tt.HasExactText("运行日志") || tt.HasExactText("关闭诊断") {
		t.Fatal("did not transition from drawer to log tools", tt.Texts())
	}
}

func TestNativeSettingsQuota(t *testing.T) {
	upload, download, total := int64(4), int64(12), int64(64)
	expire := time.Now().Add(25 * time.Hour).UnixMilli()
	info := &biz.SubscriptionUserinfo{Upload: &upload, Download: &download, Total: &total, Expire: &expire}
	formatted := subscriptionMeta(biz.SubscriptionProfile{ID: "test"}, info)
	if !strings.Contains(formatted, "剩余 48B / 64B") || !strings.Contains(formatted, "剩余 2 天") {
		t.Fatal(formatted)
	}
	expire = time.Now().Add(-time.Hour).Unix()
	download = 128
	formatted = subscriptionMeta(biz.SubscriptionProfile{ID: "test"}, info)
	if !strings.Contains(formatted, "剩余 0B / 64B") || !strings.Contains(formatted, "已过期") {
		t.Fatal(formatted)
	}
}

func TestNativeSettingsExitKeyboard(t *testing.T) {
	d := biz.AppSnapshot{Status: "stopped", Mode: "rule", RuleProfile: "ruleset", Features: biz.FeatureSettings{AIExit: "fixed", AINode: "missing"}}
	for i := range 4096 {
		d.Nodes = append(d.Nodes, biz.ProxyNode{Name: fmt.Sprintf("线路 %04d", i)})
	}
	var saved []map[string]any
	_, tt, click := settingsTester(t, d, func(method string, args []any, done func(any, error)) {
		if method == "saveSettings" {
			saved = append(saved, args[0].(map[string]any))
		}
		done(nil, nil)
	})
	tt.SetScale(1.5)
	tt.SetReduceMotion(true)
	click("高级")
	click("AI 服务出口")
	if !tt.HasText("（不可用）") {
		t.Fatal("unavailable fixed node not shown", tt.Texts())
	}
	tt.Type("线路 40")
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyUp)
	tt.Key(0, ui.KeyEnter)
	tt.Advance(time.Second)
	if len(saved) != 1 || saved[0]["aiNode"] != "线路 4094" {
		t.Fatal("keyboard selection", saved, tt.Texts())
	}
	click("优先地区")
	click("日本")
	if len(saved) != 2 || saved[1]["autoRegion"] != "jp" {
		t.Fatal("did not save region", saved, tt.Texts())
	}
}

func TestNativeSettingsBusyDialog(t *testing.T) {
	d := biz.AppSnapshot{Status: "stopped"}
	var reply func(any, error)
	var cancelCount int
	_, tt, click := settingsTester(t, d, func(method string, args []any, done func(any, error)) {
		switch method {
		case "exportBackup", "repair":
			reply = done
			return
		case "cancelOperation":
			cancelCount++
		}
		done(nil, nil)
	})
	click("配置备份")
	for _, label := range []string{"备份密码", "确认密码"} {
		click(label)
		tt.Type("testonly-password")
	}
	click("加密保存")
	if reply == nil {
		t.Fatal("missing export")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	click("关闭")
	reply(true, nil)
	tt.Advance(time.Second)
	if !tt.HasText("备份已加密保存") {
		t.Fatal("dismissed during export", tt.Texts())
	}
	click("关闭")
	click("网络")
	click("修复")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	click("关闭")
	if cancelCount != 1 || !tt.HasExactText("取消中") {
		t.Fatal("expected one cancel on escape", cancelCount, tt.Texts())
	}
	reply(d, nil)
	tt.Advance(time.Second)
	click("完成")
	if tt.HasText("网络修复") {
		t.Fatal("failed to dismiss completed repair")
	}
}

func TestNativeSettingsSubscriptionConfirmation(t *testing.T) {
	d := biz.AppSnapshot{Subscriptions: []biz.SubscriptionProfile{{ID: "profile-1", Name: "示例", Kind: "url"}}, ActiveSubscriptionID: "profile-1", SubscriptionDiff: &biz.SubscriptionDiff{CanRestore: true, Pending: true, UpdatedAt: "2026-12-21T10:00:00Z"}}
	var calls []string
	h, tt, click := settingsTester(t, d, func(method string, args []any, done func(any, error)) {
		if method == "restoreSubscription" || method == "deleteSubscriptionProfile" {
			if args[0] != "profile-1" {
				t.Fatal("wrong profile", args[0])
			}
			calls = append(calls, method)
		}
		done(nil, nil)
	})
	click("订阅")
	click("删除 示例")
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)
	if !tt.HasExactText("删除 示例") || len(calls) > 0 {
		t.Fatal("escape failed to cancel inline deletion", tt.Texts())
	}
	click("待验证")
	click("恢复上版")
	replaced := d
	replaced.SubscriptionDiff = &biz.SubscriptionDiff{CanRestore: true, UpdatedAt: "2026-12-22T10:00:00Z"}
	h.data.Set(&replaced)
	tt.Advance(time.Second)
	_ = tt.Click("确认恢复")
	if len(calls) > 0 || !tt.HasText("订阅有新变更") {
		t.Fatal("restored a changed profile")
	}
	click("取消")
	click("变更")
	click("恢复上版")
	click("确认恢复")
	click("删除 示例")
	click("确认删除 示例")
	if !slices.Equal(calls, []string{"restoreSubscription", "deleteSubscriptionProfile"}) {
		t.Fatal(calls, tt.Texts())
	}
}

func TestNativeSettingsUpdateTransfer(t *testing.T) {
	d := biz.AppSnapshot{Update: biz.AppUpdateSnapshot{Status: "downloading", AvailableVersion: "2.5.9", DownloadPhase: "full-download", Total: 1 << 22, Transferred: 1 << 20, BytesPerSecond: 1 << 19}}
	h, tt, click := settingsTester(t, d, func(_ string, _ []any, done func(any, error)) { done(nil, nil) })
	if !tt.HasText("2.5.9 25%") || !tt.HasText("1MB / 4MB") || !tt.HasText("512KB/s") || !tt.HasText("完整包") {
		t.Fatal("download status missing", tt.Texts())
	}
	_ = tt.Click("恢复推荐默认")
	if tt.HasExactText("恢复默认") {
		t.Fatal("resetting preferences during download")
	}
	verify := d
	verify.Update.DownloadPhase = "verifying"
	h.data.Set(&verify)
	tt.Frame()
	if !tt.HasText("校验中") || tt.HasText("512KB/s") {
		t.Fatal("verification reports stale speed")
	}
	failed := d
	failed.Update.Status = "failed"
	failed.Update.Message = "context deadline exceeded"
	h.data.Set(&failed)
	tt.Frame()
	if !tt.HasText("更新超时") || tt.HasText("deadline") {
		t.Fatal("technical updater error was not translated", tt.Texts())
	}
	click("恢复推荐默认")
	click("取消")
}
