// SPDX-License-Identifier: GPL-3.0-only
import { strict as assert } from 'node:assert';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync, mkdtempSync, rmSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { tmpdir } from 'node:os';
import { runInNewContext } from 'node:vm';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import postcss from 'postcss';
import ts from 'typescript';
import { mapViewportWidth as width, mapViewportHeight as height } from './terrain-size.mjs';
import { LAND_PATH, LAND_SCALE } from '../../../src/renderer/components/worldLand.ts';

const renderer = resolve(import.meta.dirname, '../../../src/renderer');
const read = (file) => readFileSync(join(renderer, file), 'utf8').replaceAll('\r\n', '\n');
const source = read('components/WorldRouteMap.tsx');
function part(from, to) {
  const i = source.indexOf(from),
    j = source.indexOf(to, i);
  assert(i >= 0 && j > i);
  return source.slice(i, j);
}
// Only the geographic underlay is static. Use the component's own JSX
// and projection so the live route never becomes part of the asset.
const script =
  part('const MAP_WIDTH', 'const reference').replaceAll('export ', '') +
  part('function createGrid', 'function Pin') +
  `const box=GLOBAL_VIEW_BOX, id="terrain",scale=Math.max(box.w/width,box.h/height)
 const route=null
 const artwork=(` +
  part('<svg\n        className="world-map-svg"', '        {active && secondary}') +
  '</svg>)';
const compiled = ts.transpileModule(script, {
  fileName: 'terrain.tsx',
  compilerOptions: {
    module: ts.ModuleKind.None,
    target: ts.ScriptTarget.ES2022,
    jsx: ts.JsxEmit.React,
    jsxFactory: 'createElement'
  }
});
const markup = renderToStaticMarkup(
  runInNewContext(compiled.outputText + '\nartwork', {
    createElement,
    LAND_PATH,
    LAND_SCALE,
    width,
    height,
    description: '',
    originTitle: ''
  })
);
assert(markup.includes('world-map-graticule') && markup.includes('map-coast') && !markup.includes('route-pin'));
const styles = postcss.parse(read('styles/home.css'));
const css = [];
styles.walkRules((rule) => {
  const key = rule.selector
    .split(',')
    .map((k) => k.trim())
    .filter((k) => /^\.(world-map-(panel|stage|svg|graticule|land)|map-coast( \+ use)?)$/.test(k));
  if (!key.length || rule.parent.type !== 'root') return;
  css.push(rule.clone({ selector: key.join(',') }).toString());
});
const material = postcss.parse(read('desktop/material.css'));
const themes = ['light', 'dark'];
function page(theme) {
  let accent = '';
  material.walkDecls('--accent', (d) => {
    if (d.parent.parent.type === 'root' && (!d.parent.selector.includes('dark') || theme === 'dark')) accent = d.value;
  });
  assert(accent);
  const colors = [];
  if (theme === 'dark')
    styles.walkRules('& .world-map-panel', (r) => r.walkDecls(/^--map-/, (d) => colors.push(d.toString())));
  if (theme === 'dark') assert(colors.length >= 4);
  return `<!doctype html><meta charset="utf-8"><style>body{margin:0;--accent:${accent}}svg{display:block}
 ${css.join('\n')}
 .world-map-panel{width:${width}px;height:${height}px;${colors.join(';')}}
 </style><div class="world-map-panel"><div class="world-map-stage">${markup}</div></div>`;
}
const digest = (bytes) => createHash('sha256').update(bytes).digest('hex');
const target = process.argv[3] || resolve(import.meta.dirname, '../assets');
const file = (name) => join(target, name);
const input = themes.map(page);
const hashes = { source: digest(input.join('')) };
if (process.argv[2] === '--render') {
  const tmp = mkdtempSync(join(tmpdir(), 'youyu-map-'));
  try {
    const binary = join(tmp, 'terrain');
    execFileSync('swiftc', ['-parse-as-library', join(import.meta.dirname, 'terrain.swift'), '-o', binary], {
      stdio: 'inherit'
    });
    for (const [i, theme] of themes.entries()) {
      const html = join(tmp, theme + '.html');
      writeFileSync(html, input[i]);
      execFileSync(
        binary,
        [html, file('map-' + theme), String(Math.round(width)), String(Math.round(height)), 'opaque'],
        { stdio: 'inherit', timeout: 30000 }
      );
    }
  } finally {
    rmSync(tmp, { recursive: true, force: true });
  }
}
for (const theme of themes)
  for (const k of [1, 2]) {
    const name = 'map-' + theme + '-' + k + '.png';
    const bytes = readFileSync(file(name));
    assert.equal(bytes.readUInt32BE(16), Math.round(width) * k);
    assert.equal(bytes.readUInt32BE(20), Math.round(height) * k);
    hashes[name] = digest(bytes);
  }
const manifest = file('map-source.json');
if (process.argv[2] === '--render') writeFileSync(manifest, JSON.stringify(hashes, null, 2) + '\n');
else
  assert.deepEqual(
    hashes,
    JSON.parse(readFileSync(manifest, 'utf8')),
    '请在 Mac 上重新运行 node native/mygo/product/native-terrain.mjs --render'
  );
