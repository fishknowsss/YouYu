// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

const petSelectedScale = 1.04

var (
	petLift      = ui.CubicBezier(.16, 1, .3, 1)
	petEaseOut   = ui.CubicBezier(0, 0, .58, 1)
	petEaseInOut = ui.CubicBezier(.42, 0, .58, 1)
)

// The active sheet already includes the gallery's 1.04 scale. CSS animations
// replace the computed transform, so apply only their delta at the same origin.
func petPose(name string, elapsed time.Duration, entering bool) (ui.Matrix, bool) {
	const selected = petSelectedScale
	ms := float32(elapsed) / float32(time.Millisecond)
	scale := float32(selected)
	transition := entering && ms < 120
	if transition {
		scale = lerp(1, selected, petLift(ms/120))
	}
	switch name {
	case "jump":
		t := petLift(min(ms/300, 1))
		k := lerp(scale, 1.03, t) / selected
		return ui.Matrix{A: k, D: k, Y: -12 * t}, ms < 300
	case "fallRecover":
		t := ms / 520
		if t < .58 {
			q := petLift(t / .58)
			return ui.Matrix{A: lerp(1.02, 1.03, q) / selected, D: lerp(1.02, .96, q) / selected, Y: lerp(-10, 5, q)}, true
		}
		q := petLift(min(1, (t-.58)/.42))
		return ui.Matrix{A: lerp(1.03, 1, q) / selected, D: lerp(.96, 1, q) / selected, Y: 5 * (1 - q)}, ms < 520
	case "topSleep", "bottomSleep":
		t := float32(elapsed%(2400*time.Millisecond)) / float32(1200*time.Millisecond)
		if t > 1 {
			t = 2 - t
		}
		q := petEaseInOut(t)
		base, dy := float32(.92*selected), float32(28+3*q)
		if name == "topSleep" {
			base, dy = .94*selected, 6-3*q
		}
		return ui.Matrix{A: (1.18 + .02*q) / base, D: (.94 - .03*q) / base, Y: dy}, true
	case "bottomDizzy", "bottomAngry":
		duration, left, right, a, b := float32(360), float32(.42), float32(.76), float32(-1.5), float32(1.2)
		if name == "bottomAngry" {
			duration, left, right, a, b = 340, .35, .70, 0, 0
		}
		t := ms / duration
		if t >= 1 {
			return ui.Identity, false
		}
		var amount, shift, angle float32
		switch {
		case t < left:
			amount = petEaseOut(t / left)
			shift, angle = -2*amount, a*amount
		case t < right:
			q := petEaseOut((t - left) / (right - left))
			amount, shift, angle = 1, lerp(-2, 2, q), lerp(a, b, q)
		default:
			amount = 1 - petEaseOut((t-right)/(1-right))
			shift, angle = 2*amount, b*amount
		}
		k := lerp(.92*scale, 1, amount) / (.92 * selected)
		m := ui.Scaling(k, k).Then(ui.Rotation(angle))
		m.X, m.Y = shift, 2*amount
		return m, true
	}
	return ui.Scaling(scale/selected, scale/selected), transition
}
