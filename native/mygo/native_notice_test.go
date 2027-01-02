// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"errors"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func noticeTester(t *testing.T, state biz.AppSnapshot, pro bool, invoke func(string, []any, func(any, error))) *networkTester {
	t.Helper()
	h := newNativeHome(&state, pro)
	h.dispatch = func(m string, args []any, done func(any, error)) {
		switch m {
		case "getThroughput":
			done([]biz.RateSample{}, nil)
		case "getTestSession":
			done(biz.TestSession{}, nil)
		default:
			if invoke == nil {
				t.Fatal("unexpected request", m)
			}
			invoke(m, args, done)
		}
	}
	t.Cleanup(h.cancel)
	w, height := 380, 420
	if pro {
		w, height = 900, 600
	}
	n := &networkTester{t: t, h: h}
	n.Tester = ui.NewTester(func() { n.ctx = ui.Current(); h.view() }, float32(w), float32(height))
	t.Cleanup(n.Close)
	n.SetLocale("zh-CN")
	n.Frame()
	return n
}
func noticeSnapshot() biz.AppSnapshot {
	d := networkFixture()
	d.SubscriptionURL = "https://example.invalid/notice"
	d.Nodes = []biz.ProxyNode{{Name: d.CurrentNode, Active: true}}
	return d
}
func TestNativePortNotice(t *testing.T) {
	old := acknowledgedPort.Swap(0)
	defer acknowledgedPort.Store(old)
	d := noticeSnapshot()
	d.Network.MixedPort = 27891
	d.Network.PortChange = &biz.PortChange{ID: 1, Previous: 7890}
	compact := noticeTester(t, d, false, nil)
	if !compact.HasText("端口 7890 被占用，已改用 27891") {
		t.Fatal(compact.Texts())
	}
	compact.shot("port-easy")
	compact.click("知道了")
	compact.act(func() { copy := d; compact.h.data.Set(&copy) })
	if compact.HasText("知道了") {
		t.Fatal("repeated after refresh")
	}
	pro := noticeTester(t, d, true, nil)
	if pro.HasText("知道了") {
		t.Fatal("repeated across windows")
	}
	change := func(id int64, status string, port int) {
		pro.act(func() {
			copy := d
			copy.Status = status
			copy.Network.MixedPort = port
			copy.Network.PortChange = &biz.PortChange{ID: id, Previous: 7890}
			pro.h.data.Set(&copy)
		})
	}
	change(2, "stopped", 27891)
	if pro.HasText("知道了") {
		t.Fatal("inactive")
	}
	change(2, "running", 0)
	if pro.HasText("知道了") {
		t.Fatal("missing port")
	}
	change(2, "running", 29870)
	if !pro.HasText("已改用 29870") {
		t.Fatal(pro.Texts())
	}
	pro.shot("port-pro")
	pro.act(func() { pro.h.busy.Set("repair") })
	if pro.HasText("知道了") {
		t.Fatal("repair overlay")
	}
	pro.act(func() { pro.h.busy.Set("") })
	pro.click("知道了")
	if pro.HasText("知道了") {
		t.Fatal("not dismissed")
	}
}

func TestNativeEasyRecovery(t *testing.T) {
	for _, panel := range []string{"选择节点", "设置"} {
		t.Run(panel, func(t *testing.T) {
			d := noticeSnapshot()
			var finish func(any, error)
			requests := 0
			n := noticeTester(t, d, false, func(m string, _ []any, done func(any, error)) {
				if m != "stop" {
					t.Fatal("recovery must only stop", m)
				}
				requests++
				finish = done
			})
			n.click(panel)
			n.act(func() {
				copy := d
				copy.Status = "failed"
				copy.Update.Status = "available"
				copy.Update.AvailableVersion = "9.9.9"
				n.h.data.Set(&copy)
			})
			n.Advance(400 * time.Millisecond)
			n.shot("recover")
			if n.h.page.Peek() != 0 || !n.Focused("重试恢复") || !n.HasText("系统网络待恢复") {
				t.Fatal(n.Texts(), n.h.page.Peek())
			}
			for _, name := range []string{"设置", "选择节点", "安装", "完成", "返回"} {
				if _, ok := n.Find(name); ok {
					t.Fatal("still active", name)
				}
			}
			n.click("重试恢复")
			if requests != 1 || !n.HasText("恢复中") {
				t.Fatal(requests, n.Texts())
			}
			n.Click("恢复中")
			n.Click("连接开关")
			n.Frame()
			if requests != 1 {
				t.Fatal("repeated recovery", requests)
			}
			n.act(func() { finish(nil, errors.New("系统网络恢复失败")) })
			if !n.HasText("系统网络恢复失败") || n.HasText("修复") {
				t.Fatal(n.Texts())
			}
			n.click("重试恢复")
			n.act(func() { copy := d; copy.Status = "stopped"; finish(copy, nil) })
			if requests != 2 || n.HasText("系统网络待恢复") || n.h.page.Peek() != 0 {
				t.Fatal(n.Texts())
			}
		})
	}
}

func TestNativeEasyActionNotice(t *testing.T) {
	d := noticeSnapshot()
	d.Status = "stopped"
	n := noticeTester(t, d, false, func(method string, _ []any, done func(any, error)) {
		switch method {
		case "start":
			done(nil, errors.New("Command failed: reg.exe query ProxyServer"))
		case "repair":
			done(d, nil)
		case "installUpdate":
			done(nil, errors.New("请先安装 YouYu，再使用自动更新"))
		case "selectBestAutoNode":
			copy := d
			copy.NodeSelectionNotice = &biz.NodeSelectionNotice{Message: "日本节点均不可用，已自动切换至美国节点"}
			done(copy, nil)
		default:
			t.Fatal(method)
		}
	})
	n.click("连接开关")
	n.Advance(5 * time.Second)
	n.shot("error")
	if !n.HasText("系统代理设置读取失败") || n.HasText("reg.exe") {
		t.Fatal(n.Texts())
	}
	n.click("关闭提示")
	if n.HasText("修复") {
		t.Fatal(n.Texts())
	}
	n.click("连接开关")
	n.click("修复")
	n.shot("repair")
	n.click("完成")
	n.act(func() { n.h.runUpdate(true) })
	n.shot("update")
	if !n.HasText("请先安装 YouYu") || n.HasText("修复") {
		t.Fatal(n.Texts())
	}
	n.click("关闭提示")
	n.act(func() { n.h.operation("selectBestAutoNode", nil) })
	if !n.HasText("日本节点均不可用") || n.HasText("修复") {
		t.Fatal(n.Texts())
	}
	n.click("设置")
	if n.HasText("日本节点均不可用") {
		t.Fatal("opening settings did not dismiss")
	}
}

func TestNativeNoticePriority(t *testing.T) {
	d := noticeSnapshot()
	d.Status = "stopped"
	d.Update.Status = "available"
	d.Update.AvailableVersion = "9.9.9"
	var failure = errors.New("读取订阅失败 HTTP 403")
	n := noticeTester(t, d, false, func(m string, _ []any, done func(any, error)) {
		if m != "start" {
			t.Fatal("unexpected request", m)
		}
		done(nil, failure)
	})
	n.SetDark(true)
	n.Frame()
	if !n.HasText("安装") {
		t.Fatal(n.Texts())
	}
	n.click("连接开关")
	if !n.HasText("链接可能已过期") || n.HasText("安装") {
		t.Fatal(n.Texts())
	}
	n.shot("detail-dark")
	n.act(func() { n.h.busy.Set("updateSubscription") })
	n.Click("修复")
	if n.h.dialogs[0].Peek() != nil {
		t.Fatal("unexpected repair while busy")
	}
	n.act(func() { n.h.busy.Set("") })
	n.click("关闭提示")
	if !n.HasText("安装") {
		t.Fatal(n.Texts())
	}
	failure = errors.New("operation replaced")
	n.click("连接开关")
	if n.HasText("修复") || n.HasText("operation replaced") {
		t.Fatal(n.Texts())
	}
}
