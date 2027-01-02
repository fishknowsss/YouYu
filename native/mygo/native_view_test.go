package main

import (
	"bytes"
	"fmt"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
			defer func() {
				tt.Close()
				if h.marks != (marks{}) {
					t.Error("closed main view retained bitmap layers")
				}
			}()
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
					click(55, 27)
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

func TestNativePreparedFrames(t *testing.T) {
	render := func(prepare bool) [][]byte {
		h := newNativeHome(&biz.AppSnapshot{Mode: "rule", Status: "stopped"}, false)
		defer h.cancel()
		h.spring = func(bool, bool) {}
		tt := ui.NewTester(h.view, 380, 420)
		defer tt.Close()
		tt.SetReduceMotion(false)
		tt.Frame()
		if err := tt.Click("专业视图"); err != nil {
			t.Fatal(err)
		}
		if !prepare {
			h.glyphCursor = -1
		}
		tt.Advance(gatherMS * time.Millisecond)
		tt.Resize(655, 518)
		if _, ok := any((*ui.Painter)(nil)).(interface{ PrepareDesktopText(int) int }); ok && prepare && h.glyphCursor == 0 {
			t.Fatal("no text prepared before reveal")
		}
		// A theme change during flight must not reuse masks of the old shade.
		tt.SetDark(true)
		tt.Advance((revealStartMS - gatherMS) * time.Millisecond)
		tt.Resize(831, 576)
		reveal := tt.Image().Pix
		tt.Resize(900, 600)
		tt.Advance(time.Second)
		if !h.pro.Peek() || tt.FrameRequested() {
			t.Fatal("view not settled")
		}
		return [][]byte{reveal, tt.Image().Pix}
	}
	cold, warm := render(false), render(true)
	for i := range cold {
		if len(cold[i]) == 0 || !bytes.Equal(cold[i], warm[i]) {
			t.Fatalf("preparing text changed frame %d", i)
		}
	}
}

func TestNativeInstantResize(t *testing.T) {
	for _, size := range []ui.Size{{Width: 900, Height: 600}, {Width: 674, Height: 439}, {Width: 1170, Height: 890}, {Width: 380, Height: 420}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			h := newNativeHome(&biz.AppSnapshot{Mode: "rule", Status: "stopped"}, false)
			defer h.cancel()
			h.spring = func(bool, bool) {}
			tt := ui.NewTester(h.view, 380, 420)
			defer tt.Close()
			h.win.Store(new(mygo.Window))
			defer h.win.Store(nil)
			tt.SetReduceMotion(true)
			tt.Frame()
			old, ok := tt.Find("专业视图")
			if !ok {
				t.Fatal("switch unavailable")
			}
			toggle := func(name string) {
				if err := tt.Click(name); err != nil {
					t.Fatal(err)
				}
			}
			toggle("专业视图")
			if r, ok := tt.Find("专业视图"); !ok || r != old || h.pro.Peek() {
				t.Fatal("scaled the new page to the old surface", r, old)
			}
			toggle("专业视图")
			if h.aim {
				t.Fatal("missing reversal during pending resize")
			}
			toggle("专业视图")
			tt.Resize(size.Width, size.Height)
			if size.Width == 380 {
				h.confirmInstant(1, 380, 420, 380, 420)
				if h.pro.Peek() {
					t.Fatal("stale resize")
				}
				h.confirmInstant(0, 380, 420, 380, 420)
				tt.Frame()
			}
			actual, ok := tt.Find("简洁视图")
			z := min(float32(1), size.Width/900, size.Height/600)
			if !ok || !h.pro.Peek() || math.Abs(float64(actual.W-z*old.W)) > .01 || math.Abs(float64(actual.H-z*old.H)) > .01 {
				t.Fatal("wrong final scale", actual, z)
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
	_, average := n.Find("下载 512.0KB")
	texts := n.Texts()
	i := slices.Index(texts, "下载")
	if !average || i < 0 || i+4 > len(texts) || !slices.Equal(texts[i:i+4], []string{"下载", "512.0KB", "上传", "0B"}) {
		t.Fatal("daily traffic direction, amount or accessible label", texts)
	}
	if !n.HasExactText("1.0MB") || !n.HasExactText("3.0MB") || !n.HasExactText("<1%") || !n.HasExactText(">99%") {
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

func TestNativeDashboardSnapshotChanges(t *testing.T) {
	d := networkFixture()
	d.Subscriptions = []biz.SubscriptionProfile{{ID: d.ActiveSubscriptionID, Name: "本机测试", Kind: "manual"}}
	d.Nodes = []biz.ProxyNode{{Name: "东京"}, {Name: "自动节点"}}
	n := networkTest(t, &d, func(method string, _ []any, _ func(any, error)) { t.Fatal(method) })
	if !n.HasExactText("共 1 个节点") || !n.HasExactText("本机测试") {
		t.Fatal(n.Texts())
	}
	patch := usagePatch{ActiveSubscriptionID: d.ActiveSubscriptionID, SubscriptionTraffic: &biz.PersistentTrafficStats{TodayDownload: 7 << 20}}
	n.act(func() { n.h.setUsage(patch) })
	if !n.HasExactText("7.0MB") || !n.HasExactText("共 1 个节点") {
		t.Fatal(n.Texts())
	}
	next := *n.h.data.Peek()
	next.FavoriteNodes = []string{"东京"}
	n.act(func() { n.h.data.Set(&next) })
	if !n.HasExactText("共 1 个节点，收藏 1") {
		t.Fatal(n.Texts())
	}
	replaced := next
	replaced.Nodes = []biz.ProxyNode{{Name: "东京"}, {Name: "大阪"}}
	n.act(func() { n.h.data.Set(&replaced) })
	if !n.HasExactText("共 2 个节点，收藏 1") {
		t.Fatal(n.Texts())
	}
	other := replaced
	other.ActiveSubscriptionID = "other"
	other.Subscriptions = []biz.SubscriptionProfile{{ID: "other", Name: "备用订阅"}}
	other.SubscriptionTraffic = nil
	n.act(func() { n.h.data.Set(&other); n.h.setUsage(patch) })
	if n.HasExactText("7.0MB") || n.HasExactText("本机测试") || !n.HasExactText("备用订阅") {
		t.Fatal(n.Texts())
	}
}

func TestNativeCapsuleAndMovingTarget(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5, 1.75, 2} {
		t.Run(fmt.Sprint(scale), func(t *testing.T) {
			snap := networkFixture()
			snap.Features.SystemProxyEnabled = true
			snap.CurrentNode = "Local 0087 新加坡"
			snap.Nodes = []biz.ProxyNode{{Name: snap.CurrentNode, Active: true, Delay: 180}}
			h := newNativeHome(&snap, false)
			defer h.cancel()
			h.spring = func(bool, bool) {}
			tt := ui.NewTester(h.view, 380, 420)
			defer tt.Close()
			tt.SetScale(scale)
			tt.Frame()
			var prev float32
			for _, name := range []string{snap.CurrentNode, "香港", "Local 0087 新加坡 经日本中转的一个很长的自定义节点名称"} {
				next := snap
				next.CurrentNode = name
				next.Nodes = []biz.ProxyNode{{Name: name, Active: true, Delay: 180}}
				h.data.Set(&next)
				tt.Frame()
				box, ok := tt.Find("选择节点")
				text, a := tt.Find(name)
				delay, b := tt.Find("180 ms")
				mode, c := tt.Find("规则")
				if !ok || !a || !b || !c || box.X < 28 || box.X+box.W > 352 || text.X+text.W > delay.X || delay.X+delay.W > mode.X || mode.X+mode.W > box.X+box.W-20 {
					t.Fatalf("clipped compact controls %q, bounds %v text %v delay %v mode %v", name, box, text, delay, mode)
				}
				if prev != 0 && prev == box.W {
					t.Fatal("node name did not resize the control")
				}
				prev = box.W
			}
			x := float32(325)
			if runtime.GOOS == "windows" {
				x = 55
			}
			tt.ClickAt(ui.Point{X: x, Y: 27})
			tt.Advance(230 * time.Millisecond)
			tt.Resize(666, 520)
			if runtime.GOOS != "windows" {
				x = 611
			}
			tt.Press(ui.Point{X: x, Y: 27}, 0)
			tt.Resize(750, 548)
			tt.Release(ui.Point{X: x - 50, Y: 5})
			tt.Advance(time.Second)
			tt.Resize(380, 420)
			if h.aim || h.pro.Peek() || h.moving.Peek() >= 0 {
				t.Fatal("second press failed to reverse expanding window")
			}
		})
	}
}

func TestNativePlanSummary(t *testing.T) {
	d := &biz.AppSnapshot{ActiveSubscriptionID: "id", Subscriptions: []biz.SubscriptionProfile{{ID: "id", Name: "本机", Kind: "manual", NodeCount: 5}}}
	status, source, meta, _ := planFallback(d)
	if status != "手动节点" || source != "本机" || meta != "共 5 个节点" {
		t.Fatal(status, source, meta)
	}
	d.Nodes = []biz.ProxyNode{{Name: "自动节点"}, {Name: "东京"}}
	d.FavoriteNodes = []string{"东京"}
	d.Subscriptions[0].Kind = "url"
	status, _, meta, _ = planFallback(d)
	if status != "无流量配额" || meta != "共 1 个节点，收藏 1" {
		t.Fatal(status, meta)
	}
}

func TestNativeThroughputScale(t *testing.T) {
	const kb = 1024
	const mb = kb * 1024
	for _, c := range []struct {
		peak     int64
		expected float64
	}{{0, 100 * kb}, {1, 2}, {1000, 1000}, {1001, 1024}, {1023, 1024}, {420 * kb, 500 * kb}, {6501171, 8 * mb}, {11953766, 12 * mb}, {1023 * kb, mb}} {
		if v := throughputCeiling(c.peak); v != c.expected {
			t.Fatal(c.peak, v)
		}
	}
	snap := networkFixture()
	h := newNativeHome(&snap, true)
	defer h.cancel()
	h.dispatch = func(method string, args []any, done func(any, error)) {
		if method == "getThroughput" {
			now := time.Now().UnixMilli()
			done([]biz.RateSample{{At: now - 6000, Up: 50}, {At: now - 1000, Down: 420 * kb}, {At: now, Up: kb, Down: 32 * kb}}, nil)
		} else {
			done(biz.TestSession{}, nil)
		}
	}
	n := ui.NewTester(h.view, 900, 600)
	defer n.Close()
	n.Frame()
	n.Advance(48 * time.Millisecond)
	n.Image()
	if !n.HasExactText("32.0KB/s") || !n.HasExactText("1.0KB/s") || !n.HasExactText("500") {
		t.Fatal(n.Texts())
	}
}

func TestNativeNodeSearchComposition(t *testing.T) {
	for _, scale := range []float32{1, 1.25, 1.5, 1.75, 2} {
		t.Run(fmt.Sprint(scale), func(t *testing.T) {
			snap := networkFixture()
			snap.Nodes = []biz.ProxyNode{{Name: "香港"}, {Name: "新加坡"}}
			n := networkTest(t, &snap, func(method string, args []any, done func(any, error)) { done(biz.TestSession{}, nil) })
			n.SetScale(scale)
			n.Frame()
			n.click("节点")
			field, ok := n.Find("搜索节点")
			if !ok {
				t.Fatal("missing search field")
			}
			n.ClickAt(ui.Point{X: field.X + field.W/2, Y: field.Y + field.H/2})
			n.Type("Local ")
			n.Compose("xin", 3)
			n.Key(0, ui.KeyEnter)
			if n.h.filter.Peek() != "Local " || n.h.page.Peek() != 1 {
				t.Fatal("preedit changed the active filter or page", n.h.filter.Peek())
			}
			if box, ok := n.TextCaret(); !ok || box.X < field.X || box.X >= field.X+field.W || box.Y < field.Y || box.Y >= field.Y+field.H {
				t.Fatal("candidate caret outside the search box", box)
			}
			n.Type("新加坡")
			n.Frame()
			if n.h.filter.Peek() != "Local 新加坡" {
				t.Fatal("commit", n.h.filter.Peek())
			}
			n.Key(ui.Cmd, ui.KeyA)
			n.Type("香港")
			n.Compose("g", 1)
			n.Compose("", 0)
			n.Frame()
			if n.h.filter.Peek() != "香港" || !n.HasExactText("香港") {
				t.Fatal("replacement or cancellation", n.h.filter.Peek())
			}
			n.click("清空节点搜索")
			if n.h.filter.Peek() != "" || !n.Focused("搜索节点") || !n.HasExactText("新加坡") {
				t.Fatal("search cancel did not restore all rows and focus", n.h.filter.Peek())
			}
			n.Type("新加坡")
			n.Frame()
			if n.h.filter.Peek() != "新加坡" {
				t.Fatal("stale composition", n.h.filter.Peek())
			}
		})
	}
}
