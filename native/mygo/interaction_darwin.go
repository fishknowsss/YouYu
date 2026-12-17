//go:build darwin && youyucheck

package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

func init() { checkPetInput = checkPanelPet }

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
			target := mygo.Point{X: area.X + area.Width/2, Y: area.Y + area.Height/2}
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
			if !visible || scale != screen.ScaleFactor || frame.Width != 190 || frame.Height != 212 ||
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
		d.setNativeNotice(&UserNotice{Revision: 1, Tone: "info", Message: "本机测试", ExpiresAt: time.Now().Add(time.Minute).Format(time.RFC3339)})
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
	want := macNoticeBounds(primary.WorkArea)
	if err := nativeUntil(func() bool {
		n := desktop.noticeWindow()
		return n != nil && n.IsVisible() && n.Bounds() == want
	}); err != nil {
		return fmt.Errorf("notice not at primary screen bottom right: %w", err)
	}
	mygo.RunOnMain(func() { interactionProbe.window.Destroy() })
	fmt.Printf("AppKit pet: transparent pixels, body, accessible press, drag/cancel/drop across %d display(s), notice %+v passed\n", len(displays), want)
	return nil
}
