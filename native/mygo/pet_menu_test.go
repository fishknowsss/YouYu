package main

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func samplePetMenu() traySnapshotView {
	const name = "香港 HK-05 超长节点名 ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789 精品线路"
	return traySnapshotView{Status: "running", Mode: "rule", Strategy: "manual", TUN: true, CurrentNode: name, CurrentDelay: 1293, FastestName: name, Nodes: []trayNodeView{{Name: name, Delay: 1293, Active: true}, {Name: "新加坡 02", Delay: 4567}}}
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
				tt := ui.NewTester(m.view, petMenuWidth, m.initialHeight())
				tt.SetScale(dpi)
				tt.SetDark(size > 1)
				tt.SetPreferences(ui.Preferences{TextScale: size})
				settle := func() {
					tt.Frame()
					if height < 100 {
						t.Fatalf("no menu height %d", height)
					}
					for range 3 {
						tt.SetSize(width, height)
						tt.Frame()
					}
					tt.Advance(time.Second)
					if tt.FramePending() {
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
				pair(v.CurrentNode, "1293 ms  最快")
				tt.Key(0, ui.KeyEnd)
				tt.Advance(time.Second)
				if r := bounds("4567 ms"); r.Y < 0 || r.Y+r.H > float32(height) {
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
	tt := ui.NewTester(m.view, petMenuWidth, 340)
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
	key(ui.KeyEnter)
	key(ui.KeyDown)
	if len(choices) != 0 {
		t.Fatal("highlight triggered a command")
	}
	key(ui.KeyEnter)
	if len(choices) != 1 || choices[0] == nil || choices[0].Label != "全局" {
		t.Fatalf("wrong mode: %v", choices)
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

func TestPetCascade(t *testing.T) {
	for _, left := range []bool{false, true} {
		work := mygo.Rectangle{X: -1450, Y: 25, Width: 1400, Height: 820}
		p := mygo.Point{X: work.X + 20, Y: 100}
		if left {
			p.X = work.X + work.Width - 10
		}
		base := petMenuBounds(work, p, 310, 1)
		expanded, ok, reverse := petCascadeBounds(work, base)
		if !ok || reverse != left || expanded.X < work.X || expanded.X+expanded.Width > work.X+work.Width || expanded.Y != base.Y || expanded.Height != base.Height {
			t.Fatal("cascade outside monitor", expanded)
		}
		m := newPetMenu(nil, samplePetMenu(), "light")
		m.side, m.left = true, left
		m.done = func(*mygo.MenuItem) { t.Fatal("unexpected command") }
		tt := ui.NewTester(m.view, base.Width, base.Height)
		tt.Frame()
		if err := tt.Click(m.node); err != nil {
			t.Fatal(err)
		}
		if len(m.pages) != 1 || m.details != nil {
			t.Fatal("status text opened a command")
		}
		hover := func(label string) {
			rect, ok := tt.Find(label)
			if !ok {
				t.Fatalf("missing %s", label)
			}
			tt.Move(rect.X+rect.W/2, rect.Y+rect.H/2)
			tt.Advance(75 * time.Millisecond)
		}
		hover("切换节点")
		if len(m.pages) > 1 {
			t.Fatal("opened immediately")
		}
		tt.Advance(160 * time.Millisecond)
		if len(m.pages) != 2 {
			t.Fatal("hover did not open nodes")
		}
		if _, ok := tt.Find("停止代理"); !ok {
			t.Fatal("parent vanished before resize")
		}
		if _, ok := tt.Find("自动节点"); ok {
			t.Fatal("child replaced parent before resize")
		}
		tt.SetSize(expanded.Width, expanded.Height)
		tt.Frame()
		tt.Advance(time.Second)
		parent, present := tt.Find("停止代理")
		sub, shown := tt.Find("自动节点")
		if !present || !shown || (parent.X > sub.X) != left || math.Abs(float64(parent.X-sub.X)) < 240 {
			t.Fatal("not side by side", parent, sub)
		}
		hover("代理模式")
		tt.Advance(time.Second)
		if len(m.pages) != 2 || m.pages[1].title != "代理模式" {
			t.Fatal("hover did not switch to sibling")
		}
		if _, ok := tt.Find("全局"); !ok {
			t.Fatal("missing mode")
		}
		tt.Key(0, ui.KeyLeft)
		tt.SetSize(base.Width, base.Height)
		tt.Advance(time.Second)
		if len(m.pages) != 1 || !tt.Focused("代理模式") || tt.FramePending() {
			t.Fatal("did not settle on parent", left, len(m.pages), tt.Focused("代理模式"), tt.FramePending())
		}
	}
	if _, ok, _ := petCascadeBounds(mygo.Rectangle{Width: 440}, mygo.Rectangle{X: 10, Width: 278}); ok {
		t.Fatal("no room for cascade")
	}
}
