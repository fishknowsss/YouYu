// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func TestNativeNetworkDashboardPreview(t *testing.T) {
	d := networkFixture()
	d.Runtime.ActiveConnections = 4
	var requests []func(any, error)
	full := 0
	n := networkTest(t, &d, func(method string, args []any, done func(any, error)) {
		if method != "getConnections" {
			done(nil, nil)
			return
		}
		if len(args) == 0 {
			full++
			done(biz.ConnectionsSnapshot{}, nil)
			return
		}
		if len(args) != 1 || args[0] != "preview" {
			t.Fatalf("wrong query %v", args)
		}
		requests = append(requests, done)
	})
	if len(requests) != 0 || full != 0 {
		t.Fatal("polled closed drawer")
	}
	n.click("活动连接")
	n.Advance(100 * time.Millisecond)
	if n.h.page.Peek() != 0 || !n.HasText("正在加载连接") || len(requests) != 1 || full != 0 {
		t.Fatal("expected immediate preview only", len(requests), full, n.Texts())
	}
	n.Advance(3500 * time.Millisecond)
	if !n.HasText("超时") {
		t.Fatal("stalled request", n.Texts())
	}
	n.Advance(1500 * time.Millisecond)
	if len(requests) != 2 {
		t.Fatal("did not recover", len(requests))
	}
	frame := biz.ConnectionsSnapshot{TotalCount: 42}
	for i := 0; i < 24; i++ {
		frame.Connections = append(frame.Connections, biz.ActiveConnection{ID: fmt.Sprint(i), Host: fmt.Sprintf("demo%d.example.org", i), DestinationPort: "443", Rule: "RuleSet", RulePayload: "demo", Process: "Browser", Chains: []string{"新加坡 01", "日本线路"}, Download: 6100, Upload: 250})
	}
	frame.Connections[1].Chains = []string{"DIRECT"}
	n.act(func() { requests[1](frame, nil); requests[0](biz.ConnectionsSnapshot{}, nil) })
	if !n.HasExactText("42 条") || !n.HasText("demo0.example.org:443") || !n.HasExactText("直连") || !n.HasText("6.0KB") {
		t.Fatal("late result overwrote rows", n.Texts())
	}
	n.shot("preview")
	r, ok := n.Find("活动连接预览")
	if !ok || r.H != 180 {
		t.Fatal("expected four frozen rows", r)
	}
	n.Scroll(ui.Point{X: r.X + 70, Y: r.Y + 50}, 0, 280)
	n.Advance(300 * time.Millisecond)
	n.shot("preview-scroll")
	scrolled, ok := n.Find("demo0.example.org:443")
	if !ok || scrolled.Y >= r.Y {
		t.Fatal("preview did not scroll", scrolled)
	}
	n.act(func() { d.SubscriptionRevision++; d.Runtime.ActiveConnections = 21; n.h.data.Set(&d) })
	if len(requests) != 2 || !n.HasText("demo0.example.org:443") {
		t.Fatal("rebuilt session on revision only")
	}
	n.Advance(1500 * time.Millisecond)
	if len(requests) != 3 {
		t.Fatal("unexpected polling", len(requests))
	}
	n.act(func() { requests[2](nil, errors.New("暂时不可用")) })
	if !n.HasText("刷新失败") || !n.HasText("demo0.example.org:443") {
		t.Fatal("lost retained rows", n.Texts())
	}
	if after, ok := n.Find("demo0.example.org:443"); !ok || after.Y != scrolled.Y {
		t.Fatal("failed refresh lost list position", after, scrolled)
	}
	n.click("诊断")
	n.Advance(2 * time.Second)
	if len(requests) != 3 || n.HasExactText("关闭活动连接") || !n.HasExactText("日志与规则") {
		t.Fatal("did not switch to diagnostics", n.Texts())
	}
	n.click("活动连接")
	if len(requests) != 4 || n.HasExactText("关闭诊断") {
		t.Fatal("expected mutual exclusion")
	}
	n.Key(0, ui.KeyEscape)
	n.Advance(time.Second)
	if !n.Focused("活动连接") || n.HasText("查看全部") {
		t.Fatal("Escape did not restore focus", n.Texts())
	}
	n.click("活动连接")
	if len(requests) != 4 {
		t.Fatal("overlapping preview requests")
	}
	n.act(func() { requests[3](frame, nil) })
	if len(requests) != 5 || n.HasText("demo0.example.org") {
		t.Fatal("accepted result of earlier opening")
	}
	n.click("关闭活动连接")
	if !n.Focused("活动连接") {
		t.Fatal("close button did not restore focus")
	}
	n.act(func() { requests[4](frame, nil) })
	n.click("活动连接")
	n.click("查看全部")
	if n.h.page.Peek() != 4 || full != 1 || n.HasExactText("查看全部") {
		t.Fatal("missing list navigation", full, n.Texts())
	}
}

func TestNativeNetworkDashboardPreviewVisibility(t *testing.T) {
	d := networkFixture()
	d.Status = "stopped"
	var pending []func(any, error)
	n := networkTest(t, &d, func(method string, args []any, done func(any, error)) {
		if method == "getConnections" {
			pending = append(pending, done)
			return
		}
		done(nil, nil)
	})
	n.click("活动连接")
	n.Advance(2 * time.Second)
	if !n.HasText("代理未启动") || len(pending) != 0 {
		t.Fatal("polled offline")
	}
	n.shot("preview-stopped")
	n.act(func() { d.Status = "running"; n.h.data.Set(&d) })
	if len(pending) != 1 {
		t.Fatal("no read after starting")
	}
	n.act(func() { n.h.visible.Set(false) })
	n.act(func() { pending[0](biz.ConnectionsSnapshot{TotalCount: 42}, nil) })
	n.Advance(5 * time.Second)
	if len(pending) != 1 || n.HasExactText("42 条") {
		t.Fatal("accepted hidden read")
	}
	n.act(func() { n.h.visible.Set(true) })
	if len(pending) != 2 {
		t.Fatal("resume did not read")
	}
	n.act(func() { pending[1](biz.ConnectionsSnapshot{}, nil) })
	if !n.HasExactText("暂无活动连接") {
		t.Fatal("missing empty state")
	}
	n.ClickAt(ui.Point{X: 500, Y: 85})
	n.Advance(2 * time.Second)
	if len(pending) != 2 || n.HasExactText("查看全部") {
		t.Fatal("outside press did not dismiss")
	}
}
