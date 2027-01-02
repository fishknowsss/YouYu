package main

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func TestTrayTUNCheckboxInMainMenu(t *testing.T) {
	isTUN := func(item *mygo.MenuItem) bool { return item.ID == "tun" }
	for _, enabled := range []bool{false, true} {
		v := traySnapshotView{Status: "running", Mode: "rule", TUN: enabled}
		items := buildProductTrayItems(&Desktop{}, v)
		index := slices.IndexFunc(items, isTUN)
		if index < 0 {
			t.Fatal("missing TUN action")
		}
		item := items[index]
		if item.Type != mygo.MenuItemCheckbox || item.Checked != enabled || item.Click == nil {
			t.Fatalf("unexpected TUN item: %+v", item)
		}
		if strings.Contains(items[0].Label, "TUN") != enabled {
			t.Fatalf("wrong TUN state in header: %q", items[0].Label)
		}
		if slices.ContainsFunc(buildQuickMenu(&Desktop{}, v, true), isTUN) {
			t.Fatal("pet quick menu includes TUN toggle")
		}
	}
}

func TestTrayRepairActionInMainMenuOnly(t *testing.T) {
	isRepair := func(item *mygo.MenuItem) bool { return item.Label == "网络修复…" }
	v := traySnapshotView{Status: "running", Mode: "rule"}
	items := buildProductTrayItems(&Desktop{}, v)
	index := slices.IndexFunc(items, isRepair)
	if index < 0 {
		t.Fatal("main tray menu missing 网络修复… action")
	}
	if slices.ContainsFunc(items[index+1:], isRepair) {
		t.Fatal("duplicate repair action in main tray menu")
	}
	if items[index].Click == nil {
		t.Fatalf("main tray menu 网络修复… missing Click handler: %+v", items[index])
	}
	if slices.ContainsFunc(buildQuickMenu(&Desktop{}, v, true), isRepair) {
		t.Fatal("pet quick menu must not include 网络修复… action")
	}
}

func TestTrayIgnoresStaleDelaysAndKeepsNumberedRegions(t *testing.T) {
	snap := biz.AppSnapshot{CurrentNode: "HK001", Nodes: []biz.ProxyNode{
		{Name: "HK001", Delay: 1, TestState: "testing", Active: true},
		{Name: "HK002", Delay: 2, TestState: "failed"},
		{Name: "us101", Delay: 42}, {Name: "us102", Delay: 57},
		{Name: "bonus101", Delay: 1, Unstable: true}, {Name: "bonus102"},
	}}
	view := newTrayRefresh(snap).menuView()
	if view.CurrentDelay != 0 || view.FastestName != "us101" || len(view.Nodes) != len(snap.Nodes) {
		t.Fatalf("stale delay affected current or fastest node: %+v", view)
	}
	snap.NodeListUnavailable = true
	if stale := newTrayRefresh(snap).menuView(); len(stale.Nodes) != 0 || stale.FastestName != "" {
		t.Fatal("tray offered stale rows for selection")
	}
	view.Status = "running"
	busy := view
	busy.DelayBatchID = "tray-delay-test"
	if view.sameMenu(busy) || nodeMenuItems(&Desktop{}, busy, nil)[1].Label != "停止测速" || nodeMenuItems(&Desktop{}, busy, map[*mygo.MenuItem]trayNodeView{})[1].Label != "停止测速" {
		t.Fatal("tray and pet must both expose the active batch")
	}
	regionOrder := biz.RegionGroups()
	for i, n := range view.Nodes {
		if region := regionOrder[n.region].Key; region != []string{"hk", "us", "other"}[i/2] {
			t.Fatalf("unexpected region %s for %s", region, n.Name)
		}
	}
}

func TestTrayFavoritesPinnedAndRegionSubmenus(t *testing.T) {
	snap := biz.AppSnapshot{
		Status:      "running",
		Mode:        "rule",
		Strategy:    "manual",
		CurrentNode: "美国 03",
		Nodes: []biz.ProxyNode{
			{Name: "自动节点"},
			{Name: "自动选择"},
			{Name: "故障转移"},
			{Name: "负载均衡"},
			{Name: "DIRECT"},
			{Name: "REJECT"},
			{Name: "香港 01", Delay: 35},
			{Name: "香港 02", Delay: 48, Favorite: true},
			{Name: "香港 03", Delay: 60},
			{Name: "日本 01", Delay: 55, Favorite: true},
			{Name: "日本 02", Delay: 70},
			{Name: "新加坡 01", Delay: 62},
			{Name: "美国 01", Delay: 140},
			{Name: "美国 02", Delay: 155},
			{Name: "美国 03", Delay: 170, Active: true},
			{Name: "德国 01", Delay: 190},
			{Name: "英国 01", Delay: 180},
		},
	}

	view := newTrayRefresh(snap).menuView()
	items := trayNodeItems(&Desktop{}, view)

	if len(items) < 10 {
		t.Fatalf("expected favorites and region submenus, got %d items", len(items))
	}
	if items[0].Label != "自动节点" || items[0].Checked || items[1].Label != "全部测速" {
		t.Fatalf("unexpected header actions: %q, %q", items[0].Label, items[1].Label)
	}
	if !isTrayStrategyNode("自动节点") || !isTrayStrategyNode("自动选择") {
		t.Fatal("isTrayStrategyNode must recognize both 自动节点 and 自动选择")
	}
	if items[2].Type != mygo.MenuItemSeparator {
		t.Fatal("expected separator after actions")
	}
	// Favorites pinned at top in delay order with plain star prefix.
	if items[3].Label != "★ 香港 02 · 48 ms" || items[4].Label != "★ 日本 01 · 55 ms" {
		t.Fatalf("unexpected pinned favorites: %q, %q", items[3].Label, items[4].Label)
	}
	if items[5].Type != mygo.MenuItemSeparator {
		t.Fatal("expected separator between favorites and region groups")
	}

	regionLabels := make([]string, 0)
	var usSub, euSub []*mygo.MenuItem
	for _, it := range items[6:] {
		regionLabels = append(regionLabels, it.Label)
		if strings.HasPrefix(it.Label, "美国") {
			usSub = it.Submenu
		}
		if strings.HasPrefix(it.Label, "欧洲") {
			euSub = it.Submenu
		}
	}
	wantRegions := []string{"香港 (3)", "日本 (2)", "新加坡 (1)", "美国 (3) · 当前", "欧洲 (2)"}
	if !slices.Equal(regionLabels, wantRegions) {
		t.Fatalf("region submenus = %v, want %v", regionLabels, wantRegions)
	}
	if len(usSub) != 3 || !usSub[0].Checked || usSub[0].Label != "美国 03 · 170 ms" {
		t.Fatalf("expected active manual node first and checked in US submenu, got %+v", usSub)
	}
	if len(euSub) != 2 || euSub[0].Label != "英国 01 · 180 ms" || euSub[1].Label != "德国 01 · 190 ms" {
		t.Fatalf("unexpected EU submenu ordering: %+v", euSub)
	}
}

func TestTrayRetainsAllFavoritesAndRegionsBeyondLimit(t *testing.T) {
	snap := biz.AppSnapshot{
		Status:      "running",
		Mode:        "rule",
		Strategy:    "manual",
		CurrentNode: "香港 44",
	}
	// 45 HK nodes would have wiped out all other regions and late favorites under a global cap of 40.
	for i := range 45 {
		snap.Nodes = append(snap.Nodes, biz.ProxyNode{
			Name:   fmt.Sprintf("香港 %02d", i),
			Delay:  20 + i,
			Active: i == 44,
		})
	}
	snap.Nodes = append(snap.Nodes,
		biz.ProxyNode{Name: "日本 01", Delay: 60},
		biz.ProxyNode{Name: "日本 02", Delay: 65, Favorite: true},
		biz.ProxyNode{Name: "新加坡 01", Delay: 70},
		biz.ProxyNode{Name: "美国 01", Delay: 150, Favorite: true},
		biz.ProxyNode{Name: "德国 01", Delay: 190, Favorite: true},
	)

	view := newTrayRefresh(snap).menuView()

	hkCount, jpCount, sgCount, usCount, euCount, favCount := 0, 0, 0, 0, 0, 0
	foundSelected := false
	for _, n := range view.Nodes {
		if n.Favorite {
			favCount++
		}
		if n.Name == "香港 44" {
			foundSelected = true
		}
		switch biz.MatchNodeRegion(n.Name).Group {
		case "hk":
			hkCount++
		case "jp":
			jpCount++
		case "sg":
			sgCount++
		case "us":
			usCount++
		case "eu":
			euCount++
		}
	}
	if favCount != 3 {
		t.Fatalf("favorites truncated: got %d, want 3", favCount)
	}
	if hkCount != trayRegionNodeLimit {
		t.Fatalf("HK count = %d, want %d", hkCount, trayRegionNodeLimit)
	}
	if jpCount != 2 || sgCount != 1 || usCount != 1 || euCount != 1 {
		t.Fatalf("regions dropped: jp=%d sg=%d us=%d eu=%d", jpCount, sgCount, usCount, euCount)
	}
	if !foundSelected {
		t.Fatal("manual selected node beyond per-region limit was dropped")
	}
}

func TestMenuBarTitleFormatting(t *testing.T) {
	running := traySnapshotView{
		Status:         "running",
		Mode:           "rule",
		CurrentNode:    "香港 IPLC 01",
		MenuBarDisplay: "speed",
	}

	for _, tc := range []struct {
		down, up         int64
		wantDown, wantUp string
	}{
		{0, -50, "0.0K", "0.0K"},
		{512, 900, "512B", "900B"},
		{0, 64 * 1024, "0.0K", "64.0K"},
		{240 * 1024, 8 * 1024, "240K", "8.0K"},
		{999 * 1024, 1000 * 1024, "999K", "1.0M"},
		{1258291, 10440000, "1.2M", "10.0M"},
		{15 * 1024 * 1024, 1288490188, "15.0M", "1.2G"},
		{12 * 1024 * 1024 * 1024, 1<<63 - 1, "12.0G", "8.0E"},
	} {
		stats := biz.RuntimeStats{DownloadPerSecond: tc.down, UploadPerSecond: tc.up}
		if got := menuBarContent("darwin", running, stats); got != (menuBarDisplay{down: tc.wantDown, up: tc.wantUp}) {
			t.Errorf("rates %d/%d = %+v, want %s/%s", tc.down, tc.up, got, tc.wantDown, tc.wantUp)
		}
	}
	stopped, iconMode := running, running
	stopped.Status = "stopped"
	iconMode.MenuBarDisplay = "icon"
	for _, tc := range []struct {
		os   string
		view traySnapshotView
	}{{"windows", running}, {"darwin", stopped}, {"darwin", iconMode}} {
		if got := menuBarContent(tc.os, tc.view, biz.RuntimeStats{DownloadPerSecond: 1024}); got != (menuBarDisplay{}) {
			t.Errorf("%s %s %s should use plain icon, got %+v", tc.os, tc.view.Status, tc.view.MenuBarDisplay, got)
		}
	}

	// Region mode cases on darwin.
	regionCases := []struct {
		name   string
		view   traySnapshotView
		expect string
	}{
		{name: "HK chinese", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "香港 01"}, expect: "HK"},
		{name: "JP english", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "Tokyo-BGP-02"}, expect: "JP"},
		{name: "TW traditional", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "台灣 03"}, expect: "TW"},
		{name: "SG lion city", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "狮城 IEPL 01"}, expect: "SG"},
		{name: "US code", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "[US] San Jose 01"}, expect: "US"},
		{name: "KR seoul", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "韩国 首尔 01"}, expect: "KR"},
		{name: "UK london", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "英国 伦敦 01"}, expect: "UK"},
		{name: "DE frankfurt", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "德国 法兰克福"}, expect: "DE"},
		{name: "FR paris", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "FR-01 Paris"}, expect: "FR"},
		{name: "CA toronto", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "加拿大 01"}, expect: "CA"},
		{name: "AU sydney", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "澳洲 悉尼"}, expect: "AU"},
		{name: "measured region overrides route name", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "香港中转日本 01", NetworkRegion: "SG"}, expect: "SG"},
		{name: "network region fallback", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "Premium-01", NetworkRegion: "GB"}, expect: "UK"},
		{name: "network colo fallback", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "Node-01", NetworkColo: "NRT"}, expect: "JP"},
		{name: "direct mode empty", view: traySnapshotView{Status: "running", Mode: "direct", MenuBarDisplay: "region", CurrentNode: "香港 01", NetworkRegion: "HK"}, expect: ""},
		{name: "named proxy uses measured region", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "direct", NetworkRegion: "HK"}, expect: "HK"},
		{name: "DIRECT node empty", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "DIRECT", NetworkRegion: "HK"}, expect: ""},
		{name: "disconnected empty", view: traySnapshotView{Status: "stopped", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "香港 01"}, expect: ""},
		{name: "no false match", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "Dedicated Auto Main"}, expect: ""},
	}
	for _, tc := range regionCases {
		if got := menuBarContent("darwin", tc.view, biz.RuntimeStats{}).region; got != tc.expect {
			t.Errorf("region %s = %q, want %q", tc.name, got, tc.expect)
		}
	}
}

func TestTrayClickDebounce(t *testing.T) {
	d := &Desktop{}
	base := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	if !d.shouldHandleTrayClick(base) {
		t.Fatal("first click should be accepted")
	}
	if d.shouldHandleTrayClick(base.Add(120 * time.Millisecond)) {
		t.Fatal("second click within 260ms should be debounced")
	}
	if d.shouldHandleTrayClick(base.Add(259 * time.Millisecond)) {
		t.Fatal("click at 259ms should still be debounced")
	}
	if !d.shouldHandleTrayClick(base.Add(260 * time.Millisecond)) {
		t.Fatal("click at 260ms should be accepted")
	}
}

func TestMacMenuShortcuts(t *testing.T) {
	items := macMenuItems()
	found := map[string]*mygo.MenuItem{}
	var walk func([]*mygo.MenuItem)
	walk = func(list []*mygo.MenuItem) {
		for _, it := range list {
			if it.Accelerator != "" {
				found[it.Accelerator] = it
			}
			if len(it.Submenu) > 0 {
				walk(it.Submenu)
			}
		}
	}
	walk(items)

	required := []string{"Cmd+,", "Cmd+W", "Cmd+R", "Cmd+1", "Cmd+2", "Cmd+3", "Cmd+4", "Cmd+5", "Cmd+6"}
	for _, acc := range required {
		it := found[acc]
		if it == nil {
			t.Errorf("missing macOS menu accelerator %s", acc)
			continue
		}
		if it.Click == nil {
			t.Errorf("menu accelerator %s has nil Click handler", acc)
		}
	}
	if w := found["Cmd+W"]; w != nil && w.Role == mygo.RoleClose {
		t.Fatal("Cmd+W must hide main window via Click, not use RoleClose")
	}
}

func TestShouldAutoConnectOnLaunch(t *testing.T) {
	if shouldAutoConnectOnLaunch(biz.AppSettings{AutoConnectOnLaunch: false, SubscriptionURL: "https://example.com/sub"}) {
		t.Fatal("should not auto-connect when disabled")
	}
	if shouldAutoConnectOnLaunch(biz.AppSettings{AutoConnectOnLaunch: true}) {
		t.Fatal("should not auto-connect without any subscription source")
	}
	if !shouldAutoConnectOnLaunch(biz.AppSettings{AutoConnectOnLaunch: true, SubscriptionURL: "https://example.com/sub"}) {
		t.Fatal("should auto-connect with URL subscription")
	}
	if !shouldAutoConnectOnLaunch(biz.AppSettings{
		AutoConnectOnLaunch:  true,
		ActiveSubscriptionID: "manual-1",
		Subscriptions: []biz.SubscriptionProfile{
			{ID: "manual-1", Kind: "manual", NodeLinks: "ss://example"},
		},
	}) {
		t.Fatal("should auto-connect with active manual subscription")
	}
}

func TestTrayUpdateFeedbackDoesNotMisreportBusyStates(t *testing.T) {
	if open, msg := trayUpdateFeedback(desktopUpdateState{Status: "available", AvailableVersion: "2.1.1"}); !open || msg != "" {
		t.Fatalf("available should open settings: open=%v msg=%q", open, msg)
	}
	for _, tc := range []struct {
		name string
		st   desktopUpdateState
		want string
	}{
		{name: "checking", st: desktopUpdateState{Status: "checking"}, want: "正在检查更新"},
		{name: "downloading 0%", st: desktopUpdateState{Status: "downloading"}, want: "正在下载更新"},
		{name: "downloading 42%", st: desktopUpdateState{Status: "downloading", Percent: 42}, want: "42%"},
		{name: "installing", st: desktopUpdateState{Status: "installing"}, want: "正在安装更新"},
		{name: "failed empty", st: desktopUpdateState{Status: "failed"}, want: "失败"},
		{name: "failed with msg", st: desktopUpdateState{Status: "failed", Message: "网络超时"}, want: "网络超时"},
		{name: "not-available", st: desktopUpdateState{Status: "not-available"}, want: "已是最新版本"},
	} {
		open, msg := trayUpdateFeedback(tc.st)
		if open {
			t.Errorf("%s unexpectedly opened settings", tc.name)
		}
		if !strings.Contains(msg, tc.want) {
			t.Errorf("%s: got %q, want substring %q", tc.name, msg, tc.want)
		}
		if tc.st.Status != "not-available" && tc.st.Status != "idle" && strings.Contains(msg, "已是最新版本") {
			t.Errorf("%s misreported up-to-date: %q", tc.name, msg)
		}
	}
}

func TestTrayRegionMatcherCaseSensitivityAndDedicatedLines(t *testing.T) {
	cases := []struct {
		node      string
		wantCode  string
		wantGroup string
	}{
		// Case-sensitive 2-letter codes must NOT false-match common English words or mixed case.
		{node: "Try it fast", wantCode: "", wantGroup: "other"},
		{node: "It Works 01", wantCode: "", wantGroup: "other"},
		{node: "All in One", wantCode: "", wantGroup: "other"},
		{node: "Built-in Direct", wantCode: "", wantGroup: "other"},
		{node: "In Stock 02", wantCode: "", wantGroup: "other"},
		{node: "My Fast Server", wantCode: "", wantGroup: "other"},
		{node: "my-proxy-01", wantCode: "", wantGroup: "other"},
		{node: "Node id 03", wantCode: "", wantGroup: "other"},
		{node: "User Id Check", wantCode: "", wantGroup: "other"},
		{node: "Special se edition", wantCode: "", wantGroup: "other"},
		{node: "Se Line 01", wantCode: "", wantGroup: "other"},
		{node: "ar-backup-01", wantCode: "", wantGroup: "other"},
		{node: "Ar Relay 02", wantCode: "", wantGroup: "other"},
		{node: "Contact us support", wantCode: "", wantGroup: "other"},
		{node: "5th Gen Relay", wantCode: "", wantGroup: "other"},

		// Explicit uppercase codes and full region names must still match accurately.
		{node: "IT-01 Milan", wantCode: "IT", wantGroup: "eu"},
		{node: "[IT] 02", wantCode: "IT", wantGroup: "eu"},
		{node: "italy-01", wantCode: "IT", wantGroup: "eu"},
		{node: "IN-01", wantCode: "IN", wantGroup: "other"},
		{node: "mumbai-relay", wantCode: "IN", wantGroup: "other"},
		{node: "[MY] 01", wantCode: "MY", wantGroup: "other"},
		{node: "malaysia-02", wantCode: "MY", wantGroup: "other"},
		{node: "ID-01", wantCode: "ID", wantGroup: "other"},
		{node: "jakarta-01", wantCode: "ID", wantGroup: "other"},
		{node: "SE-01", wantCode: "SE", wantGroup: "eu"},
		{node: "stockholm-01", wantCode: "SE", wantGroup: "eu"},
		{node: "AR-01", wantCode: "AR", wantGroup: "other"},
		{node: "argentina-01", wantCode: "AR", wantGroup: "other"},
		{node: "TH-01", wantCode: "TH", wantGroup: "other"},
		{node: "us-01", wantCode: "US", wantGroup: "us"},
		{node: "USA 02", wantCode: "US", wantGroup: "us"},

		// Chinese dedicated line (IPLC/IEPL) shorthand abbreviations.
		{node: "深港 IEPL 01", wantCode: "HK", wantGroup: "hk"},
		{node: "广港 IPLC 02", wantCode: "HK", wantGroup: "hk"},
		{node: "沪港 专线 03", wantCode: "HK", wantGroup: "hk"},
		{node: "粤港 BGP 01", wantCode: "HK", wantGroup: "hk"},
		{node: "沪日 IEPL 01", wantCode: "JP", wantGroup: "jp"},
		{node: "深日 专线 02", wantCode: "JP", wantGroup: "jp"},
		{node: "深新 IEPL 01", wantCode: "SG", wantGroup: "sg"},
		{node: "沪新 专线 02", wantCode: "SG", wantGroup: "sg"},
		{node: "深台 01", wantCode: "TW", wantGroup: "tw"},
		{node: "沪美 CN2 01", wantCode: "US", wantGroup: "us"},
		{node: "美西 GIA 01", wantCode: "US", wantGroup: "us"},
		{node: "美东 02", wantCode: "US", wantGroup: "us"},
		{node: "沪韩 IEPL 01", wantCode: "KR", wantGroup: "kr"},
	}

	for _, tc := range cases {
		got := biz.MatchNodeRegion(tc.node)
		if got.MenuCode != tc.wantCode || got.Group != tc.wantGroup {
			t.Errorf("MatchNodeRegion(%q) = {MenuCode:%q, Group:%q}, want {MenuCode:%q, Group:%q}",
				tc.node, got.MenuCode, got.Group, tc.wantCode, tc.wantGroup)
		}
	}
}

func BenchmarkTrayRefresh(b *testing.B) {
	prefixes := []string{"香港 IEPL", "日本", "广港 IPLC", "US-SEA", "韩国", "新加坡", "FRA Frankfurt", "Local", "台湾", "广州"}
	for _, count := range []int{100, 1000, 5000} {
		b.Run(fmt.Sprint(count), func(b *testing.B) {
			snap := biz.AppSnapshot{Status: "running", Strategy: "manual", Nodes: make([]biz.ProxyNode, count)}
			for i := range snap.Nodes {
				snap.Nodes[i] = biz.ProxyNode{Name: fmt.Sprintf("%s %04d", prefixes[i%len(prefixes)], i), Delay: (i * 31) % 420, Favorite: i%127 == 0}
			}
			snap.CurrentNode = snap.Nodes[count-1].Name
			d := &Desktop{}
			b.ReportAllocs()
			for b.Loop() {
				menu := newTrayRefresh(snap).menuView()
				if len(trayNodeItems(d, menu)) == 0 {
					b.Fatal("empty menu")
				}
			}
		})
	}
}

func TestNativeTrayDetails(t *testing.T) {
	v := traySnapshotView{Status: "running", Mode: "rule", CurrentNode: "香港 01", MenuBarDisplay: "speed"}
	stats := biz.RuntimeStats{DownloadPerSecond: 1258291, UploadPerSecond: 512}
	if got := trayDetail(v, stats); got != "\n下载 1.2 MB/s　上传 512 B/s" {
		t.Fatal(got)
	}
	v.MenuBarDisplay = "region"
	if got := trayDetail(v, stats); got != "\nHK" {
		t.Fatal(got)
	}
	v.Status = "stopped"
	if trayDetail(v, stats) != "" {
		t.Fatal("stale region")
	}
	v.Status = "running"
	v.MenuBarDisplay = "icon"
	if trayDetail(v, stats) != "" {
		t.Fatal("unexpected detail")
	}
}
