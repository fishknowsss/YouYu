// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

type networkTester struct {
	t *testing.T
	*ui.Tester
	h   *home
	ctx *ui.Context
}

func networkFixture() biz.AppSnapshot {
	stats := biz.PersistentTrafficStats{TotalDownload: 84536002034, TotalUpload: 867385902}
	return biz.AppSnapshot{Status: "running", Mode: "rule", Strategy: "manual", CurrentNode: "新加坡 01", ActiveSubscriptionID: "isolated", SubscriptionTraffic: &stats, Traffic: stats, TestEpoch: 4, RouteEpoch: 3}
}
func networkTest(t *testing.T, d *biz.AppSnapshot, dispatch func(string, []any, func(any, error))) *networkTester {
	t.Helper()
	initial := *d
	h := newNativeHome(&initial, true)
	t.Cleanup(h.cancel)
	h.dispatch = func(method string, args []any, done func(any, error)) {
		data, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := biz.ParseWindowRequest(method, data); err != nil {
			t.Fatalf("%s %s failed main-window validation: %v", method, data, err)
		}
		if method == "getThroughput" {
			done([]biz.RateSample{}, nil)
			return
		}
		dispatch(method, args, done)
	}
	n := &networkTester{t: t, h: h}
	n.Tester = ui.NewTester(func() { n.ctx = ui.Current(); h.view() }, 900, 600)
	t.Cleanup(n.Close)
	n.SetLocale("zh-CN")
	n.Frame()
	return n
}
func (n *networkTester) act(fn func()) { n.ctx.Post(fn); n.Advance(48 * time.Millisecond) }
func (n *networkTester) click(name string) {
	n.t.Helper()
	if err := n.Click(name); err != nil {
		n.t.Fatalf("click %s: %v [%v]", name, err, n.Texts())
	}
	n.Advance(185 * time.Millisecond)
}
func (n *networkTester) shot(file string) {
	n.t.Helper()
	dir := os.Getenv("YOUYU_NATIVE_NETWORK_SHOTS")
	if dir == "" {
		dir = os.Getenv("SNAPDIR")
	}
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, "net-"+file+".png"))
	if err != nil {
		n.t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, n.Image()); err != nil {
		n.t.Fatal(err)
	}
}
func TestNativeNetworkDelta(t *testing.T) {
	now := time.Now()
	conn := biz.ActiveConnection{ID: "a", Host: "app.example.org", DestinationIP: "2001:db8::2", DestinationPort: "443", Start: now.Add(-time.Minute).Format(time.RFC3339Nano), Process: "client.exe", Chains: []string{"東京", "AI 自动避坑", "AI"}, Download: 100}
	f, err := measureLinks(biz.ConnectionsSnapshot{Cursor: "one", Connections: []biz.ActiveConnection{conn}, AppIcons: map[string]string{"client.exe": "icon"}}, now, nil)
	if err != nil {
		t.Fatal(err)
	}
	delta := biz.ConnectionsSnapshot{BasedOn: "one", Cursor: "two", Counters: []biz.ConnectionCounters{{ID: "a", Download: 300, Upload: 50}}, TotalCount: 1}
	out, err := measureLinks(delta, now.Add(2*time.Second), f)
	if err != nil || len(out.rows) != 1 || out.rows[0].downloadRate != 100 || out.rows[0].uploadRate != 25 || !out.rows[0].avoidsAI() || out.icons["client.exe"] != "icon" {
		t.Fatalf("delta: %+v, %v", out, err)
	}
	if len(filterLinks(out, 1, "CLIENT", linkSort{})) != 1 || len(filterLinks(out, 2, "", linkSort{})) != 0 {
		t.Fatal("filter lost process or chain")
	}
	scopes := linkScopes(out.rows[0], "example.org")
	if len(scopes) != 5 || scopes[2].input.Value != "example.org" || scopes[3].input.Value != "2001:db8::2/128" || scopes[4].input.Type != "PROCESS-NAME" {
		t.Fatalf("rule scopes: %v", scopes)
	}
	late, err := measureLinks(delta, now.Add(5*time.Second), f)
	if err != nil || late.rows[0].downloadRate != -1 {
		t.Fatal("suspended gap counted as live")
	}
	if _, err = measureLinks(delta, now, out); err == nil {
		t.Fatal("accepted stale cursor")
	}
	delta.Counters[0].ID = "other"
	if _, err = measureLinks(delta, now, f); err == nil {
		t.Fatal("accepted unmatched counter")
	}
}
func TestNativeNetworkConnections(t *testing.T) {
	d := networkFixture()
	d.UserRules = []biz.UserRule{{ID: "old-rule", Type: "DOMAIN-SUFFIX", Value: "internal.example.org", Action: "DIRECT"}}
	var rows []biz.ActiveConnection
	for i := range 125 {
		chain := []string{"新加坡 01", "自动节点"}
		if i%3 == 1 {
			chain = []string{"DIRECT"}
		}
		rows = append(rows, biz.ActiveConnection{ID: fmt.Sprint(i), Host: fmt.Sprintf("cdn%d.example.org", i), Network: "tcp", DestinationIP: "192.0.2.4", SourceIP: "127.0.0.1", DestinationPort: "443", Start: time.Now().Add(-time.Minute * time.Duration(i+1)).Format(time.RFC3339Nano), Process: []string{"Music", "Browser", "Player"}[i%3], Rule: "RuleSet", RulePayload: "example-cdn", Chains: chain, Download: int64((125 - i) * 123456), Upload: int64((i + 1) * 762)})
	}
	calls, saved, removed, closed, cleared := 0, 0, 0, 0, false
	n := networkTest(t, &d, func(method string, args []any, done func(any, error)) {
		switch method {
		case "getConnections":
			calls++
			done(biz.ConnectionsSnapshot{Cursor: "conn-demo1", Connections: rows}, nil)
		case "getRuleDomain":
			done("example.org", nil)
		case "addUserRule":
			saved++
			a := args[0].(biz.UserRuleInput)
			d.UserRules = append(d.UserRules, biz.UserRule{ID: "new-rule", Type: a.Type, Value: a.Value, Action: a.Action})
			done(d, nil)
		case "removeUserRule":
			removed++
			d.UserRules = slices.DeleteFunc(d.UserRules, func(rule biz.UserRule) bool { return rule.ID == args[0] })
			done(d, nil)
		case "closeConnection":
			closed++
			rows = slices.DeleteFunc(rows, func(c biz.ActiveConnection) bool { return c.ID == args[0] })
			done(nil, nil)
		case "closeConnections":
			cleared = true
			rows = nil
			done(nil, nil)
		case "testRuleMatch":
			a := args[0].(biz.RuleMatchInput)
			done(biz.RuleMatchResult{Source: "user", Target: a.Target, RuleType: "DOMAIN-SUFFIX", RulePayload: "example.org", Policy: "DIRECT", Matched: true}, nil)
		default:
			t.Fatal(method)
		}
	})
	n.click("连接")
	if calls != 1 || !n.HasText("cdn0.example.org") {
		t.Fatalf("connections %d %v", calls, n.Texts())
	}
	n.shot("links")
	n.click("筛选连接")
	n.Type("cdn0")
	n.Advance(1300 * time.Millisecond)
	if !n.Focused("筛选连接") || n.HasText("cdn1.example.org") {
		t.Fatal("poll lost filter or focus")
	}
	n.click("查看 cdn0.example.org:443 连接详情")
	if err := n.Focus("规则范围"); err != nil {
		t.Fatal(err)
	}
	n.Advance(1300 * time.Millisecond)
	if !n.Focused("规则范围") {
		t.Fatal("poll lost detail menu focus")
	}
	n.shot("detail")
	n.click("设为代理")
	if saved != 1 || d.UserRules[1].Type != "DOMAIN" || d.UserRules[1].Value != "cdn0.example.org" {
		t.Fatalf("quick rule: %+v", d.UserRules)
	}
	n.click("撤销")
	if removed != 1 || len(d.UserRules) != 1 {
		t.Fatal("quick rule undo")
	}
	n.click("断开 cdn0.example.org:443")
	if closed != 1 || len(rows) != 124 {
		t.Fatal("single disconnect")
	}
	n.click("清除筛选")
	n.act(n.h.openRules)
	n.click("添加")
	if saved != 1 || !n.Focused("规则匹配值") || !n.HasText("请输入规则匹配值") {
		t.Fatal("empty rule submitted or missing validation focus")
	}
	n.Type("app.example.net")
	before := calls
	n.act(func() { next := *n.h.data.Peek(); next.Runtime.SampledAt++; n.h.data.Set(&next) })
	n.Advance(1400 * time.Millisecond)
	if before != calls || !n.Focused("规则匹配值") {
		t.Fatal("continued polling or lost active form")
	}
	n.click("添加")
	if saved != 2 || d.UserRules[1].Value != "app.example.net" {
		t.Fatalf("save: %+v", d.UserRules)
	}
	n.shot("rules")
	n.click("删除规则 app.example.net")
	n.click("筛选规则")
	if n.HasText("确认删除") || removed != 1 {
		t.Fatal("delete confirmation outlived focus")
	}
	n.click("删除规则 app.example.net")
	n.click("确认删除规则 app.example.net")
	if removed != 2 || len(d.UserRules) != 1 {
		t.Fatal("rule removal")
	}
	n.click("规则测试")
	n.click("测试目标域名或 IP")
	n.Type("app.example.org")
	n.click("测试命中")
	if !n.HasText("DOMAIN-SUFFIX example.org") {
		t.Fatal(n.Texts())
	}
	n.shot("rule-match")
	n.click("关闭")
	if err := n.Focus("自定义规则"); err != nil {
		t.Fatal(err)
	}
	n.Key(0, ui.KeyLeft)
	n.Advance(180 * time.Millisecond)
	n.click("全部断开")
	if cleared {
		t.Fatal("disconnected without confirmation")
	}
	n.click("全部断开")
	if !cleared || !n.HasText("暂无活动连接") {
		t.Fatal(n.Texts())
	}
}

func BenchmarkNativeNetworkConnections(b *testing.B) {
	const size = 4096
	now := time.Now()
	full := biz.ConnectionsSnapshot{Cursor: "conn-full"}
	next := biz.ConnectionsSnapshot{BasedOn: full.Cursor, Cursor: "conn-next", TotalCount: size}
	for i := range size {
		id := fmt.Sprint(i)
		full.Connections = append(full.Connections, biz.ActiveConnection{ID: id, Host: fmt.Sprintf("site%d.example.org", i), DestinationPort: "443", Start: now.Add(-time.Hour).Format(time.RFC3339Nano), Process: "Browser", Network: "tcp", Chains: []string{"新加坡", "自动节点"}})
		next.Counters = append(next.Counters, biz.ConnectionCounters{ID: id, Download: int64(i * 73 % size), Upload: 20})
	}
	prev, err := measureLinks(full, now, nil)
	if err != nil {
		b.Fatal(err)
	}
	after := now.Add(1200 * time.Millisecond)
	b.Run("delta", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			v, err := measureLinks(next, after, prev)
			if err != nil || len(v.rows) != size {
				b.Fatal(err)
			}
		}
	})
	b.Run("target", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(filterLinks(prev, 0, "", linkSort{field: "目标", descending: true})) != size {
				b.Fatal("list shortened")
			}
		}
	})
	b.Run("search", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if len(filterLinks(prev, 0, "site4095", linkSort{})) != 1 {
				b.Fatal("search failed")
			}
		}
	})
}

func TestNativeNetworkPolling(t *testing.T) {
	d := networkFixture()
	var pending []func(any, error)
	var cursors []string
	n := networkTest(t, &d, func(method string, args []any, done func(any, error)) {
		switch method {
		case "getConnections":
			cursor := ""
			if len(args) > 0 {
				cursor = args[0].(string)
			}
			pending = append(pending, done)
			cursors = append(cursors, cursor)
		case "getRuleDomain":
			done("example.org", nil)
		default:
			t.Fatal(method)
		}
	})
	n.click("连接")
	if len(pending) != 1 {
		t.Fatal("first query not dispatched")
	}
	now := time.Now().Format(time.RFC3339Nano)
	row := biz.ActiveConnection{ID: "same", Start: now, Host: "first.example.org", Download: 200, Upload: 12}
	n.act(func() { n.h.visible.Set(false) })
	n.act(func() {
		pending[0](biz.ConnectionsSnapshot{Connections: []biz.ActiveConnection{row}, Cursor: "conn-old1"}, nil)
	})
	n.Advance(3 * time.Second)
	if n.HasText(row.Host) || len(pending) != 1 {
		t.Fatal("applied stale read or polled while hidden")
	}
	n.act(func() { n.h.visible.Set(true) })
	if len(pending) != 2 || cursors[1] != "" {
		t.Fatal(cursors)
	}
	n.act(func() {
		pending[1](biz.ConnectionsSnapshot{Connections: []biz.ActiveConnection{row}, Cursor: "conn-new1"}, nil)
	})
	name := "查看 " + row.Host + " 连接详情"
	if err := n.Focus(name); err != nil {
		t.Fatal(err)
	}
	n.Advance(1250 * time.Millisecond)
	if len(pending) != 3 || cursors[2] != "conn-new1" {
		t.Fatal(cursors)
	}
	n.act(func() {
		pending[2](biz.ConnectionsSnapshot{BasedOn: cursors[2], Cursor: "conn-new2", Counters: []biz.ConnectionCounters{{ID: "same", Download: 6100, Upload: 99}}, TotalCount: 1}, nil)
	})
	if !n.Focused(name) || !n.HasText(netAmount(6100)) {
		t.Fatal("delta replaced active controls or did not update counters")
	}
	if err := n.RightClick(name); err != nil {
		t.Fatal(err)
	}
	n.Advance(1250 * time.Millisecond)
	if n.h.dialogs[0].Peek() == nil {
		t.Fatal("secondary click did not open details")
	}
	if len(pending) != 4 {
		t.Fatal("detail stopped live updates")
	}
	n.act(func() {
		row.Start = time.Now().Add(time.Second).Format(time.RFC3339Nano)
		row.Host = "another.example.org"
		pending[3](biz.ConnectionsSnapshot{Connections: []biz.ActiveConnection{row}, Cursor: "conn-new3"}, nil)
	})
	if n.h.dialogs[0].Peek() != nil || !n.HasText(row.Host) {
		t.Fatal("recycled id held an unrelated detail window")
	}
	n.act(func() { n.h.visible.Set(false) })
	n.act(func() { n.h.visible.Set(true) })
	if len(cursors) != 5 || cursors[4] != "" {
		t.Fatal("resumed with stale counters")
	}
}
