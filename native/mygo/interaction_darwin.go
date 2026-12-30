//go:build darwin && youyucheck

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func init() {
	checkPetInput = checkPanelPet
}

func pinCheckWindow(w *mygo.Window) {
	// A WKWebView outside the active Space suspends animation frames. MyGo's
	// all-Spaces setter also changes fullscreen eligibility, which we must test.
	mygo.RunOnMain(func() {
		const moveToActiveSpace = 1 << 1
		win := objc.ID(w.NativeHandle())
		behavior := win.Send(objc.RegisterName("collectionBehavior"))
		win.Send(objc.RegisterName("setCollectionBehavior:"), uintptr(behavior)|moveToActiveSpace)
	})
	w.SetAlwaysOnTop(true)
}

func checkNativeWindowControls(w *mygo.Window) error {
	var behavior uintptr
	var zoomVisible bool
	var zoomActions, fullScreenActions int
	var enabled bool
	mygo.RunOnMain(func() {
		sel := objc.RegisterName
		win := objc.ID(w.NativeHandle())
		behavior = uintptr(win.Send(sel("collectionBehavior")))
		zoom := win.Send(sel("standardWindowButton:"), 2)
		zoomVisible = zoom != 0 && zoom.Send(sel("isHidden")) == 0
		app := objc.ID(objc.GetClass("NSApplication")).Send(sel("sharedApplication"))
		var walk func(objc.ID)
		walk = func(menu objc.ID) {
			for i, n := 0, int(menu.Send(sel("numberOfItems"))); i < n; i++ {
				item := menu.Send(sel("itemAtIndex:"), i)
				if sub := item.Send(sel("submenu")); sub != 0 {
					walk(sub)
				}
				switch objc.SEL(item.Send(sel("action"))) {
				case sel("performZoom:"):
					zoomActions++
				case sel("toggleFullScreen:"):
					fullScreenActions++
				default:
					continue
				}
				enabled = enabled || item.Send(sel("isEnabled")) != 0
			}
		}
		walk(app.Send(sel("mainMenu")))
		win.Send(sel("performZoom:"), 0)
	})
	const blocked = macFullScreenNone | macDisallowTiling
	if behavior&blocked != blocked || !zoomVisible || w.IsMaximizable() || enabled || zoomActions == 0 || fullScreenActions == 0 {
		return fmt.Errorf("unexpected zoom or full screen: flags=%#x zoomVisible=%t zoomEnabled=%t menu zoom=%d fullscreen=%d enabled=%t", behavior, zoomVisible, w.IsMaximizable(), zoomActions, fullScreenActions, enabled)
	}
	return nil
}

func checkPlatformLayout(w *mygo.Window) error {
	// Exercise the first native resize after AppKit has attached its toolbar.
	before := w.ContentBounds()
	target := before
	target.Width++
	w.SetContentBounds(target)
	resized := w.ContentBounds()
	w.SetContentBounds(before)
	if resized.Height != before.Height || resized.Width != target.Width || w.ContentBounds() != before {
		return fmt.Errorf("first resize changed toolbar compensation: %+v -> %+v -> %+v", before, resized, w.ContentBounds())
	}
	_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
		// Simulate AppKit moving a hidden window after a display change.
		desktop.hideMainLocked()
		displaced := before
		displaced.X = mygo.Screen.DisplayMatching(before).WorkArea.X
		w.SetContentBounds(displaced)
		desktop.showMain()
		if got := w.ContentBounds(); got != before {
			return DesktopReply{}, fmt.Errorf("hidden main restored %+v, want %+v", got, before)
		}
		d := &Desktop{tray: desktop.tray, renderedTray: traySnapshotView{Status: "running", MenuBarDisplay: "speed", Mode: "rule", CurrentNode: "香港 01"}}
		defer func() {
			d.renderedTray = desktop.renderedTray
			d.trayRates = desktop.trayRates
			d.syncTrayDisplayLocked()
		}()
		original := d.tray.Bounds().Width
		width := 0
		for i, sample := range []biz.RuntimeStats{{}, {DownloadPerSecond: 13212058, UploadPerSecond: 876544}, {DownloadPerSecond: 999 * 1024, UploadPerSecond: 2 << 30}} {
			d.trayRates = sample
			d.syncTrayDisplayLocked()
			if d.trayDisplay.down == "" || d.trayDisplay.region != "" {
				return DesktopReply{}, errors.New("speed image missing")
			}
			if os.Getenv("YOUYU_VERIFY_CAPTURE") == "1" {
				if err := os.WriteFile(fmt.Sprintf(".cache/speed-%d.png", i), menuBarSpeedIcon(d.trayDisplay.down, d.trayDisplay.up), 0644); err != nil {
					return DesktopReply{}, err
				}
			}
			if err := nativeUntil(func() bool { return d.tray.Bounds().Width > original }); err != nil {
				return DesktopReply{}, fmt.Errorf("status item did not grow: %d -> %d", original, d.tray.Bounds().Width)
			}
			if n := d.tray.Bounds().Width; n-original > 42 || width != 0 && width != n {
				return DesktopReply{}, fmt.Errorf("unstable status item: %d -> %d", width, n)
			} else {
				width = n
			}
		}
		d.renderedTray.MenuBarDisplay = "region"
		d.syncTrayDisplayLocked()
		if err := nativeUntil(func() bool { n := d.tray.Bounds().Width; return n > original && n < width }); err != nil {
			return DesktopReply{}, fmt.Errorf("failed to restore region item: %d", d.tray.Bounds().Width)
		}
		d.renderedTray.MenuBarDisplay = "icon"
		d.syncTrayDisplayLocked()
		if err := nativeUntil(func() bool { return d.tray.Bounds().Width == original }); err != nil {
			return DesktopReply{}, errors.New("failed to restore plain status item")
		}
		fmt.Printf("Native menu bar width: icon %d pt, two rates %d pt, region and icon restored\n", original, width)
		return DesktopReply{}, nil
	})
	return err
}

// Exercise the actual AppKit panel and the shared drag handlers. Only points
// inside this fixture are supplied. Never move the pointer or post global input.
func checkPanelPet() error {
	type panelFrame struct{ X, Y, Width, Height float64 }
	primary := mygo.Screen.PrimaryDisplay()
	displays := mygo.Screen.Displays()
	_, err := desktop.perform(context.Background(), func() (DesktopReply, error) {
		d, w := desktop, desktop.pet
		if w == nil || !d.petReady || w.art == nil || w.NativeHandle() == 0 {
			return DesktopReply{}, errors.New("pet not ready")
		}
		d.setState("idle")
		if !d.drawPet(time.Now()) {
			return DesktopReply{}, errors.New("missing pet image")
		}
		panel := objc.ID(w.NativeHandle())
		for _, p := range []struct {
			x, y int
			hit  bool
		}{{12, 12, false}, {34, 37, false}, {102, 120, true}, {80, 150, true}} {
			d.setIgnoring(!w.art.Hit(p.x, p.y))
			var ignores bool
			mygo.RunOnMain(func() { ignores = panel.Send(objc.RegisterName("ignoresMouseEvents")) != 0 })
			if ignores == p.hit {
				return DesktopReply{}, fmt.Errorf("wrong panel hit at %d,%d", p.x, p.y)
			}
		}
		for _, screen := range displays {
			area := screen.WorkArea
			target := mygo.Point{X: area.X + area.Width/3, Y: area.Y + area.Height/3}
			origin := w.Bounds()
			start := mygo.Point{X: origin.X + 95, Y: origin.Y + 106}
			d.handlePetInput(petInput{w, "startDrag", start})
			d.movePet(time.Now(), target)
			var frame panelFrame
			var scale float64
			var visible bool
			mygo.RunOnMain(func() {
				frame = objc.Send[panelFrame](panel, objc.RegisterName("frame"))
				scale = objc.Send[float64](panel, objc.RegisterName("backingScaleFactor"))
				visible = panel.Send(objc.RegisterName("isVisible")) != 0 && panel.Send(objc.RegisterName("isOpaque")) == 0
			})
			if !d.drag.moved || !visible || scale != screen.ScaleFactor || frame.Width != 190 || frame.Height != 212 ||
				int(frame.X)+95 != target.X || primary.Bounds.Height-int(frame.Y)-106 != target.Y {
				return DesktopReply{}, fmt.Errorf("panel frame %+v scale %.2f target %+v", frame, scale, target)
			}
			d.handlePetInput(petInput{owner: w, op: "cancel"})
			if d.drag != nil || w.Bounds() != origin {
				return DesktopReply{}, errors.New("drag cancellation lost original bounds")
			}
			d.handlePetInput(petInput{w, "startDrag", start})
			d.handlePetInput(petInput{w, "stopDrag", target})
			if d.drag != nil || d.petDisplay.ID != screen.ID || w.bounds.X+95 != target.X || w.bounds.Y+106 != target.Y {
				return DesktopReply{}, errors.New("drag ended on the wrong display")
			}
		}
		mygo.RunOnMain(func() {
			panel.Send(objc.RegisterName("contentView")).Send(objc.RegisterName("accessibilityPerformPress"))
		})
		return DesktopReply{}, nil
	})
	if err != nil {
		return err
	}
	if err := nativeUntil(func() bool {
		var done bool
		_, _ = desktop.perform(context.Background(), func() (DesktopReply, error) {
			done = interactionProbe.waves > 0 && desktop.state == "wave"
			return DesktopReply{}, nil
		})
		return done
	}); err != nil {
		return fmt.Errorf("AppKit accessibility press: %w", err)
	}
	mygo.RunOnMain(func() {
		objc.ID(shownPet.NativeHandle()).Send(objc.RegisterName("contentView")).Send(objc.RegisterName("accessibilityPerformShowMenu"))
	})
	if err := nativeUntil(func() bool {
		var anchored bool
		_, _ = desktop.perform(context.Background(), func() (DesktopReply, error) {
			w := desktop.pet
			center := mygo.Point{X: w.bounds.X + w.bounds.Width/2, Y: w.bounds.Y + w.bounds.Height/2}
			mygo.RunOnMain(func() {
				if menu := w.quick; menu != nil && menu.IsVisible() {
					b := menu.Bounds()
					anchored = b == petMenuBounds(desktop.petDisplay.WorkArea, center, b.Height, 1)
				}
			})
			return DesktopReply{}, nil
		})
		return anchored
	}); err != nil {
		return fmt.Errorf("AppKit accessibility menu away from pet: %w", err)
	}
	mygo.RunOnMain(func() { interactionProbe.window.Destroy() })
	fmt.Printf("AppKit pet: transparent pixels, body, accessible press and menu, drag/cancel/drop across %d display(s) passed\n", len(displays))
	return nil
}
