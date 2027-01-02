// SPDX-License-Identifier: GPL-3.0-only
package text

import (
	"runtime"
	"unicode/utf16"
)

var (
	copyGraphicsFont   func(font, attributes uintptr) uintptr
	createFromGraphics func(font uintptr, size float64, matrix, desc uintptr) uintptr
	fontForString      func(base, str uintptr, scope cfRange, lang uintptr) uintptr
	fontGlyphs         func(font uintptr, chars, glyphs *uint16, n int) bool
)

// The 2.5.9 WebKit cascade uses the system's Display optical face for
// Chinese even at compact sizes. Resolve it through the system cascade.
// Resizing a CTFont directly would switch back to the Text face.
func (e *coreText) desktopChinese(size float32, weight int) uintptr {
	base := e.systemFont(20, weight, false, false)
	if base == 0 {
		return 0
	}
	defer ct.release(base)
	lang := cfString("zh-Hans")
	sample := cfString("中")
	font := fontForString(base, sample, cfRange{0, 1}, lang)
	ct.release(sample)
	ct.release(lang)
	if font == 0 {
		return 0
	}
	face := copyGraphicsFont(font, 0)
	ct.release(font)
	if face == 0 {
		return 0
	}
	defer ct.release(face)
	return createFromGraphics(face, float64(size), 0, 0)
}

// Fill only Core Text's own bounds cache. A worker owns the font references
// and its autorelease pool, so disposing a window never waits for it.
func PrepareDesktopBounds() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if coreTextLoaded() != nil {
		return
	}
	pool := ct.poolPush()
	defer ct.poolPop(pool)
	var engine coreText
	// Distinct Han characters by dashboard style. No dynamic strings.
	for _, group := range [...]struct {
		size   float32
		weight int
		chars  string
	}{
		{16, 500, "节点测试流量连接桌宠设置"},
		{16, 600, "首页自动节点"},
		{13, 600, "启动代理实时吞吐流量统计节点使用订阅套餐活连接诊断"},
		{13, 500, "规则全局直连暂无"},
		{12, 600, "简洁视图明细本订阅"},
		{12, 400, "秒前现在"},
		{12, 500, "系统代理峰值今日累计下行上过去天均载传最常长历史错误条运正未连接全部尚添加订阅前往设置链或手动节点有完整一的记录后显示用量配暂无流额当提供套餐与切换不受影响共个收藏"},
	} {
		runes := []rune(group.chars)
		st := Style{Family: "Inter, system-ui", Features: "tnum,cv05", Size: group.size, Weight: group.weight, LineHeight: 1.45, Lang: "zh-CN"}
		var scratch [1]Span
		spans := desktopRuns(runes, &st, nil, scratch[:])
		if len(spans) != 1 {
			continue
		}
		face := spans[0]
		weight := face.Weight
		if weight == 0 {
			weight = st.Weight
		}
		font := engine.desktopChinese(face.Size, weight)
		if font == 0 {
			continue
		}
		u := utf16.Encode(runes)
		glyphs := make([]uint16, len(u))
		if fontGlyphs(font, &u[0], &glyphs[0], len(u)) {
			rects := make([]cgRect, len(u))
			ct.fontGetBoundingRects(font, ctFontOrientationDefault, &glyphs[0], &rects[0], len(u))
		}
		ct.release(font)
	}
}
