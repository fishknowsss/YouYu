import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { chmodSync, copyFileSync, cpSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

const cwd = resolve(import.meta.dirname, '..');

// Core Graphics snaps the outline as well as the pen. Keep that mode
// under a separate atlas key for our desktop faces and their OFL masks.
export const desktopQuantization = [
  [
    'font := f.native\n\tg := uint16(id)',
    'quantize := shade&desktopMask != 0\n\tshade &^= desktopMask\n\tfont := f.native\n\tg := uint16(id)'
  ],
  ['ct.contextAllowQuantize(ctx, false)', 'ct.contextAllowQuantize(ctx, quantize)'],
  ['ct.contextQuantize(ctx, false)', 'ct.contextQuantize(ctx, quantize)']
];

// Both the packager and win:cross own their staging directory.
export function stageBrowserEvents(directory, env = process.env) {
  const go = (...args) => execFileSync('go', args, { cwd, env, encoding: 'utf8', windowsHide: true }).trim();
  const module = 'github.com/egoist/mygo';
  const source = go('list', '-m', '-f', '{{.Dir}}', module);
  if (!source) throw new Error('未找到 MyGo 源码');
  const stage = resolve(cwd, directory);
  const copy = join(stage, 'mygo');
  const modfile = join(stage, 'build.mod');
  copySDK(source, copy);
  for (const [file, dir] of [
    ['prepare.go', join(copy, 'ui')],
    ['fonts_darwin.go', join(copy, 'ui')],
    ['login_darwin.go', copy],
    ['observe_windows.go', copy],
    ['browser_windows.go', join(copy, 'internal', 'windows')]
  ]) {
    chmodSync(dir, 0o755);
    copyFileSync(join(import.meta.dirname, '_mygo', file), join(dir, 'youyu_' + file));
  }
  function patch(name, digest, before, after, ...extra) {
    const file = join(copy, name);
    let src = readFileSync(file, 'utf8').replaceAll('\r\n', '\n');
    if (createHash('sha256').update(src).digest('hex') !== digest) throw new Error('MyGo 源码已变化，请复核 ' + name);
    for (const [from, to] of [[before, after], ...extra]) {
      if (src.split(from).length !== 2) throw new Error('MyGo 替换位置不唯一，请复核 ' + name);
      src = src.replace(from, to);
    }
    chmodSync(file, 0o644);
    writeFileSync(file, src);
  }
  // beta.20 retains the last path rasterizer and mask atlas through the
  // closed engine. Only release it at disposal, never when hiding the window.
  const close = 'e.styles = styleTable{}\n\te.painter = Painter{}';
  patch(
    'ui/window.go',
    '4cc8509eda3f9a0663119a0adb8cd9fb9f28451ca682a9f4c026082d0b18a6b5',
    close,
    close + '\n\te.paths = nil',
    [
      'damage := h.soft.Render(s)',
      'h.soft.PrepareDesktopFrame(s, h.e != nil && h.e.desktopCSS && h.e.loops != nil && h.e.loops.running())\n\tdamage := h.soft.Render(s)'
    ]
  );

  // A synchronous WM_SIZE can present again before DwmFlush returns.
  // Bound only the CPU animation wait. Never delay dispatch or a resize.
  patch(
    'ui/displaywait.go',
    '168dfd128f05c0ea0915cb9648a0d542e679a39de0dc1cd23d1877742f401add',
    'type refreshWaiter struct {',
    'type refreshWaiter struct {\n\tnotBefore time.Time',
    ['r.presented()', 'r.presented(h.e)'],
    [
      'func (r *refreshWaiter) presented() {',
      'func (r *refreshWaiter) presented(e *engine) {\n\tlimit := r.desktopWait(e)'
    ],
    ['go r.await(r.surface, r.period)', 'go r.await(r.surface, r.period, limit)'],
    [
      'func (r *refreshWaiter) await(s platform.RefreshSurface, period time.Duration) {',
      'func (r *refreshWaiter) await(s platform.RefreshSurface, period, limit time.Duration) {'
    ],
    ['t := time.NewTimer(2 * period)', 't := time.NewTimer(limit)'],
    [
      'func (r *refreshWaiter) refreshed() {',
      'func (r *refreshWaiter) refreshed() {\n\tif r.justPresented() { return }'
    ]
  );

  // Closing the last window leaves its pointer in the backing array in
  // beta.20. Delete also clears that slot under the existing registry lock.
  patch(
    'window.go',
    '935b0cb2367741a33d70771d7899bc33afc29618fdebbc3efa6ed86fc2944d1b',
    'windows.list = append(windows.list[:i:i], windows.list[i+1:]...)',
    'windows.list = slices.Delete(windows.list, i, i+1)'
  );
  // WebKit positions path vertices on a finer grid than the SDK. Hash
  // the very same snapped offsets used to draw, in device pixels.
  patch(
    'ui/path.go',
    '74eca7122a9178383374b34c20214379ac0dd99b859f784a322385a9ac68aae8',
    'for i, pt := range f.pts {\n\t\tf.pts[i] = [2]float32{x0 + round((pt[0]-x0)*4)/4, y0 + round((pt[1]-y0)*4)/4}',
    'grid := float32(4)\n\tif p.e.desktopCSS && p.scale == 1 {grid = 64}\n\tfor i, pt := range f.pts {\n\t\tf.pts[i] = [2]float32{x0 + round((pt[0]-x0)*grid)/grid, y0 + round((pt[1]-y0)*grid)/grid}',
    ['math.Float32bits(round((pt[0]-x0)*4))', 'math.Float32bits(pt[0]-x0)'],
    ['math.Float32bits(round((pt[1]-y0)*4))', 'math.Float32bits(pt[1]-y0)']
  );
  // Keep original vector rendering for every other size and DPI. Use the
  // regular atlas and tint path for the exact 1x alpha from our source SVG.
  patch(
    'ui/image.go',
    'adc492bf793a50ed9baead2e27c9219baf4d58401a3f3a14b09f35b42658f368',
    'type SVG struct {',
    'func (s *SVG) SetDesktopMask(mask string) { s.desktopMask=mask }\n\ntype SVG struct {\n desktopMask string',
    [
      'binary.LittleEndian.PutUint64(buf[1:], s.id)',
      'useMask:=p.e.desktopCSS && p.scale==1 && w==h && len(s.desktopMask)==w*h\n if useMask{buf[0]=1}\n binary.LittleEndian.PutUint64(buf[1:], s.id)'
    ],
    [
      'img := image.NewRGBA(image.Rect(0, 0, w, h))',
      'if useMask{return w,h,[]byte(s.desktopMask)}\n img := image.NewRGBA(image.Rect(0, 0, w, h))'
    ],
    ['Color: sceneColor(c), Shape: true}', 'Color: sceneColor(c), Shape: true, DesktopMask: useMask}']
  );
  const raster = join(copy, 'internal/raster');
  chmodSync(raster, 0o755);
  // Only the native main window opts in. Keep the SDK defaults for
  // WebView hosts, the pet and other windows in the same process.
  patch(
    'ui/engine.go',
    'dd5f6a15eaece4424c9067c42f6fa85ea01fed6cd9cc879038265cd483df3e1a',
    'type engine struct {',
    'type engine struct {\n\tdesktopCSS bool'
  );
  patch(
    'internal/scene/scene.go',
    'cf5d2e40b8e54810b527ac1f07ac50b4aa2644c7ea03803d234a15ed6314606b',
    'type Scene struct {',
    'type Scene struct {\n\tDesktopCSS bool',
    ['\n\tShape bool\n}', '\n\tShape bool\n\tDesktopMask bool\n}']
  );
  patch(
    'internal/scene/kept.go',
    '95b66e22fc8c4fca615ee187f32413acf1e9bb4b84918b35b2fdbc634cb9150e',
    'a.Shape == b.Shape',
    'a.Shape == b.Shape && a.DesktopMask == b.DesktopMask'
  );
  copyFileSync(join(import.meta.dirname, '_mygo/shadow.go'), join(raster, 'youyu_shadow.go'));
  copyFileSync(join(import.meta.dirname, '_mygo/frame.go'), join(raster, 'youyu_frame.go'));
  patch(
    'internal/raster/damage.go',
    '98f208c5d734b46ef90ce31794b99237f7b0fc77246b496f259b2c621c383fc8',
    'type Renderer struct {',
    'type Renderer struct {\n\tdesktopMoving bool\n\treserve int',
    ['r.mem = allocPixels(n)', 'r.mem = allocPixels(max(n, r.reserve))']
  );
  const fillBorder = 'blendFilled(p, fc, oc, bcol, max(bc, 0), clipCov)';
  patch(
    'internal/raster/raster.go',
    '70d489a2f721ca5a90c05462b98d7708307110b5228377159baf92c0b07072e7',
    '} else if op.Inset {',
    '} else if s.DesktopCSS && r.desktopShadow(op) {\n\t\t\t\tcontinue\n\t\t\t} else if op.Inset {',
    [
      'if to > 0 && px == nil && bounds[0].Overlaps(r.area) &&',
      'if runtime.GOOS == "windows" && s.DesktopCSS && px == nil && dst.W < 1<<20 && dst.H < 1<<20 {\n\t\t\tclearColor, from = desktopClear(s.Ops[:to], dst.W, dst.H, clearColor)\n\t\t} else if to > 0 && px == nil && bounds[0].Overlaps(r.area) &&'
    ],
    // For a desktop-sized software layer, waking more than two workers
    // spends more CPU scheduling and scanning the scene than it saves.
    [
      'pixels := area.Dx() * area.Dy()',
      'pixels := area.Dx() * area.Dy()\n\tif runtime.GOOS == "windows" && s.DesktopCSS && px == nil && pixels <= 800000 {workers = min(workers, 2)}'
    ],
    [
      'for i, m := range masks {\n\t\t\tif m == 0 {\n\t\t\t\tcontinue\n\t\t\t}\n\t\t\tp := row[4*i : 4*i+4]',
      `solid := runtime.GOOS == "windows" && r.s.DesktopCSS && g.Shape && !g.DesktopMask && len(masks) >= 64 && cl <= box.Min.X && ch >= box.Max.X
        for i := 0; i < len(masks); i++ {
            if solid {
                ink := uint32(c.B)|uint32(c.G)<<8|uint32(c.R)<<16|0xff000000
                i += flatMask(row[4*i:], masks[i:], uint64(ink)*0x100000001)
                if i == len(masks) {break}
            }
            m := masks[i]
            if m == 0 {continue}
            p := row[4*i : 4*i+4]`
    ],
    // The 1x WebKit samples are closer to truncation on solid opaque
    // backings. Leave icon masks, clipped edges and alpha layers alone.
    [
      'p[0] = mixMask(c.B, p[0], weight)',
      'if r.s.DesktopCSS && r.s.Scale == 1 && p[3] == 255 && (runtime.GOOS == "darwin" && !g.Shape || g.DesktopMask) {\n\t\t\t\tp[0] = byte((uint32(c.B)*weight+uint32(p[0])*(255-weight))/255)\n\t\t\t\tp[1] = byte((uint32(c.G)*weight+uint32(p[1])*(255-weight))/255)\n\t\t\t\tp[2] = byte((uint32(c.R)*weight+uint32(p[2])*(255-weight))/255)\n\t\t\t\tcontinue\n\t\t\t}\n\t\t\tp[0] = mixMask(c.B, p[0], weight)'
    ],
    // Full pixels of a CSS border use the same premultiplied channels as
    // a solid fill. Keep antialiased edge coverage on the original path.
    [
      fillBorder,
      'if r.s.DesktopCSS && clipCov == 1 && bc == 1 {\n\t\t\t\tblend(p, fc, oc)\n\t\t\t\tblendSpan(p, 0, 1, bcol, 1)\n\t\t\t\tcontinue\n\t\t\t}\n\t\t\t' +
        fillBorder
    ],
    [
      'blend(row[4*i:4*i+4], tint, cov*c)',
      'if r.s.DesktopCSS && g.Shape && m == 255 && cov == 1 {\n\t\t\t\tblendSpan(row, i, i+1, tint, 1)\n\t\t\t\tcontinue\n\t\t\t}\n\t\t\tblend(row[4*i:4*i+4], tint, cov*c)'
    ]
  );
  copyFileSync(join(import.meta.dirname, '_mygo/canvas.go'), join(raster, 'youyu_canvas.go'));
  patch(
    'internal/raster/canvas.go',
    '170b6e54c77fd4d973e9aa9992061344dd51af60d93051de8bc0b322a37fffae',
    'for i := 0; i+3 < len(scratch.image.Pix); i += 4 {\n\t\t\tp := scratch.image.Pix[i : i+4]\n\t\t\tc.Pix[i], c.Pix[i+1], c.Pix[i+2], c.Pix[i+3] = p[2], p[1], p[0], p[3]\n\t\t}',
    'canvasRGBA(c.Pix, scratch.image.Pix)',
    ['type canvasScratch struct {', 'type canvasScratch struct {\n\thistory *canvasHistory'],
    ['s.EachCanvas(func(c *scene.Image) {', 'seen := false\n\ts.EachCanvas(func(c *scene.Image) {'],
    [
      'scratch.diff.Reach = 1\n\t\tscratch.diff.Diff(cs)',
      `diff := &scratch.diff
        previous := r.desktopHistory(c)
        if previous != nil {
            seen = true
            diff = &previous.diff
            defer previous.remember(c)
        }
        diff.Reach = 1
        dirty, known := diff.Diff(cs)`
    ],
    [
      'd.draw(&scratch.image, cs, image.Rect(0, 0, c.W, c.H), scratch.diff.Bounds())',
      `if previous != nil && known && area(dirty)*4 < c.W*c.H*3 {
            previous.update(&d, &scratch.image, c, dirty)
            return
        }
        d.draw(&scratch.image, cs, image.Rect(0, 0, c.W, c.H), diff.Bounds())`
    ],
    [
      'c.PixVersion = c.Version()\n\t})',
      'c.PixVersion = c.Version()\n\t})\n\tif !seen && r.canvas != nil {r.canvas.history = nil}'
    ]
  );
  copyFileSync(join(import.meta.dirname, '_mygo/composite.go'), join(raster, 'youyu_composite.go'));
  patch(
    'internal/raster/image.go',
    '8f3e33a077d3add6ee7b3aaa8ad62642e20054ecfebdbebc9d9509a1be174849',
    'for i := 0; i < len(sf); i += 4 {\n\t\t\t\t\tp := sf[i : i+4 : i+4]\n\t\t\t\t\tif p[3] == 0 {\n\t\t\t\t\t\tcontinue\n\t\t\t\t\t}\n\t\t\t\t\tblend(st[i:i+4:i+4], [4]float32{float32(p[0]) / 255, float32(p[1]) / 255, float32(p[2]) / 255, float32(p[3]) / 255}, opacity)\n\t\t\t\t}',
    'if r.s.DesktopCSS {\n\t\t\t\t\tcompositeLayer(st, sf, opacity, true)\n\t\t\t\t} else {\n\t\t\t\t\tcompositeSpan(st, sf, opacity)\n\t\t\t\t}',
    [
      'if p[3] == 255 && cov == 1 {',
      'if r.s.DesktopCSS {\n\t\t\tcompositePixel(q, [4]byte(p), uint32(to8(cov)))\n\t\t} else if p[3] == 255 && cov == 1 {'
    ]
  );
  const text = join(copy, 'internal/text');
  chmodSync(text, 0o755);
  for (const name of ['typography.go', 'inter.go', 'inter_windows.go', 'bounds_darwin.go', 'han.go', 'han_windows.go'])
    copyFileSync(join(import.meta.dirname, '_mygo', name), join(text, 'youyu_' + name));
  const inter = join(cwd, 'assets/inter-1x.bin');
  const masks = readFileSync(inter);
  const hash = (data) => createHash('sha256').update(data).digest('hex');
  if (
    hash(masks) !== 'f43c8148fa8cdc6947abda7dca70baea23ad70abcaef27ac4422641b319cfeb3' ||
    hash(readFileSync(join(cwd, 'assets/InterVariable.ttf'))) !== masks.subarray(4, 36).toString('hex')
  )
    throw new Error('请使用 product/native-inter.mjs 重新核对 Inter 字形');
  copyFileSync(inter, join(text, 'inter-1x.bin'));
  const shape = 'if lines := e.shapeASCII(text, style, spans, width, rtl); lines != nil {';
  const runs = 'var desktop [6]Span\n\tspans = desktopRuns(text, &style, spans, desktop[:])\n\t' + shape;
  patch(
    'internal/text/coretext_darwin.go',
    'a45069d5d12082e138f766a25021b9ab4d5c9fd28172501d607c8f103a9dc939',
    shape,
    runs,
    [
      'bind(text, &ct.fontGetBoundingRects, "CTFontGetBoundingRectsForGlyphs")',
      'bind(text, &ct.fontGetBoundingRects, "CTFontGetBoundingRectsForGlyphs")\n\tbind(text, &fontForString, "CTFontCreateForStringWithLanguage")\n\tbind(text, &fontGlyphs, "CTFontGetGlyphsForCharacters")\n\tbind(text, &copyGraphicsFont, "CTFontCopyGraphicsFont")\n\tbind(text, &createFromGraphics, "CTFontCreateWithGraphicsFont")'
    ],
    ...desktopQuantization,
    [
      'if key.Features != "" {',
      'if key.Family == desktopHan {\n\t\tif font := e.desktopChinese(key.Size,key.Weight); font != 0 { e.primary[key] = font; return font }\n\t\tkey.Family = "system-ui"\n\t}\n\tif key.Features != "" {'
    ]
  );
  patch(
    'internal/text/dwrite_windows.go',
    '6f560fa68b64319a2df739577d6b049cb5b76bf565431bcddcefb7aec797ca37',
    shape,
    runs,
    ['ppem  atomic.Uint32', 'ppem  atomic.Uint32\n\than bool'],
    ['e.own(f)', 'f.data.(*dwriteFont).han = e.desktopHanFace(f)\n\te.own(f)'],
    [
      '_ Shade, subpixel bool) bitmap {\n\treturn e.hinted(f, id, scale, dx, subpixel, true)',
      'shade Shade, subpixel bool) bitmap {\n\tif shade&hanMask == hanMask {\n\t\tif b := e.hanBitmap(f, id, dx, shade); b.w > 0 { return b }\n\t\tshade = 0\n\t}\n\treturn e.hinted(f, id, scale, dx, subpixel, true, desktopDirectWrite(f, shade))'
    ],
    ['return e.hinted(f, id, scale, dx, subpixel, false)', 'return e.hinted(f, id, scale, dx, subpixel, false, 0)'],
    ['subpixel, hint bool) bitmap {\n\te.settings()', 'subpixel, hint bool, dy float32) bitmap {\n\te.settings()'],
    ['b = e.rasterize(&run, dx, 0, mode, gridFit, subpixel)', 'b = e.rasterize(&run, dx, dy, mode, gridFit, subpixel)']
  );
  patch(
    'internal/text/raster.go',
    '6d5f8ba68c46e98be3a5e589f52483bc799901366edbf3332e8660ee3767c8e8',
    'Thin: gi.Thin,',
    'Thin: gi.Thin || (!gi.Colored && !gi.Subpixel && desktopThin(l, gc, scale)),',
    [
      'useHint := !unhint',
      'useHint := !unhint\n\tmaskSize := desktopMaskSize(l, scale)\n\tvar ink, han Shade\n\tvar left, hanSize float32\n\tif shade&PlainLabel != 0 {\n\t\tshade &^= PlainLabel\n\t\tif useHint && !opaque {\n\t\t\tink, left = interLabel(l, x, scale, shade, gc)\n\t\t\than, hanSize = hanLabel(l, scale, shade, gc)\n\t\t\tif ink == 0 { x = left }\n\t\t}\n\t}'
    ],
    [
      'q, n, carry := s.placeScaled(f, scaleKey, scale, subpixel, pen)',
      'q, n, carry := s.placeScaled(f, scaleKey, scale, subpixel, pen)\n\t\t\tinter := ink != 0 && interGlyph(g,l)\n\t\t\tisHan := han != 0 && n == 4 && hanGlyph(g,l,hanSize)\n\t\t\tif inter || isHan {\n\t\t\t\tif inter { pen, fshade = left+g.X+dx, ink } else { pen, fshade = pen+.25, han }\n\t\t\t\tq,n,carry=int((float64(pen)-math.Floor(float64(pen)))*3),3,0\n\t\t\t}'
    ],
    // Calibrated glyph masks already encode contrast. The Shape flag skips the
    // renderer's DirectWrite correction on CPU and GPU.
    [
      'Color: gc, Wide: gw, Colored: gi.Colored,',
      'Color: gc, Wide: gw, Shape: inter || isHan, DesktopMask: inter || isHan, Colored: gi.Colored,'
    ],
    [
      'b = s.engineGlyph(key.font, key.id, scale, dx, key.shade, key.subpixel, hint)',
      'if key.shade>=firstInk && key.shade<firstInk+Shade(5*len(interSizes)) { b=interBitmap(key) } else { b=s.engineGlyph(key.font, key.id, scale, dx, key.shade, key.subpixel, hint) }'
    ],
    [
      'fshade := f.shadeFor(shade)',
      'fshade := f.shadeFor(shade)\n\t\t\tif maskSize > 0 && f.Size == maskSize && !f.color && !subpixel && useHint && shade != Flat { fshade |= desktopMask }'
    ]
  );
  // Subpixel RGB coverage makes colour fringes on white and changes the
  // text when an opaque control starts fading into a transparent layer.
  patch(
    'ui/textedit_paint.go',
    'b81a192bb78d4c93d28dcfbfec9a8071f86bc931e6c37d4c0df83014eb693a66',
    'p.Text(pl, px, py, placeholder)',
    `if dx, ok := text.DesktopPlaceholder(pl); ok && !ed.multi && p.e.desktopCSS && !p.xf.Set && p.Scale()==1 {
        p.glyphs(pl, px+dx, py, placeholder, nil, true)
    } else {
        p.Text(pl, px, py, placeholder)
    }`
  );
  const added = 'func (p *Painter) added(op *scene.Op) {';
  const lcd = 'lcd := p.lcd()\n\tif len(l.Lines) > 0 {';
  patch(
    'ui/paint.go',
    '82c8da4edc74dc21b040a2870750ebf990ae75f9428e8a51e55f3dec33b506d7',
    lcd,
    'lcd := p.lcd()\n\tif text.DesktopText(l.Params.Style) {\n\t\tlcd = false\n\t\tif colorAt == nil { shade = text.DesktopShade(l, c.R, c.G, c.B, shade) }\n\t\tif !p.xf.Set { x, y = text.DesktopPen(l, x, y, s); if len(plain)>0 && p.e.desktopCSS && s==1 { shade|=text.PlainLabel } }\n\t}\n\tif len(l.Lines) > 0 {',
    ['p.Text(l2, x, y, tc.color)', 'p.glyphs(l2, x, y, tc.color, nil, true)'],
    ['p.Text(l2, x, y, ts.color)', 'p.glyphs(l2, x, y, ts.color, nil, true)'],
    [
      'colorAt func(cluster int) (style.Color, bool)) {',
      'colorAt func(cluster int) (style.Color, bool), plain ...bool) {'
    ],
    ['// added poses', 'func (c *Context) UseDesktopCSS() { c.e.desktopCSS = true }\n\n// added poses'],
    [added, added + '\n\tif p.e != nil && p.e.desktopCSS {\n\t\top.Continuous = false\n\t\tp.s.DesktopCSS = true\n\t}']
  );
  copyFileSync(join(cwd, 'go.mod'), modfile);
  copyFileSync(join(cwd, 'go.sum'), join(stage, 'build.sum'));
  go('mod', 'edit', '-modfile=' + modfile, '-replace=' + module + '=' + directory.replaceAll('\\', '/') + '/mygo');
  return '-modfile=' + modfile;
}

export function withBrowserEvents(build) {
  // Go records the replacement path in the executable even with -trimpath.
  const relative = './.cache/mygo-browser-events';
  const stage = join(cwd, relative);
  mkdirSync(join(cwd, '.cache'), { recursive: true });
  mkdirSync(stage);
  try {
    return build(stageBrowserEvents(relative));
  } finally {
    rmSync(stage, { recursive: true, force: true, maxRetries: 3, retryDelay: 100 });
  }
}

export function copySDK(source, copy) {
  if (process.platform === 'darwin') {
    // Go module directories are read-only. Keep permissions on the source
    // intact and create writable directories for this disposable copy.
    mkdirSync(copy);
    for (const entry of readdirSync(source, { recursive: true, withFileTypes: true })) {
      const file = join(entry.parentPath, entry.name);
      const target = join(copy, relative(source, file));
      if (entry.isDirectory()) mkdirSync(target);
      else if (entry.isFile()) copyFileSync(file, target);
      else throw new Error('MyGo 模块内出现未知文件类型');
    }
  } else cpSync(source, copy, { recursive: true });
}
