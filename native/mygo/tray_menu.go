package main

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

const trayRegionNodeLimit = 25

// Only the newest refresh can retain a full list during a burst. Compute the
// visible menu after coalescing, off the native window loop.
type trayRefresh struct {
	view  traySnapshotView
	nodes []biz.ProxyNode
}

type trayNodeView struct {
	Name             string
	Delay            int
	Active, Favorite bool
	region           uint8
}

type traySnapshotView struct {
	revision                            uint64
	Status, Mode, Strategy, CurrentNode string
	CurrentDelay                        int
	FastestName, DelayBatchID           string
	MenuBarDisplay                      string
	NetworkRegion, NetworkColo          string
	OpenAtLogin, TUN, LocalOnly         bool
	Traffic                             struct{ TodayUpload, TodayDownload int64 }
	Nodes                               []trayNodeView
}

func (v traySnapshotView) isDirect() bool {
	return v.Mode == "direct" || v.Strategy == "direct" || v.CurrentNode == "DIRECT"
}

func resolveExitRegionCode(v traySnapshotView) string {
	if v.Status != "running" || v.isDirect() || v.CurrentNode == "REJECT" {
		return ""
	}
	if code := biz.RegionCodeFromNetwork(v.NetworkRegion, v.NetworkColo); code != "" {
		return code
	}
	return biz.MatchNodeRegion(v.CurrentNode).MenuCode
}

type menuBarDisplay struct {
	region, down, up string
}

func formatCompactSpeed(bps int64) string {
	if bps <= 0 {
		return "0.0K"
	}
	const units = "BKMGTPE"
	value := float64(bps)
	i := 0
	for value >= 999.5 && i+1 < len(units) {
		value /= 1024
		i++
	}
	if i > 0 && value < 99.95 {
		return fmt.Sprintf("%.1f%c", value, units[i])
	}
	return fmt.Sprintf("%.0f%c", value, units[i])
}

func fullSpeedLabel(rate string) string {
	unit := rate[len(rate)-1:]
	if unit != "B" {
		unit += "B"
	}
	return rate[:len(rate)-1] + " " + unit + "/s"
}

func menuBarContent(goos string, v traySnapshotView, stats biz.RuntimeStats) menuBarDisplay {
	if goos == "darwin" && v.Status == "running" {
		switch v.MenuBarDisplay {
		case "speed":
			return menuBarDisplay{down: formatCompactSpeed(stats.DownloadPerSecond), up: formatCompactSpeed(stats.UploadPerSecond)}
		case "region":
			return menuBarDisplay{region: resolveExitRegionCode(v)}
		}
	}
	return menuBarDisplay{}
}

func formatTrayBytes(bytes int64) string {
	if bytes < 0 {
		bytes = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case bytes >= gb:
		return fmt.Sprintf("%.1fGB", float64(bytes)/float64(gb))
	case bytes >= mb:
		return fmt.Sprintf("%.1fMB", float64(bytes)/float64(mb))
	case bytes >= kb:
		return fmt.Sprintf("%.0fKB", float64(bytes)/float64(kb))
	default:
		return fmt.Sprintf("%dB", bytes)
	}
}

func modeDisplayLabel(mode string) string {
	switch mode {
	case "global":
		return "全局"
	case "direct":
		return "直连"
	default:
		return "规则"
	}
}

func formatTrayStatusLine(v traySnapshotView) string {
	switch v.Status {
	case "running":
		if v.LocalOnly {
			if v.isDirect() {
				return "仅本地端口（直连）"
			}
			return fmt.Sprintf("仅本地端口（%s） %s", modeDisplayLabel(v.Mode), v.CurrentNode)
		}
		if v.isDirect() {
			return "已连接 · 直连模式"
		}
		node := strings.TrimSpace(v.CurrentNode)
		if node == "" || node == "未连接" {
			return fmt.Sprintf("已连接（%s）", modeDisplayLabel(v.Mode))
		}
		if d := v.CurrentDelay; d > 0 {
			return fmt.Sprintf("已连接 · %s · %d ms（%s）", node, d, modeDisplayLabel(v.Mode))
		}
		return fmt.Sprintf("已连接 · %s（%s）", node, modeDisplayLabel(v.Mode))
	case "failed":
		return "连接异常 · 待恢复"
	default:
		return "未连接"
	}
}

func formatTrayDetailLine(v traySnapshotView) string {
	if v.Traffic.TodayUpload > 0 || v.Traffic.TodayDownload > 0 {
		return fmt.Sprintf("今日流量  ↑ %s · ↓ %s", formatTrayBytes(v.Traffic.TodayUpload), formatTrayBytes(v.Traffic.TodayDownload))
	}

	return ""
}

func formatTrayTooltip(v traySnapshotView) string {
	if v.Status == "failed" || v.LocalOnly || v.isDirect() {
		return trayTooltipText("YouYu · "+formatTrayStatusLine(v), "")
	}
	if v.Status == "running" {
		node := strings.TrimSpace(v.CurrentNode)
		if node != "" && node != "未连接" {
			var delay string
			if d := v.CurrentDelay; d > 0 {
				delay = fmt.Sprintf(" (%d ms)", d)
			}
			return trayTooltipText("YouYu · "+node, delay)
		}
		return "YouYu · 已连接"
	}
	return "YouYu · 未连接"
}

func trayTooltipText(text, delay string) string {
	// NOTIFYICONDATAW.szTip holds 128 UTF-16 units including the terminator.
	if runtime.GOOS == "windows" && len(text)+len(delay) > 127 {
		remaining, cut := 127-len(delay), 0
		for i, r := range text {
			if remaining > 0 {
				cut = i
			}
			remaining -= utf16.RuneLen(r)
			if remaining < 0 {
				return text[:cut] + "…" + delay
			}
		}
	}
	return text + delay
}

func isTrayStrategyNode(name string) bool {
	return biz.IsStrategyGroupName(name)
}

func (n trayNodeView) before(other trayNodeView) bool {
	return n.Delay > 0 && (other.Delay == 0 || n.Delay < other.Delay)
}

func insertOrderedTrayNode(list []trayNodeView, n trayNodeView, limit int) []trayNodeView {
	if limit > 0 && len(list) == limit {
		if !n.before(list[limit-1]) {
			return list
		}
		list = list[:limit-1]
	}
	pos := sort.Search(len(list), func(i int) bool { return n.before(list[i]) })
	return slices.Insert(list, pos, n)
}

// Retain all favorite nodes plus up to trayRegionNodeLimit servers per region,
// inserting after equal delays so ties and untested nodes keep subscription order.
func (r *trayRefresh) menuView() traySnapshotView {
	v := r.view
	regionOrder := biz.RegionGroups()
	type regionBucket struct {
		favorites []trayNodeView
		others    []trayNodeView
	}
	buckets := make(map[string]*regionBucket, len(regionOrder))
	bucketFor := func(key string) *regionBucket {
		b := buckets[key]
		if b == nil {
			b = &regionBucket{}
			buckets[key] = b
		}
		return b
	}
	best, count := 0, 0
	var selected trayNodeView
	var selectedKey string
	// Region patterns distinguish numeric boundaries, not the digits in an
	// index. Reuse a bounded number of numbered prefixes for this menu only.
	regions := map[string]string{}
	for i := range r.nodes {
		raw := &r.nodes[i]
		if isTrayStrategyNode(raw.Name) {
			continue
		}
		n := trayNodeView{Name: raw.Name, Delay: raw.Delay, Active: raw.Active, Favorite: raw.Favorite}
		if raw.TestState == "testing" || raw.TestState == "failed" {
			n.Delay = 0
		}
		if v.CurrentDelay == 0 && (n.Active || n.Name == v.CurrentNode) {
			v.CurrentDelay = n.Delay
		}
		key := n.Name
		if stem := strings.TrimRight(n.Name, "0123456789"); len(stem) < len(n.Name) {
			key = n.Name[:len(stem)+1]
		}
		region := regions[key]
		if region == "" {
			region = biz.MatchNodeRegion(n.Name).Group
			if len(regions) < 128 && len(key) < len(n.Name) {
				regions[key] = region
			}
		}
		if n.Name == v.CurrentNode || (selected.Name == "" && n.Active) {
			selected, selectedKey = n, region
		}
		if n.Delay > 0 && !raw.Unstable {
			count++
			if best == 0 || n.Delay < best {
				best = n.Delay
				v.FastestName = n.Name
			}
		}
		b := bucketFor(region)
		if n.Favorite {
			b.favorites = insertOrderedTrayNode(b.favorites, n, 0)
		} else {
			b.others = insertOrderedTrayNode(b.others, n, trayRegionNodeLimit)
		}
	}
	if v.Strategy == "manual" && selected.Name != "" && !selected.Favorite {
		b := bucketFor(selectedKey)
		if !slices.Contains(b.others, selected) {
			if len(b.others) == trayRegionNodeLimit {
				b.others[len(b.others)-1] = selected
			} else {
				b.others = append(b.others, selected)
			}
		}
	}
	if count < 2 {
		v.FastestName = ""
	}
	total := 0
	for _, rg := range regionOrder {
		if b := buckets[rg.Key]; b != nil {
			total += len(b.favorites) + len(b.others)
		}
	}
	v.Nodes = make([]trayNodeView, 0, total)
	for index, rg := range regionOrder {
		b := buckets[rg.Key]
		if b == nil {
			continue
		}
		offset := len(v.Nodes)
		v.Nodes = append(v.Nodes, b.favorites...)
		v.Nodes = append(v.Nodes, b.others...)
		for i := offset; i < len(v.Nodes); i++ {
			v.Nodes[i].region = uint8(index)
		}
	}
	return v
}

func buildProductTrayItems(d *Desktop, v traySnapshotView) []*mygo.MenuItem {
	return buildQuickMenu(d, v, false)
}

func trayMenuLabel(text string) string {
	if runtime.GOOS == "windows" {
		// Win32 uses a single ampersand to mark a keyboard mnemonic.
		return strings.ReplaceAll(text, "&", "&&")
	}
	return text
}

func trayModeItems(d *Desktop, mode string) []*mygo.MenuItem {
	if mode != "global" && mode != "direct" {
		mode = "rule"
	}
	var items []*mygo.MenuItem
	for _, value := range []string{"rule", "global", "direct"} {
		items = append(items, &mygo.MenuItem{ID: value, Label: modeDisplayLabel(value), Type: mygo.MenuItemRadio, Checked: mode == value, Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("setMode", value) }})
	}
	return items
}

func trayNodeItems(d *Desktop, v traySnapshotView) []*mygo.MenuItem {
	return nodeMenuItems(d, v, nil)
}

func nodeMenuItems(d *Desktop, v traySnapshotView, details map[*mygo.MenuItem]trayNodeView) []*mygo.MenuItem {
	if len(v.Nodes) == 0 {
		return nil
	}
	regionOrder := biz.RegionGroups()
	var favorites []trayNodeView
	grouped := make(map[uint8][]trayNodeView, len(regionOrder))
	for _, n := range v.Nodes {
		if n.Favorite {
			favorites = insertOrderedTrayNode(favorites, n, 0)
		}
		grouped[n.region] = insertOrderedTrayNode(grouped[n.region], n, 0)
	}
	test := &mygo.MenuItem{ID: "test", Label: "全部测速", Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("testAllNodes") }}
	if id := v.DelayBatchID; id != "" {
		test.Label = "停止测速"
		test.Click = func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("cancelOperation", id) }
	}
	items := []*mygo.MenuItem{
		{Label: "自动节点", Type: mygo.MenuItemRadio, Checked: v.Strategy != "manual", Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("selectBestAutoNode") }},
		test,
		mygo.Separator(),
	}
	buildItems := func(list []trayNodeView, showStar bool) ([]*mygo.MenuItem, bool) {
		out := make([]*mygo.MenuItem, 0, len(list))
		hasChecked := false
		for _, n := range list {
			label := n.Name
			if details == nil {
				label = trayMenuLabel(label)
			}
			if showStar && n.Favorite {
				label = "★ " + label
			}
			if details == nil {
				if n.Delay > 0 {
					label += fmt.Sprintf(" · %d ms", n.Delay)
				}
				if n.Name == v.FastestName {
					label += " · 最快"
				}
			}
			name := n.Name
			checked := v.Strategy == "manual" && (n.Active || n.Name == v.CurrentNode)
			item := &mygo.MenuItem{
				Label:   label,
				Type:    mygo.MenuItemRadio,
				Checked: checked,
				Click:   func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("selectNode", name) },
			}
			if details != nil {
				details[item] = n
			}
			if checked {
				hasChecked = true
				out = slices.Insert(out, 0, item)
			} else {
				out = append(out, item)
			}
		}
		return out, hasChecked
	}
	if len(favorites) > 0 {
		favItems, _ := buildItems(favorites, true)
		items = append(items, favItems...)
	}
	useRegionSubmenus := len(v.Nodes) > 8 && len(grouped) >= 2
	if !useRegionSubmenus {
		var rest []trayNodeView
		for _, n := range v.Nodes {
			if !n.Favorite {
				rest = insertOrderedTrayNode(rest, n, 0)
			}
		}
		if len(rest) == 0 {
			return items
		}
		if len(favorites) > 0 {
			items = append(items, mygo.Separator())
		}
		choices, _ := buildItems(rest, false)
		const quick = 8
		if len(choices) > quick {
			items = append(items, choices[:quick]...)
			return append(items, &mygo.MenuItem{Label: "更多节点", Submenu: choices[quick:]})
		}
		return append(items, choices...)
	}
	if len(favorites) > 0 {
		items = append(items, mygo.Separator())
	}
	for index, rg := range regionOrder {
		list := grouped[uint8(index)]
		if len(list) == 0 {
			continue
		}
		sub, hasChecked := buildItems(list, true)
		label := fmt.Sprintf("%s (%d)", rg.Label, len(sub))
		if hasChecked {
			label += " · 当前"
		}
		items = append(items, &mygo.MenuItem{Label: label, Submenu: sub})
	}
	return items
}

func buildQuickMenu(d *Desktop, v traySnapshotView, pet bool) []*mygo.MenuItem {
	running := v.Status == "running"
	status := formatTrayStatusLine(v)
	if running && v.TUN {
		status += " · TUN"
	}
	if !pet {
		status = trayMenuLabel(status)
	}
	items := []*mygo.MenuItem{{Label: status, Disabled: true}}
	if !pet {
		if detail := formatTrayDetailLine(v); detail != "" {
			items = append(items, &mygo.MenuItem{ID: "usage", Label: detail, Disabled: true})
		}
	}
	return append(append(items, mygo.Separator()), quickMenuActions(d, v, pet, false)...)
}

func quickMenuActions(d *Desktop, v traySnapshotView, pet, lazyNodes bool) []*mygo.MenuItem {
	running := v.Status == "running"
	label, op := "启动代理", "start"
	if running {
		label, op = "停止代理", "stop"
	} else if v.Status == "failed" {
		label, op = "重试恢复", "stop"
	}
	items := []*mygo.MenuItem{{ID: "power", Label: label, Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall(op) }}}
	if running && v.Mode != "direct" && len(v.Nodes) > 0 {
		entry := &mygo.MenuItem{ID: "nodes", Label: "切换节点"}
		if !lazyNodes {
			entry.Submenu = trayNodeItems(d, v)
		}
		items = append(items, entry)
	}
	if !pet || running {
		items = append(items, &mygo.MenuItem{ID: "mode", Label: "代理模式", Submenu: trayModeItems(d, v.Mode)})
	}
	if !pet {
		nextTUN := !v.TUN
		items = append(items, &mygo.MenuItem{
			ID:      "tun",
			Label:   "TUN 模式",
			Type:    mygo.MenuItemCheckbox,
			Checked: v.TUN,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go d.runTrayCall("saveSettings", map[string]any{"tunEnabled": nextTUN}, "advanced-save")
			},
		})
	}
	open := &mygo.MenuItem{ID: "open", Label: "打开界面", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(d.showMain) }}
	hide := &mygo.MenuItem{ID: "hide", Label: "隐藏桌宠", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(func() { d.hidePetLocked(true) }) }}
	if pet {
		return append(items, mygo.Separator(), open, hide)
	}
	items = append(items, mygo.Separator())
	if d.petVisible {
		items = append(items, hide)
	} else {
		items = append(items, &mygo.MenuItem{Label: "显示桌宠", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(func() { d.showPetLocked(true) }) }})
	}
	items = append(items,
		&mygo.MenuItem{ID: "login", Label: "登录时启动", Type: mygo.MenuItemCheckbox, Disabled: d.loginPending, Checked: !d.loginPending && v.OpenAtLogin, Click: func(item *mygo.MenuItem, _ *mygo.Window) { d.changeLoginItem(item.IsChecked()) }},
		&mygo.MenuItem{Label: "检查更新…", Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCheckUpdate() }},
		&mygo.MenuItem{Label: "设置…", Click: func(*mygo.MenuItem, *mygo.Window) { d.openSettingsFromMenu() }},
		&mygo.MenuItem{ID: "repair", Label: "网络修复…", Click: func(*mygo.MenuItem, *mygo.Window) { go d.repairFromTray() }})
	if runtime.GOOS == "darwin" && !running {
		items = append(items, &mygo.MenuItem{ID: "remove-tun", Label: "卸载 TUN 服务…", Click: func(*mygo.MenuItem, *mygo.Window) { go uninstallTunnelFromTray() }})
	}
	return append(items, mygo.Separator(), open, &mygo.MenuItem{Label: "退出 YouYu", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }})
}

func uninstallTunnelFromTray() {
	if !core.repairDialog.CompareAndSwap(false, true) {
		return
	}
	defer core.repairDialog.Store(false)
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine == nil {
		return
	}
	message := "未检测到已注册的 TUN 服务"
	if tunnelRegistration() != 0 {
		reply, err := mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageWarning, Title: "YouYu", Message: "卸载本机的 TUN 辅助服务？", Detail: "所有账户下次使用 TUN 时都需要重新授权。订阅和设置将保留。", Buttons: []string{"取消", "卸载"}, DefaultButton: 0, CancelButton: 0})
		if err != nil || reply.Button != 1 || core.quitPending.Load() {
			return
		}
		message = "TUN 服务已卸载"
		if err := engine.UninstallTunnel(context.Background()); err != nil {
			message = err.Error()
		}
	}
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageInfo, Title: "YouYu", Message: message, Buttons: []string{"好"}})
}

func (d *Desktop) repairFromTray() {
	if !core.repairDialog.CompareAndSwap(false, true) {
		return
	}
	defer core.repairDialog.Store(false)
	answer, err := mygo.Dialog.Message(mygo.MessageOptions{
		Type:    mygo.MessageInfo,
		Title:   "网络修复",
		Message: "选择修复方式",
		Detail:  "先尝试修复当前连接。重启会中断连接并重新打开 YouYu，系统隧道需要手动开启。",
		Buttons: []string{"修复", "重启应用", "取消"}, DefaultButton: 0, CancelButton: 2,
	})
	if err != nil || core.quitPending.Load() {
		return
	}
	switch answer.Button {
	case 0:
		d.runTrayCall("repair")
	case 1:
		core.relaunch.Store(true)
		mygo.App.Quit()
	}
}

func trayUpdateFeedback(st desktopUpdateState) (openSettings bool, message string) {
	switch st.Status {
	case "available":
		return true, ""
	case "checking":
		return false, "正在检查更新，请稍候"
	case "downloading":
		if st.Percent > 0 {
			return false, fmt.Sprintf("正在下载更新（%.0f%%），请在设置页查看进度", st.Percent)
		}
		return false, "正在下载更新，请在设置页查看进度"
	case "installing":
		return false, "正在安装更新，请稍候"
	case "failed":
		if st.Message != "" {
			return false, st.Message
		}
		return false, "检查更新失败，请稍后重试"
	default:
		if st.Message != "" {
			return false, st.Message
		}
		return false, "已是最新版本"
	}
}

func (d *Desktop) runTrayCheckUpdate() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = manageUpdate(ctx, false)
	openSettings, msg := trayUpdateFeedback(updateState())
	if openSettings {
		d.openSettingsFromMenu()
		return
	}
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Type:    mygo.MessageInfo,
		Title:   "软件更新",
		Message: msg,
		Buttons: []string{"好"},
	})
}

func (d *Desktop) scheduleTrayRefresh() {
	if d.trayRefresh == nil {
		return
	}
	select {
	case d.trayRefresh <- struct{}{}:
	default:
	}
}

func (d *Desktop) trayRefreshWorker() {
	gate := d.trayRefresh
	var previous traySnapshotView
	for {
		select {
		case <-d.stop:
			return
		case <-gate:
			// Brief coalesce window to avoid rebuilding menu multiple times during bursts.
			select {
			case <-d.stop:
				return
			case <-time.After(120 * time.Millisecond):
			}
			select {
			case <-gate:
			default:
			}
			d.applyTraySnapshot(&previous)
		}
	}
}

// Compare only the fields that change menu structure or labels. Test progress
// and usage have their own updates and never invalidate node menu items.
func (v traySnapshotView) sameMenu(other traySnapshotView) bool {
	return v.Status == other.Status && v.LocalOnly == other.LocalOnly && v.TUN == other.TUN && v.Mode == other.Mode && v.Strategy == other.Strategy &&
		v.CurrentNode == other.CurrentNode && v.OpenAtLogin == other.OpenAtLogin &&
		v.DelayBatchID == other.DelayBatchID && v.CurrentDelay == other.CurrentDelay && v.FastestName == other.FastestName && slices.Equal(v.Nodes, other.Nodes)
}

func newTrayRefresh(snapshot biz.AppSnapshot) *trayRefresh {
	view := traySnapshotView{
		revision:       snapshot.NodesRevision,
		DelayBatchID:   snapshot.DelayBatchID,
		Status:         snapshot.Status,
		Mode:           snapshot.Mode,
		Strategy:       snapshot.Strategy,
		CurrentNode:    snapshot.CurrentNode,
		MenuBarDisplay: snapshot.Features.MenuBarDisplay,
		NetworkRegion:  snapshot.Network.Region,
		NetworkColo:    snapshot.Network.Colo,
	}
	view.TUN = snapshot.Features.TUNEnabled
	view.LocalOnly = !view.TUN && !snapshot.Features.SystemProxyEnabled
	view.Traffic.TodayUpload = snapshot.Traffic.TodayUpload
	view.Traffic.TodayDownload = snapshot.Traffic.TodayDownload
	if snapshot.NodeListUnavailable {
		return &trayRefresh{view: view}
	}
	return &trayRefresh{view: view, nodes: snapshot.Nodes}
}

// Reuse only menu fields from an RPC already completed in this burst.
func (d *Desktop) rememberTraySnapshot(snapshot biz.AppSnapshot) {
	d.pendingTray.Store(newTrayRefresh(snapshot))
	d.scheduleTrayRefresh()
}

// This is private to the tray worker. Keep at most the visible menu, not
// a second full list. Mode, usage and ports can change independently.
func (r *trayRefresh) resolveMenu(previous traySnapshotView) traySnapshotView {
	v := r.view
	if v.revision == 0 || v.revision != previous.revision || v.CurrentNode != previous.CurrentNode || v.Strategy != previous.Strategy {
		return r.menuView()
	}
	v.Nodes, v.FastestName, v.CurrentDelay = previous.Nodes, previous.FastestName, previous.CurrentDelay
	return v
}

func (d *Desktop) applyTraySnapshot(previous *traySnapshotView) {
	if d.stopping.Load() || d.tray == nil {
		return
	}
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine == nil {
		return
	}
	pending := d.pendingTray.Swap(nil)
	if pending == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		snapshot, err := engine.ReadSnapshot(ctx)
		if err != nil {
			return
		}
		pending = newTrayRefresh(snapshot)
	}
	view := pending.resolveMenu(*previous)
	*previous = view
	// Install in order on the desktop loop alongside the ten-second samples.
	_, _ = d.perform(context.Background(), func() (DesktopReply, error) {
		if !d.stopping.Load() {
			// Network activity never needs to query login items.
			view.OpenAtLogin = d.renderedTray.OpenAtLogin
			if d.renderedTray.sameMenu(view) {
				d.renderedTray.MenuBarDisplay = view.MenuBarDisplay
				d.renderedTray.NetworkRegion = view.NetworkRegion
				d.renderedTray.NetworkColo = view.NetworkColo
				d.syncTrayTUNCheckLocked(view.TUN)
				d.updateTrayUsage(view.Traffic.TodayUpload, view.Traffic.TodayDownload)
				d.syncTrayDisplayLocked()
			} else {
				d.setTrayMenu(view)
			}
		}
		return DesktopReply{}, nil
	})
}

func backgroundRequest(args []string) bool {
	return runtime.GOOS == "windows" && (slices.Contains(args, "--hidden") || slices.Contains(args, "--startup"))
}

// A slow ServiceManagement reply must not hold up the desktop loop.
// Keep only the login item disabled, even if the menu is rebuilt.
func (d *Desktop) prepareLoginItem() {
	if d.initialLogin == nil {
		d.loginEnabled.Store(!verifyWindow && mygo.App.OpenAtLogin())
		return
	}
	select {
	case <-d.initialLogin:
		if d.loginEnabled.Load() {
			d.notifySnapshot(0)
		}
	default:
		d.loginPending = true
		go func() {
			select {
			case <-d.stop:
				return
			case <-d.initialLogin:
				d.action(func() {
					d.loginPending = false
					d.syncLoginItem()
				})
			}
		}()
	}
}

// Login status crosses the UI thread and may query the registry. Recheck
// on focus, menu access and writes, never on traffic or node snapshots.
func (d *Desktop) refreshLoginItem() {
	if verifyWindow || d.stopping.Load() || d.loginPending || d.changingLogin.Load() || d.menu == nil {
		return
	}
	if d.loginRead != nil {
		// Activation and focus can arrive together. ServiceManagement can
		// take hundreds of milliseconds on a cold reopen.
		if d.loginReadMu.TryLock() {
			go func() {
				defer d.loginReadMu.Unlock()
				if d.stopping.Load() || d.changingLogin.Load() {
					return
				}
				enabled := d.loginRead()
				if !d.stopping.Load() && !d.changingLogin.Load() && d.loginEnabled.Swap(enabled) != enabled {
					d.action(d.syncLoginItem)
				}
			}()
		}
		return
	}
	previous := d.loginEnabled.Load()
	enabled := mygo.App.OpenAtLogin()
	if !d.changingLogin.Load() && d.loginEnabled.CompareAndSwap(previous, enabled) {
		d.syncLoginItem()
	}
}

func (d *Desktop) syncLoginItem() {
	if d.menu == nil || d.loginPending || d.stopping.Load() {
		return
	}
	item := d.menu.ItemByID("login")
	if item == nil {
		return
	}
	enabled := d.loginEnabled.Load()
	changed := enabled != d.renderedTray.OpenAtLogin || enabled != item.IsChecked()
	if changed {
		d.renderedTray.OpenAtLogin = enabled
		item.SetChecked(enabled)
	}
	if !item.IsEnabled() {
		item.SetEnabled(true)
	}
	if !changed {
		return
	}
	if runtime.GOOS == "windows" && d.tray != nil {
		d.tray.SetMenu(d.menu)
	}
	d.notifySnapshot(0)
}

func (d *Desktop) setLoginItem(wanted bool) error {
	return d.writeLoginItem(func() (bool, string) {
		message := applyLoginItemChange(wanted, mygo.App.SetOpenAtLogin)
		return mygo.App.OpenAtLogin(), message
	})
}

func (d *Desktop) writeLoginItem(write func() (bool, string)) error {
	if verifyWindow || d.stopping.Load() {
		return nil
	}
	if !d.changingLogin.CompareAndSwap(false, true) {
		return errors.New("正在设置登录项")
	}
	defer d.changingLogin.Store(false)
	if d.initialLogin != nil {
		<-d.initialLogin
		d.loginReadMu.Lock()
		defer d.loginReadMu.Unlock()
		if d.stopping.Load() {
			return nil
		}
	}
	enabled, message := write()
	d.loginEnabled.Store(enabled)
	d.action(d.syncLoginItem)
	if message != "" {
		return errors.New(message)
	}
	return nil
}

func (d *Desktop) changeLoginItem(wanted bool) {
	go func() {
		if err := d.setLoginItem(wanted); err != nil {
			_, _ = mygo.Dialog.Message(mygo.MessageOptions{
				Type: mygo.MessageWarning, Title: "登录时启动",
				Message: err.Error(), Buttons: []string{"好"},
			})
		}
	}()
}

// Windows has no text beside the tray icon. Use the existing usage
// samples in its tooltip, without starting another rate subscription.
func trayDetail(v traySnapshotView, stats biz.RuntimeStats) string {
	if v.Status != "running" {
		return ""
	}
	switch v.MenuBarDisplay {
	case "speed":
		return "\n下载 " + fullSpeedLabel(formatCompactSpeed(stats.DownloadPerSecond)) + "　上传 " + fullSpeedLabel(formatCompactSpeed(stats.UploadPerSecond))
	case "region":
		if region := resolveExitRegionCode(v); region != "" {
			return "\n" + region
		}
	}
	return ""
}
func (d *Desktop) syncTrayDisplayLocked() {
	if d.tray == nil {
		return
	}
	v := d.renderedTray
	next := menuBarContent(runtime.GOOS, v, d.trayRates)
	windowsTip := runtime.GOOS == "windows" && nativeMainEnabled()
	if next.down == "" {
		if !windowsTip || v.Status != "running" || v.MenuBarDisplay != "speed" {
			d.trayRates = biz.RuntimeStats{}
		}
		d.syncTrayIconLocked(v.Status == "running")
	} else if d.trayDisplay != next {
		icon := menuBarSpeedIcon(next.down, next.up)
		if len(icon) > 0 && d.tray.SetIcon(icon, true) == nil {
			d.trayIconState = 0
		} else {
			d.syncTrayIconLocked(true)
			next.region = "↓" + next.down + " ↑" + next.up
		}
	}
	if d.trayDisplay.region != next.region {
		d.tray.SetTitle(next.region)
	}
	d.trayDisplay = next
	tip := formatTrayTooltip(v)
	if windowsTip {
		tip = trayTooltipText(tip, trayDetail(v, d.trayRates))
	} else if next.down != "" {
		tip += "\n下载 " + fullSpeedLabel(next.down) + "　上传 " + fullSpeedLabel(next.up)
	}
	if tip != d.trayTooltip {
		d.tray.SetToolTip(tip)
		d.trayTooltip = tip
	}
}

func (d *Desktop) syncTrayTUNCheckLocked(enabled bool) {
	if d.menu == nil {
		return
	}
	item := d.menu.ItemByID("tun")
	if item == nil || item.IsChecked() == enabled {
		return
	}
	item.SetChecked(enabled)
	if runtime.GOOS == "windows" && d.tray != nil {
		d.tray.SetMenu(d.menu)
	}
}

func (d *Desktop) syncTrayIconLocked(connected bool) {
	if d.tray == nil {
		return
	}
	wantState := uint8(1)
	if connected {
		wantState = 2
	}
	wantSize := windowsTrayIconTargetSize()
	if d.trayIconState == wantState && d.trayIconSize == wantSize {
		return
	}
	icon, size := trayIconWithSize(connected)
	d.tray.SetIcon(icon, runtime.GOOS == "darwin")
	d.trayIconState = wantState
	d.trayIconSize = size
}

func (d *Desktop) setTrayMenu(view traySnapshotView) {
	d.renderedTray = view
	d.menu = mygo.NewMenu(buildProductTrayItems(d, view))
	d.tray.SetMenu(d.menu)
	d.syncTrayDisplayLocked()
}

func (d *Desktop) updateTrayUsage(up, down int64) {
	v := &d.renderedTray
	if d.menu == nil || v.Traffic.TodayUpload == up && v.Traffic.TodayDownload == down {
		return
	}
	before := formatTrayDetailLine(*v)
	v.Traffic.TodayUpload, v.Traffic.TodayDownload = up, down
	after := formatTrayDetailLine(*v)
	if before == after {
		return
	}
	item := d.menu.ItemByID("usage")
	if item == nil || after == "" {
		d.setTrayMenu(*v)
		return
	}
	item.SetLabel(after)
	// MyGo on Windows stores the closed tray's snapshot separately from
	// visible native menu items. Reuse the existing items for its next popup.
	if runtime.GOOS == "windows" {
		d.tray.SetMenu(d.menu)
	}
}

func (d *Desktop) runTrayCall(method string, args ...any) *trayRefresh {
	result, err := service.call(context.Background(), method, args...)
	d.action(func() { d.notifySnapshot(0) })
	if snap, ok := result.(biz.AppSnapshot); ok && method == "repair" && err == nil && snap.Diagnostics.Repair != nil {
		r := snap.Diagnostics.Repair
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageInfo, Title: "网络修复", Message: r.Summary, Detail: strings.Join(r.Checks, "\n"), Buttons: []string{"好"}})
	}
	if _, refreshed := result.(biz.AppSnapshot); !refreshed || err != nil {
		d.pendingTray.Store(nil)
		d.scheduleTrayRefresh()
	}
	if err != nil {
		d.action(d.showMain)
		_, _ = mygo.Dialog.Message(mygo.MessageOptions{
			Parent:  d.mainWindow(),
			Type:    mygo.MessageWarning,
			Title:   "YouYu",
			Message: err.Error(),
			Buttons: []string{"好"},
		})
	}
	if snap, ok := result.(biz.AppSnapshot); ok && err == nil {
		return newTrayRefresh(snap)
	}
	return nil
}
