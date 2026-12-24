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
	findTUN := func(items []*mygo.MenuItem) (int, *mygo.MenuItem) {
		for i, it := range items {
			if it.ID == "tun" || it.Label == "TUN 模式" {
				return i, it
			}
		}
		return -1, nil
	}
	findLabel := func(items []*mygo.MenuItem, label string) int {
		for i, it := range items {
			if it.Label == label {
				return i
			}
		}
		return -1
	}

	v := traySnapshotView{Status: "running", Mode: "rule", TUN: false}
	items := buildProductTrayItems(&Desktop{}, v)
	modeIdx := findLabel(items, "代理模式")
	tunIdx, tunItem := findTUN(items)
	if modeIdx < 0 || tunItem == nil || tunIdx != modeIdx+1 {
		t.Fatalf("expected TUN 模式 directly below 代理模式 (mode=%d tun=%d)", modeIdx, tunIdx)
	}
	if tunItem.Type != mygo.MenuItemCheckbox || tunItem.Checked || tunItem.Click == nil {
		t.Fatalf("unexpected unchecked TUN item: %+v", tunItem)
	}

	v.TUN = true
	items = buildProductTrayItems(&Desktop{}, v)
	_, tunItem = findTUN(items)
	if tunItem == nil || !tunItem.Checked {
		t.Fatalf("expected checked TUN item when TUN=true, got %+v", tunItem)
	}
	if !strings.Contains(items[0].Label, "· TUN") {
		t.Fatalf("expected header to mention TUN, got %q", items[0].Label)
	}

	// Verify full refactored menu ordering: 检查更新… -> 设置… and 打开界面 -> 退出 YouYu.
	updateIdx := findLabel(items, "检查更新…")
	settingsIdx := findLabel(items, "设置…")
	openIdx := findLabel(items, "打开界面")
	quitIdx := findLabel(items, "退出 YouYu")
	if updateIdx < 0 || settingsIdx != updateIdx+1 {
		t.Fatalf("expected 设置… directly below 检查更新… (update=%d settings=%d)", updateIdx, settingsIdx)
	}
	if openIdx < 0 || quitIdx != openIdx+1 || quitIdx != len(items)-1 {
		t.Fatalf("expected 打开界面 directly above 退出 YouYu at bottom (open=%d quit=%d len=%d)", openIdx, quitIdx, len(items))
	}
	if findLabel(items, "打开 YouYu") >= 0 || findLabel(items, "移到右下角") >= 0 {
		t.Fatal("legacy 打开 YouYu or 移到右下角 should not exist in tray menu")
	}
	for _, it := range items {
		if strings.Contains(it.Label, "复制终端代理命令") {
			t.Fatalf("unexpected proxy command item %q", it.Label)
		}
	}

	// Pet quick menu must remain concise without the TUN toggle or dock item.
	petItems := buildQuickMenu(&Desktop{}, v, true)
	if _, petTUN := findTUN(petItems); petTUN != nil {
		t.Fatal("pet quick menu should not include TUN checkbox")
	}
	if findLabel(petItems, "移到右下角") >= 0 || findLabel(petItems, "打开界面") < 0 {
		t.Fatal("pet quick menu should use 打开界面 and omit 移到右下角")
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
		switch extractNodeRegion(n.Name).GroupKey {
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

	// Non-darwin platforms always emit an empty menu bar title.
	if got := formatMenuBarTitleForOS("windows", running, biz.RuntimeStats{DownloadPerSecond: 2 * 1024 * 1024}); got != "" {
		t.Fatalf("windows menu bar title = %q, want empty", got)
	}

	// Speed mode cases on darwin: fixed 4-slot figure-space width prevents menu bar jitter.
	speedCases := []struct {
		name  string
		stats biz.RuntimeStats
		want  string
	}{
		{name: "idle zero", stats: biz.RuntimeStats{}, want: "↓\u2007\u20070K"},
		{name: "sub-kb trickle", stats: biz.RuntimeStats{UploadPerSecond: 512, DownloadPerSecond: 900}, want: "↓\u2007\u20070K"},
		{name: "single digit kb", stats: biz.RuntimeStats{DownloadPerSecond: 8 * 1024}, want: "↓\u2007\u20078K"},
		{name: "kilobytes down", stats: biz.RuntimeStats{UploadPerSecond: 32 * 1024, DownloadPerSecond: 240 * 1024}, want: "↓240K"},
		{name: "upload only", stats: biz.RuntimeStats{UploadPerSecond: 64 * 1024, DownloadPerSecond: 0}, want: "↑\u200764K"},
		{name: "kb to mb boundary", stats: biz.RuntimeStats{DownloadPerSecond: 1000 * 1024}, want: "↓1.0M"},
		{name: "megabytes down", stats: biz.RuntimeStats{DownloadPerSecond: 1258291}, want: "↓1.2M"},
		{name: "mb rounding boundary", stats: biz.RuntimeStats{DownloadPerSecond: 10440000}, want: "↓\u200710M"},
		{name: "high megabytes down", stats: biz.RuntimeStats{DownloadPerSecond: 15 * 1024 * 1024}, want: "↓\u200715M"},
		{name: "gigabytes down", stats: biz.RuntimeStats{DownloadPerSecond: 1288490188}, want: "↓1.2G"},
		{name: "high gigabytes down", stats: biz.RuntimeStats{DownloadPerSecond: 12 * 1024 * 1024 * 1024}, want: "↓\u200712G"},
		{name: "negative clamped", stats: biz.RuntimeStats{UploadPerSecond: -50, DownloadPerSecond: -100}, want: "↓\u2007\u20070K"},
	}
	for _, tc := range speedCases {
		got := formatMenuBarTitleForOS("darwin", running, tc.stats)
		if got != tc.want {
			t.Errorf("speed %s = %q, want %q", tc.name, got, tc.want)
		}
		if len([]rune(got)) != 5 {
			t.Errorf("speed %s = %q has %d runes, want fixed 5 runes", tc.name, got, len([]rune(got)))
		}
	}

	// Stopped or icon mode always returns empty string.
	stopped := running
	stopped.Status = "stopped"
	if got := formatMenuBarTitleForOS("darwin", stopped, biz.RuntimeStats{DownloadPerSecond: 1024 * 1024}); got != "" {
		t.Fatalf("stopped speed title = %q, want empty", got)
	}
	iconMode := running
	iconMode.MenuBarDisplay = "icon"
	if got := formatMenuBarTitleForOS("darwin", iconMode, biz.RuntimeStats{DownloadPerSecond: 1024 * 1024}); got != "" {
		t.Fatalf("icon mode title = %q, want empty", got)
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
		{name: "network region fallback", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "Premium-01", NetworkRegion: "GB"}, expect: "UK"},
		{name: "network colo fallback", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "Node-01", NetworkColo: "NRT"}, expect: "JP"},
		{name: "direct mode empty", view: traySnapshotView{Status: "running", Mode: "direct", MenuBarDisplay: "region", CurrentNode: "香港 01", NetworkRegion: "HK"}, expect: ""},
		{name: "DIRECT node empty", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "DIRECT", NetworkRegion: "HK"}, expect: ""},
		{name: "disconnected empty", view: traySnapshotView{Status: "stopped", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "香港 01"}, expect: ""},
		{name: "no false match", view: traySnapshotView{Status: "running", Mode: "rule", MenuBarDisplay: "region", CurrentNode: "Dedicated Auto Main"}, expect: ""},
	}
	for _, tc := range regionCases {
		if got := formatMenuBarTitleForOS("darwin", tc.view, biz.RuntimeStats{}); got != tc.expect {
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
	if !shouldAutoConnectOnLaunch(biz.AppSettings{AutoConnectOnLaunch: true, RemoteSubscriptionURL: "https://remote.example/sub"}) {
		t.Fatal("should auto-connect with remote subscription")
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
		got := extractNodeRegion(tc.node)
		if got.Code != tc.wantCode || got.GroupKey != tc.wantGroup {
			t.Errorf("extractNodeRegion(%q) = {Code:%q, GroupKey:%q}, want {Code:%q, GroupKey:%q}",
				tc.node, got.Code, got.GroupKey, tc.wantCode, tc.wantGroup)
		}
	}
}
