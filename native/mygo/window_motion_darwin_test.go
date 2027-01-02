// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
)

func TestFrameMotionCursorDuringExpansion(t *testing.T) {
	now := time.Now()
	from := mygo.Rectangle{X: 322, Y: 115, Width: 380, Height: 420}
	to := mygo.Rectangle{X: 62, Y: 25, Width: 900, Height: 600}
	m := newFrameMotion(from, to, now)
	p := mygo.Point{X: from.X + from.Width - 55, Y: from.Y + 26}
	for i := range 8 {
		at := now.Add(time.Duration(i) * 16 * time.Millisecond)
		m.trackButton(p, at)
		if m.approaching {
			t.Fatal("stationary cursor limited expansion")
		}
		m.frame, _ = m.step(at)
	}
	p = mygo.Point{X: m.frame.X + m.frame.Width - 55, Y: m.frame.Y + 26}
	m.trackButton(p, now.Add(130*time.Millisecond))
	if !m.approaching {
		t.Fatal("missed a pointer entering the moving button")
	}
	p.X++
	m.trackButton(p, now.Add(199*time.Millisecond))
	if m.approaching {
		t.Fatal("extended a single approach indefinitely")
	}
	m.trackButton(mygo.Point{}, now.Add(200*time.Millisecond))
	m.trackButton(p, now.Add(201*time.Millisecond))
	m.trackButton(mygo.Point{}, now.Add(202*time.Millisecond))
	if m.approaching {
		t.Fatal("limited the frame after leaving")
	}
}

func TestFrameMotionAfterButtonApproach(t *testing.T) {
	from := mygo.Rectangle{X: 159, Y: 67, Width: 706, Height: 532}
	target := mygo.Rectangle{X: 245, Y: 97, Width: 534, Height: 472}
	m := newFrameMotion(from, target, time.Now())
	if m.followButton(target) != target {
		t.Fatal("uninterrupted spring was clipped")
	}
	m.approaching = true
	m.frame = m.followButton(target)
	m.approaching = false
	for range 10 {
		previous := m.frame
		m.frame = m.followButton(target)
		if abs(m.frame.X-previous.X) > modeButtonWidth/4 || abs(m.frame.Y-previous.Y) > modeButtonHeight/4 {
			t.Fatal("jump after leaving button", previous, m.frame)
		}
		if m.frame == target && !m.catchingUp {
			return
		}
	}
	t.Fatal("never caught up")
}
