package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/pet"
)

func TestDockWakeWithoutPointerMovement(t *testing.T) {
	now := time.Now()
	const idle = time.Hour
	d := &Desktop{petVisible: true, pet: &petWindow{}, state: "edgeRight"}
	if d.nextDockTick(now, idle) != 0 {
		t.Fatal("uninitialized pose should start its timer")
	}
	d.tickDock(now)
	for _, test := range []struct {
		state         string
		elapsed, wait time.Duration
	}{
		{"edgeRight", 0, 7 * time.Second},
		{"edgeRight", 27 * time.Second, time.Second},
		{"edgeRightSleep", 30 * time.Second, 35 * time.Second},
		{"topSleep", 30 * time.Second, 22 * time.Second},
		{"idle", 0, idle},
	} {
		d.state = test.state
		if test.elapsed > 0 {
			d.nextBlink = now.Add(29 * time.Second)
		}
		if got := d.nextDockTick(now.Add(test.elapsed), idle); got != test.wait {
			t.Errorf("%s after %s: next wake %s, want %s", test.state, test.elapsed, got, test.wait)
		}
	}
	d.state = "edgeLeftBlink"
	d.steps = []stateStep{{"edgeLeft", now.Add(time.Second)}}
	if d.nextDockTick(now, idle) != idle {
		t.Fatal("timed step already owns the wake-up")
	}
}

func TestPetDoubleClickAcrossTransparentPose(t *testing.T) {
	now := time.Now()
	point := mygo.Point{X: 155, Y: 108}
	w := &petWindow{art: &pet.Art{}, hover: point, clickPoint: point, clickUntil: now.Add(time.Second)}
	if !w.pointerHit(now) || w.nextPaint(time.Hour) > time.Second {
		t.Fatal("first click lost during wave or missing expiry")
	}
	if w.pointerHit(now.Add(time.Second)) || w.nextPaint(time.Hour) != time.Hour {
		t.Fatal("expired press blocked a transparent pixel or left a wakeup")
	}
	w.clickUntil = now.Add(time.Second)
	w.hover.X += 3
	if w.pointerHit(now) {
		t.Fatal("transparent neighbor captured input")
	}
	w.hover = point
	if w.pointerHit(now) {
		t.Fatal("returning pointer resumed an abandoned press")
	}
}
