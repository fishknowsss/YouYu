package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
)

func TestCodexProxyLaunchScope(t *testing.T) {
	isCodex := func(item *mygo.MenuItem) bool { return item.ID == "codex" && item.Click != nil }
	for _, tc := range []struct {
		status, mode, strategy string
		visible                bool
	}{
		{"running", "rule", "manual", true},
		{"running", "global", "auto", true},
		{"running", "direct", "manual", false},
		{"running", "rule", "direct", false},
		{"failed", "rule", "manual", false},
		{"stopped", "rule", "manual", false},
	} {
		v := traySnapshotView{Status: tc.status, Mode: tc.mode, Strategy: tc.strategy}
		if slices.ContainsFunc(buildProductTrayItems(&Desktop{}, v), isCodex) != tc.visible || slices.ContainsFunc(buildQuickMenu(&Desktop{}, v, true), isCodex) {
			t.Fatalf("wrong launcher context: %+v", tc)
		}
	}
	const proxy = "http://127.0.0.1:51342"
	env := codexProxyEnv(proxy)
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY"} {
		if !slices.Contains(env, name+"="+proxy) {
			t.Fatal(name)
		}
	}
	for _, entry := range env {
		if strings.HasPrefix(strings.ToUpper(entry), "NO_PROXY=") {
			if !strings.Contains(entry, "127.0.0.1") || !strings.Contains(entry, "localhost") || strings.Contains(entry, "*") || strings.Contains(entry, "chatgpt.com") {
				t.Fatal("unsafe bypass", entry)
			}
		}
	}
}
