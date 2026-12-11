package main

import (
	"github.com/egoist/mygo"
	"testing"
	"time"
)

func TestFrameMotionMaintainsCenterAndRetargets(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 25, Width: 1512, Height: 920}
	from := mygo.Rectangle{X: 566, Y: 275, Width: 380, Height: 420}
	target := centeredFrame(from, 900, 600, area)
	now := time.Now()
	motion := newFrameMotion(from, target, now)
	for i := 1; i <= 9; i++ {
		b, _ := motion.step(now.Add(time.Duration(i) * 16 * time.Millisecond))
		if abs(b.X*2+b.Width-from.X*2-from.Width) > 1 || abs(b.Y*2+b.Height-from.Y*2-from.Height) > 1 {
			t.Fatalf("center drift: %+v", b)
		}
	}
	current, _ := motion.step(now.Add(160 * time.Millisecond))
	if current.Width <= 380 || current.Width >= 900 {
		t.Fatal("no intermediate native frame")
	}
	reverse := newFrameMotion(current, from, now.Add(160*time.Millisecond))
	for i := range reverse.axes {
		reverse.axes[i].velocity = motion.axes[i].velocity
	}
	if reverse.axes[2].velocity != motion.axes[2].velocity {
		t.Fatal("velocity lost on reversal")
	}
	settled := false
	for i := 11; i < 80; i++ {
		var b mygo.Rectangle
		b, settled = reverse.step(now.Add(time.Duration(i) * 16 * time.Millisecond))
		if settled {
			if b != from {
				t.Fatalf("settled at %+v", b)
			}
			break
		}
	}
	if !settled {
		t.Fatal("spring did not settle")
	}
	clamped := centeredFrame(mygo.Rectangle{X: 0, Y: 25, Width: 380, Height: 420}, 900, 600, area)
	if clamped.X < area.X || clamped.Y < area.Y {
		t.Fatal("expanded frame outside work area")
	}
}
