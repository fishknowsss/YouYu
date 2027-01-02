// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func TestNativeMainSelection(t *testing.T) {
	original := verifyWindow
	t.Cleanup(func() { verifyWindow = original })
	verifyWindow = false
	for _, override := range []string{"", "1", "0"} {
		t.Setenv("YOUYU_NATIVE_UI", override)
		if nativeMainEnabled() != (override != "0") {
			t.Fatalf("unexpected main window with override %q", override)
		}
	}
	t.Setenv("YOUYU_NATIVE_UI", "1")
	verifyWindow = true
	if nativeMainEnabled() {
		t.Fatal("DOM fixture must keep its WebView")
	}
}

func TestNativeOfflineSelection(t *testing.T) {
	dir := t.TempDir()
	open := func() *Business {
		engine, err := biz.NewService(biz.Options{DataDir: dir, ResourcesDir: t.TempDir(), AppVersion: "2.5.8", Platform: &exitRestorePlatform{}})
		if err != nil {
			t.Fatal(err)
		}
		b := &Business{engine: engine}
		t.Cleanup(func() {
			if err := b.close(false); err != nil {
				t.Error(err)
			}
		})
		return b
	}
	b := open()
	invoke := func(method string, args ...any) any {
		if args == nil {
			args = []any{}
		}
		blob, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		v, err := b.invokeWindow(t.Context(), nil, method, blob, 0)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return v
	}
	if _, err := b.Invoke(t.Context(), "getSnapshot", json.RawMessage("[]"), 0); err == nil {
		t.Fatal("accepted an unauthenticated window")
	}
	initial := invoke("saveSubscriptionProfile", biz.SubscriptionProfileInput{Kind: "yaml", Activate: true, Name: "离线", YamlContent: "proxies:\n  - {name: Tokyo, type: direct}\n  - {name: London, type: direct}\n"}).(biz.AppSnapshot)
	// A saved source can be newer than the verified offline node list.
	if err := b.close(false); err != nil {
		t.Fatal(err)
	}
	id := initial.ActiveSubscriptionID
	path := filepath.Join(dir, "subscriptions", fmt.Sprintf("%x.json", sha256.Sum256([]byte(id))))
	scope := sha256.Sum256([]byte(id + "\x00yaml\x00"))
	history := fmt.Sprintf(`{"version":1,"scope":"%x","current":{"hash":"%s","nodes":[{"name":"Tokyo"},{"name":"London"}]}}`, scope, initial.Subscriptions[0].ContentHash)
	if err := os.WriteFile(path, []byte(history), 0600); err != nil {
		t.Fatal(err)
	}
	b = open()
	initial = invoke("getSnapshot").(biz.AppSnapshot)
	h := newNativeHome(&initial, true)
	t.Cleanup(h.cancel)
	h.dispatch = func(method string, args []any, done func(any, error)) {
		switch method {
		case "selectNode", "toggleFavoriteNode", "getSnapshot", "setMode", "getTestSession", "getTrafficHistory", "getProxyUsage", "getRuntimeLogs", "selectStrategy":
		default:
			t.Fatalf("unexpected action: %s", method)
		}
		done(invoke(method, args...), nil)
	}
	tt := ui.NewTester(h.view, 900, 600)
	defer tt.Close()
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Advance(250 * time.Millisecond)
	}
	tt.Frame()
	click("全局")
	if h.data.Peek().Mode != "global" {
		t.Fatal(h.data.Peek().Mode)
	}
	click("节点")
	click("搜索节点")
	tt.Type("Lond")
	tt.Frame()
	click("London")
	if h.data.Peek().CurrentNode != "London" {
		t.Fatal("selection missing", h.data.Peek().CurrentNode)
	}
	click("收藏 London")
	if !slices.Contains(h.data.Peek().FavoriteNodes, "London") {
		t.Fatal("lost favorite")
	}
	click("首页")
	click("连接")
	click("测试")
	click("流量")
	click("设置")
	click("节点")
	if h.filter.Peek() != "Lond" {
		t.Fatal("query lost")
	}
	if err := b.close(false); err != nil {
		t.Fatal(err)
	}
	b = open()
	next := invoke("getSnapshot").(biz.AppSnapshot)
	if next.CurrentNode != "London" || next.Status != "stopped" || !slices.Contains(next.FavoriteNodes, "London") || next.Mode != "global" {
		t.Fatalf("persisted state: %s %s %v %s", next.CurrentNode, next.Status, next.FavoriteNodes, next.Mode)
	}
}
func TestNativeSnapshotOrdering(t *testing.T) {
	h := newNativeHome(&biz.AppSnapshot{ChangeRevision: 7, Status: "stopped"}, true)
	defer h.cancel()
	var reply []func(any, error)
	h.dispatch = func(method string, args []any, done func(any, error)) { reply = append(reply, done) }
	tt := ui.NewTester(h.view, 900, 600)
	defer tt.Close()
	tt.Frame()
	h.request("getSnapshot", nil)
	h.request("getSnapshot", nil)
	h.request("getSnapshot", nil)
	reply[1](biz.AppSnapshot{ChangeRevision: 8, CurrentNode: "new", Status: "stopped"}, nil)
	reply[0](biz.AppSnapshot{ChangeRevision: 8, CurrentNode: "old", Status: "stopped"}, nil)
	reply[2](biz.AppSnapshot{ChangeRevision: 7, CurrentNode: "stale", Status: "stopped"}, nil)
	tt.Frame()
	if h.data.Peek().CurrentNode != "new" {
		t.Fatal("a stale snapshot replaced current selection")
	}
}

func TestNativeFilteredProbeSession(t *testing.T) {
	d := &biz.AppSnapshot{Status: "running", TestEpoch: 10, Nodes: []biz.ProxyNode{{Name: "West A"}, {Name: "West B"}, {Name: "East"}}}
	h := newNativeHome(d, true)
	defer h.cancel()
	var finish func(any, error)
	var id string
	canceled := false
	h.dispatch = func(method string, args []any, done func(any, error)) {
		b, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = biz.ParseWindowRequest(method, b); err != nil {
			t.Fatal(method, err)
		}
		switch method {
		case "getTestSession":
			done(biz.TestSession{TestEpoch: 10}, nil)
		case "testAllNodes":
			id = args[0].(biz.OperationRequest).RequestID
			if !slices.Equal(args[1].([]string), []string{"West A", "West B"}) {
				t.Fatal(args[1])
			}
			finish = done
		case "cancelNodeTests":
			canceled = true
			done(*d, nil)
		case "getThroughput":
			done([]biz.RateSample{}, nil)
		default:
			t.Fatal("unexpected action", method)
		}
	}
	tt := ui.NewTester(h.view, 900, 600)
	defer tt.Close()
	tt.Frame()
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(100 * time.Millisecond)
	}
	click("节点")
	click("搜索节点")
	tt.Type("West")
	tt.Frame()
	click("筛选测速 2")
	progress := biz.NodeTestProgress{RequestID: id, Changes: []biz.NodeTestChange{{Name: "West A", TestState: "tested", Delay: 55}, {Name: "West B", TestState: "testing"}}}
	h.nodeProgress(progress)
	h.nodeProgress(progress)
	tt.Frame()
	if !tt.HasExactText("55 ms") || !tt.HasExactText("测速中") || !tt.HasExactText("停止 1/2") {
		t.Fatal("no simultaneous result and pending row", h.nodes.completed)
	}
	click("停止测速")
	if !canceled {
		t.Fatal("batch cancellation missing")
	}
	finish(*d, nil)
	h.nodeProgress(progress)
	tt.Frame()
	if h.nodes.batch != "" || tt.HasExactText("测速中") || tt.HasExactText("55 ms") {
		t.Fatal("late progress resurrected canceled batch")
	}
}

func TestNativeOfflineRefreshIntent(t *testing.T) {
	d := biz.AppSnapshot{Status: "stopped", SubscriptionURL: "http://127.0.0.1/local", Nodes: []biz.ProxyNode{{Name: "Local"}}}
	h := newNativeHome(&d, true)
	defer h.cancel()
	var id, canceled string
	var complete func(any, error)
	h.dispatch = func(method string, args []any, done func(any, error)) {
		switch method {
		case "updateSubscription":
			payload, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = biz.ParseWindowRequest(method, payload); err != nil {
				t.Fatal(err)
			}
			if len(args) != 2 || args[1] != "start" {
				t.Fatalf("missing start intent: %v", args)
			}
			id = args[0].(biz.OperationRequest).RequestID
			complete = done
		case "cancelOperation":
			canceled = args[0].(string)
			complete(d, nil)
			done(nil, nil)
		default:
			t.Fatal("unexpected", method)
		}
	}
	tt := ui.NewTester(h.view, 900, 600)
	defer tt.Close()
	tt.Frame()
	for _, label := range []string{"节点", "启动并更新", "取消更新"} {
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Advance(100 * time.Millisecond)
	}
	if id == "" || id != canceled {
		t.Fatal("unmatched cancel")
	}
	tt.Frame()
	if !tt.HasExactText("启动并更新") || !tt.HasExactText("离线预选，下次连接生效") {
		t.Fatal("did not return to offline preview")
	}
}

func TestNativeNodePreferencesImport(t *testing.T) {
	dir := t.TempDir()
	key := biz.RegionGroups()[0].Key
	importStoredView(dir, `{"grid":true,"delay":true,"groups":{"local":"favorites:all","office":"favorites:`+key+`","missing":"unknown"}}`)
	p := biz.LoadNodeViewPreferences(dir)
	if !p.Grid || !p.SortByDelay || len(p.Filters) != 2 || !p.Filters[""].Favorites || p.Filters["office"] != (biz.NodeViewFilter{Favorites: true, Region: key}) {
		t.Fatalf("bad import: %+v", p)
	}
	p.Grid = false
	if err := p.Save(dir); err != nil {
		t.Fatal(err)
	}
	importStoredView(dir, `{"grid":true}`)
	if next := biz.LoadNodeViewPreferences(dir); next.Grid || !next.SortByDelay {
		t.Fatal("overwrote native choice")
	}
}

func TestNativeNodeOrdering(t *testing.T) {
	n := nativeNodes{group: ui.NewSignal(""), favorites: ui.NewSignal(false), sorted: ui.NewSignal(false), revision: ui.NewSignal(0)}
	nodes := []biz.ProxyNode{{Name: "a", Delay: 1, Unstable: true}, {Name: "b", Favorite: true}, {Name: "c", TestState: "failed"}, {Name: "d", Favorite: true, Delay: 34}, {Name: "e", Delay: 34}}
	check := func(order string) {
		t.Helper()
		var got string
		for _, x := range n.filter(nodes, "") {
			got += x.Name
		}
		if got != order {
			t.Fatalf("got %s want %s", got, order)
		}
	}
	check("bdace")
	n.sorted.Set(true)
	check("deabc")
	n.favorites.Set(true)
	check("db")
}
