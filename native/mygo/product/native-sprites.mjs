// SPDX-License-Identifier: GPL-3.0-only
import assert from 'node:assert/strict';
import sharp from 'sharp';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { resolve, join } from 'node:path';
import postcss from 'postcss';
import { runInNewContext } from 'node:vm';
import ts from 'typescript';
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
const columns = Number(read('pet/model.ts').match(/const atlasColumns = (\d+)/)[1]);
const sprite = read('components/PetSprite.tsx');
const start = sprite.indexOf('const style = {');
const end = sprite.indexOf('} as CSSProperties', start);
assert(start > 0 && end > start);
// Use PetSprite's own atlas dimensions and frame offsets for every column,
// including frames not shown in the initial pose.
const frameStyle = ts.transpileModule(sprite.slice(start, end) + '};style;', {
  compilerOptions: { target: ts.ScriptTarget.ES2022, module: ts.ModuleKind.None }
}).outputText;
const css = styles('styles/pet.css')
  .nodes.find((r) => r.selector === '.pet-sprite')
  .toString();
const assets = [];
for (const [name, atlas] of Object.entries(art.atlases)) {
  const rows = Math.max(...Object.values(atlas.rows).map((v) => v.row)) + 1;
  const width = art.frame.width * scale,
    height = art.frame.height * scale;
  const w = Math.ceil(width),
    h = Math.ceil(height);
  const animation = {
    imageUrl: 'sprite',
    frameHeight: art.frame.height,
    frameWidth: art.frame.width,
    atlasColumns: columns,
    atlasRows: rows
  };
  const cells = Array.from({ length: rows * columns }, (_, i) => {
    const style = runInNewContext(frameStyle, {
      animation: { ...animation, row: Math.floor(i / columns) },
      scale,
      width,
      frameIndex: i % columns
    });
    delete style.backgroundImage;
    return renderToStaticMarkup(createElement('span', { className: 'pet-sprite', style }));
  });
  const source = url('assets/pet/youyu/' + atlas.webp, 'webp');
  assets.push([
    'preview-' + name,
    w * columns,
    Math.ceil((rows * h) / 2) * 2,
    '<style>body{margin:0;display:grid;grid-template-columns:repeat(' +
      columns +
      ',' +
      w +
      'px);grid-auto-rows:' +
      h +
      'px}' +
      css +
      '.pet-sprite{background-image:url(' +
      source +
      ')}</style>' +
      cells.join('')
  ]);
}
const home = styles('styles/home.css');
const filter = home.nodes
  .filter(
    (r) =>
      r.selector === '.easy-power-button .startup-mark' ||
      r.selector === ".easy-power-button[data-connection-phase='stopped'] .startup-mark"
  )
  .join('\n');
const bright = [];
styles('desktop/material.css').walkDecls('--mac-idle-fish-light', (d) => bright.push(d.value));
assert.equal(bright.length, 2);
const icon = url('assets/youyu-icon.png', 'png');
const size = Number(read('styles/home.css').match(/--mark-size:\s*(\d+)px/)[1]);
assert(size === 146 && filter.includes('grayscale'));
for (const [i, theme] of ['light', 'dark'].entries()) {
  assets.push([
    'idle-' + theme,
    size,
    size,
    '<style>img{display:block}body{margin:0;overflow:hidden;--mac-idle-fish-light:' +
      bright[i] +
      '}' +
      filter +
      '</style><div class="easy-power-button" data-connection-phase="stopped"><div class="startup-mark" style="width:' +
      size +
      'px;height:' +
      size +
      'px"><img src="' +
      icon +
      '" width="' +
      size +
      '" height="' +
      size +
      '"></div></div>'
  ]);
}
const out = process.argv[3] || resolve(import.meta.dirname, '../assets');
const render = process.argv[2] === '--render';
const hash = (data) => createHash('sha256').update(data).digest('hex');
const manifest = { source: hash(JSON.stringify(assets)) };
const temp = render ? mkdtempSync(join(tmpdir(), 'youyu-sprite-')) : null;
try {
  if (render)
    execFileSync('swiftc', [
      '-parse-as-library',
      join(import.meta.dirname, 'terrain.swift'),
      '-o',
      join(temp, 'render')
    ]);
  for (const [name, w, h, markup] of assets) {
    const filename = name + '-1.png';
    if (render) {
      const html = join(temp, 'input.html');
      writeFileSync(html, '<!doctype html><meta charset="utf-8">' + markup);
      execFileSync(join(temp, 'render'), [html, join(out, name), String(w), String(h), 'alpha'], { timeout: 30000 });
    }
    const bytes = readFileSync(join(out, filename));
    assert.equal(bytes.readUInt32BE(16), w);
    assert.equal(bytes.readUInt32BE(20), h);
    if (name.startsWith('idle-')) {
      const { data, info } = await sharp(bytes).ensureAlpha().raw().toBuffer({ resolveWithObject: true });
      const alpha = (x, y) => data[(y * info.width + x) * 4 + 3];
      // Reject a clipped brand mark or an opaque WebKit canvas.
      for (let z = 0; z < w; z++) assert.equal(alpha(0, z) + alpha(w - 1, z) + alpha(z, 0) + alpha(z, h - 1), 0, name);
      assert(alpha(w / 2, (h / 3) | 0) > 0);
    }
    manifest[filename] = hash(bytes);
  }
} finally {
  if (temp) rmSync(temp, { recursive: true, force: true });
}
const file = join(out, 'sprites-source.json');
if (render) writeFileSync(file, JSON.stringify(manifest, null, 2) + '\n');
else
  assert.deepEqual(
    manifest,
    JSON.parse(readFileSync(file, 'utf8')),
    '请在 Mac 运行 node native/mygo/product/native-sprites.mjs --render'
  );
