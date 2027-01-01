// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

type nativeLoopbackPlatform struct{ biz.PlatformAdapter }

func (*nativeLoopbackPlatform) ReadSecretKey(string, bool) ([]byte, error) {
	return make([]byte, 32), nil
}
func (*nativeLoopbackPlatform) EnableSystemProxy(context.Context, string, int) error {
	return errors.New("unexpected system proxy")
}
func (*nativeLoopbackPlatform) RestoreSystemProxy(context.Context, string) error { return nil }
func (*nativeLoopbackPlatform) WatchNetwork(ctx context.Context, _ string, _ func(string)) error {
	<-ctx.Done()
	return nil
}

func TestNativeLoopback(t *testing.T) {
	resources := os.Getenv("YOUYU_MIHOMO_DIR")
	if resources == "" {
		t.Skip("requires the packaged offline core")
	}
	if !filepath.IsAbs(resources) {
		t.Fatal(resources)
	}
	raw, err := os.ReadFile(filepath.Join(resources, "YouYu.json"))
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		CoreSHA256 string `json:"coreSha256"`
	}
	if err = json.Unmarshal(raw, &meta); err != nil || len(meta.CoreSHA256) != 64 {
		t.Fatal("invalid core metadata", err)
	}
	engine, err := biz.NewService(biz.Options{DataDir: t.TempDir(), ResourcesDir: resources, MihomoSHA256: meta.CoreSHA256, Platform: &nativeLoopbackPlatform{biz.NewDefaultPlatformAdapter(resources)}, AppVersion: "2.5.8"})
	if err != nil {
		t.Fatal(err)
	}
	b := &Business{engine: engine}
	defer func() {
		if err := b.close(false); err != nil {
			t.Error(err)
		}
	}()
	invoke := func(method string, args ...any) any {
		if args == nil {
			args = []any{}
		}
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		v, err := b.invokeWindow(t.Context(), nil, method, raw, 0)
		if err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		return v
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	port := listener.Addr().(*net.TCPAddr).Port
	if err = listener.Close(); err != nil {
		t.Fatal(err)
	}
	invoke("saveSettings", map[string]any{"customMixedPort": port, "ruleProfile": "subscription", "systemProxyEnabled": false, "tunEnabled": false, "dnsEnhanced": false, "adBlockEnabled": false}, "advanced-save")
	invoke("saveSubscriptionProfile", biz.SubscriptionProfileInput{Kind: "yaml", Activate: true, Name: "回环测试", YamlContent: "proxies:\n  - {name: Tokyo, type: direct}\n  - {name: London, type: direct}\nrules: [\"MATCH,DIRECT\"]\n"})
	initial := invoke("updateSubscription").(biz.AppSnapshot)
	if len(initial.Nodes) != 2 || initial.Features.TUNEnabled || initial.Features.SystemProxyEnabled || initial.Features.CustomMixedPort != port {
		t.Fatal("unexpected loopback profile", len(initial.Nodes))
	}
	h := newNativeHome(&initial, true)
	defer h.cancel()
	h.dispatch = func(method string, args []any, done func(any, error)) {
		switch method {
		case "selectNode", "getSnapshot", "getThroughput", "getTestSession", "getConnections", "getRuntimeLogs", "getTrafficHistory", "getProxyUsage", "start", "stop":
		default:
			t.Fatal(method)
		}
		done(invoke(method, args...), nil)
	}
	tt := ui.NewTester(h.view, 900, 600)
	defer tt.Close()
	tt.Frame()
	click := func(name string) {
		t.Helper()
		if err := tt.Click(name); err != nil {
			t.Fatal(err)
		}
		tt.Advance(310 * time.Millisecond)
	}
	click("节点")
	click("London")
	click("首页")
	click("启动代理")
	d := h.data.Peek()
	if d.Status != "running" || d.CurrentNode != "London" || d.Network.MixedPort != port {
		t.Fatalf("start %s %s %d", d.Status, d.CurrentNode, d.Network.MixedPort)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "native loopback") }))
	defer server.Close()
	tr := &http.Transport{Proxy: http.ProxyURL(&url.URL{Scheme: "http", Host: addr})}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, Timeout: 4 * time.Second}
	check := func() {
		resp, err := client.Get(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || string(body) != "native loopback" {
			t.Fatal("forwarding failed", err)
		}
	}
	check()
	click("节点")
	click("Tokyo")
	click("首页")
	if h.data.Peek().CurrentNode != "Tokyo" {
		t.Fatal("live node switch")
	}
	check()
	click("连接")
	click("首页")
	click("停止代理")
	if h.data.Peek().Status != "stopped" || h.data.Peek().CurrentNode != "Tokyo" {
		t.Fatal("selection after stop", h.data.Peek().Status, h.data.Peek().CurrentNode)
	}
}
