package main

import (
	"context"
	"errors"
	"math"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

// A nil viewport precedes a native transition. A size is the final client
// area in DIPs, including any mode change made while the window was expanded.
type mainViewport struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

var viewportChanged = mygo.NewEvent[*mainViewport]("youyu:viewport")

func sendMainViewport(w *mygo.Window) {
	b := w.ContentBounds()
	_ = viewportChanged.Emit(w, &mainViewport{Width: b.Width, Height: b.Height})
}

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

func (d *Desktop) mainModeSize(mode string) (int, int) {
	if mode == "easy" {
		return 380, 420
	}
	if d.advancedBounds.Width > 0 && d.advancedBounds.Height > 0 {
		return d.advancedBounds.Width, d.advancedBounds.Height
	}
	return d.mainMetrics.Width, d.mainMetrics.Height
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
	var done chan bool
	_, err := d.perform(ctx, func() (DesktopReply, error) {
		if d.main == nil || d.main != w {
			return DesktopReply{}, errors.New("main window unavailable")
		}
		if d.frame != nil {
			d.frame.done <- false
		}
		previous := d.mode
		d.mode = mode
		// The OS owns both the expanded frame and its saved normal bounds.
		// Wait for the latter before sizing or changing minimum constraints.
		var expanded bool
		mygo.RunOnMain(func() { expanded = d.viewportPending() || w.IsFullScreen() || w.IsMaximized() })
		if expanded {
			if d.frame != nil {
				d.modeFrameInterrupted = true
			}
			if d.modeBeforeExpand == "" {
				d.modeBeforeExpand = previous
			}
			d.frame = nil
			setMainTrafficLightsAlpha(w, 1, false)
		} else {
			d.modeBeforeExpand = ""
			done = d.applyWindowMode(w, previous, animated, mygo.Rectangle{})
		}
		return DesktopReply{}, nil
	})
	if err != nil || done == nil {
		return err == nil, err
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

func (d *Desktop) restoreWindowMode(w *mygo.Window, normal mygo.Rectangle) {
	if d.main != w || d.modeBeforeExpand == "" || w.IsFullScreen() || w.IsMaximized() || w.IsMinimized() {
		return
	}
	previous := d.modeBeforeExpand
	d.modeBeforeExpand = ""
	if previous != d.mode || d.modeFrameInterrupted {
		d.applyWindowMode(w, previous, false, normal)
	}
}

func (d *Desktop) applyWindowMode(w *mygo.Window, previous string, animated bool, normal mygo.Rectangle) chan bool {
	current := w.ContentBounds()
	if normal.Width == 0 {
		normal = current
	}
	old := d.frame
	// An interrupted spring leaves an intermediate frame, never a saved size.
	if old == nil && !d.modeFrameInterrupted && previous == "advanced" && d.mode == "easy" {
		d.advancedBounds = normal
	}
	d.modeFrameInterrupted = false
	width, height := d.mainModeSize(d.mode)
	screen := chooseDisplay(mygo.Screen.Displays(), windowMonitor(w), "", current)
	target := centeredFrame(normal, width, height, screen.WorkArea)
	setMainMinimumContentSize(w, min(340, target.Width), min(360, target.Height))
	if !animated || current == target || !w.IsVisible() || w.IsMinimized() {
		setMainTrafficLightsAlpha(w, 1, false)
		if current != target {
			w.SetContentBounds(target)
		}
		d.frame = nil
		d.finishMode(d.mode, target)
		return nil
	}
	setMainTrafficLightsAlpha(w, 0, true)
	motion := newFrameMotion(current, target, time.Now())
	motion.mode = d.mode
	if old != nil {
		for i := range motion.axes {
			motion.axes[i].velocity = old.axes[i].velocity
		}
	}
	d.frame = motion
	return motion.done
}

func (d *Desktop) finishMode(mode string, target mygo.Rectangle) {
	if d.main == nil {
		return
	}
	minW, minH := target.Width, target.Height
	if mode == "advanced" {
		minW, minH = min(d.mainMetrics.MinWidth, target.Width), min(d.mainMetrics.MinHeight, target.Height)
	}
	// Default compact size (380x420) is also the exact minimum size so
	// interactive dragging never snaps larger and cannot shrink below default.
	setMainMinimumContentSize(d.main, minW, minH)
	syncMainWindowDPI(d.main, minW, minH)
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
		// Check ownership and write on the same UI turn. If the OS took
		// over mid-spring, only finish sizing once normal bounds return.
		w := d.main
		var expanded bool
		mygo.RunOnMain(func() {
			expanded = d.viewportPending() || w.IsFullScreen() || w.IsMaximized()
			if !expanded {
				w.SetContentBounds(b)
			}
		})
		if expanded {
			d.modeBeforeExpand = d.mode
			d.modeFrameInterrupted = true
			d.frame.done <- true
			d.frame = nil
			setMainTrafficLightsAlpha(w, 1, false)
			return
		}
		d.frame.frame = b
	}
	if settled {
		d.finishMode(d.frame.mode, d.frame.target)
		d.frame.done <- true
		d.frame = nil
	}
}
func macMenuItems() []*mygo.MenuItem {
	shortcutItem := func(label, acc, name string) *mygo.MenuItem {
		return &mygo.MenuItem{
			Label:       label,
			Accelerator: acc,
			Click:       func(*mygo.MenuItem, *mygo.Window) { desktop.emitShortcut(name) },
		}
	}
	return []*mygo.MenuItem{
		{Label: "有鱼", Submenu: []*mygo.MenuItem{
			{Label: "关于有鱼", Role: mygo.RoleAbout}, mygo.Separator(),
			{Label: "设置…", Accelerator: "Cmd+,", Click: func(*mygo.MenuItem, *mygo.Window) { desktop.openSettingsFromMenu() }}, mygo.Separator(),
			{Label: "服务", Role: mygo.RoleServices}, mygo.Separator(),
			{Label: "隐藏有鱼", Role: mygo.RoleHide}, {Label: "隐藏其他", Role: mygo.RoleHideOthers}, {Label: "全部显示", Role: mygo.RoleUnhide}, mygo.Separator(), {Label: "退出有鱼", Role: mygo.RoleQuit},
		}},
		{Label: "编辑", Submenu: []*mygo.MenuItem{
			{Label: "撤销", Role: mygo.RoleUndo}, {Label: "重做", Role: mygo.RoleRedo}, mygo.Separator(),
			{Label: "剪切", Role: mygo.RoleCut}, {Label: "复制", Role: mygo.RoleCopy}, {Label: "粘贴", Role: mygo.RolePaste}, {Label: "全选", Role: mygo.RoleSelectAll},
		}},
		{Label: "视图", Submenu: []*mygo.MenuItem{
			shortcutItem("刷新订阅", "Cmd+R", "refresh"),
			mygo.Separator(),
			shortcutItem("首页", "Cmd+1", "page:1"),
			shortcutItem("节点", "Cmd+2", "page:2"),
			shortcutItem("连接", "Cmd+3", "page:3"),
			shortcutItem("测试", "Cmd+4", "page:4"),
			shortcutItem("桌宠", "Cmd+5", "page:5"),
			shortcutItem("设置", "Cmd+6", "page:6"),
		}},
		{Label: "窗口", Submenu: []*mygo.MenuItem{
			{Label: "最小化", Role: mygo.RoleMinimize},
			{Label: "缩放", Role: mygo.RoleZoom},
			{Label: "切换全屏", Role: mygo.RoleToggleFullScreen},
			{Label: "关闭窗口", Accelerator: "Cmd+W", Click: func(*mygo.MenuItem, *mygo.Window) { desktop.action(desktop.closeOrHideMainLocked) }},
			mygo.Separator(),
			{Label: "前置所有窗口", Role: mygo.RoleFront},
			{Role: mygo.RoleWindow},
		}},
	}
}

func configureMacMenu() {
	if runtime.GOOS != "darwin" {
		return
	}
	mygo.App.SetMenu(mygo.NewMenu(macMenuItems()))
}

var settingsRequested = mygo.NewEvent[bool]("youyu:settings")

func (d *Desktop) openSettingsFromMenu() {
	d.action(func() {
		d.settingsPending = true
		d.showMain()
		d.deliverSettings()
	})
}

func (d *Desktop) emitShortcut(shortcut string) {
	if shortcut == "" {
		return
	}
	d.action(func() {
		if d.main != nil && d.mainReady && d.main.IsVisible() {
			_ = ShortcutTriggered.Emit(d.main, shortcut)
			return
		}
		if strings.HasPrefix(shortcut, "page:") {
			d.shortcutPending = shortcut
			d.showMain()
			d.deliverSettings()
			return
		}
		if d.main != nil && d.mainReady {
			_ = ShortcutTriggered.Emit(d.main, shortcut)
		}
	})
}

func (d *Desktop) deliverSettings() {
	if d.main != nil && d.mainReady && d.settingsPending {
		if settingsRequested.Emit(d.main, true) == nil {
			d.settingsPending = false
		}
	}
	if d.main != nil && d.mainReady && d.shortcutPending != "" {
		if ShortcutTriggered.Emit(d.main, d.shortcutPending) == nil {
			d.shortcutPending = ""
		}
	}
}
