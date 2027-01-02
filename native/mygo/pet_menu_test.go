package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func samplePetMenu() traySnapshotView {
	const name = "香港 HK-05 超长节点名 ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 精品线路"
	return traySnapshotView{Status: "running", Mode: "rule", Strategy: "manual", TUN: true, CurrentNode: name, CurrentDelay: 1293, FastestName: name, Nodes: []trayNodeView{{Name: name, Delay: 1293, Active: true}, {Name: "新加坡 02", Delay: 4567}}}
}

func testPetMenu(t *testing.T, m *petMenu, height int) *ui.Tester {
	t.Helper()
	tt := ui.NewTester(m.view, petMenuWidth, float32(height))
	t.Cleanup(tt.Close)
	return tt
}

func TestPetMenuLayout(t *testing.T) {
	for _, dpi := range []float32{1, 1.25, 1.5, 1.75, 2} {
		for _, size := range []float32{1, 1.5, 2.25} {
			t.Run(fmt.Sprintf("dpi%.2f/text%.2f", dpi, size), func(t *testing.T) {
				v := samplePetMenu()
				m := newPetMenu(nil, v, "system")
				var width, height int
				m.fit = func(h int, scale float32) {
					b := petMenuBounds(mygo.Rectangle{Width: 1280, Height: 720}, mygo.Point{}, h, scale)
					width, height = b.Width, b.Height
				}
				tt := testPetMenu(t, m, m.initialHeight())
				tt.SetScale(dpi)
				tt.SetDark(size > 1)
				tt.SetPreferences(ui.Preferences{TextScale: size})
				settle := func() {
					tt.Frame()
					if height < 100 {
						t.Fatalf("no menu height %d", height)
					}
					for range 3 {
						tt.Resize(float32(width), float32(height))
						tt.Frame()
					}
					tt.Advance(time.Second)
					if tt.FrameRequested() {
						t.Fatal("idle menu still requesting frames")
					}
					if got := tt.Image().Bounds().Dx(); abs(got-int(float32(width)*dpi)) > 1 {
						t.Fatalf("frame width %d", got)
					}
				}
				bounds := func(label string) ui.Rect {
					r, ok := tt.Find(label)
					if !ok || r.W <= 0 || r.H <= 0 || r.X < 6 || r.X+r.W > float32(width)-6 {
						t.Fatalf("clipped or absent %q: %+v", label, r)
					}
					return r
				}
				pair := func(left, right string) {
					a, b := bounds(left), bounds(right)
					if a.X+a.W > b.X+0.1 && a.Y+a.H > b.Y+0.1 {
						t.Fatalf("text overlap: %v %v", a, b)
					}
					if a.H <= b.H {
						t.Fatalf("name did not wrap: %v %v", a, b)
					}
				}
				settle()
				if m.details != nil {
					t.Fatal("constructed node lists on opening")
				}
				pair(v.CurrentNode, m.delay)
				bounds("规则")
				if size == 1 {
					if r := bounds("隐藏桌宠"); r.Y+r.H > float32(height) {
						t.Fatalf("last row clipped: %v, %d", r, height)
					}
				}
				if err := tt.Click("切换节点"); err != nil {
					t.Fatal(err)
				}
				settle()
				pair(v.CurrentNode, "1293 ms")
				bounds("最快")
				x := bounds("1293 ms")
				tt.Key(0, ui.KeyEnd)
				tt.Advance(time.Second)
				if r := bounds("4567 ms"); r.Y < 0 || r.Y+r.H > float32(height) || abs(int((r.X+r.W-x.X-x.W)*10)) > 10 {
					t.Fatalf("keyboard failed to reveal last node %v in %d", r, height)
				}
			})
		}
	}
}

func TestPetMenuNavigation(t *testing.T) {
	m := newPetMenu(nil, samplePetMenu(), "light")
	var choices []*mygo.MenuItem
	m.done = func(i *mygo.MenuItem) { choices = append(choices, i) }
	tt := testPetMenu(t, m, 340)
	tt.Frame()
	key := func(k ui.Key) { tt.Key(0, k) }
	key(ui.KeyDown)
	key(ui.KeyRight)
	if len(m.pages) != 2 || !tt.Focused("自动节点") {
		t.Fatalf("node page not focused: %v", tt.Texts())
	}
	key(ui.KeyLeft)
	if !tt.Focused("切换节点") {
		t.Fatal("did not restore focus")
	}
	key(ui.KeyDown)
	key(ui.KeyRight)
	if len(choices) != 0 {
		t.Fatal("highlight triggered a command")
	}
	key(ui.KeyEnter)
	if len(choices) != 1 || choices[0] == nil || choices[0].Label != "全局" {
		t.Fatalf("wrong mode: %v", choices)
	}
	if op, args := m.selection(choices[0]); op != "setMode" || len(args) != 1 || args[0] != "global" {
		t.Fatal("unexpected mode command", op, args)
	}
	if err := tt.Click("切换节点"); err != nil {
		t.Fatal(err)
	}
	key(ui.KeyEscape)
	key(ui.KeyEscape)
	if len(choices) != 2 || choices[1] != nil {
		t.Fatal("Esc did not back out then dismiss")
	}
}

func TestPetMenuManyFavorites(t *testing.T) {
	v := samplePetMenu()
	v.Nodes = nil
	for i := range 4096 {
		v.Nodes = append(v.Nodes, trayNodeView{Name: fmt.Sprintf("n%d", i), Favorite: true})
	}
	m := newPetMenu(nil, v, "dark")
	m.choose(m.nodes)
	seen := map[string]bool{}
	var visit func([]*mygo.MenuItem)
	visit = func(items []*mygo.MenuItem) {
		for _, item := range items {
			if len(item.Submenu) > 0 {
				visit(item.Submenu)
			} else if item.Type == mygo.MenuItemRadio {
				seen[item.Label] = true
			}
		}
	}
	visit(m.pages[1].items)
	if len(seen) != len(v.Nodes)+1 || len(m.pages[1].items) > 110 {
		t.Fatalf("favorites lost or no pagination: %d/%d", len(seen), len(m.pages[1].items))
	}
}

func TestPetMenuInsideWorkArea(t *testing.T) {
	for _, a := range []mygo.Rectangle{{X: -1536, Y: -380, Width: 1536, Height: 824}, {X: 100, Y: 900, Width: 250, Height: 300}} {
		for _, x := range []int{a.X, a.X + a.Width - 1} {
			for _, y := range []int{a.Y, a.Y + a.Height - 1} {
				b := petMenuBounds(a, mygo.Point{X: x, Y: y}, 380, 1)
				if b.X < a.X || b.Y < a.Y || b.X+b.Width > a.X+a.Width || b.Y+b.Height > a.Y+a.Height {
					t.Fatalf("off screen: %v in %v", b, a)
				}
			}
		}
	}
}

func TestPetMenuKeepsFrame(t *testing.T) {
	for _, x := range []int{-1440, -750, -70} {
		work := mygo.Rectangle{X: -1450, Y: 25, Width: 1400, Height: 820}
		click := mygo.Point{X: x, Y: 805}
		m := newPetMenu(nil, samplePetMenu(), "light")
		m.done = func(*mygo.MenuItem) { t.Fatal("unexpected command") }
		var frame mygo.Rectangle
		m.fit = func(h int, s float32) { frame = petMenuBounds(work, click, h, s) }
		tt := testPetMenu(t, m, m.initialHeight())
		tt.Frame()
		tt.Resize(float32(frame.Width), float32(frame.Height))
		tt.Frame()
		base := frame
		if err := tt.Click(m.node); err != nil {
			t.Fatal(err)
		}
		if len(m.pages) != 1 || m.details != nil {
			t.Fatal("status opened a command")
		}
		r, _ := tt.Find("切换节点")
		tt.MoveTo(ui.Point{X: r.X + 3, Y: r.Y + 3})
		tt.Advance(time.Second)
		if len(m.pages) != 1 {
			t.Fatal("hover replaced controls")
		}
		for _, step := range []time.Duration{0, 48 * time.Millisecond, time.Second} {
			if err := tt.Click("切换节点"); err != nil {
				t.Fatal(err)
			}
			tt.Advance(step)
			if _, ok := tt.Find("自动节点"); !ok || len(m.pages) != 2 || frame != base {
				t.Fatal("moved away from pointer", frame, base, tt.Texts())
			}
			tt.Key(0, ui.KeyLeft)
			tt.Advance(time.Second)
			if !tt.Focused("切换节点") || len(m.pages) != 1 || frame != base || tt.FrameRequested() {
				t.Fatal("interrupted back did not settle")
			}
		}
		var chosen *mygo.MenuItem
		m.done = func(v *mygo.MenuItem) { chosen = v }
		if err := tt.Click("全局"); err != nil {
			t.Fatal(err)
		}
		if chosen == nil || chosen.Label != "全局" || len(m.pages) != 1 {
			t.Fatal("mode not selected in one click")
		}
	}
}

func TestPetMenuPointerTravel(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		v := samplePetMenu()
		v.Nodes = nil
		for i := range 24 {
			v.Nodes = append(v.Nodes, trayNodeView{Name: fmt.Sprintf("路线 %02d", i), region: uint8(i / 12)})
		}
		m := newPetMenu(nil, v, "light")

		var choices int
		m.done = func(*mygo.MenuItem) { choices++ }
		tt := testPetMenu(t, m, 320)
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Frame()
		bounds := func(name string) ui.Rect {
			t.Helper()
			r, ok := tt.Find(name)
			if !ok {
				t.Fatalf("missing %s: %v", name, tt.Texts())
			}
			return r
		}
		hover := func(label string, wait time.Duration) {
			t.Helper()
			r := bounds(label)
			tt.MoveTo(ui.Point{X: r.X + r.W/2, Y: r.Y + r.H/2})
			tt.Advance(wait)
		}
		hover("切换节点", 190*time.Millisecond)
		hover("代理模式", time.Second)
		if err := tt.Click("切换节点"); err != nil {
			t.Fatal(err)
		}
		if len(m.pages) != 2 {
			t.Fatal("node menu absent")
		}
		group := m.pages[1].items[3].Label
		tt.MoveTo(ui.Point{X: 8, Y: 200})
		tt.Advance(150 * time.Millisecond)
		hover(group, time.Second)
		if len(m.pages) != 2 || m.pages[1].title != "切换节点" {
			t.Fatal("diagonal motion switched or drilled into the wrong menu")
		}
		back, label := bounds("返回切换节点"), bounds("返回")
		if err := tt.Click(group); err != nil {
			t.Fatal(err)
		}
		offset := bounds("返回"+group).X - back.X
		if reduced {
			if offset != 0 {
				t.Fatal("reduced motion slid a page", offset)
			}
		} else {
			// Exiting rows no longer take input. Locate the old back label
			// in the rendered frame, one viewport left of the new one.
			if offset <= 0 || offset >= petMenuWidth {
				t.Fatal("missing forward transition", offset)
			}
			frame := tt.Image()
			left, top := int(label.X+offset-petMenuWidth), int(label.Y)
			background := frame.RGBAAt(left, top)
			ink := false
			for y := range int(label.H) {
				for x := range int(label.W) {
					if frame.RGBAAt(left+x, top+y) != background {
						ink = true
					}
				}
			}
			if !ink {
				t.Fatal("group must leave towards the left")
			}
		}
		tt.Advance(time.Second)
		if len(m.pages) != 3 {
			t.Fatal("click did not drill in")
		}
		tt.Key(0, ui.KeyEnd)
		tt.Advance(time.Second)
		if b := bounds("返回" + group); b.Y < 0 || b.Y > 15 {
			t.Fatal("return control scrolled away", b)
		}
		if err := tt.Click("返回" + group); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if len(m.pages) != 2 || !tt.Focused(group) {
			t.Fatal("lost position on back")
		}
		tt.Key(0, ui.KeyEscape)
		hover("打开界面", time.Second)
		if len(m.pages) != 1 {
			t.Fatal("Esc did not restore parent")
		}
		power := bounds("停止代理")
		tt.Press(ui.Point{X: power.X + 2, Y: power.Y + 2}, 0)
		tt.MoveTo(ui.Point{X: 1, Y: 1})
		tt.Release(ui.Point{X: 1, Y: 1})
		if choices != 0 {
			t.Fatal("hover or cancelled press executed a command")
		}
	}
}

func TestPetMenuSingleColumnAndPause(t *testing.T) {
	m := newPetMenu(nil, samplePetMenu(), "dark")
	tt := testPetMenu(t, m, 340)
	tt.Frame()
	r, _ := tt.Find("切换节点")
	tt.MoveTo(ui.Point{X: r.X + 3, Y: r.Y + 3})
	tt.Advance(time.Second)
	if len(m.pages) != 1 {
		t.Fatal("narrow panel replaced the control under the pointer")
	}
	if err := tt.Click("切换节点"); err != nil {
		t.Fatal(err)
	}
	if len(m.pages) != 2 {
		t.Fatal("manual expansion failed")
	}
	now := time.Now()
	w := &petWindow{since: now.Add(-time.Second), menuSince: now, nextAmbient: now.Add(time.Second)}
	w.menuVisible.Store(true)
	d := &Desktop{pet: w, petVisible: true, drop: &petDrop{start: now.Add(-100 * time.Millisecond)}, steps: []stateStep{{"idle", now.Add(300 * time.Millisecond)}}}
	later := now.Add(2 * time.Minute)
	d.resumePet(later)
	if w.menuSince != now {
		t.Fatal("resumed while menu was open")
	}
	w.menuVisible.Store(false)
	d.resumePet(later)
	d.resumePet(later.Add(time.Second))
	if later.Sub(d.drop.start) != 100*time.Millisecond || d.steps[0].until.Sub(later) != 300*time.Millisecond || w.nextAmbient.Sub(later) != time.Second || later.Sub(w.since) != time.Second {
		t.Fatal("pause skipped or replayed part of the animation")
	}
}

func TestPetMenuDoesNotCoverPointer(t *testing.T) {
	for _, size := range []int{410, 830, 1280, 1720} {
		work := mygo.Rectangle{X: -size, Y: 40, Width: size, Height: 850}
		for x := work.X + 1; x < 0; x += 13 {
			p := mygo.Point{X: x, Y: 400}
			b := petMenuBounds(work, p, 260, 1)
			if b.X <= x && x < b.X+b.Width {
				t.Fatal("menu covered click", p, b)
			}
			if b.X < work.X+6 || b.X+b.Width > work.X+work.Width-6 {
				t.Fatal("off screen", b)
			}
		}
	}
}

func TestPetRouteAndModeDrag(t *testing.T) {
	name, flag := petRoute("🇯🇵 日本 01")
	if name != "日本 01" || flag == nil {
		t.Fatal(name, flag)
	}
	if _, f := petRoute("名称未知"); f != nil {
		t.Fatal("flag inferred without a region")
	}
	v := samplePetMenu()
	v.CurrentNode = "River 01"
	v.NetworkRegion = "JP"
	m := newPetMenu(nil, v, "light")
	if m.flag != flag {
		t.Fatal("missing flag for known exit location")
	}
	var choices []string
	m.done = func(it *mygo.MenuItem) { choices = append(choices, it.Label) }
	tt := testPetMenu(t, m, 360)
	tt.Frame()
	from, _ := tt.Find("规则")
	to, _ := tt.Find("全局")
	tt.Press(ui.Point{X: from.X + 5, Y: from.Y + 5}, 0)
	tt.MoveTo(ui.Point{X: to.X + 5, Y: to.Y + 5})
	tt.Advance(130 * time.Millisecond)
	if len(choices) > 0 || m.preview.Peek() == nil || m.preview.Peek().Label != "全局" {
		t.Fatal("drag preview", m.preview.Peek(), choices)
	}
	tt.Release(ui.Point{X: 0, Y: 0})
	tt.Advance(time.Second)
	if len(choices) > 0 || m.preview.Peek() != nil {
		t.Fatal("cancelled drag changed mode")
	}
	tt.Press(ui.Point{X: from.X + 5, Y: from.Y + 5}, 0)
	tt.MoveTo(ui.Point{X: to.X + 5, Y: to.Y + 5})
	tt.Release(ui.Point{X: to.X + 5, Y: to.Y + 5})
	if len(choices) != 1 || choices[0] != "全局" {
		t.Fatal("drag did not commit exactly once", choices)
	}
}

func TestPetSelectionReturnsInPlace(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		v := samplePetMenu()
		v.CurrentNode = "香港 01"
		v.FastestName = v.CurrentNode
		v.Nodes[0].Name = v.CurrentNode
		v.Nodes[1].Favorite = true
		m := newPetMenu(nil, v, "light")
		root := m.pages[0]
		var calls int
		m.done = func(it *mygo.MenuItem) {
			op, args := m.selection(it)
			if op != "selectNode" || len(args) != 1 || args[0] != "新加坡 02" {
				t.Fatal("label decorations reached business call", op, args)
			}
			calls++
			m.pending.Set(it)
		}
		tt := testPetMenu(t, m, m.initialHeight())
		tt.SetPreferences(ui.Preferences{ReduceMotion: reduced})
		tt.Frame()
		if err := tt.Click("切换节点"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		for range 2 {
			if err := tt.Click("★ 新加坡 02"); err != nil {
				t.Fatal(err)
			}
		}
		if calls != 1 || len(m.pages) != 2 || m.node != v.CurrentNode {
			t.Fatal("pending selection was repeated or displayed early")
		}
		v.CurrentNode = v.Nodes[1].Name
		v.CurrentDelay = 4567
		v.Nodes[0].Active = false
		v.Nodes[1].Active = true
		m.applied(nil, v)
		tt.Frame()
		tt.Advance(50 * time.Millisecond)
		if !reduced && !tt.FrameRequested() {
			t.Fatal("selection returned without motion")
		}
		tt.Advance(time.Second)
		if len(m.pages) != 1 || m.pages[0] != root || m.node != v.CurrentNode || m.delay != "4567 ms" || m.pending.Peek() != nil || tt.FrameRequested() || !tt.Focused("切换节点") {
			t.Fatal("return did not settle", tt.Texts())
		}
	}
}

func TestPetMenuModeAcknowledgment(t *testing.T) {
	for _, reduced := range []bool{false, true} {
		v := samplePetMenu()
		m := newPetMenu(nil, v, "system")
		var calls []string
		m.done = func(choice *mygo.MenuItem) {
			calls = append(calls, choice.ID)
			m.pending.Set(choice)
		}
		tt := testPetMenu(t, m, 360)
		tt.SetReduceMotion(reduced)
		tt.Frame()
		for _, key := range []ui.Key{ui.KeyDown, ui.KeyDown, ui.KeyRight, ui.KeyEnter} {
			tt.Key(0, key)
		}
		if len(calls) != 1 || calls[0] != "global" || !tt.Focused("全局") || !tt.Checked("规则") {
			t.Fatal("mode committed before acknowledgement", calls)
		}
		before := m.position.Peek()
		if reduced && before != 1 || !reduced && (before <= 0 || before >= 1) {
			t.Fatal("unexpected thumb position while switching", before, reduced)
		}
		v.Mode = "global"
		m.applied(nil, v)
		tt.Frame()
		if !reduced && (m.position.Peek() <= before || m.position.Peek() >= 1) {
			t.Fatal("acknowledgement interrupted the thumb", before, m.position.Peek())
		}
		tt.Advance(time.Second)
		if !tt.Focused("全局") || !tt.Checked("全局") || m.position.Peek() != 1 || tt.FrameRequested() {
			t.Fatal("mode, keyboard focus or thumb did not settle")
		}
		tt.Key(0, ui.KeyRight)
		tt.Key(0, ui.KeyEnter)
		if len(calls) != 2 || calls[1] != "direct" {
			t.Fatal("next activation left the mode picker", calls)
		}
	}
}
