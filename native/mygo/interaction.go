//go:build youyucheck

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/egoist/mygo"
)

// This fixture is available only with -interaction. It puts a clickable normal
// window underneath the transparent pet, so real input delivery is observable.
type Interaction struct {
	window                      *mygo.Window
	clicks, waves, drags, drops int
	eventPoint, nativePoint     mygo.Point
}

var interactionProbe = &Interaction{}

func (p *Interaction) Click(ctx context.Context, phase string, x, y int) (int, error) {
	if mygo.CallerWindow(ctx) != p.window || p.window == nil || mygo.CallerPage(ctx) != p.window.Page() {
		return 0, fmt.Errorf("interaction fixture permission denied")
	}
	count := 0
	_, err := desktop.perform(ctx, func() (DesktopReply, error) {
		if phase == "down" {
			p.eventPoint = mygo.Point{X: x, Y: y}
			p.nativePoint = mygo.Screen.CursorScreenPoint()
		} else if phase == "click" {
			p.clicks++
		} else {
			return DesktopReply{}, fmt.Errorf("invalid mouse fixture phase")
		}
		count = p.clicks
		return DesktopReply{}, p.record()
	})
	return count, err
}
func (p *Interaction) record() error {
	if p.window == nil || desktop.pet == nil {
		return nil
	}
	data, err := json.MarshalIndent(map[string]any{"underlayClicks": p.clicks, "waves": p.waves, "dragStarts": p.drags, "dragStops": p.drops, "petBounds": desktop.pet.Bounds(), "hitRegion": desktop.hit, "cursor": mygo.Screen.CursorScreenPoint(), "eventPointOnDown": p.eventPoint, "nativePointOnDown": p.nativePoint, "fixtureBounds": p.window.ContentBounds(), "state": desktop.state, "ignoring": desktop.ignoring}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(".cache/interaction.json", append(data, '\n'), 0600)
}
func startInteraction() error {
	p := interactionProbe
	p.window = mygo.NewWindow(mygo.WindowOptions{Title: "YouYu 鼠标验收", Width: 700, Height: 500, UseContentSize: true, Frameless: true, Page: mygo.PageOptions{PreloadScript: errorProbe}})
	p.window.Page().OnPageTitleUpdated(func(e *mygo.TitleEvent) { e.PreventDefault() })
	// A test fixture, not a product page or a replacement for the React UI.
	p.window.Page().LoadHTML(`<!doctype html><html lang="zh"><meta charset="utf-8"><style>
*{box-sizing:border-box}body{margin:0;background:#f5f0fb;font:18px system-ui;color:#292333}h1{margin:28px;font-size:24px}p{margin:28px}
button{position:absolute;left:255px;top:144px;width:190px;height:212px;border:2px solid #8256be;background:#fff;border-radius:12px;color:#292333;font:18px system-ui}
.corner{position:absolute;left:4px;top:4px;width:24px;height:24px;background:#d7c2ed;border-radius:4px}.count{position:absolute;left:270px;top:390px}
</style><h1>鼠标穿透验收</h1><p>左上角色块用于检查透明区，中央用于检查桌宠交互。</p>
<button id="underlay"><span class="corner"></span>底层按钮</button><p class="count">已接收 <output id="count">0</output> 次点击</p>
<script>const button=document.querySelector('button');button.onpointerdown=e=>void mygo.call('Interaction.Click','down',Math.round(e.screenX),Math.round(e.screenY));button.onclick=async e=>{document.querySelector('output').textContent=await mygo.call('Interaction.Click','click',Math.round(e.screenX),Math.round(e.screenY))};</script></html>`, "http://127.0.0.1:5173/")
	p.window.ShowInactive()
	p.window.SetAlwaysOnTop(true)
	b := p.window.ContentBounds()
	_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
		desktop.steps = nil
		desktop.drag = nil
		desktop.setState("idle")
		desktop.pet.SetPosition(b.X+255, b.Y+144)
		desktop.notice.Hide()
		desktop.pet.ShowInactive()
		return DesktopReply{}, p.record()
	})
	return err
}
