package main

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

const trayNodeLimit = 40

// Only the newest refresh can retain a full list during a burst. Compute the
// visible menu after coalescing, off the native window loop.
type trayRefresh struct {
	view  traySnapshotView
	nodes []biz.ProxyNode
}

type trayNodeView struct {
	Name             string
	Delay            int
	Active, strategy bool
}

type traySnapshotView struct {
	revision                            uint64
	Status, Mode, Strategy, CurrentNode string
	CurrentDelay                        int
	FastestName                         string
	OpenAtLogin, TUN                    bool
	Ports                               struct{ MixedPort int }
	Traffic                             struct{ TodayUpload, TodayDownload int64 }
	Nodes                               []trayNodeView
}

func formatProxyExportCommand(port int) string {
	if port < 1 || port > 65535 {
		return ""
	}
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("$env:HTTPS_PROXY = $env:HTTP_PROXY = 'http://127.0.0.1:%d'\r\n$env:ALL_PROXY = 'socks5://127.0.0.1:%d'", port, port)
	}
	return fmt.Sprintf("export https_proxy=http://127.0.0.1:%d http_proxy=http://127.0.0.1:%d all_proxy=socks5://127.0.0.1:%d", port, port, port)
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
		if v.Mode == "direct" {
			return "代理运行中  直连模式"
		}
		node := strings.TrimSpace(v.CurrentNode)
		if node == "" || node == "未连接" {
			return fmt.Sprintf("已连接（%s）", modeDisplayLabel(v.Mode))
		}
		if d := v.CurrentDelay; d > 0 {
			return fmt.Sprintf("已连接  %s  %dms（%s）", node, d, modeDisplayLabel(v.Mode))
		}
		return fmt.Sprintf("已连接  %s（%s）", node, modeDisplayLabel(v.Mode))
	case "failed":
		return "网络设置待恢复"
	default:
		return "未连接"
	}
}

func formatTrayDetailLine(v traySnapshotView) string {
	if v.Traffic.TodayUpload > 0 || v.Traffic.TodayDownload > 0 {
		return fmt.Sprintf("今日流量 ↑ %s  ↓ %s", formatTrayBytes(v.Traffic.TodayUpload), formatTrayBytes(v.Traffic.TodayDownload))
	}

	return ""
}

func formatTrayTooltip(v traySnapshotView) string {
	if v.Status == "failed" || v.Mode == "direct" {
		return "YouYu  " + formatTrayStatusLine(v)
	}
	if v.Status == "running" {
		node := strings.TrimSpace(v.CurrentNode)
		if node != "" && node != "未连接" {
			if d := v.CurrentDelay; d > 0 {
				return fmt.Sprintf("YouYu  %s (%dms)", node, d)
			}
			return "YouYu  " + node
		}
		return "YouYu  已连接"
	}
	return "YouYu  未连接"
}

func isTrayStrategyNode(name string) bool {
	trimmed := strings.TrimSpace(name)
	return trimmed == "自动选择" || trimmed == "DIRECT" || trimmed == "REJECT"
}

func (n trayNodeView) before(other trayNodeView) bool {
	if n.strategy != other.strategy {
		return n.strategy
	}
	return n.Delay > 0 && (other.Delay == 0 || n.Delay < other.Delay)
}

// Order only the visible prefix, inserting after equal delays so that ties
// and untested nodes keep subscription order. The current node may be outside.
func (r *trayRefresh) menuView() traySnapshotView {
	v := r.view
	v.Nodes = make([]trayNodeView, 0, min(len(r.nodes), trayNodeLimit))
	best, count := 0, 0
	var selected trayNodeView
	for i := range r.nodes {
		raw := &r.nodes[i]
		if v.CurrentDelay == 0 && (raw.Active || raw.Name == v.CurrentNode) {
			v.CurrentDelay = raw.Delay
		}
		n := trayNodeView{Name: raw.Name, Delay: raw.Delay, Active: raw.Active, strategy: isTrayStrategyNode(raw.Name)}
		if !n.strategy && n.Name == v.CurrentNode {
			selected = n
		}
		if !n.strategy && n.Delay > 0 {
			count++
			if best == 0 || n.Delay < best {
				best = n.Delay
				v.FastestName = n.Name
			}
		}
		if len(v.Nodes) == trayNodeLimit {
			if !n.before(v.Nodes[trayNodeLimit-1]) {
				continue
			}
			v.Nodes = v.Nodes[:trayNodeLimit-1]
		}
		pos := sort.Search(len(v.Nodes), func(i int) bool { return n.before(v.Nodes[i]) })
		v.Nodes = slices.Insert(v.Nodes, pos, n)
	}
	if v.Strategy == "manual" && selected.Name != "" && len(v.Nodes) == trayNodeLimit && !slices.Contains(v.Nodes, selected) {
		v.Nodes[len(v.Nodes)-1] = selected
	}
	if count < 2 {
		v.FastestName = ""
	}
	return v
}

func buildProductTrayItems(d *Desktop, v traySnapshotView) []*mygo.MenuItem {
	return buildQuickMenu(d, v, false)
}

func trayModeItems(d *Desktop, mode string) []*mygo.MenuItem {
	if mode != "global" && mode != "direct" {
		mode = "rule"
	}
	var items []*mygo.MenuItem
	for _, value := range []string{"rule", "global", "direct"} {
		items = append(items, &mygo.MenuItem{Label: modeDisplayLabel(value), Type: mygo.MenuItemRadio, Checked: mode == value, Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("setMode", value) }})
	}
	return items
}

func trayNodeItems(d *Desktop, v traySnapshotView) []*mygo.MenuItem {
	// Use the same automatic selection policy as Home. Strategy placeholders
	// are not servers and must not reappear as manual pinning options.
	items := []*mygo.MenuItem{
		{Label: "自动选择", Type: mygo.MenuItemRadio, Checked: v.Strategy != "manual", Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("selectBestAutoNode") }},
		{Label: "全部测速", Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("testAllNodes") }},
	}
	var choices []*mygo.MenuItem
	for _, n := range v.Nodes {
		if n.strategy {
			continue
		}
		label := n.Name
		if n.Delay > 0 {
			label += fmt.Sprintf("  %d ms", n.Delay)
		}
		if n.Name == v.FastestName {
			label += "  最快"
		}
		item := &mygo.MenuItem{Label: label, Type: mygo.MenuItemRadio, Checked: v.Strategy == "manual" && (n.Active || n.Name == v.CurrentNode), Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCall("selectNode", n.Name) }}
		if item.Checked {
			choices = slices.Insert(choices, 0, item)
		} else {
			choices = append(choices, item)
		}
	}
	if len(choices) == 0 {
		return nil
	}
	items = append(items, mygo.Separator())
	const quick = 8
	if len(choices) > quick {
		items = append(items, choices[:quick]...)
		return append(items, &mygo.MenuItem{Label: "更多节点", Submenu: choices[quick:]})
	}
	return append(items, choices...)
}

func buildQuickMenu(d *Desktop, v traySnapshotView, pet bool) []*mygo.MenuItem {
	running := v.Status == "running"
	status := formatTrayStatusLine(v)
	if running && v.TUN {
		status += "  TUN"
	}
	items := []*mygo.MenuItem{{Label: status, Disabled: true}}
	if !pet {
		if detail := formatTrayDetailLine(v); detail != "" {
			items = append(items, &mygo.MenuItem{ID: "usage", Label: detail, Disabled: true})
		}
	}
	label, op := "启动代理", "start"
	if running {
		label, op = "停止代理", "stop"
	} else if v.Status == "failed" {
		label, op = "重试恢复", "stop"
	}
	items = append(items, mygo.Separator(), &mygo.MenuItem{Label: label, Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayOperation(op) }})
	if running && v.Mode != "direct" {
		if nodes := trayNodeItems(d, v); len(nodes) > 0 {
			items = append(items, &mygo.MenuItem{Label: "切换节点", Submenu: nodes})
		}
	}
	if !pet || running {
		items = append(items, &mygo.MenuItem{Label: "代理模式", Submenu: trayModeItems(d, v.Mode)})
	}
	open := &mygo.MenuItem{Label: "打开 YouYu", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(d.showMain) }}
	hide := &mygo.MenuItem{Label: "隐藏桌宠", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(func() { d.hidePetLocked(true) }) }}
	dock := &mygo.MenuItem{Label: "移到右下角", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(d.dockPetBottomRightLocked) }}
	if pet {
		return append(items, mygo.Separator(), open, dock, hide)
	}
	if running && v.Ports.MixedPort > 0 {
		items = append(items, &mygo.MenuItem{Label: fmt.Sprintf("复制终端代理命令  :%d", v.Ports.MixedPort), Click: func(*mygo.MenuItem, *mygo.Window) {
			mygo.Clipboard.WriteText(formatProxyExportCommand(v.Ports.MixedPort))
		}})
	}
	items = append(items, mygo.Separator(), open)
	if d.petVisible {
		items = append(items, hide, dock)
	} else {
		items = append(items, &mygo.MenuItem{Label: "显示桌宠", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(func() { d.showPetLocked(true) }) }})
	}
	items = append(items, mygo.Separator(),
		&mygo.MenuItem{Label: "设置…", Click: func(*mygo.MenuItem, *mygo.Window) { d.openSettingsFromMenu() }},
		&mygo.MenuItem{ID: "login", Label: "登录时启动", Type: mygo.MenuItemCheckbox, Checked: v.OpenAtLogin, Click: func(item *mygo.MenuItem, _ *mygo.Window) { d.changeLoginItem(item.IsChecked()) }},
		&mygo.MenuItem{Label: "检查更新…", Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCheckUpdate() }})
	if runtime.GOOS == "windows" {
		items = append(items, &mygo.MenuItem{Label: "网络修复…", Click: func(*mygo.MenuItem, *mygo.Window) { go d.repairFromTray() }})
	}
	return append(items, mygo.Separator(), &mygo.MenuItem{Label: "退出 YouYu", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }})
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
		d.runTrayOperation("repair")
	case 1:
		core.relaunch.Store(true)
		mygo.App.Quit()
	}
}

func (d *Desktop) runTrayCheckUpdate() {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	_ = manageUpdate(ctx, false)
	st := updateState()
	if st.Status == "available" {
		d.openSettingsFromMenu()
		return
	}
	msg := st.Message
	if msg == "" {
		msg = "已是最新版本"
	}
	_, _ = mygo.Dialog.Message(mygo.MessageOptions{
		Type:    mygo.MessageInfo,
		Title:   "软件更新",
		Message: msg,
		Buttons: []string{"好"},
	})
}

func (d *Desktop) dockPetBottomRightLocked() {
	if d.pet == nil {
		d.showPetLocked(false)
	}
	if d.pet == nil {
		return
	}
	a := d.petDisplay.WorkArea
	pos := mygo.Rectangle{X: a.X + a.Width - 190, Y: a.Y + a.Height - 212, Width: 190, Height: 212}
	d.pet.SetPosition(pos.X, pos.Y)
	d.petBounds = pos
	d.setState("edgeRight")
	d.steps = nil
	d.drag = nil
	d.layoutNotice()
	d.savePosition()
}

func (d *Desktop) scheduleTrayRefresh() {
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
	return v.Status == other.Status && v.TUN == other.TUN && v.Mode == other.Mode && v.Strategy == other.Strategy &&
		v.CurrentNode == other.CurrentNode && v.OpenAtLogin == other.OpenAtLogin && v.Ports == other.Ports &&
		v.CurrentDelay == other.CurrentDelay && v.FastestName == other.FastestName && slices.Equal(v.Nodes, other.Nodes)
}

func newTrayRefresh(snapshot biz.AppSnapshot) *trayRefresh {
	view := traySnapshotView{revision: snapshot.NodesRevision, Status: snapshot.Status, Mode: snapshot.Mode, Strategy: snapshot.Strategy, CurrentNode: snapshot.CurrentNode}
	view.TUN = snapshot.Features.TUNEnabled
	view.Traffic.TodayUpload = snapshot.Traffic.TodayUpload
	view.Traffic.TodayDownload = snapshot.Traffic.TodayDownload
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
	if v.revision == 0 || v.revision != previous.revision || v.CurrentNode != previous.CurrentNode {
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
	view.Ports.MixedPort = engine.MixedPort()
	// Install in order on the desktop loop alongside the ten-second samples.
	_, _ = d.perform(context.Background(), func() (DesktopReply, error) {
		if !d.stopping.Load() {
			// Network activity never needs to query login items.
			view.OpenAtLogin = d.renderedTray.OpenAtLogin
			if d.renderedTray.sameMenu(view) {
				d.updateTrayUsage(view.Traffic.TodayUpload, view.Traffic.TodayDownload)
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

// Run only on activation or menu access, and once after an explicit change.
func (d *Desktop) refreshLoginItem() {
	if d.stopping.Load() || d.changingLogin.Load() || d.menu == nil {
		return
	}
	enabled := mygo.App.OpenAtLogin()
	item := d.menu.ItemByID("login")
	if item == nil || (enabled == d.renderedTray.OpenAtLogin && enabled == item.IsChecked()) {
		return
	}
	d.renderedTray.OpenAtLogin = enabled
	item.SetChecked(enabled)
	if runtime.GOOS == "windows" {
		d.tray.SetMenu(d.menu)
	}
}

func (d *Desktop) changeLoginItem(wanted bool) {
	if !d.changingLogin.CompareAndSwap(false, true) {
		return
	}
	go func() {
		message := ""
		if !verifyWindow {
			if wanted {
				message = loginConflict(true)
			}
			if message == "" && !d.stopping.Load() {
				if err := mygo.App.SetOpenAtLogin(wanted); err != nil {
					message = "请在系统设置的登录项中检查 YouYu"
				}
			}
			if message == "" && !wanted && runtime.GOOS == "windows" {
				message = disableLegacyLogin()
			}
		}
		d.action(func() {
			d.changingLogin.Store(false)
			d.refreshLoginItem()
			if message != "" {
				go func() {
					_, _ = mygo.Dialog.Message(mygo.MessageOptions{
						Type: mygo.MessageWarning, Title: "登录时启动",
						Message: message, Buttons: []string{"好"},
					})
				}()
			}
		})
	}()
}

func (d *Desktop) setTrayMenu(view traySnapshotView) {
	d.renderedTray = view
	d.menu = mygo.NewMenu(buildProductTrayItems(d, view))
	d.tray.SetMenu(d.menu)
	d.tray.SetIcon(trayIcon(view.Status == "running"), runtime.GOOS == "darwin")
	d.tray.SetToolTip(formatTrayTooltip(view))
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

func (d *Desktop) runTrayCall(method string, args ...any) {
	_, err := service.call(context.Background(), method, args...)
	d.action(func() {
		if d.main != nil && d.mainReady {
			_ = SnapshotChanged.Emit(d.main, true)
		}
	})
	d.scheduleTrayRefresh()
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
}
