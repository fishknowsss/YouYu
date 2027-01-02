package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/install"
)

func TestStartupMessage(t *testing.T) {
	msg := "请先在旧版中关闭代理并退出，再启动新版"
	if startupMessage(errors.New(msg)) != msg {
		t.Fatal("lost migration guidance")
	}
	if got := startupMessage(&os.PathError{Op: "open", Path: "private-path", Err: os.ErrPermission}); strings.Contains(got, "private-path") || got == "" {
		t.Fatal("unsafe disk failure detail")
	}
}

func TestDesktopPermissions(t *testing.T) {
	want := map[string][]string{
		"main":    {"role", "mainReady", "hideMain"},
		"pet":     {}, // no web page or IPC on the native overlay
		"notice":  {},
		"unknown": {},
	}
	ops := []string{"role", "wave", "startDrag", "stopDrag", "passthrough", "showMain", "hideMain", "petState", "notice", "acknowledge", "publishNotice", "hitRegion", "petMenu", "start", "installUpdate", "garbage", "mainReady"}
	for role, permitted := range want {
		for _, op := range ops {
			expected := false
			for _, p := range permitted {
				if p == op {
					expected = true
				}
			}
			if allowedDesktop(role, op) != expected {
				t.Errorf("%s/%s permission differs", role, op)
			}
		}
	}
	d := &Desktop{}
	if _, err := d.Invoke(context.Background(), "role", DesktopInput{}); err == nil {
		t.Fatal("accepted a call without a native caller")
	}
}

func TestInitialLoginPublication(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d := &Desktop{}
		release := make(chan struct{})
		d.readInitialLogin(func() bool { <-release; return true })
		synctest.Wait()
		select {
		case <-d.initialLogin:
			t.Error("login state published before the read finished")
		default:
		}
		close(release)
		<-d.initialLogin
		if !d.loginEnabled.Load() {
			t.Fatal("menu built with stale login state")
		}
	})
}

func TestInitialLoginMenu(t *testing.T) {
	for _, mode := range []string{"on", "off", "exit", "write", "already known"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				d := &Desktop{requests: make(chan desktopRequest, 4), stop: make(chan struct{})}
				release := make(chan struct{})
				d.readInitialLogin(func() bool { <-release; return mode != "off" })
				if mode == "already known" {
					close(release)
					<-d.initialLogin
				}
				d.prepareLoginItem()
				d.renderedTray.OpenAtLogin = !d.loginPending && d.loginEnabled.Load()
				d.menu = mygo.NewMenu(buildProductTrayItems(d, d.renderedTray))
				login := d.menu.ItemByID("login")
				if mode == "already known" {
					if !login.IsEnabled() || !login.IsChecked() {
						t.Fatal("lost known state")
					}
					return
				}
				if login.IsEnabled() || login.IsChecked() || !d.menu.ItemByID("open").IsEnabled() {
					t.Fatal("unexpected startup menu state")
				}
				d.menu = mygo.NewMenu(buildProductTrayItems(d, d.renderedTray))
				login = d.menu.ItemByID("login")
				d.refreshLoginItem()
				writes := 0
				if mode == "exit" || mode == "write" {
					go func() {
						if err := d.writeLoginItem(func() (bool, string) { writes++; return false, "" }); err != nil {
							t.Error(err)
						}
					}()
					synctest.Wait()
					if writes != 0 || !d.changingLogin.Load() {
						t.Fatal("write raced the initial read")
					}
				}
				if mode == "exit" {
					d.shutdown()
				}
				close(release)
				synctest.Wait()
				if mode == "exit" {
					if len(d.requests) != 0 || writes != 0 || d.loginEnabled.Load() {
						t.Fatal("work published after exit")
					}
					return
				}
				for len(d.requests) > 0 {
					r := <-d.requests
					reply, err := r.fn()
					r.result <- desktopResult{reply, err}
				}
				if d.loginPending || !login.IsEnabled() || login.IsChecked() != (mode == "on") || d.renderedTray.OpenAtLogin != login.IsChecked() || (writes == 1) != (mode == "write") {
					t.Fatalf("unexpected final state: %t writes: %d", login.IsChecked(), writes)
				}
			})
		})
	}
}

func TestLoginRefreshDuringReopen(t *testing.T) {
	for _, mode := range []string{"refresh", "write", "exit"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			slow := make(chan struct{})
			start := make(chan struct{})
			d := &Desktop{requests: make(chan desktopRequest, 1), stop: make(chan struct{})}
			d.readInitialLogin(func() bool {
				if calls.Add(1) == 1 {
					return false
				}
				close(start)
				<-slow
				return true
			})
			<-d.initialLogin
			d.menu = &mygo.Menu{}
			d.refreshLoginItem()
			<-start
			d.refreshLoginItem()
			if calls.Load() != 2 {
				t.Fatal("duplicate focus read")
			}
			switch mode {
			case "refresh":
				close(slow)
				select {
				case req := <-d.requests:
					if !d.loginEnabled.Load() {
						t.Fatal("login value not updated")
					}
					req.result <- desktopResult{}
				case <-time.After(time.Second):
					t.Fatal("menu was not refreshed")
				}
			case "exit":
				d.shutdown()
				close(slow)
				d.loginReadMu.Lock()
				defer d.loginReadMu.Unlock()
				if d.loginEnabled.Load() || len(d.requests) > 0 {
					t.Fatal("published after exit")
				}
			case "write":
				done := make(chan error, 1)
				go func() { done <- d.writeLoginItem(func() (bool, string) { return false, "failed" }) }()
				until := time.Now().Add(time.Second)
				for !d.changingLogin.Load() && time.Now().Before(until) {
					runtime.Gosched()
				}
				waiting := d.changingLogin.Load()
				close(slow)
				if err := <-done; !waiting || err == nil || err.Error() != "failed" || d.loginEnabled.Load() {
					t.Fatal("old value defeated readback", err)
				}
				d.shutdown()
			}
		})
	}
}

func TestDesktopInstanceIntent(t *testing.T) {
	before := quitAppFn
	t.Cleanup(func() { quitAppFn = before })
	quits := 0
	quitAppFn = func() { quits++ }
	d := &Desktop{requests: make(chan desktopRequest, 1)}
	if !d.handleInstance([]string{"--mygo-opened-at-login"}) || len(d.requests) != 0 || quits != 0 {
		t.Fatal("login handoff activated the main window or quit")
	}
	if !d.handleInstance([]string{install.QuitArgument}) || len(d.requests) != 0 || quits != 1 {
		t.Fatal("setup quit must not reveal the window")
	}
	if !d.handleInstance(nil) || len(d.requests) != 1 {
		t.Fatal("foreground launch not delivered")
	}
}

func TestDesktopCancellationAndStop(t *testing.T) {
	d := &Desktop{requests: make(chan desktopRequest), stop: make(chan struct{}), done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	if _, err := d.perform(ctx, func() (DesktopReply, error) { called = true; return DesktopReply{}, nil }); err != context.Canceled || called {
		t.Fatalf("canceled action ran: %v", err)
	}
	d.shutdown()
	if _, err := d.perform(context.Background(), func() (DesktopReply, error) { called = true; return DesktopReply{}, nil }); err == nil || called {
		t.Fatal("stopped controller accepted work")
	}
	d.shutdown() // idempotent, including tray destruction and cancellation
	go d.run()
	select {
	case <-d.done:
	case <-time.After(time.Second):
		t.Fatal("controller did not stop")
	}
}

func TestDesktopHibernateConfigAndRoleConcurrency(t *testing.T) {
	d := &Desktop{}
	if got := d.hibernateGrace(); got != 1500*time.Millisecond {
		t.Fatalf("default hibernateGrace = %v, want 1.5s", got)
	}
	t.Setenv("YOUYU_MAIN_HIBERNATE_MS", "250")
	if d.hibernateGrace() != 1500*time.Millisecond {
		t.Fatal("acceptance override affected product")
	}
	d.hibernateArmed.Store(true)
	if got := d.hibernateGrace(); got != 250*time.Millisecond {
		t.Fatalf("env hibernateGrace = %v, want 250ms", got)
	}
	t.Setenv("YOUYU_MAIN_HIBERNATE_MS", "10")
	if got := d.hibernateGrace(); got != 1500*time.Millisecond {
		t.Fatalf("clamped hibernateGrace = %v, want 1.5s", got)
	}
	w1 := new(mygo.Window)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			d.setWindowRole(w1, "main")
			d.clearWindowRole(w1, "main")
		}
	}()
	for i := 0; i < 200; i++ {
		_ = d.roleOf(w1)
		_ = d.isMainWindow(w1)
		_ = d.mainWindow()
		_ = d.petWindow()
	}
	<-done
}

func TestPetMixedScale(t *testing.T) {
	base := mygo.Rectangle{Width: 1920, Height: 1080}
	two := mygo.Rectangle{X: 960, Width: 1280, Height: 720}
	first := mygo.Display{ID: 1, Label: "first", Bounds: base, WorkArea: base, ScaleFactor: 1}
	second := mygo.Display{ID: 2, Label: "second", Bounds: two, WorkArea: two, ScaleFactor: 2}
	screens := []mygo.Display{first, second}
	from := mygo.Rectangle{X: 1680, Y: 320, Width: 190, Height: 212}
	// Physical x=2400 belongs to monitor 2. Its logical x=1200 is
	// also inside monitor 1. Keep the same 90x100 grab offset.
	to := draggedPet(from, mygo.Point{X: 1770, Y: 420}, mygo.Point{X: 2400, Y: 800}, 1, 2, two)
	if to.X != 1110 || to.Y != 300 ||
		chooseDisplay(screens, 2, "first", to) != second || chooseDisplay(screens, 0, "second", to) != second ||
		chooseDisplay(screens[:1], 0, "second", to) != first {
		t.Fatal("ambiguous monitor or drag anchor", to)
	}
	left := mygo.Rectangle{X: -1280, Y: -100, Width: 1280, Height: 720}
	back := draggedPet(to, mygo.Point{X: 2400, Y: 800}, mygo.Point{X: -870, Y: 264}, 2, 1.5, left)
	if back.X != -670 || back.Y != 76 {
		t.Fatal("negative monitor coordinates", back)
	}
}

func TestPetSnapAndClamp(t *testing.T) {
	a := mygo.Rectangle{X: -1440, Y: 30, Width: 1440, Height: 870}
	for _, tc := range []struct {
		x, y, wantX, wantY int
		state              string
	}{
		{-1400, 400, -1440, 400, "edgeLeft"}, {-200, 400, -190, 400, "edgeRight"},
		{-800, 55, -800, 30, "topSleep"}, {-800, 660, -800, 688, "bottomSleep"},
		{-1430, 680, -1440, 688, "edgeLeft"}, {-800, 300, -800, 300, "fallRecover"},
		{-2000, -200, -1440, 30, "edgeLeft"},
	} {
		b, s := settlePet(mygo.Rectangle{X: tc.x, Y: tc.y, Width: 190, Height: 212}, a)
		if b.X != tc.wantX || b.Y != tc.wantY || s != tc.state {
			t.Errorf("(%d,%d) => %+v %s", tc.x, tc.y, b, s)
		}
	}
}

// Inputs and expected results captured directly from v1.8.7 windowSizing.ts
// and noticePlacement.ts before retirement. Includes negative monitor origins.
func TestWindowsGeometryCompatibility(t *testing.T) {
	var cases struct {
		Notices  []struct{ Pet, Area, Expected mygo.Rectangle }
		Displays []struct {
			Size, WorkAreaSize size
			Expected           metrics
		}
	}
	data, err := os.ReadFile("testdata/windows-v1.8.7.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases.Displays) != 12 {
		t.Fatal("incomplete geometry data")
	}
	displayCases := []struct {
		name string
		in   display
		want metrics
	}{
		{
			name: "macbook_14_retina",
			in:   display{size{1512, 982}, size{1512, 900}},
			want: metrics{Width: 900, Height: 600, MinWidth: 900, MinHeight: 600, ZoomFactor: 1},
		},
		{
			name: "macbook_13_air",
			in:   display{size{1440, 900}, size{1440, 830}},
			want: metrics{Width: 900, Height: 600, MinWidth: 900, MinHeight: 600, ZoomFactor: 1},
		},
		{
			name: "windows_1080p_100",
			in:   display{size{1920, 1080}, size{1920, 1040}},
			want: metrics{Width: 900, Height: 600, MinWidth: 900, MinHeight: 600, ZoomFactor: 1},
		},
		{
			name: "windows_1080p_125",
			in:   display{size{1536, 864}, size{1536, 824}},
			want: metrics{Width: 900, Height: 600, MinWidth: 900, MinHeight: 600, ZoomFactor: 1},
		},
		{
			name: "windows_1080p_150",
			in:   display{size{1280, 720}, size{1280, 680}},
			want: metrics{Width: 900, Height: 600, MinWidth: 900, MinHeight: 600, ZoomFactor: 1},
		},
		{
			name: "large_2k_native_clarity",
			in:   display{size{2560, 1440}, size{2560, 1400}},
			want: metrics{Width: 900, Height: 600, MinWidth: 900, MinHeight: 600, ZoomFactor: 1},
		},
		{
			name: "large_4k_native_clarity",
			in:   display{size{3840, 2160}, size{3840, 2100}},
			want: metrics{Width: 900, Height: 600, MinWidth: 900, MinHeight: 600, ZoomFactor: 1},
		},
		{
			name: "small_work_area_height_constrained",
			in:   display{size{1920, 1080}, size{1200, 500}},
			want: metrics{Width: 750, Height: 500, MinWidth: 750, MinHeight: 500, ZoomFactor: float64(750) / 900},
		},
		{
			name: "small_work_area_width_constrained",
			in:   display{size{1920, 1080}, size{640, 480}},
			want: metrics{Width: 640, Height: 427, MinWidth: 640, MinHeight: 427, ZoomFactor: float64(640) / 900},
		},
		{
			name: "compact_1024x576",
			in:   display{size{1024, 576}, size{1024, 552}},
			want: metrics{Width: 828, Height: 552, MinWidth: 828, MinHeight: 552, ZoomFactor: float64(828) / 900},
		},
		{
			name: "zero_display_fallback",
			in:   display{size{0, 0}, size{0, 0}},
			want: metrics{Width: 900, Height: 600, MinWidth: 900, MinHeight: 600, ZoomFactor: 1},
		},
	}
	for _, tc := range displayCases {
		got, err := calculate(tc.in)
		if err != nil || got != tc.want {
			t.Errorf("%s (%+v): got %+v, want %+v, err=%v", tc.name, tc.in, got, tc.want, err)
		}
	}
}

func TestTrayKeepsOnlyVisibleNodes(t *testing.T) {
	snap := biz.AppSnapshot{Status: "running", CurrentNode: "已选", Features: biz.FeatureSettings{SystemProxyEnabled: true}}
	for i := range 64 {
		snap.Nodes = append(snap.Nodes, biz.ProxyNode{Name: fmt.Sprintf("节点%d", i), Delay: 100})
	}
	snap.Nodes = append(snap.Nodes, biz.ProxyNode{Name: "已选", Active: true, Delay: 220}, biz.ProxyNode{Name: "快", Delay: 12}, biz.ProxyNode{Name: "DIRECT"})
	menu := newTrayRefresh(snap).menuView()
	if len(menu.Nodes) != trayRegionNodeLimit || cap(menu.Nodes) != trayRegionNodeLimit || menu.Nodes[0].Name != "快" || menu.FastestName != "快" || menu.Nodes[trayRegionNodeLimit-1].Name != fmt.Sprintf("节点%d", trayRegionNodeLimit-2) {
		t.Fatalf("speed or subscription order changed: len=%d cap=%d first=%+v last=%+v", len(menu.Nodes), cap(menu.Nodes), menu.Nodes[0], menu.Nodes[len(menu.Nodes)-1])
	}
	if got := formatTrayTooltip(menu); got != "YouYu · 已选 (220 ms)" {
		t.Fatal(got)
	}
	snap.Nodes[63].Delay++
	if !menu.sameMenu(newTrayRefresh(snap).menuView()) {
		t.Fatal("off-menu changes rebuilt the tray")
	}
	snap.Nodes[64].Delay++
	if menu.sameMenu(newTrayRefresh(snap).menuView()) {
		t.Fatal("off-menu active delay ignored")
	}
}

func TestTrayReusesOnlyCurrentNodes(t *testing.T) {
	snap := biz.AppSnapshot{Status: "running", NodesRevision: 7, CurrentNode: "a", Nodes: []biz.ProxyNode{{Name: "a", Active: true, Delay: 150}, {Name: "b", Delay: 2}}}
	first := newTrayRefresh(snap).menuView()
	snap.Mode = "direct"
	snap.Traffic.TodayDownload = 123
	next := newTrayRefresh(snap).resolveMenu(first)
	if &next.Nodes[0] != &first.Nodes[0] || next.Mode != "direct" || next.Traffic.TodayDownload != 123 {
		t.Fatal("unchanged rows or live fields not reused correctly")
	}
	snap.CurrentNode = "b"
	snap.Nodes[0].Active, snap.Nodes[1].Active = false, true
	switched := newTrayRefresh(snap).resolveMenu(next)
	if switched.CurrentDelay != 2 || !switched.Nodes[0].Active || next.Nodes[0].Active {
		t.Fatal("stale active node")
	}
	snap.NodesRevision++
	snap.Nodes[1].Delay = 3
	rechecked := newTrayRefresh(snap).resolveMenu(switched)
	if rechecked.CurrentDelay != 3 {
		t.Fatal("stale delay")
	}
	snap.Strategy = "auto"
	rechecked.Strategy = "manual"
	autoMenu := newTrayRefresh(snap).resolveMenu(rechecked)
	if autoMenu.Strategy != "auto" || &autoMenu.Nodes[0] == &rechecked.Nodes[0] {
		t.Fatal("strategy change reused stale menu nodes")
	}
}

func TestBuildProductTrayItems(t *testing.T) {
	delaySlow := 120
	delayFast := 42
	view := traySnapshotView{
		Status:      "running",
		Mode:        "global",
		Strategy:    "manual",
		CurrentNode: "香港 01",
	}
	view.Traffic.TodayUpload = 3_670_016
	view.Traffic.TodayDownload = 495_242_445
	view = (&trayRefresh{view: view, nodes: []biz.ProxyNode{
		{Name: "自动节点"},
		{Name: "自动选择"},
		{Name: "日本 01", Delay: delaySlow},
		{Name: "香港 01", Delay: delayFast, Active: true},
	}}).menuView()

	if got := formatTrayStatusLine(view); got != "已连接 · 香港 01 · 42 ms（全局）" {
		t.Fatalf("unexpected status line: %q", got)
	}
	if got := formatTrayDetailLine(view); got != "今日流量  ↑ 3.5MB · ↓ 472.3MB" {
		t.Fatalf("unexpected detail line: %q", got)
	}
	if got := formatTrayTooltip(view); got != "YouYu · 香港 01 (42 ms)" {
		t.Fatalf("unexpected tooltip: %q", got)
	}
	other := view
	view.OpenAtLogin = true
	if view.sameMenu(other) {
		t.Fatal("login preference did not update tray")
	}
	other = view
	other.Traffic.TodayUpload++
	if !view.sameMenu(other) {
		t.Fatal("traffic rebuilt all menu items")
	}
	other.Nodes = append([]trayNodeView(nil), view.Nodes...)
	other.Nodes[0].Delay = delayFast
	if !view.sameMenu(other) {
		t.Fatal("identical delay invalidated the node menu")
	}
	other.Nodes[0].Delay++
	if view.sameMenu(other) {
		t.Fatal("new delay ignored")
	}
	items := buildProductTrayItems(&Desktop{petVisible: true}, view)
	var labels []string
	for _, it := range items {
		if it.Type == mygo.MenuItemSeparator {
			labels = append(labels, "---")
		} else {
			labels = append(labels, it.Label)
		}
	}
	wantLabels := []string{
		"已连接 · 香港 01 · 42 ms（全局）",
		"今日流量  ↑ 3.5MB · ↓ 472.3MB",
		"---",
		"停止代理",
		"切换节点",
		"代理模式",
		"TUN 模式",
		"---",
		"隐藏桌宠",
		"登录时启动",
		"检查更新…",
		"设置…",
		"网络修复…",
		"---",
		"打开界面",
		"退出 YouYu",
	}
	if !slices.Equal(labels, wantLabels) {
		t.Fatalf("tray menu order = %v, want %v", labels, wantLabels)
	}
	if !items[0].Disabled || !items[1].Disabled {
		t.Fatalf("expected status and usage items disabled")
	}
	findItem := func(label string) *mygo.MenuItem {
		for _, it := range items {
			if it.Label == label {
				return it
			}
		}
		t.Fatalf("missing tray item %q", label)
		return nil
	}
	for _, forbidden := range []string{"启动代理", "打开 YouYu", "移到右下角"} {
		if slices.ContainsFunc(items, func(item *mygo.MenuItem) bool { return item.Label == forbidden }) {
			t.Fatalf("forbidden tray item %q present", forbidden)
		}
	}
	if slices.ContainsFunc(items, func(item *mygo.MenuItem) bool { return strings.Contains(item.Label, "复制终端代理命令") }) {
		t.Fatal("terminal proxy copy command should be removed from tray menu")
	}
	if findItem("停止代理").Disabled {
		t.Fatal("stop item should be enabled while running")
	}
	modeMenu := findItem("代理模式").Submenu
	if len(modeMenu) != 3 || !modeMenu[1].Checked || modeMenu[1].Label != "全局" {
		t.Fatalf("unexpected mode submenu: %+v", modeMenu)
	}
	nodeMenu := findItem("切换节点").Submenu
	if len(nodeMenu) != 5 || nodeMenu[0].Label != "自动节点" || nodeMenu[0].Checked || nodeMenu[1].Label != "全部测速" {
		t.Fatalf("unexpected automatic actions: %+v", nodeMenu)
	}
	if !nodeMenu[3].Checked || nodeMenu[3].Label != "香港 01 · 42 ms · 最快" || nodeMenu[4].Label != "日本 01 · 120 ms" {
		t.Fatal("missing checked node, fastest marker or measured delay")
	}
	if !slices.ContainsFunc(items, func(it *mygo.MenuItem) bool { return it.Label == "网络修复…" }) {
		t.Fatal("network repair action missing from main tray menu")
	}
}

func TestQuickMenuStates(t *testing.T) {
	labels := func(items []*mygo.MenuItem) []string {
		var out []string
		for _, item := range items {
			if item.Label != "" {
				out = append(out, item.Label)
			}
		}
		return out
	}
	d := &Desktop{}
	v := traySnapshotView{Status: "stopped"}
	menu := labels(buildProductTrayItems(d, v))
	if !slices.Contains(menu, "启动代理") || !slices.Contains(menu, "显示桌宠") || slices.Contains(menu, "隐藏桌宠") || slices.Contains(menu, "切换节点") {
		t.Fatal(menu)
	}
	v.Status = "failed"
	if !slices.Contains(labels(buildProductTrayItems(d, v)), "重试恢复") {
		t.Fatal("no restore")
	}
	d.petVisible = true
	v.Status = "running"
	v.Mode = "direct"
	v.CurrentNode = "unused"
	v.Nodes = []trayNodeView{{Name: "unused"}}
	menu = labels(buildQuickMenu(d, v, true))
	if !slices.Equal(menu, []string{"已连接 · 直连模式", "停止代理", "代理模式", "打开界面", "隐藏桌宠"}) {
		t.Fatal(menu)
	}
	menu = labels(buildProductTrayItems(d, v))
	if !slices.Contains(menu, "隐藏桌宠") || slices.Contains(menu, "显示桌宠") || slices.Contains(menu, "移到右下角") {
		t.Fatal(menu)
	}
	snap := biz.AppSnapshot{Status: "running", CurrentNode: "N49", Strategy: "manual", Nodes: []biz.ProxyNode{{Name: "自动节点"}, {Name: "自动选择"}, {Name: "DIRECT"}, {Name: "REJECT"}}}
	for i := range 50 {
		snap.Nodes = append(snap.Nodes, biz.ProxyNode{Name: fmt.Sprintf("N%d", i), Delay: i + 1})
	}
	nodes := trayNodeItems(d, newTrayRefresh(snap).menuView())
	if len(nodes) != 12 || nodes[0].Label != "自动节点" || nodes[3].Label != "N49 · 50 ms" || !nodes[3].Checked || nodes[11].Label != "更多节点" || len(nodes[11].Submenu) != trayRegionNodeLimit-8 {
		t.Fatal(labels(nodes))
	}
}

func TestDesktopPetEnabledBidirectionalSyncAndVerifyGuard(t *testing.T) {
	if !initialPetVisible(biz.AppSettings{FeatureSettings: biz.FeatureSettings{DesktopPetEnabled: true}}, true, true) {
		t.Fatal("expected initialPetVisible true when setting enabled")
	}
	if initialPetVisible(biz.AppSettings{FeatureSettings: biz.FeatureSettings{DesktopPetEnabled: false}}, true, true) {
		t.Fatal("expected initialPetVisible false when setting disabled")
	}
	if !initialPetVisible(biz.AppSettings{FeatureSettings: biz.FeatureSettings{DesktopPetEnabled: false}}, true, false) {
		t.Fatal("verifyWindow (non-lazy) startup must still create pet window eagerly")
	}

	origSync := syncDesktopPetSettingFn
	origVerify := verifyWindow
	t.Cleanup(func() {
		syncDesktopPetSettingFn = origSync
		verifyWindow = origVerify
	})

	synced := make(chan bool, 8)
	syncDesktopPetSettingFn = func(enabled bool) { synced <- enabled }
	verifyWindow = false

	var opened int
	d := &Desktop{
		petVisible: true,
		openPetWindowFn: func(*Desktop) *petWindow {
			opened++
			return nil
		},
	}

	// 1. Settings -> Desktop (hide & show): updates petVisible without calling syncDesktopPetSettingFn (no loop).
	d.applySettingsChangedLocked(biz.AppSettings{FeatureSettings: biz.FeatureSettings{DesktopPetEnabled: false}})
	if d.petVisible {
		t.Fatal("applySettingsChangedLocked(false) did not hide pet")
	}
	d.applySettingsChangedLocked(biz.AppSettings{FeatureSettings: biz.FeatureSettings{DesktopPetEnabled: true}})
	if !d.petVisible || opened != 1 {
		t.Fatalf("applySettingsChangedLocked(true) did not show pet: visible=%t opened=%d", d.petVisible, opened)
	}
	select {
	case v := <-synced:
		t.Fatalf("settings-initiated change looped back into saveSettings(%t)", v)
	case <-time.After(30 * time.Millisecond):
	}

	// 2. Tray/Pet manual toggle -> Settings: queues async sync, and subsequent echo does not loop.
	d.hidePetLocked(true)
	if d.petVisible {
		t.Fatal("hidePetLocked did not hide pet")
	}
	select {
	case got := <-synced:
		if got {
			t.Fatal("expected syncDesktopPetSetting(false), got true")
		}
	case <-time.After(time.Second):
		t.Fatal("hidePetLocked(true) did not sync desktopPetEnabled=false")
	}
	// Echo back from OnSettingsChanged is a no-op.
	d.applySettingsChangedLocked(biz.AppSettings{FeatureSettings: biz.FeatureSettings{DesktopPetEnabled: false}})
	d.showPetLocked(true)
	if !d.petVisible || opened != 2 {
		t.Fatalf("showPetLocked did not show pet: visible=%t opened=%d", d.petVisible, opened)
	}
	select {
	case got := <-synced:
		if !got {
			t.Fatal("expected syncDesktopPetSetting(true), got false")
		}
	case <-time.After(time.Second):
		t.Fatal("showPetLocked(true) did not sync desktopPetEnabled=true")
	}

	// 3. verifyWindow guard: applySettingsChangedLocked must not toggle pet visibility under verifyWindow.
	verifyWindow = true
	d.applySettingsChangedLocked(biz.AppSettings{FeatureSettings: biz.FeatureSettings{DesktopPetEnabled: false}})
	if !d.petVisible {
		t.Fatal("verifyWindow boundary violated by applySettingsChangedLocked")
	}
}

func TestCloseOrHideMainRespectsQuitSetting(t *testing.T) {
	origCheck := shouldQuitOnMainCloseFn
	origQuit := quitAppFn
	t.Cleanup(func() {
		shouldQuitOnMainCloseFn = origCheck
		quitAppFn = origQuit
	})

	d := &Desktop{}
	var quitCount int
	quitAppFn = func() { quitCount++ }

	// When closeBehavior == "quit", closeOrHideMainLocked (used by both Ctrl+W/hideMain and Cmd+W) quits.
	shouldQuitOnMainCloseFn = func() bool { return true }
	d.closeOrHideMainLocked()
	if quitCount != 1 {
		t.Fatalf("expected quitApp called once, got %d", quitCount)
	}

	// When closeBehavior != "quit", closeOrHideMainLocked hides instead of quitting.
	shouldQuitOnMainCloseFn = func() bool { return false }
	d.closeOrHideMainLocked()
	if quitCount != 1 {
		t.Fatalf("expected hide without quit, quitCount=%d", quitCount)
	}
}

func TestTrayLocalOnlyAndDirect(t *testing.T) {
	snap := biz.AppSnapshot{Status: "running", Mode: "rule", CurrentNode: "测试节点", Strategy: "manual"}
	menu := newTrayRefresh(snap).menuView()
	if !strings.Contains(formatTrayTooltip(menu), "仅本地端口") {
		t.Fatal("local port claimed system takeover")
	}
	snap.Strategy = "direct"
	view := newTrayRefresh(snap).menuView()
	if menu.sameMenu(view) || strings.Contains(formatTrayTooltip(view), "测试节点") {
		t.Fatal("stale node in direct mode")
	}
}
