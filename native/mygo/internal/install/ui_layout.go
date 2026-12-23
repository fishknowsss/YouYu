package install

import "math"

const (
	dialogLogicalW       int32 = 500
	dialogLogicalH       int32 = 336
	dialogFooterLogicalH int32 = 68
)

type dialogPhase int

const (
	phaseReady dialogPhase = iota
	phaseRunning
	phaseDone
	phaseError
)

type dialogHit int

const (
	hitNone dialogHit = iota
	hitCheck
	hitSecondary
	hitPrimary
)

type uiColor struct {
	R, G, B, A uint8
}

func solidColor(r, g, b uint8) uiColor {
	return uiColor{R: r, G: g, B: b, A: 255}
}

func alphaColor(r, g, b, a uint8) uiColor {
	return uiColor{R: r, G: g, B: b, A: a}
}

func (c uiColor) argb() uint32 {
	return (uint32(c.A) << 24) | (uint32(c.R) << 16) | (uint32(c.G) << 8) | uint32(c.B)
}

func (c uiColor) colorref() uintptr {
	return rgb(uint32(c.R), uint32(c.G), uint32(c.B))
}

func rgb(r, g, b uint32) uintptr {
	return uintptr(r | (g << 8) | (b << 16))
}

func scalePx(v int32, dpi uint32) int32 {
	if dpi == 0 {
		dpi = 96
	}
	return int32((int64(v)*int64(dpi) + 48) / 96)
}

type uiRect struct {
	X, Y, W, H int32
}

func (r uiRect) contains(x, y int32) bool {
	return r.W > 0 && r.H > 0 && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

func (r uiRect) scale(dpi uint32) uiRect {
	return uiRect{
		X: scalePx(r.X, dpi),
		Y: scalePx(r.Y, dpi),
		W: scalePx(r.W, dpi),
		H: scalePx(r.H, dpi),
	}
}

type gpPoint struct {
	X, Y int32
}

// dialogPalette aligns strictly with YouYu's desktop Light/Dark design tokens
// (src/renderer/desktop/material.css) — ceramic surfaces, 1px uniform borders,
// brand purple accents, no neon glow or single-side thick accent bars.
type dialogPalette struct {
	Dark            bool
	Surface         uiColor
	Footer          uiColor
	Card            uiColor
	IconBg          uiColor
	Border          uiColor
	BorderStrong    uiColor
	Divider         uiColor
	Ink             uiColor
	InkSoft         uiColor
	Muted           uiColor
	PillBg          uiColor
	PillText        uiColor
	PillBorder      uiColor
	Primary         uiColor
	PrimaryHover    uiColor
	PrimaryPress    uiColor
	PrimaryBorder   uiColor
	PrimaryText     uiColor
	SecondaryBg     uiColor
	SecondaryHover  uiColor
	SecondaryPress  uiColor
	SecondaryBorder uiColor
	SecondaryText   uiColor
	Danger          uiColor
	DangerHover     uiColor
	DangerPress     uiColor
	DangerBorder    uiColor
	DangerText      uiColor
	DangerSoft      uiColor
	DangerNote      uiColor
	Success         uiColor
	SuccessEnd      uiColor
	SuccessSoft     uiColor
	TrackBg         uiColor
	TrackBorder     uiColor
	ProgStart       uiColor
	ProgEnd         uiColor
	ShimmerPeak     uiColor
	DisabledBg      uiColor
	DisabledBorder  uiColor
	DisabledText    uiColor
	FocusRing       uiColor
	RimHighlight    uiColor
	NoticeDot       uiColor
}

func paletteForMode(dark bool) dialogPalette {
	if dark {
		return dialogPalette{
			Dark:            true,
			Surface:         solidColor(22, 21, 28),
			Footer:          solidColor(27, 25, 34),
			Card:            solidColor(34, 31, 44),
			IconBg:          solidColor(39, 35, 51),
			Border:          solidColor(56, 52, 71),
			BorderStrong:    solidColor(83, 77, 102),
			Divider:         solidColor(48, 44, 62),
			Ink:             solidColor(243, 239, 250),
			InkSoft:         solidColor(213, 205, 226),
			Muted:           solidColor(174, 166, 192),
			PillBg:          solidColor(51, 41, 68),
			PillText:        solidColor(203, 166, 255),
			PillBorder:      solidColor(86, 67, 118),
			Primary:         solidColor(124, 77, 201),
			PrimaryHover:    solidColor(138, 92, 214),
			PrimaryPress:    solidColor(108, 63, 181),
			PrimaryBorder:   solidColor(156, 118, 224),
			PrimaryText:     solidColor(255, 255, 255),
			SecondaryBg:     solidColor(42, 38, 54),
			SecondaryHover:  solidColor(52, 47, 68),
			SecondaryPress:  solidColor(35, 32, 46),
			SecondaryBorder: solidColor(74, 68, 94),
			SecondaryText:   solidColor(236, 231, 246),
			Danger:          solidColor(194, 52, 100),
			DangerHover:     solidColor(210, 66, 114),
			DangerPress:     solidColor(168, 41, 84),
			DangerBorder:    solidColor(224, 96, 138),
			DangerText:      solidColor(255, 255, 255),
			DangerSoft:      solidColor(62, 32, 46),
			DangerNote:      solidColor(242, 152, 180),
			Success:         solidColor(39, 161, 111),
			SuccessEnd:      solidColor(62, 188, 136),
			SuccessSoft:     solidColor(28, 56, 46),
			TrackBg:         solidColor(44, 40, 58),
			TrackBorder:     solidColor(64, 58, 84),
			ProgStart:       solidColor(124, 77, 201),
			ProgEnd:         solidColor(164, 122, 236),
			ShimmerPeak:     alphaColor(255, 255, 255, 72),
			DisabledBg:      solidColor(38, 35, 48),
			DisabledBorder:  solidColor(54, 50, 68),
			DisabledText:    solidColor(126, 119, 142),
			FocusRing:       solidColor(178, 142, 240),
			RimHighlight:    alphaColor(255, 255, 255, 24),
			NoticeDot:       solidColor(186, 146, 248),
		}
	}
	return dialogPalette{
		Dark:            false,
		Surface:         solidColor(250, 249, 252),
		Footer:          solidColor(244, 242, 248),
		Card:            solidColor(255, 255, 255),
		IconBg:          solidColor(255, 255, 255),
		Border:          solidColor(226, 223, 233),
		BorderStrong:    solidColor(200, 193, 214),
		Divider:         solidColor(233, 230, 240),
		Ink:             solidColor(30, 22, 42),
		InkSoft:         solidColor(68, 59, 84),
		Muted:           solidColor(102, 94, 118),
		PillBg:          solidColor(235, 227, 247),
		PillText:        solidColor(93, 50, 156),
		PillBorder:      solidColor(214, 199, 238),
		Primary:         solidColor(111, 68, 180),
		PrimaryHover:    solidColor(98, 57, 165),
		PrimaryPress:    solidColor(84, 46, 146),
		PrimaryBorder:   solidColor(88, 50, 150),
		PrimaryText:     solidColor(255, 255, 255),
		SecondaryBg:     solidColor(255, 255, 255),
		SecondaryHover:  solidColor(245, 243, 249),
		SecondaryPress:  solidColor(236, 233, 243),
		SecondaryBorder: solidColor(211, 206, 222),
		SecondaryText:   solidColor(40, 32, 54),
		Danger:          solidColor(180, 40, 87),
		DangerHover:     solidColor(158, 32, 74),
		DangerPress:     solidColor(138, 25, 63),
		DangerBorder:    solidColor(148, 30, 70),
		DangerText:      solidColor(255, 255, 255),
		DangerSoft:      solidColor(252, 238, 243),
		DangerNote:      solidColor(158, 37, 80),
		Success:         solidColor(22, 121, 78),
		SuccessEnd:      solidColor(40, 152, 102),
		SuccessSoft:     solidColor(232, 247, 240),
		TrackBg:         solidColor(235, 232, 243),
		TrackBorder:     solidColor(220, 215, 232),
		ProgStart:       solidColor(111, 68, 180),
		ProgEnd:         solidColor(144, 100, 214),
		ShimmerPeak:     alphaColor(255, 255, 255, 84),
		DisabledBg:      solidColor(242, 240, 247),
		DisabledBorder:  solidColor(226, 223, 234),
		DisabledText:    solidColor(150, 143, 165),
		FocusRing:       solidColor(115, 70, 182),
		RimHighlight:    alphaColor(255, 255, 255, 190),
		NoticeDot:       solidColor(115, 70, 182),
	}
}

type dialogLayout struct {
	Client       uiRect
	IconCard     uiRect
	IconInner    uiRect
	TitleArea    uiRect
	Subtitle     uiRect
	Card         uiRect
	PathLabel    uiRect
	PathValue    uiRect
	NoticeRow    uiRect
	CardDivider  uiRect
	CheckRow     uiRect
	CheckBox     uiRect
	CheckLabel   uiRect
	CheckSub     uiRect
	StageLabel   uiRect
	PctLabel     uiRect
	ProgressBar  uiRect
	ProgressNote uiRect
	ErrorBar     uiRect
	ErrorText    uiRect
	ErrorDivider uiRect
	ErrorCheck   uiRect
	ErrorChkBox  uiRect
	ErrorChkLbl  uiRect
	Footer       uiRect
	FooterDiv    uiRect
	FooterNote   uiRect
	SecondaryBtn uiRect
	PrimaryBtn   uiRect
}

func computeDialogLayout(dpi uint32) dialogLayout {
	s := func(x, y, w, h int32) uiRect { return uiRect{X: x, Y: y, W: w, H: h}.scale(dpi) }
	return dialogLayout{
		Client:       s(0, 0, dialogLogicalW, dialogLogicalH),
		IconCard:     s(24, 22, 52, 52),
		IconInner:    s(32, 30, 36, 36),
		TitleArea:    s(90, 22, 386, 26),
		Subtitle:     s(90, 52, 386, 38),
		Card:         s(24, 100, 452, 148),
		PathLabel:    s(42, 114, 62, 18),
		PathValue:    s(106, 114, 352, 18),
		NoticeRow:    s(42, 140, 416, 20),
		CardDivider:  s(42, 172, 416, 1),
		CheckRow:     s(42, 184, 416, 52),
		CheckBox:     s(42, 188, 18, 18),
		CheckLabel:   s(68, 187, 390, 20),
		CheckSub:     s(68, 211, 390, 22),
		StageLabel:   s(42, 118, 356, 22),
		PctLabel:     s(402, 118, 56, 22),
		ProgressBar:  s(42, 150, 416, 10),
		ProgressNote: s(42, 176, 416, 56),
		ErrorBar:     s(42, 114, 416, 6),
		ErrorText:    s(42, 128, 416, 64),
		ErrorDivider: s(42, 198, 416, 1),
		ErrorCheck:   s(42, 208, 416, 28),
		ErrorChkBox:  s(42, 213, 18, 18),
		ErrorChkLbl:  s(68, 212, 390, 20),
		Footer:       s(0, dialogLogicalH-dialogFooterLogicalH, dialogLogicalW, dialogFooterLogicalH),
		FooterDiv:    s(0, dialogLogicalH-dialogFooterLogicalH, dialogLogicalW, 1),
		FooterNote:   s(24, dialogLogicalH-dialogFooterLogicalH+24, 232, 20),
		SecondaryBtn: s(266, dialogLogicalH-dialogFooterLogicalH+16, 98, 36),
		PrimaryBtn:   s(376, dialogLogicalH-dialogFooterLogicalH+16, 100, 36),
	}
}

type dialogHitState struct {
	Phase            dialogPhase
	ShowCheck        bool
	SecondaryEnabled bool
	PrimaryEnabled   bool
}

func hitTestDialog(l dialogLayout, st dialogHitState, x, y int32) dialogHit {
	if st.PrimaryEnabled && l.PrimaryBtn.contains(x, y) {
		return hitPrimary
	}
	if st.SecondaryEnabled && l.SecondaryBtn.contains(x, y) {
		return hitSecondary
	}
	if st.ShowCheck {
		switch st.Phase {
		case phaseReady:
			if l.CheckRow.contains(x, y) {
				return hitCheck
			}
		case phaseError:
			if l.ErrorCheck.contains(x, y) {
				return hitCheck
			}
		}
	}
	return hitNone
}

func nextFocusTarget(current dialogHit, st dialogHitState, reverse bool) dialogHit {
	var order []dialogHit
	if st.ShowCheck && (st.Phase == phaseReady || st.Phase == phaseError) {
		order = append(order, hitCheck)
	}
	if st.SecondaryEnabled {
		order = append(order, hitSecondary)
	}
	if st.PrimaryEnabled {
		order = append(order, hitPrimary)
	}
	if len(order) == 0 {
		return hitNone
	}
	idx := -1
	for i, h := range order {
		if h == current {
			idx = i
			break
		}
	}
	if idx < 0 {
		if reverse {
			return order[len(order)-1]
		}
		return order[0]
	}
	if reverse {
		return order[(idx-1+len(order))%len(order)]
	}
	return order[(idx+1)%len(order)]
}

// stepProgressAnimation smoothly eases displayed progress toward target and
// advances the subtle highlight shimmer phase while running.
func stepProgressAnimation(display, target, shimmer float64, running bool) (nextDisplay, nextShimmer float64, active bool) {
	if target < 0 {
		target = 0
	} else if target > 100 {
		target = 100
	}
	goal := target
	// Keep slow phases (extraction / closing old process) gently alive without faking completion.
	if running && goal >= 6 && goal < 94 {
		capGoal := math.Min(goal+4.5, 95)
		if display >= goal && display < capGoal {
			nextDisplay = math.Min(capGoal, display+0.05)
		} else {
			diff := goal - display
			if math.Abs(diff) < 0.2 {
				nextDisplay = goal
			} else {
				nextDisplay = display + diff*0.18
			}
		}
		nextShimmer = shimmer + 0.022
		if nextShimmer > 1.35 {
			nextShimmer = -0.35
		}
		return nextDisplay, nextShimmer, true
	}
	diff := goal - display
	if math.Abs(diff) < 0.25 {
		return goal, -0.35, false
	}
	return display + diff*0.24, -0.35, true
}

// roundedRectPathPoints returns integer cubic-Bezier control points and GDI+
// PathPointType bytes (0=Start, 1=Line, 3=Bezier, 0x80=CloseSubpath) for an
// anti-aliased rounded rectangle using only integer arguments.
func roundedRectPathPoints(x, y, w, h, r int32) ([]gpPoint, []byte) {
	if w <= 0 || h <= 0 {
		return nil, nil
	}
	maxR := min(w, h) / 2
	if r < 1 {
		r = 1
	}
	if r > maxR {
		r = maxR
	}
	k := int32(math.Round(float64(r) * 0.55228475))
	pts := make([]gpPoint, 0, 17)
	types := make([]byte, 0, 17)
	add := func(px, py int32, typ byte) {
		pts = append(pts, gpPoint{X: px, Y: py})
		types = append(types, typ)
	}
	const (
		ptStart  byte = 0
		ptLine   byte = 1
		ptBezier byte = 3
		ptClose  byte = 0x80
	)
	x2 := x + w
	y2 := y + h
	add(x+r, y, ptStart)
	if x2-r > x+r {
		add(x2-r, y, ptLine)
	}
	// Top-right corner
	add(x2-r+k, y, ptBezier)
	add(x2, y+r-k, ptBezier)
	add(x2, y+r, ptBezier)
	if y2-r > y+r {
		add(x2, y2-r, ptLine)
	}
	// Bottom-right corner
	add(x2, y2-r+k, ptBezier)
	add(x2-r+k, y2, ptBezier)
	add(x2-r, y2, ptBezier)
	if x2-r > x+r {
		add(x+r, y2, ptLine)
	}
	// Bottom-left corner
	add(x+r-k, y2, ptBezier)
	add(x, y2-r+k, ptBezier)
	add(x, y2-r, ptBezier)
	if y2-r > y+r {
		add(x, y+r, ptLine)
	}
	// Top-left corner (closes back to Start)
	add(x, y+r-k, ptBezier)
	add(x+r-k, y, ptBezier)
	add(x+r, y, ptBezier|ptClose)
	return pts, types
}

// checkmarkPolygon returns a crisp filled polygon for a checkmark inside box.
func checkmarkPolygon(box uiRect) ([]gpPoint, []byte) {
	if box.W < 6 || box.H < 6 {
		return nil, nil
	}
	fx := func(t float64) int32 { return box.X + int32(math.Round(float64(box.W)*t)) }
	fy := func(t float64) int32 { return box.Y + int32(math.Round(float64(box.H)*t)) }
	pts := []gpPoint{
		{fx(0.21), fy(0.51)},
		{fx(0.30), fy(0.42)},
		{fx(0.43), fy(0.55)},
		{fx(0.71), fy(0.26)},
		{fx(0.80), fy(0.35)},
		{fx(0.43), fy(0.73)},
	}
	types := []byte{0, 1, 1, 1, 1, 1 | 0x80}
	return pts, types
}
