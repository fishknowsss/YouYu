// SPDX-License-Identifier: GPL-3.0-only
package text

import (
	"runtime"
	"unicode/utf16"
)

var (
	fontForString func(base, str uintptr, scope cfRange, lang uintptr) uintptr
	fontGlyphs    func(font uintptr, chars, glyphs *uint16, n int) bool
)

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
	lang := cfString("zh-Hans")
	defer ct.release(lang)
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
		base := engine.systemFont(face.Size, weight, false, false)
		if base == 0 {
			continue
		}
		str := cfString(group.chars)
		u := utf16.Encode(runes)
		font := fontForString(base, str, cfRange{0, len(u)}, lang)
		ct.release(str)
		ct.release(base)
		if font == 0 {
			continue
		}
		glyphs := make([]uint16, len(u))
		if fontGlyphs(font, &u[0], &glyphs[0], len(u)) {
			rects := make([]cgRect, len(u))
			ct.fontGetBoundingRects(font, ctFontOrientationDefault, &glyphs[0], &rects[0], len(u))
		}
		ct.release(font)
	}
}
