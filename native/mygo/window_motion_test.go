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

func TestNativeFrameUnderDelayedDraw(t *testing.T) {
	from := mygo.Rectangle{X: -962, Y: 56, Width: 900, Height: 600}
	to := mygo.Rectangle{X: -702, Y: 146, Width: 380, Height: 420}
	for _, pair := range [][2]mygo.Rectangle{{from, to}, {to, from}} {
		start := time.Now()
		m := newFrameMotion(pair[0], pair[1], start)
		for frame := 1; frame <= 40; frame++ {
			next, settled := m.step(start.Add(time.Duration(frame) * 24 * time.Millisecond))
			if !settled {
				next = presentNativeFrame(m.frame, next, false)
			}
			if abs(next.X-m.frame.X) > modeButtonWidth/4 || abs(next.Y-m.frame.Y) > modeButtonHeight/4 || abs(2*next.X+next.Width-(2*from.X+from.Width)) > 1 || abs(2*next.Y+next.Height-(2*from.Y+from.Height)) > 1 {
				t.Fatal(frame, m.frame, next)
			}
			m.frame = next
			if settled {
				break
			}
		}
		if m.frame != pair[1] {
			t.Fatal("did not reach target", m.frame)
		}
	}
}

func TestFrameMotionWorkAreaDuringExpansion(t *testing.T) {
	area := mygo.Rectangle{X: 0, Y: 25, Width: 1024, Height: 705}
	from := mygo.Rectangle{X: 322, Y: 210, Width: 380, Height: 420}
	target := centeredFrame(from, 900, 600, area)
	now := time.Now()
	m := newFrameMotion(from, target, now)
	m.frame, _ = m.step(now.Add(24 * time.Millisecond))
	axes, frame, last := m.axes, m.frame, m.last
	if !m.retarget(frame, area) || m.target != target {
		t.Fatal("duplicate display event changed the destination")
	}
	area.Height -= 52
	if !m.retarget(frame, area) || m.target.Y+m.target.Height > area.Y+area.Height || m.axes != axes || m.last != last || m.frame != frame {
		t.Fatal("lost the motion during a change of work area")
	}
	next, done := m.step(now.Add(32 * time.Millisecond))
	if done || next.Width <= frame.Width || next.Width >= m.target.Width || len(m.done) != 0 {
		t.Fatal("premature resize completion", next)
	}
	final, done := m.step(now.Add(time.Second))
	if !done || final != m.target {
		t.Fatal("spring did not reach the adjusted bounds", final)
	}
	if m.retarget(frame, mygo.Rectangle{X: -1800, Width: 1600, Height: 900}) || m.target != final {
		t.Fatal("detached display needs immediate correction")
	}
}
