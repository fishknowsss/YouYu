package main

import (
	"context"
	"errors"
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo"
)

type springAxis struct{ position, velocity float64 }

func (s springAxis) step(target, dt float64) springAxis {
	const omega = 18.5
	offset := s.position - target
	coefficient := s.velocity + omega*offset
	exp := math.Exp(-omega * dt)
	return springAxis{target + (offset+coefficient*dt)*exp, (s.velocity - omega*coefficient*dt) * exp}
}

type frameMotion struct {
	axes   [4]springAxis
	target mygo.Rectangle
	frame  mygo.Rectangle
	last   time.Time
	mode   string
	done   chan bool
}

func frameEdges(b mygo.Rectangle) [4]int {
	return [4]int{b.X, b.Y, b.X + b.Width, b.Y + b.Height}
}

func newFrameMotion(from, to mygo.Rectangle, now time.Time) *frameMotion {
	m := &frameMotion{frame: from, target: to, last: now, done: make(chan bool, 1)}
	for i, edge := range frameEdges(from) {
		m.axes[i].position = float64(edge)
	}
	return m
}
func (m *frameMotion) step(now time.Time) (mygo.Rectangle, bool) {
	dt := now.Sub(m.last).Seconds()
	m.last = now
	target := frameEdges(m.target)
	values := [4]int{}
	settled := true
	for i := range m.axes {
		m.axes[i] = m.axes[i].step(float64(target[i]), dt)
		values[i] = int(math.Round(m.axes[i].position))
		if math.Abs(m.axes[i].position-float64(target[i])) > 0.25 || math.Abs(m.axes[i].velocity) > 3 {
			settled = false
		}
	}
	if settled {
		return m.target, true
	}
	return mygo.Rectangle{X: values[0], Y: values[1], Width: values[2] - values[0], Height: values[3] - values[1]}, false
}
func centeredFrame(current mygo.Rectangle, width, height int, area mygo.Rectangle) mygo.Rectangle {
	width = min(width, area.Width)
	height = min(height, area.Height)
	b := mygo.Rectangle{X: current.X + (current.Width-width)/2, Y: current.Y + (current.Height-height)/2, Width: width, Height: height}
	return clampPet(b, area)
}

// ResizeMain is main-only. The spring keeps velocity when a new mode interrupts
// the current movement. A stale request returns false without committing UI.
func (d *Desktop) ResizeMain(ctx context.Context, mode string, animated bool) (bool, error) {
	w := mygo.CallerWindow(ctx)
	if w == nil || d.roleOf(w) != "main" || mygo.CallerPage(ctx) != w.Page() {
		return false, errors.New("window mode permission denied")
	}
	if mode != "easy" && mode != "advanced" {
		return false, errors.New("invalid window mode")
	}
	if runtime.GOOS != "darwin" {
		return true, nil
	}
	var done chan bool
	_, err := d.perform(ctx, func() (DesktopReply, error) {
		if d.main == nil || d.main != w {
			return DesktopReply{}, errors.New("main window unavailable")
		}
		now := time.Now()
		current := d.main.ContentBounds()
		old := d.frame
		if old != nil {
			old.done <- false
		}
		if old == nil && d.mode == "advanced" && mode == "easy" && !w.IsFullScreen() && !w.IsMaximized() {
			d.advancedBounds = current
		}
		d.mode = mode
		// This is the current SmokeDev compact content size. Keep it as the
		// source of truth so the default small window matches the preview.
		width, height := 380, 420
		if mode == "advanced" {
			width, height = d.advancedBounds.Width, d.advancedBounds.Height
		}
		target := centeredFrame(current, width, height, mygo.Screen.DisplayMatching(current).WorkArea)
		setMainMinimumContentSize(d.main, min(340, target.Width), min(360, target.Height))
		if animated && !w.IsFullScreen() && !w.IsMaximized() {
			setMainTrafficLightsAlpha(d.main, 0, true)
		} else {
			setMainTrafficLightsAlpha(d.main, 1, false)
		}
		motion := newFrameMotion(current, target, now)
		motion.mode = mode
		if old != nil {
			for i := range motion.axes {
				motion.axes[i].velocity = old.axes[i].velocity
			}
		}
		done = motion.done
		if !animated || w.IsFullScreen() || w.IsMaximized() {
			if !w.IsFullScreen() && !w.IsMaximized() {
				w.SetContentBounds(target)
			}
			d.frame = nil
			d.finishMode(mode, target)
			done <- true
		} else {
			d.frame = motion
		}
		return DesktopReply{}, nil
	})
	if err != nil {
		return false, err
	}
	select {
	case completed := <-done:
		return completed, nil
	case <-ctx.Done():
		return false, ctx.Err()
	case <-d.stop:
		return false, errors.New("desktop stopped")
	}
}
func (d *Desktop) finishMode(mode string, target mygo.Rectangle) {
	if d.main == nil {
		return
	}
	if mode == "advanced" {
		setMainMinimumContentSize(d.main, min(d.mainMetrics.MinWidth, target.Width), min(d.mainMetrics.MinHeight, target.Height))
	} else {
		// Default compact size (380x420) is also the exact minimum size so
		// interactive dragging never snaps larger and cannot shrink below default.
		setMainMinimumContentSize(d.main, target.Width, target.Height)
	}
	setMainTrafficLightsAlpha(d.main, 1, true)
}
func (d *Desktop) tickMainFrame(now time.Time) {
	if d.frame == nil {
		return
	}
	if d.main == nil {
		d.frame.done <- false
		d.frame = nil
		return
	}
	b, settled := d.frame.step(now)
	if d.frame.frame != b {
		d.main.SetContentBounds(b)
		d.frame.frame = b
	}
	if settled {
		d.finishMode(d.frame.mode, d.frame.target)
		d.frame.done <- true
		d.frame = nil
	}
}
func configureMacMenu() {
	if runtime.GOOS != "darwin" {
		return
	}
	mygo.App.SetMenu(mygo.NewMenu([]*mygo.MenuItem{
		{Label: "有鱼", Submenu: []*mygo.MenuItem{
			{Label: "关于有鱼", Role: mygo.RoleAbout}, mygo.Separator(),
			{Label: "设置…", Accelerator: "Cmd+,", Click: func(*mygo.MenuItem, *mygo.Window) { desktop.openSettingsFromMenu() }}, mygo.Separator(),
			{Label: "服务", Role: mygo.RoleServices}, mygo.Separator(),
			{Label: "隐藏有鱼", Role: mygo.RoleHide}, {Label: "隐藏其他", Role: mygo.RoleHideOthers}, {Label: "全部显示", Role: mygo.RoleUnhide}, mygo.Separator(), {Label: "退出有鱼", Role: mygo.RoleQuit},
		}},
		{Label: "编辑", Submenu: []*mygo.MenuItem{{Label: "撤销", Role: mygo.RoleUndo}, {Label: "重做", Role: mygo.RoleRedo}, mygo.Separator(), {Label: "剪切", Role: mygo.RoleCut}, {Label: "复制", Role: mygo.RoleCopy}, {Label: "粘贴", Role: mygo.RolePaste}, {Label: "全选", Role: mygo.RoleSelectAll}}},
		{Label: "窗口", Submenu: []*mygo.MenuItem{{Label: "最小化", Role: mygo.RoleMinimize}, {Label: "缩放", Role: mygo.RoleZoom}, {Label: "关闭窗口", Role: mygo.RoleClose}, mygo.Separator(), {Label: "前置所有窗口", Role: mygo.RoleFront}, {Role: mygo.RoleWindow}}},
	}))
}

func (d *Desktop) openSettingsFromMenu() {
	d.action(d.showMain)
	go func() {
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			w := d.mainWindow()
			if w != nil {
				done, err := w.Page().Eval(`(() => {
					const nav = Array.from(document.querySelectorAll('.nav-list button')).find(b => b.textContent?.trim() === '设置');
					if (nav) { nav.click(); return true; }
					const toggle = document.querySelector('.mac-mode-button[data-mode-target="advanced"]');
					if (toggle) { toggle.click(); return false; }
					return false;
				})()`)
				if err == nil && done == true {
					return
				}
			}
			time.Sleep(120 * time.Millisecond)
		}
	}()
}
