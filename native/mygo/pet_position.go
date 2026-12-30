package main

import (
	"crypto/sha256"
	"fmt"

	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/pet"
)

type desktopScreen struct {
	mygo.Display
	key string
}

func availableScreens(displays []mygo.Display) []desktopScreen {
	out := make([]desktopScreen, 0, len(displays))
	for _, display := range displays {
		if display.WorkArea.Width <= 0 || display.WorkArea.Height <= 0 {
			continue
		}
		out = append(out, identifyScreen(display))
	}
	return out
}

func identifyScreen(display mygo.Display) desktopScreen {
	key := displayDeviceID(display)
	if key != "" {
		// Monitor interface paths and serial numbers stay out of the profile.
		key = fmt.Sprintf("%x", sha256.Sum256([]byte(key)))
	}
	return desktopScreen{display, key}
}

func petPreference(s desktopScreen, b mygo.Rectangle) biz.PetPreferences {
	a := s.WorkArea
	return biz.PetPreferences{X: b.X, Y: b.Y, Display: s.Label, ScreenKey: s.key,
		WorkX: a.X, WorkY: a.Y, WorkWidth: a.Width, WorkHeight: a.Height}
}

// Preserve the original work area instead of repeatedly rounding a fraction.
// The two endpoints of each travel range are exact docks even after scaling.
func projectPet(p biz.PetPreferences, a mygo.Rectangle) mygo.Rectangle {
	b := mygo.Rectangle{X: p.X, Y: p.Y, Width: pet.Width, Height: pet.Height}
	old := mygo.Rectangle{X: p.WorkX, Y: p.WorkY, Width: p.WorkWidth, Height: p.WorkHeight}
	return projectPosition(b, old, a, b.Width, b.Height)
}

// Only an explicit drop replaces a missing monitor's preference. In particular,
// neither a visibility toggle nor the idle animation adopts a fallback screen.
func locatePet(screens []desktopScreen, p biz.PetPreferences) (desktopScreen, mygo.Rectangle, bool) {
	b := mygo.Rectangle{X: p.X, Y: p.Y, Width: pet.Width, Height: pet.Height}
	screen, temporary := restoreScreen(screens, p.ScreenKey, p.Display, b)
	return screen, projectPet(p, screen.WorkArea), temporary
}

func restoreScreen(screens []desktopScreen, key, label string, b mygo.Rectangle) (desktopScreen, bool) {
	primary := screens[0]
	var matches []desktopScreen
	for _, s := range screens {
		if s.Primary {
			primary = s
		}
		if key != "" && key == s.key {
			matches = append(matches, s)
		}
	}
	if len(matches) == 0 && label != "" {
		for _, s := range screens {
			if s.Label == label && (key == "" || s.key == "") {
				matches = append(matches, s)
			}
		}
	}
	if len(matches) == 1 {
		return matches[0], false
	}
	if len(matches) == 0 {
		if key != "" || label != "" {
			return primary, true
		}
		matches = screens
	}
	// Old coordinate-only profiles, or indistinguishable screens.
	best, area := matches[0], 0
	for _, s := range matches {
		r := s.Bounds
		w := min(b.X+b.Width, r.X+r.Width) - max(b.X, r.X)
		h := min(b.Y+b.Height, r.Y+r.Height) - max(b.Y, r.Y)
		if n := max(0, w) * max(0, h); n > area || (n == area && s.Primary) {
			best, area = s, n
		}
	}
	return best, false
}

func (d *Desktop) rememberPet() {
	d.petTemporary = false
	d.petPreference = petPreference(identifyScreen(d.petDisplay), d.currentPetBounds())
	d.savePosition()
}
