// SPDX-License-Identifier: GPL-3.0-only
import assert from 'node:assert/strict';
import { navSize, navIcons } from './native-navigation.mjs';
import sharp from 'sharp';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { resolve, join } from 'node:path';
import postcss from 'postcss';
import { format, resolveConfig } from 'prettier';
import { runInNewContext } from 'node:vm';
import ts from 'typescript';
import { tsImport } from 'tsx/esm/api';
import { renderToStaticMarkup } from 'react-dom/server';
import { createElement } from 'react';

const renderer = resolve(import.meta.dirname, '../../../src/renderer');
const read = (name) => readFileSync(join(renderer, name), 'utf8').replaceAll('\r\n', '\n');
const url = (name, ext) => 'data:image/' + ext + ';base64,' + readFileSync(join(renderer, name)).toString('base64');
const styles = (name) => postcss.parse(read(name));
const page = read('pages/PetPreviewPage.tsx');
const scale = Number(page.match(/<PetSprite [^>]*scale=\{([.0-9]+)\}/)[1]);
assert(scale > 0 && scale <= 1);
const art = JSON.parse(read('assets/pet/youyu/spritesheet-manifest.json'));
const sprite = read('components/PetSprite.tsx');
const start = sprite.indexOf('const style = {');
const end = sprite.indexOf('} as CSSProperties', start);
assert(start > 0 && end > start);
// Use PetSprite's own atlas dimensions and frame offsets for every column,
// including frames not shown in the initial pose.
const frameStyle = ts.transpileModule(sprite.slice(start, end) + '};style;', {
  compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.None }
}).outputText;
// Reuse the real pose model and sprite CSS. WebKit samples a fractional atlas
// differently after the full source has decoded (preparePetPreview).
const model = ts.transpileModule(
  read('pet/model.ts')
    .replace(/^import .*$/gm, '')
    .replaceAll('export ', '') + ';petStates.map(getPetFrames)',
  { compilerOptions: { target: ts.ScriptTarget.ES2022 } }
).outputText;
const actors = runInNewContext(model, { manifest: art });
const sheet = styles('styles/pet.css');
const radius = read('styles/tokens.css').match(/--radius-card:\s*(\d+px)/)[1];
const sources = Object.fromEntries(
  Object.entries(art.atlases).map(([name, atlas]) => [name, url('assets/pet/youyu/' + atlas.webp, 'webp')])
);
const nFrames = 1 + Math.max(...actors.map((v) => v.frames));
const pageWidth = 719,
  pageHeight = 515;
const layer = Array.from({ length: nFrames }, (_, pass) => {
  const active = pass > 0;
  const cards = actors
    .map((animation) => {
      const { state, atlas, frameIndexes } = animation;
      const edge = state.startsWith('edgeLeft')
        ? ' is-edge-left'
        : state.startsWith('edgeRight')
          ? ' is-edge-right'
          : state === 'topSleep'
            ? ' is-edge-top'
            : '';
      const pos = active ? pass - 1 : 0;
      const frameIndex = frameIndexes[pos];
      const visible = frameIndex !== undefined && frameIndexes.indexOf(frameIndex) === pos;
      let picture = '';
      if (visible) {
        const style = runInNewContext(frameStyle, {
          animation,
          scale,
          width: animation.frameWidth * scale,
          frameIndex
        });
        delete style.backgroundImage;
        picture = renderToStaticMarkup(
          createElement('span', {
            className: 'pet-sprite pet-sprite-' + state + ' pet-sprite-static atlas-' + atlas,
            style
          })
        );
      }
      return (
        '<div class="pet-preview-card mac-pet-card' +
        edge +
        (active ? ' active' : '') +
        '"><div class="pet-preview-stage mac-pet-stage">' +
        picture +
        '</div><div class="mac-pet-meta"><div class="mac-pet-name"></div><div class="mac-pet-hint"></div></div></div>'
      );
    })
    .join('');
  return '<div class="pet-preview-grid">' + cards + '</div>';
}).join('');
const poses = `<style>
body{margin:0;overflow:hidden;--line:transparent;--radius-card:${radius}}
*{box-sizing:border-box}
${sheet}
.pet-preview-grid{width:${pageWidth}px;height:${pageHeight}px}
.mac-pet-card{background:none!important;box-shadow:none!important;border-color:transparent!important}
.mac-pet-name,.mac-pet-hint{height:1lh}
</style><body><script>
const sources=${JSON.stringify(sources)}
window.spriteFrames=Promise.all(Object.values(sources).map(src=>{
 const img=new Image();img.src=src;return img.decode()
})).then(()=>{
 const css=document.createElement('style')
 css.textContent=Object.entries(sources).map(([name,src])=>'.atlas-'+name+'{background-image:url('+src+')}').join('')
 document.head.appendChild(css)
 document.body.innerHTML=${JSON.stringify(layer)}
 return JSON.stringify([...document.querySelectorAll('.mac-pet-stage')].map(node=>{
  const {x,y,width,height}=node.getBoundingClientRect();return [x,y,width,height]
 }))
})
</script>`;
// Preserve the CSS origin but discard transparent padding. Repeated frame
// indexes share one rectangle, including animations that return to a prior pose.
async function pack(png, rects, out) {
  const { data, info } = await sharp(png, { ignoreIcc: true })
    .ensureAlpha()
    .raw()
    .toBuffer({ resolveWithObject: true });
  const frames = {};
  for (const atlas of Object.keys(art.atlases)) {
    const tiles = [];
    actors.forEach(({ state, atlas: key, frameIndexes }, i) => {
      if (key !== atlas) return;
      const entries = [];
      frames[state] = entries;
      for (let pass = 0; pass <= frameIndexes.length; pass++) {
        const prior = pass === 0 ? 0 : 1 + frameIndexes.indexOf(frameIndexes[pass - 1]);
        if (prior < pass) {
          entries.push(entries[prior]);
          continue;
        }
        const [x, y, w, h] = rects[pass * actors.length + i];
        let left = info.width,
          right = 0,
          top = info.height,
          bottom = 0;
        for (let b = Math.round(y); b < Math.round(y + h); b++) {
          for (let a = Math.round(x); a < Math.round(x + w); a++) {
            if (data[(b * info.width + a) * 4 + 3] === 0) continue;
            left = Math.min(left, a);
            top = Math.min(top, b);
            right = Math.max(right, a + 1);
            bottom = Math.max(bottom, b + 1);
          }
        }
        assert(right > left && bottom > top, state);
        const entry = [0, 0, right - left, bottom - top, left - Math.round(x + w / 2), top - Math.round(y + h / 2)];
        entries.push(entry);
        tiles.push({ entry, left, top });
      }
    });
    tiles.sort((a, b) => b.entry[3] - a.entry[3]);
    // Try a few row widths at build time so extra poses fit within the
    // decoded budget of the original fixed-size frames.
    const packRows = (width) => {
      const rows = [];
      let height = 0;
      for (const { entry } of tiles) {
        let row = rows.find((r) => r.x + entry[2] <= width);
        if (!row) {
          row = { x: 0, y: height };
          rows.push(row);
          height += entry[3];
        }
        entry[0] = row.x;
        entry[1] = row.y;
        row.x += entry[2];
      }
      return height;
    };
    let width = 512,
      best = Infinity;
    for (let w = 128; w <= 768; w += 8) {
      const area = w * packRows(w);
      if (area < best) {
        best = area;
        width = w;
      }
    }
    const height = packRows(width);
    const pixels = Buffer.alloc(width * height * 4);
    for (const {
      entry: [x, y, w, h],
      left,
      top
    } of tiles) {
      for (let j = 0; j < h; j++) {
        const start = ((top + j) * info.width + left) * 4;
        data.copy(pixels, ((y + j) * width + x) * 4, start, start + w * 4);
      }
    }
    await sharp(pixels, { raw: { width, height, channels: 4 } })
      .png({ compressionLevel: 9, adaptiveFiltering: true })
      .toFile(join(out, 'preview-' + atlas + '-1.png'));
  }
  const file = join(out, 'preview-frames.json');
  const style = await resolveConfig(import.meta.filename);
  writeFileSync(file, await format(JSON.stringify(frames), { ...style, parser: 'json' }));
}
const assets = [];
const home = styles('styles/home.css');
const power = [
  '.easy-power-button',
  '.easy-power-button .brand-mark-lg',
  '.easy-power-button .startup-mark',
  ".easy-power-button[data-connection-phase='stopped'] .startup-mark"
]
  .map((selector) => home.nodes.find((rule) => rule.selectors?.includes(selector)).toString())
  .join('\n');
const mark = styles('styles/pet.css')
  .nodes.find((rule) => rule.selector === '.startup-mark')
  .toString();
const bright = [];
styles('desktop/material.css').walkDecls('--mac-idle-fish-light', (d) => bright.push(d.value));
assert.equal(bright.length, 2);
const icon = url('assets/youyu-icon.png', 'png');
const size = Number(power.match(/--mark-size:\s*(\d+)px/)[1]);
const ratio = (panel) =>
  Number(
    read('styles/easy.css')
      .split(`.easy-board[data-panel='${panel}']`)[1]
      .match(/scale\(([.\d]+)\)/)[1]
  );
const picker = ratio('nodes'),
  quick = ratio('settings');
assert(
  size === 146 && Math.round(size * picker) === 64 && Math.round(size * quick) === 24 && power.includes('grayscale')
);
// An already decoded image is sampled differently by WebKit when the
// filtered layer has its own transform. Preserve BrandMark's containing box.
for (const [i, theme] of ['light', 'dark'].entries()) {
  for (const [prefix, scale] of [
    ['', 1],
    ['picker-', picker],
    ['quick-', quick]
  ]) {
    const side = Math.round(size * scale);
    const html = `<style>*{margin:0;padding:0;border:0}
    body{overflow:hidden;display:grid;place-items:center;height:100vh;--mac-idle-fish-light:${bright[i]}}
    button{background:none;transform:scale(${scale})}
    ${mark}
    ${power}</style>
    <button class="easy-power-button" data-connection-phase="stopped">
      <span class="startup-mark"><img class="brand-mark brand-mark-lg" src="${icon}" alt="YouYu"></span>
    </button>
    <script>window.spriteFrames = document.images[0].decode()
      .then(()=>JSON.stringify(document.images[0].getBoundingClientRect()))</script>`;
    assets.push(['idle-' + prefix + theme, side, side, html]);
  }
}
const shell = styles('styles/shell.css');
const caption = shell.nodes.find((r) => r.selector === '.brand-mark-sm');
const brand = shell.nodes.find((r) => r.selector === '.brand-mark');
const dimension = (prop) => Number.parseFloat(caption.nodes.find((n) => n.prop === prop).value);
const holders = [];
styles('desktop/shell.css').walkRules('& .mac-titlebar-brand', (r) => holders.push(r.toString().replace('& ', '')));
assert.equal(holders.length, 1);
const titleSize = dimension('width');
assert.equal(titleSize, dimension('height'));
assets.push([
  'title',
  titleSize,
  titleSize,
  `<style>body{margin:0;overflow:hidden;display:grid;place-items:center;height:100vh}
    ${holders[0]}${brand}${caption}</style>
    <div class="mac-titlebar-brand"><img class="brand-mark brand-mark-sm" src="${icon}" alt="YouYu"></div>
    <script>window.spriteFrames = document.images[0].decode()
      .then(()=>JSON.stringify(document.images[0].getBoundingClientRect()))</script>`
]);
const out = process.argv[3] || resolve(import.meta.dirname, '../assets');
const render = process.argv[2] === '--render';
const renderNavigation = render || process.argv[2] === '--render-navigation';
const renderFlags = render || process.argv[2] === '--render-flags';
const hash = (data) => createHash('sha256').update(data).digest('hex');
const manifest = { source: hash(JSON.stringify([poses, assets])) };
const temp = renderNavigation || renderFlags ? mkdtempSync(join(tmpdir(), 'youyu-sprite-')) : null;
try {
  if (temp)
    execFileSync('swiftc', [
      '-parse-as-library',
      join(import.meta.dirname, 'terrain.swift'),
      '-o',
      join(temp, 'render')
    ]);
  if (render) {
    const input = join(temp, 'poses.html'),
      output = join(temp, 'poses');
    writeFileSync(input, '<!doctype html><meta charset="utf-8">' + poses);
    execFileSync(
      join(temp, 'render'),
      [input, output, String(pageWidth + 1), String((pageHeight + 1) * nFrames), 'sprites'],
      { timeout: 30000 }
    );
    await pack(output + '-1.png', JSON.parse(readFileSync(output + '.json', 'utf8')), out);
  }
  for (const name of ['preview-frames.json', ...Object.keys(art.atlases).map((key) => 'preview-' + key + '-1.png')]) {
    manifest[name] = hash(readFileSync(join(out, name)));
  }
  // Render standalone SVG art at its CSS dimensions. The desktop and the
  // tray share region identity, but only the desktop has themed SVG rims.
  const { FlagIcon, FLAG_REGION_LABELS } = await tsImport(
    '../../../src/renderer/components/FlagIcon.tsx',
    import.meta.url
  );
  const codes = Object.keys(FLAG_REGION_LABELS).sort();
  assert.deepEqual(codes, Object.keys(JSON.parse(readFileSync(join(out, 'node-flags.json'), 'utf8'))).sort());
  const flagRules = [];
  styles('styles/dashboard.css').walkRules((rule) => {
    if (
      rule.selector === '.node-flag-svg' ||
      rule.selector.startsWith('.node-flag-svg.is-') ||
      rule.nodes.some((n) => n.prop === '--flag-rim')
    )
      flagRules.push(rule.toString());
  });
  const flagFile = 'flags-1x.bin';
  const strips = [];
  for (const size of ['sm', 'md']) {
    const icons = codes.map((code) => renderToStaticMarkup(createElement(FlagIcon, { code, size }))).join('');
    const html =
      '<!doctype html><meta charset="utf-8"><style>html,body{margin:0;overflow:hidden;line-height:0}div{display:flex}svg{flex:none}' +
      flagRules.join('') +
      '</style><div>' +
      icons +
      '</div><div data-theme="dark">' +
      icons +
      '</div><script>window.spriteFrames=JSON.stringify([...document.querySelectorAll("svg")].map(s=>[s.clientWidth,s.clientHeight]))</script>';
    strips.push(html);
  }
  manifest.flags = hash(JSON.stringify(strips));
  if (renderFlags) {
    const tiles = [];
    for (const [i, html] of strips.entries()) {
      const input = join(temp, 'flags.html'),
        target = join(temp, 'flags');
      const width = i === 0 ? 16 : 20,
        height = i === 0 ? 12 : 15;
      writeFileSync(input, html);
      execFileSync(join(temp, 'render'), [input, target, String(width * codes.length), String(height * 2), 'sprites'], {
        timeout: 30000
      });
      assert.deepEqual(
        JSON.parse(readFileSync(target + '.json', 'utf8')),
        Array(2 * codes.length).fill([width, height])
      );
      const rgba = await sharp(target + '-1.png', { ignoreIcc: true })
        .ensureAlpha()
        .raw()
        .toBuffer();
      for (let j = 0; j < rgba.length; j += 4)
        for (let c = 0; c < 3; c++) rgba[j + c] = Math.round((rgba[j + c] * rgba[j + 3]) / 255);
      for (let theme = 0; theme < 2; theme++)
        for (let k = 0; k < codes.length; k++) {
          const tile = Buffer.alloc(4 * width * height);
          for (let y = 0; y < height; y++) {
            const off = 4 * width * ((theme * height + y) * codes.length + k);
            rgba.copy(tile, 4 * width * y, off, off + 4 * width);
          }
          tiles.push(tile);
        }
    }
    writeFileSync(join(out, flagFile), Buffer.concat(tiles));
  }
  const flags = readFileSync(join(out, flagFile));
  assert.equal(flags.length, codes.length * 8 * (16 * 12 + 20 * 15));
  manifest[flagFile] = hash(flags);
  // Only the source SVG's alpha is retained. Tint and selection stay dynamic.
  const maskFile = 'navigation-1x.bin';
  if (renderNavigation) {
    const input = join(temp, 'nav.html'),
      output = join(temp, 'nav');
    writeFileSync(
      input,
      '<!doctype html><style>body{margin:0;display:flex}</style>' +
        navIcons.join('') +
        '<script>window.spriteFrames=Promise.resolve("[]")</script>'
    );
    execFileSync(join(temp, 'render'), [input, output, String(navSize * navIcons.length), String(navSize), 'sprites'], {
      timeout: 30000
    });
    const strip = await sharp(output + '-1.png')
      .extractChannel('alpha')
      .raw()
      .toBuffer();
    const tiles = Buffer.alloc(navSize * navSize * navIcons.length);
    for (let i = 0; i < navIcons.length; i++) {
      for (let y = 0; y < navSize; y++) {
        const start = (y * navIcons.length + i) * navSize;
        strip.copy(tiles, (i * navSize + y) * navSize, start, start + navSize);
      }
    }
    writeFileSync(join(out, maskFile), tiles);
  }
  const masks = readFileSync(join(out, maskFile));
  assert.equal(masks.length, navIcons.length * navSize * navSize);
  for (let i = 0; i < navIcons.length; i++) {
    const a = masks.subarray(i * navSize * navSize, (i + 1) * navSize * navSize);
    assert(a.includes(0) && a.includes(255));
  }
  manifest.navigation = hash(JSON.stringify(navIcons));
  manifest[maskFile] = hash(masks);
  for (const [name, w, h, markup] of assets) {
    const filename = name + '-1.png';
    if (render) {
      const html = join(temp, 'input.html');
      writeFileSync(html, '<!doctype html><meta charset="utf-8">' + markup);
      // Snap the two edges of the CSS box independently for odd-sized marks.
      const target = join(temp, name);
      execFileSync(join(temp, 'render'), [html, target, String(size), String(size), 'sprites'], { timeout: 30000 });
      const box = JSON.parse(readFileSync(target + '.json', 'utf8'));
      assert(Math.round(box.width) === w && Math.round(box.height) === h, name);
      const left = Math.round(box.x),
        top = Math.round(box.y);
      await sharp(target + '-1.png', { ignoreIcc: true })
        .extract({ left, top, width: w, height: h })
        .png()
        .toFile(join(out, filename));
    }
    const bytes = readFileSync(join(out, filename));
    assert.equal(bytes.readUInt32BE(16), w);
    assert.equal(bytes.readUInt32BE(20), h);
    {
      const { data, info } = await sharp(bytes).ensureAlpha().raw().toBuffer({ resolveWithObject: true });
      const alpha = (x, y) => data[(y * info.width + x) * 4 + 3];
      // Reject a clipped brand mark or an opaque WebKit canvas.
      for (let z = 0; z < w; z++) assert.equal(alpha(0, z) + alpha(w - 1, z) + alpha(z, 0) + alpha(z, h - 1), 0, name);
      assert(alpha((w / 2) | 0, (h / 3) | 0) > 0);
    }
    manifest[filename] = hash(bytes);
  }
} finally {
  if (temp) rmSync(temp, { recursive: true, force: true });
}
const file = join(out, 'sprites-source.json');
if (temp && !render) {
  const regenerated = renderFlags ? ['flags', 'flags-1x.bin'] : ['navigation', 'navigation-1x.bin'];
  const otherAssets = (index) => Object.fromEntries(Object.entries(index).filter(([k]) => !regenerated.includes(k)));
  assert.deepEqual(otherAssets(manifest), otherAssets(JSON.parse(readFileSync(file, 'utf8'))));
}
if (temp) writeFileSync(file, JSON.stringify(manifest, null, 2) + '\n');
else
  assert.deepEqual(
    manifest,
    JSON.parse(readFileSync(file, 'utf8')),
    '请在 Mac 运行 node native/mygo/product/native-sprites.mjs --render'
  );
