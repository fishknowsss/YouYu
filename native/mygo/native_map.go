// SPDX-License-Identifier: GPL-3.0-only
package main

//go:generate node product/native-vectors.mjs

import (
	"embed"
	"fmt"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"math"
	"regexp"
	"strings"
	"sync"
)

type mapLocation struct {
	code     string
	lon, lat float64
}

func projectMap(lon, lat float64) ui.Point {
	miller := func(a float64) float64 { return 1.25 * math.Log(math.Tan(math.Pi/4+.4*a*math.Pi/180)) }
	return ui.Point{X: float32(math.Mod(lon+386, 360) / 360 * 640), Y: float32(280 * (miller(76) - miller(min(80, max(-80, lat)))) / (miller(76) - miller(-56)))}
}

var cityPatterns = sync.OnceValue(func() []*regexp.Regexp {
	patterns := make([]*regexp.Regexp, len(cityHints))
	for i, h := range cityHints {
		patterns[i] = regexp.MustCompile(h[0])
	}
	return patterns
})

func mapExit(region, colo, node string) mapLocation {
	code := biz.MatchNodeRegion(node).Code
	if region != "" {
		code = biz.RegionCodeFromNetwork(region, "")
		if code == "UK" {
			code = "GB"
		}
		if region == "中国" {
			code = "CN"
		}
		if code == "" {
			return mapLocation{}
		}
	}
	city, ok := cities[strings.ToUpper(colo)]
	if ok && region == "" {
		code = city.code
	}
	if !ok {
		text := node
		if region != "" {
			text = region
		}
		for i, re := range cityPatterns() {
			if re.MatchString(text) {
				city = cities[cityHints[i][1]]
				break
			}
		}
		if city.code == "" {
			for _, word := range strings.FieldsFunc(strings.ToUpper(text), func(r rune) bool { return r < 'A' || r > 'Z' }) {
				if loc, ok := cities[word]; ok {
					city = loc
					break
				}
			}
		}
	}
	if code == "" {
		code = city.code
	}
	loc := regions[code]
	if city.code == code && code != "" {
		loc.lon, loc.lat = city.lon, city.lat
	}
	return loc
}

type mapArc struct {
	a, b, c ui.Point
	code    string
}

func routeArc(loc mapLocation, lane int) mapArc {
	a := projectMap(115.6, 32.2)
	b := projectMap(loc.lon, loc.lat)
	c := ui.Point{X: (a.X + b.X) / 2, Y: (a.Y + b.Y) / 2}
	dx, dy := float64(b.X-a.X), float64(b.Y-a.Y)
	if math.Abs(dy) > math.Abs(dx) {
		bend := .7
		if lane == 1 {
			bend = .6
		} else if lane == 2 {
			bend = -.5
		}
		c.X += float32(math.Copysign(math.Abs(dy), dx*dy) * bend)
	} else {
		const rad = math.Pi / 180
		la, lb, delta := 32.2*rad, loc.lat*rad, (loc.lon-115.6)*rad
		lat := math.Atan2(math.Sin(la)+math.Sin(lb), math.Hypot(math.Cos(la)+math.Cos(lb)*math.Cos(delta), math.Cos(lb)*math.Sin(delta))) / rad
		c.Y -= max(float32(min(24, math.Abs(dx)*.49)), 2*(c.Y-projectMap(115.6, lat).Y))
	}
	return mapArc{a, b, c, loc.code}
}
func (a mapArc) point(t float32) ui.Point {
	return ui.Point{X: lerp(lerp(a.a.X, a.c.X, t), lerp(a.c.X, a.b.X, t), t), Y: lerp(lerp(a.a.Y, a.c.Y, t), lerp(a.c.Y, a.b.Y, t), t)}
}

//go:embed assets/map-*.png
var terrainFiles embed.FS

// Only the immutable terrain is shared with the original WebKit renderer.
// A dashboard owns one decoded image. Route changes reuse it, while a
// change of appearance or display replaces it.
type mapSurface struct {
	dark, retina bool
	get          func() *ui.Bitmap
}

func (m *mapSurface) prepare(dark bool, scale float32) func() *ui.Bitmap {
	retina := scale > 1
	if m.get == nil || m.dark != dark || m.retina != retina {
		m.dark, m.retina = dark, retina
		m.get = sync.OnceValue(func() *ui.Bitmap {
			theme := "light"
			if dark {
				theme = "dark"
			}
			density := 1
			if retina {
				density = 2
			}
			raw, err := terrainFiles.ReadFile(fmt.Sprintf("assets/map-%s-%d.png", theme, density))
			if err != nil {
				return nil
			}
			image, _ := ui.DecodeBitmap(raw)
			return image
		})
	}
	return m.get
}

const originLabel = "CHN"

func mapLabelStyle() s.Attr {
	return s.Of(s.FontSize(12), s.FontWeight(mapCodeWeight), s.LetterSpacing(mapCodeSpacing), s.LineHeight(16./12.))
}
func (h *home) routeMap() {
	var surface mapSurface
	if h.moving.Peek() >= 0 {
		c := ui.Current()
		decode := surface.prepare(c.Theme().Dark, c.Scale().Get()*c.Zoom())
		go decode()
	}
	type route struct {
		node, region, colo, mode, extra string
		running, checking, reduce       bool
	}
	ui.DynamicOn(func() route {
		d := h.data.Get()
		mode := "仅本地端口"
		if d.Features.TUNEnabled {
			mode = "TUN"
		} else if d.Features.SystemProxyEnabled {
			mode = "系统代理"
		}
		extra := ""
		for _, e := range d.Network.Exits {
			extra += "\n" + e.Node
		}
		return route{nodeName(d), d.Network.Region, d.Network.Colo, mode, extra, d.Status == "running", d.Network.CheckingExit, ui.Current().Preferences().ReduceMotion}
	}, func(v route) {
		loc := mapExit(v.region, v.colo, v.node)
		arcs := []mapArc{}
		if loc.code != "" {
			arcs = append(arcs, routeArc(loc, 0))
		}
		for _, n := range strings.Split(v.extra, "\n") {
			if n == "" {
				continue
			}
			l := mapExit("", "", n)
			if l.code != "" && l != loc {
				arcs = append(arcs, routeArc(l, len(arcs)))
			}
		}
		ui.ButtonBase().Label("网络概览").OnClick(h.networkDetails).Style(at(163, 133, 415, 181), s.BorderWidth(1), s.BorderColor(edge), s.Radius(16), s.Overflow(s.Clip), surfaceShadow.style(), ui.LiveOpacity(h.fading(133)), s.FocusVisible(s.BorderColor(tint))).Children(func() {
			ui.Box().Style(at(0, 0, 413, 179), s.Radius(15)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
				surface.drawMap(p, r, arcs, v.running)
			}).Cache()
			if v.running && !v.reduce && len(arcs) > 0 {
				ui.Box().Style(at(0, 0, 413, 179)).PassThrough(true).Draw(func(p *ui.Painter, r ui.Rect) {
					if !h.visible.Peek() {
						return
					}
					p.Transform(routeTransform(r), func() {
						for i, a := range arcs {
							col := tint
							if i > 0 {
								col = dual("#118775", "#52cfaf")
							}
							ms := p.Now().UnixMilli()
							u := ui.EaseOut(float32(ms%2800) / 2800)
							var ripple ui.Path
							ripple.Circle(a.b.X, a.b.Y, 9*(.85+1.25*u))
							p.FillPath(&ripple, s.RGBA(135, 86, 210, .36*(1-u)))
							t := float32((ms+int64(i)*734)%2600) / 2600
							q := a.point(t)
							var d ui.Path
							d.Circle(q.X, q.Y, 4)
							p.FillPath(&d, col)
						}
					})
					p.RepaintNext()
				})
			}
			matrix := routeTransform(ui.Rect{W: mapViewportWidth, H: mapViewportHeight})
			pin := func(code string, q ui.Point, offset float32) {
				x, y := q.X*matrix.A+matrix.X, q.Y*matrix.D+matrix.Y
				// SVG places each label by its baseline. Center the tracked
				// run on the projected pin, keeping its stroke below the fill.
				style := mapLabelStyle()
				line := ui.ShapeText(code, s.Of(desktopTypography(), style), 0).Lines[0]
				ui.Row().Style(at(max(0, min(367, x-23+mapCodeSpacing)), max(0, min(160, y+offset-line.Baseline)), 46, 18), s.Justify(s.Center), s.Align(s.Start)).Children(func() {
					ui.Text(code).Style(style, s.TextColor(txt), ui.TextStroke(mapCodeStroke, mapOcean))
				})
			}
			pin(originLabel, projectMap(115.6, 32.2), 22)
			for _, a := range arcs {
				x, y := a.b.X*matrix.A+matrix.X, a.b.Y*matrix.D+matrix.Y
				off := float32(22)
				if y < 95 && x > 122 && x < 189 {
					off = -12
				}
				pin(a.code, a.b, off)
			}
			const mapTrackWidth = ((719+runtimeColumnGap)*runtimeTrafficSpan*64/runtimeColumns)/64.0 - runtimeColumnGap
			ui.Row().Style(s.Position(s.Absolute), s.Right(8-(mapTrackWidth-415)), s.Bottom(8), s.Height(22), s.Padding(0, 7), s.Background(mapChip), s.BorderWidth(1), s.BorderColor(mapChipLine), s.Radius(6), s.Align(s.Center)).Children(func() { label(v.mode, 12, 500, softInk) })
			if v.checking {
				textAt("检测出口中", 13, 147, 105, 24, 12, 500, dim)
			}
		})
	})
}
func routeTransform(r ui.Rect) ui.Matrix {
	f := min(r.W/640, r.H/280)
	return ui.Matrix{A: f, D: f, X: r.X + (r.W-640*f)/2, Y: r.Y + (r.H-280*f)/2}
}

// The stage uses an elliptical farthest-corner gradient. Paint it in
// circular coordinates before applying the SVG's xMidYMid meet transform.
var oceanGradient = ui.RadialGradient{
	Center: ui.Point{X: .46, Y: .35}, Oklab: true,
	Stops: []ui.GradientStop{{At: 0, Color: mapOcean}, {At: 1, Color: dual("#d5dbf2", "#232942")}},
}

func drawMapVectors(p *ui.Painter, r ui.Rect) {
	width := r.W * .54 / .65
	p.Transform(ui.Matrix{A: 1, D: r.H / width, X: r.X, Y: r.Y}, func() { p.FillRadialGradient(ui.Rect{W: r.W, H: width}, oceanGradient, 0) })
	m := routeTransform(r)
	f := m.A
	coastOffset := m
	coastOffset.Y += 1.65
	p.Transform(coastOffset, func() {
		p.FillPath(coast(), mapLand.Alpha(.45))
		p.StrokePath(coast(), .75/f, mapShore.Alpha(.45))
	})
	p.Transform(m, func() {
		p.FillPath(coast(), mapLand.Alpha(.95))
		p.StrokePath(coast(), .75/f, mapShore.Alpha(.95))
		for lon := -30; lon < 360; lon += 30 {
			x := float32(lon+26) * 640 / 360
			p.Line(x, -1, x, 281, .8/f, mapGrid)
		}
		for lat := -75; lat <= 75; lat += 30 {
			y := projectMap(0, float64(lat)).Y
			p.Line(-5, y, 645, y, .8/f, mapGrid)
		}
	})
}
func (surface *mapSurface) drawMap(p *ui.Painter, r ui.Rect, arcs []mapArc, running bool) {
	p.Clip(r, 15, func() {
		if layer := surface.prepare(p.Theme().Dark, p.Scale())(); layer != nil && p.Scale() <= 2 {
			p.ImageRegion(layer, ui.Rect{}, r)
		} else {
			drawMapVectors(p, r)
		}
		m := routeTransform(r)
		f := m.A
		p.Transform(m, func() {
			dot := func(q ui.Point) {
				for i, c := range []s.Color{tint, card, tint} {
					var d ui.Path
					d.Circle(q.X, q.Y, []float32{6.1, 4.3, 2.6}[i]/f)
					p.FillPath(&d, c)
				}
			}
			for i, a := range arcs {
				var path ui.Path
				path.MoveTo(a.a.X, a.a.Y).QuadTo(a.c.X, a.c.Y, a.b.X, a.b.Y)
				col := tint
				if i > 0 {
					col = dual("#118775", "#52cfaf")
				}
				if running {
					p.StrokePath(&path, 2, col)
				}
				dot(a.b)

			}
			dot(projectMap(115.6, 32.2))
		})
	})
}
func (h *home) networkDetails() {
	h.modal("网络概览", 494, 326, func() {
		ui.Dynamic(func() {
			d := h.data.Get()
			n := d.Network
			rows := [][2]string{{"当前节点", nodeName(d)}, {"出口地址", n.PublicIP}, {"出口地区", strings.TrimSpace(n.Region + " " + n.Colo)}, {"DNS", strings.TrimSpace(n.DNSMode + " " + n.DNSEndpoint)}, {"本地端口", fmt.Sprint(n.MixedPort)}, {"局域网", strings.Join(n.LANAddresses, ", ")}}
			for i, r := range rows {
				y := float32(i * 42)
				textAt(r[0], 10, y, 84, 42, 13, 550, dim)
				if r[1] == "" {
					textAt("暂无", 104, y, 290, 42, 13, 500, dim)
					continue
				}
				textAt(r[1], 104, y, 290, 42, 13, 550, txt)
				action("复制", 410, y+6, 69, 30, 7, false, func() { h.copyText(r[1]) })
			}
		})
		textAt("CHN 是固定参考起点，不代表设备位置", 10, 257, 425, 28, 12, 500, dim)
		action("网络设置", 368, 287, 112, 30, 8, false, func() { h.dismiss(); h.settingsTab("network"); h.openPro(6) })
	})
}
