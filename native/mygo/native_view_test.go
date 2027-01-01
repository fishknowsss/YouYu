package main

import (
	"fmt"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestNativeHome(t *testing.T) {
	for _, v := range []struct {
		name                string
		scale               float32
		dark, large, reduce bool
	}{
		{"empty", 1, false, false, false}, {"large", 1, false, true, false}, {"dark", 1, true, true, false}, {"reduced", 1.25, true, false, true}, {"normal", 1.5, false, true, false}, {"high", 2, true, false, false},
	} {
		t.Run(v.name, func(t *testing.T) {
			snap := biz.AppSnapshot{Mode: "rule", Status: "stopped", Features: biz.FeatureSettings{SystemProxyEnabled: true}}
			if v.large {
				snap.CurrentNode = "Local 0087 新加坡"
				snap.ActiveSubscriptionID = "lab"
				snap.Subscriptions = []biz.SubscriptionProfile{{ID: "lab", Name: "本机测试", Kind: "yaml"}}
				for i := range 4096 {
					snap.Nodes = append(snap.Nodes, biz.ProxyNode{Name: fmt.Sprintf("Local %04d 新加坡", i), Active: i == 87})
				}
				snap.Traffic = biz.PersistentTrafficStats{TodayDownload: 12288000, TodayUpload: 300000, TotalDownload: 12288000 * 365, TotalUpload: 300000 * 365}
			}
			calls := 0
			h := newNativeHome(&snap, false)
			defer h.cancel()
			h.dispatch = func(method string, args []any, done func(any, error)) { done(biz.TestSession{}, nil) }
			h.spring = func(pro, animated bool) {
				calls++
				if animated == v.reduce {
					t.Fatal("motion setting")
				}
			}
			tt := ui.NewTester(h.view, 380, 420)
			defer tt.Close()
			tt.SetScale(v.scale)
			tt.SetDark(v.dark)
			tt.SetReduceMotion(v.reduce)
			tt.Frame()
			capture := func(s string) {
				if os.Getenv("SNAPDIR") == "" {
					return
				}
				f, err := os.Create(filepath.Join(os.Getenv("SNAPDIR"), v.name+"-"+s+".png"))
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				if err = png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
			}
			click := func(x, y float32) { tt.ClickAt(ui.Point{X: x, Y: y}) }
			toggle := func(pro bool) {
				if runtime.GOOS == "windows" {
					if pro {
						click(711, 26)
					} else {
						click(55, 26)
					}
				} else if pro {
					click(845, 26)
				} else {
					click(325, 26)
				}
			}
			capture("easy")
			if !v.large {
				click(148, 269)
				tt.Type("abc")
				tt.Frame()
				if h.draft.Peek() != "abc" {
					t.Fatal("input", h.draft.Peek())
				}
			}
			if !v.reduce {
				toggle(false)
				tt.Advance(54 * time.Millisecond)
				if h.moving.Peek() < 0 {
					t.Fatal("not gathering")
				}
				toggle(false)
				tt.Advance(220 * time.Millisecond)
				if h.pro.Peek() || calls != 0 || h.moving.Peek() >= 0 {
					t.Fatal("gather reversal", calls, h.moving.Peek())
				}
				toggle(false)
				tt.Advance(225 * time.Millisecond)
				tt.Resize(900, 600)
				if !h.pro.Peek() {
					t.Fatal("not expanded")
				}
				toggle(true)
				tt.Advance(260 * time.Millisecond)
				tt.Resize(380, 420)
				if h.pro.Peek() || calls != 2 || h.moving.Peek() >= 0 {
					t.Fatal("flight reversal", calls, h.moving.Peek())
				}
			}
			toggle(false)
			if !v.reduce {
				tt.Advance(95 * time.Millisecond)
				capture("gather")
				tt.Advance(180 * time.Millisecond)
				tt.Resize(788, 560)
				capture("flight")
				tt.Advance(140 * time.Millisecond)
			}
			tt.Resize(900, 600)
			if !v.reduce {
				tt.Advance(100 * time.Millisecond)
				capture("spread")
			}
			tt.Advance(time.Second)
			capture("pro")
			if !h.pro.Peek() || h.moving.Peek() >= 0 {
				t.Fatal("pro")
			}
			if v.large {
				click(65, 130)
				tt.Frame()
				if h.page.Peek() != 1 {
					t.Fatal("nodes")
				}
				click(420, 84)
				tt.Type("0087")
				tt.Frame()
				if h.filter.Peek() != "0087" {
					t.Fatal("filter")
				}
				capture("search")
				for _, layout := range []string{"网格", "列表"} {
					if err := tt.Click(layout); err != nil {
						t.Fatal(err)
					}
					tt.Advance(240 * time.Millisecond)
					test, ok := tt.Find("测速 " + snap.CurrentNode)
					bandwidth, bok := tt.Find("带宽 " + snap.CurrentNode)
					name, nok := tt.Find(snap.CurrentNode)
					if !ok || !bok || !nok || test.X+test.W > bandwidth.X+.1 || test.W < 70 || bandwidth.W < 90 || bandwidth.X+bandwidth.W > 882 {
						t.Fatalf("%s metrics overlap or outside workspace: %v %v", layout, test, bandwidth)
					}
					if layout == "网格" {
						if name.Y+name.H > test.Y || name.X > 510 {
							t.Fatalf("grid cell clipped or inline: %v %v", name, test)
						}
						capture("grid")
					} else if name.X+name.W > test.X {
						t.Fatal("list did not return to single row")
					}
				}
				click(65, 84)
				tt.Frame()
			}
			toggle(true)
			tt.Advance(time.Second)
			tt.Resize(380, 420)
			if h.pro.Peek() || h.moving.Peek() >= 0 || (!v.large && h.draft.Peek() != "abc") {
				t.Fatal("recovery")
			}
			tt.Advance(time.Second)
			tt.Frame()
			if tt.FrameRequested() {
				t.Fatal("idle animation loop")
			}
		})
	}
}

func TestNativeInterruptDuringResize(t *testing.T) {
	h := newNativeHome(&biz.AppSnapshot{Status: "stopped"}, true)
	defer h.cancel()
	changes := []bool{}
	h.spring = func(pro, animated bool) { changes = append(changes, pro) }
	h.dispatch = func(_ string, _ []any, done func(any, error)) { done(nil, nil) }
	tt := ui.NewTester(h.view, 900, 600)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("节点"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("简洁视图"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(232 * time.Millisecond)
	tt.Resize(730, 541)
	tt.Frame()
	x := float32(677)
	if runtime.GOOS == "windows" {
		x = 55
	}
	tt.Press(ui.Point{X: x, Y: 26}, 0)
	tt.Resize(627, 506)
	tt.Release(ui.Point{X: x - 52, Y: 8})
	tt.Advance(time.Second)
	tt.Resize(900, 600)
	if !h.pro.Peek() || h.page.Peek() != 1 || len(changes) != 2 || changes[0] || !changes[1] {
		t.Fatalf("lost interruption %v pro=%v page=%d", changes, h.pro.Peek(), h.page.Peek())
	}
	if err := tt.Click("简洁视图"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(time.Second)
	tt.Resize(380, 420)
	if h.pro.Peek() || h.page.Peek() != 0 || !tt.HasExactText("保存并连接") {
		t.Fatal("compact view did not return home")
	}
}

func TestNativeModeShortcuts(t *testing.T) {
	h := newNativeHome(&biz.AppSnapshot{Status: "stopped"}, false)
	defer h.cancel()
	h.spring = func(bool, bool) {}
	tt := ui.NewTester(h.view, 380, 420)
	defer tt.Close()
	tt.SetReduceMotion(true)
	tt.Frame()
	for _, k := range []ui.Key{ui.KeyUp, ui.KeyUp, ui.KeyDown, ui.KeyDown, ui.KeyLeft, ui.KeyRight, ui.KeyLeft, ui.KeyRight, ui.KeyB, ui.KeyA} {
		tt.Key(0, k)
	}
	tt.Frame()
	if !h.pro.Peek() {
		t.Fatal("keyboard shortcut did not open advanced mode")
	}
	tt.Resize(900, 600)
	if err := tt.Click("简洁视图"); err != nil {
		t.Fatal(err)
	}
	tt.Resize(380, 420)
	for range 7 {
		tt.ClickAt(ui.Point{X: 21, Y: 400})
	}
	if !h.pro.Peek() {
		t.Fatal("compact shortcut did not open advanced mode")
	}
}

func TestNativeRepeatedReversals(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		h := newNativeHome(&biz.AppSnapshot{Status: "stopped"}, true)
		h.spring = func(bool, bool) {}
		tt := ui.NewTester(h.view, 900, 600)
		tt.SetReduceMotion(reduced)
		tt.Frame()
		for _, delay := range []int{230, 70, 390, 560} {
			if err := tt.Click("简洁视图"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(time.Duration(delay) * time.Millisecond)
			width := float32(900)
			if !h.pro.Peek() {
				width = 380
				tt.Resize(width, 420)
			}
			x := width - 55
			if runtime.GOOS == "windows" {
				x = 55
				if h.pro.Peek() {
					x = width - 189
				}
			}
			tt.ClickCount(ui.Point{X: x, Y: 26}, 2)
			tt.Advance(1400 * time.Millisecond)
			tt.Resize(900, 600)
			if !h.pro.Peek() || !h.aim || h.moving.Peek() >= 0 {
				t.Fatalf("interrupt at %d ms, reduced %v: pro=%v moving=%v", delay, reduced, h.pro.Peek(), h.moving.Peek())
			}
		}
		tt.Close()
		h.cancel()
	}
}

func TestNativeReversalSkipsQueuedFrame(t *testing.T) {
	h := newNativeHome(&biz.AppSnapshot{Status: "stopped"}, true)
	defer h.cancel()
	h.spring = func(bool, bool) {}
	tt := ui.NewTester(h.view, 900, 600)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("简洁视图"); err != nil {
		t.Fatal(err)
	}
	tt.Advance(70 * time.Millisecond)
	if err := tt.Click("简洁视图"); err != nil {
		t.Fatal(err)
	}
	before := h.moving.Peek()
	if !h.returning || before <= 10 {
		t.Fatal("reversal did not start")
	}
	// Windows can deliver an already timestamped frame after the press.
	h.begin = tt.Now().Add(22 * time.Millisecond)
	tt.Frame()
	if h.moving.Peek() != before {
		t.Fatalf("old frame advanced after reversal: %v -> %v", before, h.moving.Peek())
	}
	tt.Frame()
	if h.moving.Peek() != before-10 {
		t.Fatalf("reversal used time from before press: %v -> %v", before, h.moving.Peek())
	}
}

func TestNativeDashboardUsageAndBandwidth(t *testing.T) {
	d := networkFixture()
	d.SubscriptionTraffic = &biz.PersistentTrafficStats{
		TodayDownload: 9 << 20,
		Proxy:         &biz.ProxyTotals{TodayDownload: 1 << 20, TodayUpload: 1, TotalDownload: 3 << 20, AverageDays: 3, AverageDownload: 1 << 19},
	}
	d.Traffic = biz.PersistentTrafficStats{TodayDownload: 8 << 20}
	var started, cancelled int
	n := networkTest(t, &d, func(method string, args []any, done func(any, error)) {
		switch method {
		case "getTestSession":
			done(biz.TestSession{TestEpoch: d.TestEpoch, RouteEpoch: d.RouteEpoch}, nil)
		case "testNodeBandwidth":
			if args[0] != nil {
				t.Fatal("not the current route", args)
			}
			started++
		case "cancelOperation":
			cancelled++
			done(true, nil)
		default:
			t.Fatalf("unexpected call %s", method)
		}
	})
	if !n.HasExactText("1.0MB") || !n.HasExactText("3.0MB") || !n.HasExactText("下载 512.0KB") || !n.HasExactText("<1%") || !n.HasExactText(">99%") {
		t.Fatal("proxy totals, daily average or proportions", n.Texts())
	}
	n.click("全部")
	if !n.HasExactText("8.0MB") {
		t.Fatal("legacy aggregate fallback", n.Texts())
	}
	n.click("本订阅")
	for range 2 {
		n.ClickAt(ui.Point{X: 852, Y: 158})
		n.Frame()
	}
	if started != 1 || cancelled != 1 || n.h.page.Peek() != 0 {
		t.Fatal(started, cancelled, n.h.page.Peek())
	}
}
