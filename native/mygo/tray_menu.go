package main

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

type trayNodeView = biz.ProxyNode

type traySnapshotView struct {
	Status      string `json:"status"`
	Mode        string `json:"mode"`
	Strategy    string `json:"strategy"`
	CurrentNode string `json:"currentNode"`
	Ports       struct {
		MixedPort int `json:"mixedPort"`
	} `json:"ports"`
	Traffic struct {
		TodayUpload   int64 `json:"todayUpload"`
		TodayDownload int64 `json:"todayDownload"`
	} `json:"traffic"`
	Nodes []trayNodeView `json:"nodes"`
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

var trayState struct {
	mu          sync.Mutex
	lastDigest  string
	pending     *traySnapshotView
	refreshGate chan struct{}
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

func currentNodeDelay(v traySnapshotView) int {
	for _, n := range v.Nodes {
		if (n.Active || n.Name == v.CurrentNode) && n.Delay != nil && *n.Delay > 0 {
			return *n.Delay
		}
	}
	return 0
}

func formatTrayStatusLine(v traySnapshotView) string {
	switch v.Status {
	case "running":
		node := strings.TrimSpace(v.CurrentNode)
		if node == "" || node == "未连接" {
			return fmt.Sprintf("已连接（%s）", modeDisplayLabel(v.Mode))
		}
		if d := currentNodeDelay(v); d > 0 {
			return fmt.Sprintf("已连接  %s  %dms（%s）", node, d, modeDisplayLabel(v.Mode))
		}
		return fmt.Sprintf("已连接  %s（%s）", node, modeDisplayLabel(v.Mode))
	case "failed":
		return "连接异常"
	default:
		return "未连接"
	}
}

func formatTrayDetailLine(v traySnapshotView) string {
	if v.Traffic.TodayUpload > 0 || v.Traffic.TodayDownload > 0 {
		return fmt.Sprintf("今日流量 ↑ %s  ↓ %s", formatTrayBytes(v.Traffic.TodayUpload), formatTrayBytes(v.Traffic.TodayDownload))
	}
	if v.Status == "running" && v.Ports.MixedPort > 0 {
		return fmt.Sprintf("本地端口 127.0.0.1:%d", v.Ports.MixedPort)
	}
	return ""
}

func formatTrayTooltip(v traySnapshotView) string {
	if v.Status == "running" {
		node := strings.TrimSpace(v.CurrentNode)
		if node != "" && node != "未连接" {
			if d := currentNodeDelay(v); d > 0 {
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

func sortedTrayNodes(nodes []trayNodeView) ([]trayNodeView, string) {
	if len(nodes) == 0 {
		return nil, ""
	}
	type indexed struct {
		node  trayNodeView
		index int
	}
	wrapped := make([]indexed, len(nodes))
	validCount := 0
	bestName := ""
	bestDelay := int(^uint(0) >> 1)
	for i, n := range nodes {
		wrapped[i] = indexed{node: n, index: i}
		if !isTrayStrategyNode(n.Name) && n.Delay != nil && *n.Delay > 0 {
			validCount++
			if *n.Delay < bestDelay {
				bestDelay = *n.Delay
				bestName = n.Name
			}
		}
	}
	sort.SliceStable(wrapped, func(i, j int) bool {
		si := isTrayStrategyNode(wrapped[i].node.Name)
		sj := isTrayStrategyNode(wrapped[j].node.Name)
		if si != sj {
			return si
		}
		di := wrapped[i].node.Delay
		dj := wrapped[j].node.Delay
		vi := di != nil && *di > 0
		vj := dj != nil && *dj > 0
		if vi != vj {
			return vi
		}
		if vi && vj && *di != *dj {
			return *di < *dj
		}
		return wrapped[i].index < wrapped[j].index
	})
	out := make([]trayNodeView, len(wrapped))
	for i, w := range wrapped {
		out[i] = w.node
	}
	if validCount < 2 {
		bestName = ""
	}
	return out, bestName
}

func buildProductTrayItems(d *Desktop, v traySnapshotView, openAtLogin bool) []*mygo.MenuItem {
	running := v.Status == "running"
	mode := v.Mode
	if mode != "global" && mode != "direct" {
		mode = "rule"
	}
	strategy := v.Strategy
	if strategy != "manual" {
		strategy = "auto"
	}

	modeItems := []*mygo.MenuItem{
		{
			Label:   "规则模式",
			Type:    mygo.MenuItemRadio,
			Checked: mode == "rule",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go d.runTrayCall("saveSettings", `[{"mode":"rule"}]`)
			},
		},
		{
			Label:   "全局模式",
			Type:    mygo.MenuItemRadio,
			Checked: mode == "global",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go d.runTrayCall("saveSettings", `[{"mode":"global"}]`)
			},
		},
		{
			Label:   "直连模式",
			Type:    mygo.MenuItemRadio,
			Checked: mode == "direct",
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go d.runTrayCall("saveSettings", `[{"mode":"direct"}]`)
			},
		},
	}

	nodeItems := []*mygo.MenuItem{
		{
			Label:    "自动选优",
			Type:     mygo.MenuItemRadio,
			Checked:  strategy == "auto",
			Disabled: !running,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go d.runTrayCall("selectStrategy", `["auto"]`)
			},
		},
		{
			Label:    "选最快节点",
			Disabled: !running || len(v.Nodes) == 0,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go d.runTrayCall("selectBestAutoNode", `[]`)
			},
		},
		{
			Label:    "立即测速",
			Disabled: !running || len(v.Nodes) == 0,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				go d.runTrayCall("testAllNodes", `[]`)
			},
		},
	}
	if len(v.Nodes) > 0 {
		ordered, fastestName := sortedTrayNodes(v.Nodes)
		nodeItems = append(nodeItems, mygo.Separator())
		limit := len(ordered)
		if limit > 40 {
			limit = 40
		}
		for _, node := range ordered[:limit] {
			n := node
			label := n.Name
			if n.Delay != nil && *n.Delay > 0 {
				label = fmt.Sprintf("%s  %dms", n.Name, *n.Delay)
				if fastestName != "" && n.Name == fastestName {
					label += "  最快"
				}
			}
			encodedName, _ := json.Marshal([]string{n.Name})
			nodeItems = append(nodeItems, &mygo.MenuItem{
				Label:    label,
				Type:     mygo.MenuItemRadio,
				Checked:  strategy == "manual" && n.Active,
				Disabled: !running,
				Click: func(*mygo.MenuItem, *mygo.Window) {
					go d.runTrayCall("selectNode", string(encodedName))
				},
			})
		}
	} else {
		nodeItems = append(nodeItems, mygo.Separator(), &mygo.MenuItem{
			Label:    "启动后显示可用节点",
			Disabled: true,
		})
	}

	items := []*mygo.MenuItem{
		{Label: formatTrayStatusLine(v), Disabled: true},
	}
	if detail := formatTrayDetailLine(v); detail != "" {
		items = append(items, &mygo.MenuItem{Label: detail, Disabled: true})
	}
	items = append(items,
		mygo.Separator(),
		&mygo.MenuItem{Label: "打开窗口", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(d.showMain) }},
		&mygo.MenuItem{Label: "启动代理", Disabled: running, Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayOperation("start") }},
		&mygo.MenuItem{Label: "停止代理", Disabled: !running, Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayOperation("stop") }},
		&mygo.MenuItem{Label: "代理模式", Submenu: modeItems},
		&mygo.MenuItem{Label: "切换节点", Submenu: nodeItems},
		&mygo.MenuItem{
			Label:    "复制终端代理命令",
			Disabled: !running || v.Ports.MixedPort <= 0,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if v.Ports.MixedPort > 0 {
					mygo.Clipboard.WriteText(formatProxyExportCommand(v.Ports.MixedPort))
				}
			},
		},
		mygo.Separator(),
		&mygo.MenuItem{
			Label:   "登录时启动",
			Type:    mygo.MenuItemCheckbox,
			Checked: openAtLogin,
			Click: func(item *mygo.MenuItem, _ *mygo.Window) {
				wanted := item.IsChecked()
				go func() {
					if err := mygo.App.SetOpenAtLogin(wanted); err != nil {
						item.SetChecked(mygo.App.OpenAtLogin())
						_, _ = mygo.Dialog.Message(mygo.MessageOptions{
							Type:    mygo.MessageWarning,
							Title:   "登录时启动",
							Message: "请在系统设置的登录项中检查 YouYu",
							Buttons: []string{"好"},
						})
					}
					d.scheduleTrayRefresh()
				}()
			},
		},
		&mygo.MenuItem{Label: "打开设置…", Click: func(*mygo.MenuItem, *mygo.Window) { d.openSettingsFromMenu() }},
		&mygo.MenuItem{Label: "检查更新…", Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayCheckUpdate() }},
		mygo.Separator(),
		&mygo.MenuItem{Label: "显示桌宠", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(func() { d.showPetLocked(true) }) }},
		&mygo.MenuItem{Label: "右下贴边", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(d.dockPetBottomRightLocked) }},
		&mygo.MenuItem{Label: "隐藏桌宠", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(func() { d.hidePetLocked(true) }) }},
		mygo.Separator(),
		&mygo.MenuItem{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	)
	return items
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
		d.showPetLocked(true)
	}
	if d.pet == nil {
		return
	}
	a := mygo.Screen.DisplayMatching(d.pet.Bounds()).WorkArea
	pos := mygo.Rectangle{X: a.X + a.Width - 190, Y: a.Y + a.Height - 212, Width: 190, Height: 212}
	d.pet.SetPosition(pos.X, pos.Y)
	d.petBounds = pos
	d.setState("edgeRight")
	d.steps = nil
	d.drag = nil
	d.layoutNotice()
	_ = d.savePosition()
}

func (d *Desktop) scheduleTrayRefresh() {
	if d.stopping.Load() || d.tray == nil {
		return
	}
	trayState.mu.Lock()
	if trayState.refreshGate == nil {
		trayState.refreshGate = make(chan struct{}, 1)
		go d.trayRefreshWorker(trayState.refreshGate)
	}
	gate := trayState.refreshGate
	trayState.mu.Unlock()
	select {
	case gate <- struct{}{}:
	default:
	}
}

func (d *Desktop) trayRefreshWorker(gate <-chan struct{}) {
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
			d.applyTraySnapshot()
		}
	}
}

func traySnapshotDigest(v traySnapshotView, openAtLogin bool) string {
	digestBytes, _ := json.Marshal(struct {
		View        traySnapshotView `json:"v"`
		OpenAtLogin bool             `json:"l"`
	}{View: v, OpenAtLogin: openAtLogin})
	return string(digestBytes)
}

func trayView(snapshot biz.AppSnapshot) traySnapshotView {
	view := traySnapshotView{Status: snapshot.Status, Mode: snapshot.Mode, Strategy: snapshot.Strategy, CurrentNode: snapshot.CurrentNode, Nodes: snapshot.Nodes}
	view.Traffic.TodayUpload = snapshot.Traffic.TodayUpload
	view.Traffic.TodayDownload = snapshot.Traffic.TodayDownload
	return view
}

// Reuse only menu fields from an RPC already completed in this burst.
func rememberTraySnapshot(snapshot biz.AppSnapshot) {
	view := trayView(snapshot)
	trayState.mu.Lock()
	trayState.pending = &view
	trayState.mu.Unlock()
	desktop.scheduleTrayRefresh()
}

func (d *Desktop) applyTraySnapshot() {
	if d.stopping.Load() || d.tray == nil {
		return
	}
	service.mu.Lock()
	engine := service.engine
	service.mu.Unlock()
	if engine == nil {
		return
	}
	trayState.mu.Lock()
	pending := trayState.pending
	trayState.pending = nil
	trayState.mu.Unlock()
	var view traySnapshotView
	if pending != nil {
		view = *pending
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		snapshot, err := engine.ReadSnapshot(ctx)
		if err != nil {
			return
		}
		view = trayView(snapshot)
	}
	view.Ports.MixedPort = engine.MixedPort()
	openAtLogin := mygo.App.OpenAtLogin()
	digest := traySnapshotDigest(view, openAtLogin)
	trayState.mu.Lock()
	same := digest == trayState.lastDigest
	if !same {
		trayState.lastDigest = digest
	}
	trayState.mu.Unlock()
	if same {
		return
	}
	menu := mygo.NewMenu(buildProductTrayItems(d, view, openAtLogin))
	tip := formatTrayTooltip(view)
	d.action(func() {
		if d.tray == nil || d.stopping.Load() {
			return
		}
		d.menu = menu
		d.tray.SetMenu(menu)
		d.tray.SetToolTip(tip)
	})
}

func (d *Desktop) runTrayCall(method, args string) {
	_, err := service.call(context.Background(), method, json.RawMessage(args))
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
