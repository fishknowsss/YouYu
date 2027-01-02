// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The first layout pays the font engine's cold cost per face. Shape a
// representative label from the real controls on existing gather frames.
// Only the regular text cache is primed. Layout still reads the live model.
func (h *home) prepareDashboard() {
	start := time.Now()
	shape := func(label string, style s.Attr) {
		ui.Current().ShapeText(label, s.Of(desktopTypography(), style), 0)
	}
	for {
		switch h.prepareCursor {
		case 0:
			navigation()
			petFlags()
			cityPatterns()
		case 1:
			shape(originLabel, mapLabelStyle())
		case 2:
			shape(brandLabel, brandStyle())
		case 3:
			shape(versionLabel(), s.Of(s.FontSize(12), s.FontWeight(500)))
		case 4:
			t := h.usageSummary().totals
			shape(dashboardBytes(t.TodayUpload+t.TodayDownload), s.Of(s.FontSize(14), s.FontWeight(600)))
		case 5:
			t := h.usageSummary().totals
			shape(trafficShare(t.TodayDownload, t.TodayUpload, false), s.Of(s.NoWrap(true), s.FontSize(12), s.FontWeight(500)))
		case 6:
			shape(fmt.Sprint(previewCount(h.data.Peek(), nil)), s.Of(s.FontSize(12), s.FontWeight(600)))
		case 7:
			shape(timeOriginLabel, s.Of(s.FontSize(12), s.FontWeight(telemetryWeight)))
		case 8:
			shape(throughputLabel, s.Of(s.FontSize(panelTitleSize), s.FontWeight(panelTitleWeight)))
		case 9, 10:
			i := h.prepareCursor - 9
			shape(names[i], s.Of(s.FontSize(16), s.NoWrap(true), s.FontWeight(navWeight(i == 0))))
		case 11:
			shape(modeLabels[0], s.Of(s.FontSize(13), s.NoWrap(true), s.FontWeight(500)))
		default:
			h.prepareCursor = -1
			return
		}
		h.prepareCursor++
		// The shared assets and the first four cold font runs can each
		// consume the budget on their own. Never combine those batches.
		if h.prepareCursor <= 5 || time.Since(start) >= 1900*time.Microsecond {
			return
		}
	}
}
