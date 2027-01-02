// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"image"
	"image/color"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestNativePetGallery(t *testing.T) {
	// Draw with an in-memory sheet so this also runs in a fresh checkout.
	bitmap := ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 4, 4)))
	art := &nativePetAtlas{States: map[string]*gallerySprite{}}
	for _, item := range petGalleryStates {
		art.States[item.key] = &gallerySprite{FrameWidth: 192, FrameHeight: 208, FPS: 4, Loop: item.key == "idle", pictures: []*ui.Bitmap{bitmap, bitmap}}
	}
	h := &home{visible: ui.NewSignal(true)}
	for _, available := range []float32{515, 517} {
		tt := ui.NewTester(func() { h.petGallery(art, available, ui.NewSignal(0)) }, 719, available)
		defer tt.Close()
		tt.SetScale(2)
		tt.Frame()
		for _, item := range petGalleryStates {
			box, ok := tt.Find(item.name)
			if !ok || box.X < 0 || box.Y < 0 || box.X+box.W > 719.1 || box.Y+box.H > available+.1 {
				t.Fatal("missing or clipped", item.key, box)
			}
		}
		last, ok := tt.Find(petGalleryStates[len(petGalleryStates)-1].name)
		if !ok || last.Y+last.H < available-.1 {
			t.Fatal("gallery did not fill the workspace", last)
		}
		if err := tt.Click("左睡"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(time.Second)
		if !tt.Checked("左睡") || tt.Timers() == 0 {
			t.Fatal("sleep pose did not animate")
		}
		tt.Key(0, ui.KeyRight)
		if !tt.Checked("右睡") {
			t.Fatal("keyboard did not switch poses")
		}
		h.visible.Set(false)
		tt.Advance(time.Second)
		if tt.FrameRequested() || tt.Timers() != 0 {
			t.Fatal("hidden gallery retained animation work")
		}
		h.visible.Set(true)
		tt.Advance(time.Second)
		if tt.Timers() == 0 {
			t.Fatal("animation did not resume")
		}
		tt.SetReduceMotion(true)
		tt.Advance(time.Second)
		if tt.FrameRequested() || tt.Timers() != 0 {
			t.Fatal("reduced motion continued to animate")
		}
		tt.SetReduceMotion(false)
		// Interrupt the continuous transforms after the short selection fade
		// and before the next image in this four-fps fixture.
		for _, label := range []string{"跳起", "倒睡", "趴睡", "晕倒", "生气", "落地"} {
			if err := tt.Click(label); err != nil {
				t.Fatal(err)
			}
			tt.Advance(200 * time.Millisecond)
			if !tt.Checked(label) || !tt.FrameRequested() {
				t.Fatal("stalled pose transition", label)
			}
		}
		if err := tt.Click("挥手"); err != nil {
			t.Fatal(err)
		}
		tt.Advance(2 * time.Second)
		if tt.FrameRequested() || tt.Timers() != 0 {
			t.Fatal("one-shot gesture did not finish")
		}
	}
}

func TestNativePetPackedFrames(t *testing.T) {
	// One transparent stage, a resting pose and two animation frames.
	sheet := image.NewNRGBA(image.Rect(0, 0, 3, 1))
	copy(sheet.Pix, []byte{255, 0, 0, 255, 0, 255, 0, 255, 0, 0, 255, 255})
	atlas, err := desktopBitmap(sheet)
	if err != nil {
		t.Fatal(err)
	}
	sprite := gallerySprite{FPS: 4, Loop: true, preview: atlas, poses: []galleryFrame{{0, 0, 1, 1, 0, 0}, {1, 0, 1, 1, -1, 0}, {2, 0, 1, 1, 1, 0}}}
	tt := ui.NewTester(func() {
		start := ui.Current().Now()
		ui.Box().Style(s.Size(s.Fill)).Draw(func(p *ui.Painter, r ui.Rect) {
			sprite.draw(p, r, "idle", time.Time{}, false, false)
			sprite.draw(p, r, "idle", start, true, false)
		})
	}, 8, 8)
	defer tt.Close()
	tt.Frame()
	red, green, blue := color.RGBA{R: 255, A: 255}, color.RGBA{G: 255, A: 255}, color.RGBA{B: 255, A: 255}
	for i := range 3 {
		img := tt.Image()
		if img.RGBAAt(4, 4) != red || i%2 == 0 && img.RGBAAt(3, 4) != green || i%2 == 1 && img.RGBAAt(5, 4) != blue {
			t.Fatal("incorrect sprite origin or sequence", i, img.RGBAAt(3, 4), img.RGBAAt(4, 4), img.RGBAAt(5, 4))
		}
		tt.Advance(250 * time.Millisecond)
	}
}
