package main

import (
	"crypto/sha256"
	"fmt"
	"math"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/pet"
)

type petScreen struct {
	mygo.Display
	key string
}

func petScreens(displays []mygo.Display) []petScreen {
	out := make([]petScreen, 0, len(displays))
	for _, display := range displays {
		if display.WorkArea.Width <= 0 || display.WorkArea.Height <= 0 {
			continue
		}
		out = append(out, newPetScreen(display))
	}
	return out
}

func newPetScreen(display mygo.Display) petScreen {
	key := petDeviceID(display)
	if key != "" {
		// Monitor interface paths and serial numbers stay out of the profile.
		key = fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
	}
	return petScreen{display, key}
}

func petPreference(s petScreen, b mygo.Rectangle) biz.PetPreferences {
	a := s.WorkArea
	return biz.PetPreferences{X: b.X, Y: b.Y, Display: s.Label, ScreenKey: s.key,
		WorkX: a.X, WorkY: a.Y, WorkWidth: a.Width, WorkHeight: a.Height}
}

// Preserve the original work area instead of repeatedly rounding a fraction.
// The two endpoints of each travel range are exact docks even after scaling.
func projectPet(p biz.PetPreferences, a mygo.Rectangle) mygo.Rectangle {
	axis := func(v, oldStart, oldSize, start, size, extent int) int {
		if oldSize <= extent {
			return v
		}
		f := (float64(v) - float64(oldStart)) / float64(oldSize-extent)
		return start + int(math.Round(min(1., max(0., f))*float64(max(0, size-extent))))
	}
	return clampPet(mygo.Rectangle{
		X:     axis(p.X, p.WorkX, p.WorkWidth, a.X, a.Width, pet.Width),
		Y:     axis(p.Y, p.WorkY, p.WorkHeight, a.Y, a.Height, pet.Height),
		Width: pet.Width, Height: pet.Height,
	}, a)
}

// Only an explicit drop replaces a missing monitor's preference. In particular,
// neither a visibility toggle nor the idle animation adopts a fallback screen.
func locatePet(screens []petScreen, p biz.PetPreferences) (petScreen, mygo.Rectangle, bool) {
	primary := screens[0]
	var matches []petScreen
	for _, s := range screens {
		if s.Primary {
			primary = s
		}
		if p.ScreenKey != "" && p.ScreenKey == s.key {
			matches = append(matches, s)
		}
	}
	if len(matches) == 0 && p.Display != "" {
		for _, s := range screens {
			if s.Label == p.Display && (p.ScreenKey == "" || s.key == "") {
				matches = append(matches, s)
			}
		}
	}
	if len(matches) == 1 {
		return matches[0], projectPet(p, matches[0].WorkArea), false
	}
	if len(matches) == 0 {
		if p.ScreenKey != "" || p.Display != "" {
			return primary, projectPet(p, primary.WorkArea), true
		}
		matches = screens
	}
	// Old coordinate-only profiles, or indistinguishable screens.
	b := mygo.Rectangle{X: p.X, Y: p.Y, Width: pet.Width, Height: pet.Height}
	best, area := matches[0], 0
	for _, s := range matches {
		r := s.Bounds
		w := min(b.X+b.Width, r.X+r.Width) - max(b.X, r.X)
		h := min(b.Y+b.Height, r.Y+r.Height) - max(b.Y, r.Y)
		if n := max(0, w) * max(0, h); n > area || (n == area && s.Primary) {
			best, area = s, n
		}
	}
	return best, projectPet(p, best.WorkArea), false
}

func (d *Desktop) rememberPet() {
	d.petTemporary = false
	d.petPreference = petPreference(newPetScreen(d.petDisplay), d.currentPetBounds())
	d.savePosition()
}
