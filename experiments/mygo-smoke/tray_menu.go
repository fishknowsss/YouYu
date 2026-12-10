package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

type traySnapshotView struct {
	Status      string `json:"status"`
	Mode        string `json:"mode"`
	Strategy    string `json:"strategy"`
	CurrentNode string `json:"currentNode"`
	Ports       struct {
		MixedPort int `json:"mixedPort"`
	} `json:"ports"`
	Nodes []struct {
		Name   string `json:"name"`
		Delay  *int   `json:"delay,omitempty"`
		Active bool   `json:"active,omitempty"`
	} `json:"nodes"`
}

func formatProxyExportCommand(port int) string {
	return fmt.Sprintf("export https_proxy=http://127.0.0.1:%d http_proxy=http://127.0.0.1:%d all_proxy=socks5://127.0.0.1:%d", port, port, port)
}

var trayState struct {
	mu          sync.Mutex
	lastDigest  string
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

func formatTrayStatusLine(v traySnapshotView) string {
	switch v.Status {
	case "running":
		node := strings.TrimSpace(v.CurrentNode)
		if node == "" || node == "未连接" {
			return fmt.Sprintf("已连接（%s）", modeDisplayLabel(v.Mode))
		}
		return fmt.Sprintf("已连接 · %s（%s）", node, modeDisplayLabel(v.Mode))
	case "failed":
		return "连接异常"
	default:
		return "未连接"
	}
}

func formatTrayTooltip(v traySnapshotView) string {
	if v.Status == "running" {
		node := strings.TrimSpace(v.CurrentNode)
		if node != "" && node != "未连接" {
			return "YouYu · " + node
		}
		return "YouYu · 已连接"
	}
	return "YouYu · 未连接"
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
	}
	if len(v.Nodes) > 0 {
		nodeItems = append(nodeItems, mygo.Separator())
		limit := len(v.Nodes)
		if limit > 40 {
			limit = 40
		}
		for _, node := range v.Nodes[:limit] {
			n := node
			label := n.Name
			if n.Delay != nil && *n.Delay > 0 {
				label = fmt.Sprintf("%s  %dms", n.Name, *n.Delay)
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
		mygo.Separator(),
		{Label: "打开窗口", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(d.showMain) }},
		{Label: "启动代理", Disabled: running, Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayOperation("start") }},
		{Label: "停止代理", Disabled: !running, Click: func(*mygo.MenuItem, *mygo.Window) { go d.runTrayOperation("stop") }},
		{Label: "代理模式", Submenu: modeItems},
		{Label: "切换节点", Submenu: nodeItems},
		{
			Label:    "复制终端代理命令",
			Disabled: !running || v.Ports.MixedPort <= 0,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				if v.Ports.MixedPort > 0 {
					mygo.Clipboard.WriteText(formatProxyExportCommand(v.Ports.MixedPort))
				}
			},
		},
		mygo.Separator(),
		{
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
				}()
			},
		},
		mygo.Separator(),
		{Label: "显示桌宠", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(func() { d.showPetLocked(true) }) }},
		{Label: "右下贴边", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(d.dockPetBottomRightLocked) }},
		{Label: "隐藏桌宠", Click: func(*mygo.MenuItem, *mygo.Window) { d.action(func() { d.hidePetLocked(true) }) }},
		mygo.Separator(),
		{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	}
	return items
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
	if productVersion == "" || d.stopping.Load() || d.tray == nil {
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
			d.applyTraySnapshot()
		}
	}
}

func (d *Desktop) applyTraySnapshot() {
	if d.stopping.Load() || d.tray == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	raw, err := service.call(ctx, "getSnapshot", json.RawMessage("[]"))
	if err != nil {
		return
	}
	var view traySnapshotView
	if json.Unmarshal(raw, &view) != nil {
		return
	}
	digestBytes, _ := json.Marshal(view)
	digest := string(digestBytes)
	trayState.mu.Lock()
	same := digest == trayState.lastDigest
	if !same {
		trayState.lastDigest = digest
	}
	trayState.mu.Unlock()
	if same {
		return
	}
	menu := mygo.NewMenu(buildProductTrayItems(d, view, mygo.App.OpenAtLogin()))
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

func shouldRefreshTrayAfterRPC(method string) bool {
	switch method {
	case "start", "stop", "restart", "repair", "saveSettings",
		"selectNode", "selectBestAutoNode", "selectStrategy",
		"testNode", "testAllNodes", "updateSubscription",
		"syncRemoteConfig", "registerTraffic":
		return true
	}
	return false
}
