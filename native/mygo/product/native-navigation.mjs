// SPDX-License-Identifier: GPL-3.0-only
import { readFileSync } from 'node:fs';
import assert from 'node:assert/strict';

const jsx = readFileSync(new URL('../../../src/renderer/desktop/NavIcon.tsx', import.meta.url), 'utf8');
const paths = new Map([...jsx.matchAll(/(\w+):\s*'([^']+)'/g)].map(([, k, v]) => [k, v]));
const svg = jsx
  .match(/<svg[\s\S]*?<\/svg>/)[0]
  .replace(/stroke(Width|Linecap|Linejoin)=/g, (_, k) => 'stroke-' + k.toLowerCase() + '=')
  .replace(/className="mac-nav-icon"/, 'xmlns="http://www.w3.org/2000/svg"')
  .replace(/\s+/g, ' ');
export const navSize = Number(svg.match(/width="(\d+)"/)[1]);
assert.equal(navSize, Number(svg.match(/height="(\d+)"/)[1]));
export const navIcons = ['home', 'nodes', 'test', 'traffic', 'connections', 'petPreview', 'settings'].map((key) => {
  assert(paths.has(key));
  const icon = svg.replace('{paths[page]}', JSON.stringify(paths.get(key)));
  assert(!/[{}]/.test(icon));
  return icon;
});
