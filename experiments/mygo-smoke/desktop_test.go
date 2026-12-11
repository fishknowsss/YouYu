package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func TestDesktopPermissions(t *testing.T) {
	want := map[string][]string{
		"main":    {"role", "wave", "startDrag", "stopDrag", "passthrough", "showMain", "petState", "notice", "acknowledge", "publishNotice", "mainReady"},
		"pet":     {"role", "wave", "startDrag", "stopDrag", "passthrough", "showMain", "petState", "hitRegion", "petMenu"},
		"notice":  {"role", "notice", "acknowledge"},
		"unknown": {},
	}
	ops := []string{"role", "wave", "startDrag", "stopDrag", "passthrough", "showMain", "petState", "notice", "acknowledge", "publishNotice", "hitRegion", "petMenu", "start", "installUpdate", "garbage", "mainReady"}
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
	if got := d.hibernateGrace(); got != 20*time.Second {
		t.Fatalf("default hibernateGrace = %v, want 20s", got)
	}
	t.Setenv("YOUYU_MAIN_HIBERNATE_MS", "250")
	if got := d.hibernateGrace(); got != 250*time.Millisecond {
		t.Fatalf("env hibernateGrace = %v, want 250ms", got)
	}
	t.Setenv("YOUYU_MAIN_HIBERNATE_MS", "10")
	if got := d.hibernateGrace(); got != 20*time.Second {
		t.Fatalf("clamped hibernateGrace = %v, want 20s", got)
	}
	w1, w2 := new(mygo.Window), new(mygo.Window)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 200; i++ {
			d.setWindowRole(w1, "main")
			d.setWindowRole(w2, "pet")
			d.clearWindowRole(w1, "main")
			d.clearWindowRole(w2, "pet")
		}
	}()
	for i := 0; i < 200; i++ {
		_ = d.roleOf(w1)
		_ = d.isMainWindow(w1)
		_ = d.mainWindow()
		_ = d.petWindow()
		_ = d.noticeWindow()
	}
	<-done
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

func TestNoticeGeometryMatchesWindows(t *testing.T) {
	// The oracle calls the existing release function, not another copy of its math.
	type rect struct {
		X      int `json:"x"`
		Y      int `json:"y"`
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	type fixture struct {
		Pet  rect `json:"pet"`
		Area rect `json:"area"`
	}
	fixtures := []fixture{}
	for _, a := range []rect{{0, 25, 1512, 920}, {-1920, -100, 1920, 1040}, {0, 0, 480, 320}} {
		for _, x := range []int{a.X, a.X + a.Width/2 - 95, a.X + a.Width - 190} {
			for _, y := range []int{a.Y, a.Y + a.Height/2 - 106, a.Y + a.Height - 212} {
				fixtures = append(fixtures, fixture{rect{x, y, 190, 212}, a})
			}
		}
	}
	data, _ := json.Marshal(fixtures)
	cmd := exec.Command("node", "geometry-oracle.mjs")
	cmd.Stdin = bytes.NewReader(data)
	output, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var expected []rect
	if err := json.Unmarshal(output, &expected); err != nil {
		t.Fatal(err)
	}
	if len(expected) != len(fixtures) {
		t.Fatal("incomplete geometry oracle")
	}
	for i, f := range fixtures {
		p, a := f.Pet, f.Area
		b := noticeBounds(mygo.Rectangle{X: p.X, Y: p.Y, Width: p.Width, Height: p.Height}, mygo.Rectangle{X: a.X, Y: a.Y, Width: a.Width, Height: a.Height})
		if b != (mygo.Rectangle{X: expected[i].X, Y: expected[i].Y, Width: 336, Height: 188}) {
			t.Errorf("fixture %d: %+v != %+v", i, b, expected[i])
		}
	}
}

func TestWindowMetricsMatchesWindows(t *testing.T) {
	displays := []display{
		{size{1024, 576}, size{1024, 552}},
		{size{1536, 864}, size{1536, 824}},
		{size{1920, 1080}, size{1920, 1040}},
		{size{2048, 1152}, size{2048, 1112}},
		{size{2560, 1440}, size{2560, 1400}},
		{size{1920, 1080}, size{1200, 500}},
		{size{3840, 2160}, size{3840, 2100}},
	}
	for _, d := range displays {
		got, err := calculate(d)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(d)
		cmd := exec.Command("node", "metrics.mjs")
		cmd.Stdin = bytes.NewReader(raw)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		var want metrics
		if err := json.Unmarshal(out, &want); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("display %+v: got %+v, want %+v", d, got, want)
		}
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
	view.Ports.MixedPort = 7897
	view.Traffic.TodayUpload = 3_670_016
	view.Traffic.TodayDownload = 495_242_445
	view.Nodes = []trayNodeView{
		{Name: "日本 01", Delay: &delaySlow, Active: false},
		{Name: "香港 01", Delay: &delayFast, Active: true},
	}

	if got := formatTrayStatusLine(view); got != "已连接 · 香港 01 · 42ms（全局）" {
		t.Fatalf("unexpected status line: %q", got)
	}
	if got := formatTrayDetailLine(view); got != "今日流量 ↑ 3.5MB · ↓ 472.3MB" {
		t.Fatalf("unexpected detail line: %q", got)
	}
	if got := formatTrayTooltip(view); got != "YouYu · 香港 01 (42ms)" {
		t.Fatalf("unexpected tooltip: %q", got)
	}
	if traySnapshotDigest(view, true) == traySnapshotDigest(view, false) {
		t.Fatal("traySnapshotDigest must reflect openAtLogin state changes")
	}

	items := buildProductTrayItems(&Desktop{}, view, true)
	if len(items) < 12 {
		t.Fatalf("expected full tray menu items, got %d", len(items))
	}
	if !items[0].Disabled || items[0].Label != "已连接 · 香港 01 · 42ms（全局）" {
		t.Fatalf("unexpected header item: %+v", items[0])
	}
	if !items[1].Disabled || items[1].Label != "今日流量 ↑ 3.5MB · ↓ 472.3MB" {
		t.Fatalf("unexpected detail item: %+v", items[1])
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
	if !findItem("启动代理").Disabled {
		t.Fatal("start item should be disabled while running")
	}
	if findItem("停止代理").Disabled {
		t.Fatal("stop item should be enabled while running")
	}
	modeMenu := findItem("代理模式").Submenu
	if len(modeMenu) != 3 || !modeMenu[1].Checked || modeMenu[1].Label != "全局模式" {
		t.Fatalf("unexpected mode submenu: %+v", modeMenu)
	}
	nodeMenu := findItem("切换节点").Submenu
	// [自动选优, 选最快节点, 立即测速, Separator, 香港 01 42ms · 最快, 日本 01 120ms]
	if len(nodeMenu) != 6 || nodeMenu[1].Label != "选最快节点" || nodeMenu[2].Label != "立即测速" {
		t.Fatalf("unexpected node submenu header: %+v", nodeMenu)
	}
	if !nodeMenu[4].Checked || nodeMenu[4].Label != "香港 01  42ms · 最快" {
		t.Fatalf("expected fastest active node first, got %+v", nodeMenu[4])
	}
	if nodeMenu[5].Label != "日本 01  120ms" {
		t.Fatalf("expected slower node second, got %+v", nodeMenu[5])
	}
	if findItem("复制终端代理命令").Disabled {
		t.Fatal("expected enabled proxy copy item")
	}
	if findItem("打开设置…") == nil || findItem("检查更新…") == nil {
		t.Fatal("expected quick settings and update tray items")
	}
	wantCmd := "export https_proxy=http://127.0.0.1:7897 http_proxy=http://127.0.0.1:7897 all_proxy=socks5://127.0.0.1:7897"
	if got := formatProxyExportCommand(7897); got != wantCmd {
		t.Fatalf("formatProxyExportCommand = %q, want %q", got, wantCmd)
	}
}

func TestMacNoticeBoundsBottomRight(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 25, Width: 1512, Height: 920}
	got := macNoticeBounds(area)
	want := mygo.Rectangle{X: 1512 - 336 - 16, Y: 25 + 920 - 188 - 16, Width: 336, Height: 188}
	if got != want {
		t.Fatalf("macNoticeBounds = %+v, want %+v", got, want)
	}
}
