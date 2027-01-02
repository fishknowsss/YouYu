// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func TestNativeEasyPicker(t *testing.T) {
	fixture := func(t *testing.T) (*networkTester, *string) {
		d := networkFixture()
		d.CurrentNode = "Local 0100"
		for i := range 4096 {
			d.Nodes = append(d.Nodes, biz.ProxyNode{Name: fmt.Sprintf("Local %04d", i), Active: i == 100, Favorite: i == 9})
		}
		chosen := ""
		n := networkTest(t, &d, func(m string, args []any, done func(any, error)) {
			if m == "selectNode" || m == "selectStrategy" {
				chosen = args[0].(string)
			}
			done(biz.TestSession{}, nil)
		})
		n.act(func() { n.h.page.Set(1) })
		n.act(func() { n.h.filter.Set("pro"); n.h.nodes.favorites.Set(true); n.h.pro.Set(false) })
		n.Resize(380, 420)
		n.Frame()
		return n, &chosen
	}
	t.Run("guard", func(t *testing.T) {
		n, chosen := fixture(t)
		n.Advance(180 * time.Millisecond)
		if _, ok := n.Find("Local 0100"); !ok {
			t.Fatal("active row not mounted", n.Texts())
		}
		point := ui.Point{X: 112, Y: 333}
		n.ClickAt(point)
		if *chosen != "" || n.h.page.Peek() != 0 {
			t.Fatalf("second click selected %q or left page %d", *chosen, n.h.page.Peek())
		}
		n.act(func() { n.h.openPage(1) })
		n.Advance(350 * time.Millisecond)
		n.ClickAt(point)
		if *chosen != "Local 0101" || n.h.page.Peek() != 0 {
			t.Fatalf("normal click selected %q on page %d", *chosen, n.h.page.Peek())
		}
	})
	t.Run("keyboard", func(t *testing.T) {
		n, chosen := fixture(t)
		key := func(k ui.Key) { n.Key(0, k); n.Frame() }
		check := func(name string) {
			t.Helper()
			if !n.Focused(name) {
				t.Fatal("expected focus", name, n.Texts())
			}
		}
		check("搜索节点")
		key(ui.KeyEscape)
		check("选择节点")
		n.act(func() { n.h.openPage(6) })
		key(ui.KeyEscape)
		check("设置")
		n.act(func() { n.h.openPage(1) })
		check("搜索节点")
		key(ui.KeyDown)
		check("自动节点")
		key(ui.KeyDown)
		check("Local 0009")
		key(ui.KeyRight)
		check("测速 Local 0009")
		key(ui.KeyLeft)
		check("Local 0009")
		key(ui.KeyUp)
		key(ui.KeyUp)
		check("搜索节点")
		key(ui.KeyUp)
		check("Local 4095")
		key(ui.KeyDown)
		check("Local 4095")
		n.Focus("搜索节点")
		n.Type("local 02")
		n.Frame()
		n.click("清空节点搜索")
		check("搜索节点")
		if n.h.page.Peek() != 1 || *chosen != "" || !n.HasExactText("Local 0100") {
			t.Fatal("search cancel changed selection or failed to reset")
		}
		n.Type("local 02")
		key(ui.KeyEscape)
		check("搜索节点")
		n.Type("local 03")
		n.Compose("abc", 3)
		key(ui.KeyEnter)
		if *chosen != "" || n.h.page.Peek() != 1 {
			t.Fatal("IME selected a node")
		}
		n.Compose("", 0)
		key(ui.KeyEnter)
		if *chosen != "Local 0300" || n.h.page.Peek() != 0 {
			t.Fatal(*chosen, n.h.page.Peek())
		}
		check("选择节点")
		if n.h.filter.Peek() != "pro" || !n.h.nodes.favorites.Peek() {
			t.Fatal("professional filters changed")
		}
	})
}
