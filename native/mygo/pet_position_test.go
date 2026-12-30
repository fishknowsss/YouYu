package main

import (
	"github.com/egoist/mygo"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"github.com/fishknowsss/YouYu/native/mygo/internal/pet"
	"testing"
)

func TestPetScreenRecovery(t *testing.T) {
	external := desktopScreen{mygo.Display{ID: 1, Primary: true, Label: "LCD", ScaleFactor: 1, Bounds: mygo.Rectangle{Width: 1888, Height: 1062}, WorkArea: mygo.Rectangle{Y: 31, Width: 1888, Height: 948}}, "external"}
	inner := desktopScreen{mygo.Display{ID: 2, Label: "LCD", ScaleFactor: 2, Bounds: mygo.Rectangle{X: 166, Y: 1062, Width: 1512, Height: 982}, WorkArea: mygo.Rectangle{X: 166, Y: 1094, Width: 1512, Height: 950}}, "internal"}
	legacy := biz.PetPreferences{X: 1322, Y: 1832}
	s, first, tmp := locatePet([]desktopScreen{external, inner}, legacy)
	if s.key != "internal" || tmp || first.X != legacy.X || first.Y != legacy.Y {
		t.Fatalf("legacy: %v %v %t", s, first, tmp)
	}
	p := petPreference(s, first)
	// Both the primary and the OS's transient monitor IDs change.
	external.ID, inner.ID = 2, 1
	inner.Primary, external.Primary = true, false
	inner.WorkArea = mygo.Rectangle{X: 1888, Y: 32, Width: 1512, Height: 950}
	inner.Bounds = mygo.Rectangle{X: 1888, Width: 1512, Height: 982}
	s, b, tmp := locatePet([]desktopScreen{external, inner}, p)
	if s.key != "internal" || tmp || b.X != 3044 || b.Y != 770 {
		t.Fatalf("rearranged: %v %v %t", s, b, tmp)
	}
	inner.WorkArea = mygo.Rectangle{X: -1152, Y: -300, Width: 1152, Height: 760}
	inner.ScaleFactor = 1.5
	s, b, tmp = locatePet([]desktopScreen{external, inner}, p)
	if s.key != "internal" || tmp || b.X != -311 || b.Y != 248 {
		t.Fatalf("rescaled: %v %v %t", s, b, tmp)
	}
	if got := projectPet(p, mygo.Rectangle{X: 166, Y: 1094, Width: 1512, Height: 950}); got != first {
		t.Fatalf("round-trip drift: %v", got)
	}
	// Mixed-DPI logical work areas can overlap. A legacy Windows label wins.
	inner.Label = "display2"
	inner.Bounds, inner.WorkArea = external.Bounds, external.WorkArea
	s, _, tmp = locatePet([]desktopScreen{external, inner}, biz.PetPreferences{X: 120, Y: 520, Display: "display2"})
	if tmp || s.key != "internal" {
		t.Fatal("overlapping display selected by coordinates")
	}
}

func TestPetFallbackSurvivesHideAndRestart(t *testing.T) {
	first := desktopScreen{mygo.Display{ID: 2, Label: "display2", WorkArea: mygo.Rectangle{X: -1920, Y: 0, Width: 1920, Height: 1040}}, "home"}
	other := desktopScreen{mygo.Display{ID: 2, Primary: true, Label: "display2", WorkArea: mygo.Rectangle{X: 0, Y: 32, Width: 1280, Height: 768}}, "borrowed"}
	p := petPreference(first, mygo.Rectangle{X: -pet.Width, Y: 0})
	s, b, tmp := locatePet([]desktopScreen{other}, p)
	if !tmp || s.key != other.key || b.X != 1280-pet.Width || b.Y != 32 {
		t.Fatalf("disconnected: %v %v %t", s, b, tmp)
	}
	dir := t.TempDir()
	d := &Desktop{petPreference: p, petTemporary: tmp, petDisplay: s.Display, petBounds: b}
	if _, err := d.petSettings.Load(dir); err != nil {
		t.Fatal(err)
	}
	d.savePosition()
	saved, err := d.petSettings.Load(dir)
	p.Hidden = true
	if err != nil || saved == nil || *saved != p {
		t.Fatalf("hidden: %v %v", saved, err)
	}
	s, b, tmp = locatePet([]desktopScreen{other, first}, *saved)
	if tmp || s.key != first.key || b.X != p.X || b.Y != p.Y {
		t.Fatalf("reconnected: %v %v %t", s, b, tmp)
	}
	d.petVisible = true
	d.petBounds.X = 320
	d.rememberPet()
	saved, err = d.petSettings.Load(dir)
	if err != nil || saved == nil || d.petTemporary || saved.Hidden || saved.X != 320 || saved.ScreenKey == p.ScreenKey || saved.WorkWidth != 1280 {
		t.Fatalf("explicit drop: %v %v", saved, err)
	}
}

func TestMainDisplayRecovery(t *testing.T) {
	old := mygo.Rectangle{X: -1920, Y: -360, Width: 1920, Height: 1040}
	primary := desktopScreen{mygo.Display{Primary: true, ID: 1, WorkArea: mygo.Rectangle{Y: 40, Width: 1920, Height: 1040}}, "primary"}
	reused := desktopScreen{mygo.Display{ID: 2, Label: "display2", WorkArea: old}, "other"}
	home := desktopScreen{mygo.Display{ID: 3, Label: "display3", WorkArea: mygo.Rectangle{X: 1280, Y: -80, Width: 960, Height: 520}}, "home"}
	last := mygo.Rectangle{X: -900, Y: 80, Width: 900, Height: 600}
	s, fallback := restoreScreen([]desktopScreen{reused, primary}, "home", "display2", last)
	if s.key != primary.key || !fallback {
		t.Fatal("adopted a recycled monitor ID or label")
	}
	s, fallback = restoreScreen([]desktopScreen{reused, primary, home}, "home", "display2", last)
	d := &Desktop{}
	if s.key != home.key || fallback || !d.updateMainMetrics(s.Display) {
		t.Fatal("failed to follow the original device")
	}
	w, h := d.mainModeSize("advanced")
	fit := projectPosition(last, old, s.WorkArea, w, h)
	if fit != (mygo.Rectangle{X: 1460, Y: -80, Width: 780, Height: 520}) {
		t.Fatalf("right dock on a smaller display: %+v", fit)
	}
	d.rememberAdvancedSize(fit)
	d.updateMainMetrics(primary.Display)
	w, h = d.mainModeSize("advanced")
	if got := projectPosition(fit, s.WorkArea, primary.WorkArea, w, h); got != (mygo.Rectangle{X: 1020, Y: 260, Width: 900, Height: 600}) {
		t.Fatalf("automatic size after reconnect: %+v", got)
	}
	d.rememberAdvancedSize(mygo.Rectangle{Width: 840, Height: 540})
	if w, h := d.mainModeSize("advanced"); w != 840 || h != 540 {
		t.Fatalf("lost manual resize: %dx%d", w, h)
	}
}
