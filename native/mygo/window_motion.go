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

type springAxis struct{ position, velocity float64 }

func (s springAxis) step(target, dt float64) springAxis {
	const omega = 18.5
	offset := s.position - target
	coefficient := s.velocity + omega*offset
	exp := math.Exp(-omega * dt)
	return springAxis{target + (offset+coefficient*dt)*exp, (s.velocity - omega*coefficient*dt) * exp}
}

type frameMotion struct {
	axes        [4]springAxis
	target      mygo.Rectangle
	frame       mygo.Rectangle
	last        time.Time
	mode        string
	approaching bool
	catchingUp  bool
	pointer     mygo.Point
	pointerSet  bool
	arrival     time.Time
	done        chan bool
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
func (m *frameMotion) retarget(current, area mygo.Rectangle) bool {
	if area.Width <= 0 || area.Height <= 0 || current.X >= area.X+area.Width || current.Y >= area.Y+area.Height || current.X+current.Width <= area.X || current.Y+current.Height <= area.Y {
		return false
	}
	m.target = centeredFrame(m.target, m.target.Width, m.target.Height, area)
	return true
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

// A delayed SetWindowPos can otherwise skip over the title-bar button
// before Windows delivers a press. Bound only the presented frame, so the
// spring and its velocity continue on the same clock through a reversal.
func presentNativeFrame(from, to mygo.Rectangle, approaching bool) mygo.Rectangle {
	a, b := frameEdges(from), frameEdges(to)
	fraction := 1.0
	for i, end := range b {
		limit := modeButtonWidth / 4
		if i%2 != 0 {
			limit = modeButtonHeight / 4
		}
		if approaching {
			limit = (limit + 3) / 4
		}
		if distance := abs(end - a[i]); distance > limit {
			fraction = min(fraction, float64(limit)/float64(distance))
		}
	}
	if fraction == 1 {
		return to
	}
	for i := range a {
		a[i] += int(math.Round(float64(b[i]-a[i]) * fraction))
	}
	return mygo.Rectangle{X: a[0], Y: a[1], Width: a[2] - a[0], Height: a[3] - a[1]}
}

// The spring keeps its velocity while a pointer approaches. Bound the
// remaining distance after the pointer leaves, too: otherwise the first
// unguarded frame can move the button past the next click.
func (m *frameMotion) followButton(target mygo.Rectangle) mygo.Rectangle {
	if !m.approaching && !m.catchingUp {
		return target
	}
	b := presentNativeFrame(m.frame, target, m.approaching)
	m.catchingUp = b != target
	return b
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

func (d *Desktop) rememberAdvancedSize(b mygo.Rectangle) {
	// A small screen's automatic fit should not become a manual size on a larger one.
	if b.Width == d.mainMetrics.Width && b.Height == d.mainMetrics.Height {
		d.advancedBounds = mygo.Rectangle{}
	} else {
		d.advancedBounds = b
	}
}

// ResizeMain is main-only. The spring keeps velocity when a new mode interrupts
// the current movement. A stale request returns false without committing UI.
func (d *Desktop) ResizeMain(ctx context.Context, mode string, animated bool) (bool, error) {
	w := mygo.CallerWindow(ctx)
	if w == nil || w.Page() == nil || d.roleOf(w) != "main" || mygo.CallerPage(ctx) != w.Page() {
		return false, errors.New("window mode permission denied")
	}
	return d.resizeMainWindow(ctx, w, mode, animated)
}
func (d *Desktop) resizeMainWindow(ctx context.Context, w *mygo.Window, mode string, animated bool) (bool, error) {
	if mode != "easy" && mode != "advanced" {
		return false, errors.New("invalid window mode")
	}
	var done chan bool
	_, err := d.perform(ctx, func() (DesktopReply, error) {
		if d.main == nil || d.main != w {
			return DesktopReply{}, errors.New("main window unavailable")
		}
		done = d.beginMainResize(w, mode, animated)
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

func (d *Desktop) beginMainResize(w *mygo.Window, mode string, animated bool) chan bool {
	if d.frame != nil {
		d.frame.done <- false
	}
	previous := d.mode
	d.mode = mode
	if mainWindowSnapped(w) {
		// Changing the frame would detach the window from its Snap group.
		d.frame = nil
		d.finishMode(mode, mainContentBounds(w))
	} else {
		return d.applyWindowMode(w, previous, animated)
	}
	return nil
}

func (d *Desktop) applyWindowMode(w *mygo.Window, previous string, animated bool) chan bool {
	current := mainContentBounds(w)
	old := d.frame
	// An interrupted spring leaves an intermediate frame, never a saved size.
	if old == nil && previous == "advanced" && d.mode == "easy" {
		d.rememberAdvancedSize(current)
	}
	screen := chooseDisplay(desktopDisplays(), windowMonitor(w), "", current)
	if !d.updateMainMetrics(screen) {
		d.frame = nil
		d.finishMode(d.mode, current)
		return nil
	}
	width, height := d.mainModeSize(d.mode)
	target := centeredFrame(current, width, height, screen.WorkArea)
	setMainMinimumContentSize(w, min(340, target.Width), min(360, target.Height))
	if !animated || current == target || !w.IsVisible() || w.IsMinimized() {
		if current != target {
			setMainContentBounds(w, target)
		}
		d.frame = nil
		d.finishMode(d.mode, target)
		return nil
	}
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
	minW, minH := min(380, target.Width), min(420, target.Height)
	if mode == "advanced" {
		minW, minH = min(d.mainMetrics.MinWidth, target.Width), min(d.mainMetrics.MinHeight, target.Height)
	}
	// Default compact size (380x420) is also the exact minimum size so
	// interactive dragging never snaps larger and cannot shrink below default.
	setMainMinimumContentSize(d.main, minW, minH)
	syncMainWindowDPI(d.main, minW, minH)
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
		// A user can snap the window in the middle of the spring.
		w := d.main
		native := !settled && w.Page() == nil
		watchPress := native && (d.frame.mode == "easy" || runtime.GOOS == "darwin")
		var snapped, pending bool
		mygo.RunOnMain(func() {
			// Let a queued press land before the moving title bar slips
			// out from under it. The spring keeps advancing in real time.
			if watchPress && nativeInputPending(w, d.frame) {
				pending = true
				return
			}
			if native && runtime.GOOS == "windows" {
				b = presentNativeFrame(d.frame.frame, b, d.frame.approaching)
			} else if runtime.GOOS == "darwin" && (native || d.frame.catchingUp) {
				if settled {
					d.frame.approaching = false
				}
				b = d.frame.followButton(b)
				settled = settled && !d.frame.catchingUp
			}
			snapped = mainWindowSnapped(w)
			if !snapped {
				setMainContentBounds(w, b)
			}
		})
		if pending {
			return
		}
		if snapped {
			d.finishMode(d.mode, mainContentBounds(w))
			d.frame.done <- true
			d.frame = nil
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
			shortcutItem("流量", "Cmd+7", "page:7"),
		}},
		{Label: "窗口", Submenu: []*mygo.MenuItem{
			{Label: "最小化", Role: mygo.RoleMinimize},
			{Label: "填充", Role: mygo.RoleZoom, Disabled: true},
			{Label: "进入全屏幕", Role: mygo.RoleToggleFullScreen, Disabled: true},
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
			_ = emitMainShortcut(d.main, shortcut)
			return
		}
		if strings.HasPrefix(shortcut, "page:") {
			d.shortcutPending = shortcut
			d.showMain()
			d.deliverSettings()
			return
		}
		if d.main != nil && d.mainReady {
			_ = emitMainShortcut(d.main, shortcut)
		}
	})
}

func (d *Desktop) deliverSettings() {
	if d.main != nil && d.mainReady && d.settingsPending {
		if emitMainShortcut(d.main, "settings") == nil {
			d.settingsPending = false
		}
	}
	if d.main != nil && d.mainReady && d.shortcutPending != "" {
		if emitMainShortcut(d.main, d.shortcutPending) == nil {
			d.shortcutPending = ""
		}
	}
}
