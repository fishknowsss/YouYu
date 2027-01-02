import { navSize, navIcons } from './native-navigation.mjs';
import { execFileSync } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';
import { strict as assert } from 'node:assert';
import { resolve } from 'node:path';
import { flight } from '../../../src/renderer/desktop/ink.ts';

process.chdir(resolve(import.meta.dirname, '..'));
const path = (file) => resolve('../../src/renderer', file);
const read = (file) => readFileSync(path(file), 'utf8');
const ink = read('desktop/ink.ts');
const rim = JSON.parse(ink.match(/const rim = (\[[\s\S]+?\])\.map/)[1]);
const profiles = JSON.parse(ink.match(/const profiles = (\[[\s\S]+?\]) as const/)[1].replaceAll("'", '"'));
assert(rim.length === 32 && profiles.length === 6);
const points = profiles.map(([, p]) => p.match(/\d+/g).map(Number));
assert(points.every((p) => p.length === 38));
const array = (v) => JSON.stringify(v).replaceAll('[', '{').replaceAll(']', '}');
const geo = read('components/routeGeography.ts');
const easy = read('pages/EasyHome.tsx');
const gear = easy
  .slice(easy.indexOf('className={settings ?'))
  .match(/<path\s+d="[^"]+"\s+transform="[^"]+"\s*\/>\s+<circle[^>]+>/)[0];
const down = easy.slice(easy.indexOf('className="easy-status-capsule"')).match(/<path d="[^"]+" \/>/)[0];
const meter = read('desktop/NodeBandwidth.tsx')
  .split('function BandwidthIcon')[1]
  .match(/<path d="[^"]+" \/>\s+<path d="[^"]+" \/>\s+<circle[^>]+>/)[0];
function symbol(name, size, weight, body) {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 ${size} ${size}" fill="none" stroke="currentColor" stroke-width="${weight}" stroke-linejoin="round" stroke-linecap="round">${body.replace(/\s+/g, ' ')}</svg>`;
  return 'const ' + name + ' = ' + JSON.stringify(svg);
}
const nodeList = read('components/NodeList.tsx');
const controls = read('desktop/NodeControls.tsx').split('const layoutOptions = [')[1].split('] as const;')[0];
const [listIcon, gridIcon] = [...controls.matchAll(/<svg [^>]+>([\s\S]+?)<\/svg>/g)].map((m) => m[1].trim());
const favorite = nodeList.split('className={`node-favorite')[1].split('</svg>')[0];
const star = favorite.match(/<path\s+d="([^"]+)"/)[1];
const starStroke = Number(favorite.match(/strokeWidth="([.0-9]+)"/)[1]);
const swap = nodeList
  .split('className="node-metric-icon"')
  .at(-1)
  .match(/<path d="[^"]+" \/>/)[0];
function pathIcon(name, svg) {
  const [, width, height] = svg.match(/viewBox="0 0 (\d+) (\d+)"/);
  assert.equal(width, height);
  const path = svg.match(/<path\s+d="([^"]+)"/)[1];
  const stroke = svg.match(/strokeWidth="([.0-9]+)"/)[1];
  return symbol(name, Number(width), Number(stroke), '<path d="' + path + '"/>');
}
const choice = read('desktop/ChoiceMenu.tsx').split('{selected ? choiceLabel(selected)')[1].split('</svg>')[0];
const full = read('pages/EasySettings.tsx').split('className="easy-full-settings"')[1].split('</svg>')[0];
const retry = read('pages/TestPage.tsx').split('className="test-retry-svg"')[1].split('</svg>')[0];
const utility = read('components/home/ProUtilityPopovers.tsx');
const [connection, diagnostics] = utility
  .split('className="pro-utility-icon"')
  .slice(1)
  .map((v) => v.split('</svg>')[0]);
assert.equal(pathIcon('nodeSwapSVG', connection), symbol('nodeSwapSVG', 16, 1.5, swap.replace(' />', '/>')));
const power = read('desktop/PowerButton.tsx').split('className="power-start-icon"')[1].split('</svg>')[0];
const powerStroke = Number(
  read('styles/dashboard.css')
    .split('.power-start-icon path,')[1]
    .match(/stroke-width: ([.0-9]+);/)[1]
);
const powerSource = read('desktop/PowerButton.tsx');
const check = powerSource.split('className="power-check"')[1].match(/<path d="([^"]+)"/)[1];
const preview = read('pages/PetPreviewPage.tsx');
const galleryScale = Number(preview.match(/<PetSprite [^>]*scale=\{([.0-9]+)\}/)[1]);
const dictionary = (name) =>
  new Map(
    [
      ...preview
        .split('const ' + name + ':')[1]
        .split('};')[0]
        .matchAll(/(\w+):\s*'([^']+)'/g)
    ].map(([, key, value]) => [key, value])
  );
const stateLabels = dictionary('stateLabels'),
  stateHints = dictionary('stateHints');
const states = [
  ...read('pet/model.ts')
    .split('const stateConfig:')[1]
    .split('};')[0]
    .matchAll(/(\w+):\s*\{ atlas:/g)
].map(([, key]) => [key, stateLabels.get(key), stateHints.get(key)]);
assert(
  states.length === stateLabels.size &&
    states.length === stateHints.size &&
    states.length > 0 &&
    states.flat().every(Boolean)
);
const picker = read('pages/EasyNodes.tsx');
const links = read('hooks/useConnections.ts');
// Static SVG only. Keep strokes, line ends, joins and per-path attributes
// from JSX. Native layout supplies the rendered dimensions and accessible labels.
function staticIcon(name, source) {
  const match = source.match(/<svg\b([^>]*)>([\s\S]*?)<\/svg>/);
  assert(match && !/[{}]/.test(match[0]), name);
  const attrs = match[1].replace(/\s+(?:className|width|height|aria-hidden|aria-label)="[^"]*"/g, '');
  const svg = ('<svg xmlns="http://www.w3.org/2000/svg" ' + attrs.trim() + '>' + match[2] + '</svg>')
    .replace(/stroke(Width|Linecap|Linejoin)=/g, (_, k) => 'stroke-' + k.toLowerCase() + '=')
    .replace(/>\s+</g, '><')
    .replace(/\s+\/>/g, '/>')
    .replace(/\s+/g, ' ');
  assert(svg.includes('viewBox=') && svg.includes('<path'), name);
  return 'const ' + name + 'SVG=' + JSON.stringify(svg);
}
const pickerIcons = picker.match(/<svg\b[^>]*>[\s\S]*?<\/svg>/g);
const names = ['easySearch', 'easyFold', 'easyAuto', 'easyStar', 'easyCheck', 'easySwap'];
assert.equal(pickerIcons.length, names.length);
const data = [
  '// Code generated by product/native-vectors.mjs; DO NOT EDIT.',
  'package main',
  staticIcon('usageView', read('pages/TrafficPage.tsx').split('className="usage-view"')[1]),
  staticIcon('usageChevron', read('components/home/RuntimePanel.tsx').split('aria-label="查看流量明细"')[1]),
  ...names.map((name, i) => staticIcon(name, pickerIcons[i])),
  staticIcon('previewClose', utility.split('aria-label="关闭活动连接"')[1]),
  'const petPreviewScale=' + galleryScale,
  'var petGalleryStates=[]struct{ key,name,hint string }' + array(states),
  pathIcon('choiceCheckSVG', read('desktop/ChoiceMenu.tsx').split('{item.value === value && (')[1].split('</svg>')[0]),
  pathIcon('probeProgressSVG', retry.replace('className="test-progress-ring" ', '')),
  pathIcon('choiceArrowSVG', choice),
  pathIcon('easyFullSVG', full),
  pathIcon('testRetrySVG', retry),
  pathIcon('utilityChevronSVG', utility.split('className={`pro-utility-chevron')[1].split('</svg>')[0]),
  pathIcon('utilityPulseSVG', diagnostics),
  pathIcon(
    'proChevronSVG',
    read('pages/ProHome.tsx').split('className="pro-node-trigger-chevron"')[1].split('</svg>')[0]
  ),
  'const powerOK=' + JSON.stringify(check),
  'const powerHoldMS=' + Number(powerSource.match(/const CONNECTED_FEEDBACK_MS = (\d+);/)[1]),
  symbol('powerStartSVG', 16, powerStroke, power.slice(power.indexOf('<path')).trim()),
  symbol('gearSVG', 24, 1.65, gear),
  symbol('downSVG', 24, 2.4, down),
  symbol('nodeListSVG', 16, 1.5, listIcon),
  symbol('nodeGridSVG', 16, 1.5, gridIcon),
  symbol('nodeSwapSVG', 16, 1.5, swap),
  symbol('nodeStarSVG', 16, starStroke, '<path d="' + star + '"/>'),
  symbol('nodeFavoriteSVG', 16, starStroke, '<path fill="currentColor" d="' + star + '"/>'),
  symbol('meterSVG', 18, 1.5, meter),
  'const navIconSize=' + navSize,
  'var navIcons=[...]string' + array(navIcons),
  'var rim=[...][2]float64' + array(rim),
  'var offsets=[...]float64' + array(profiles.map(([v]) => v)),
  'var contours=[...][38]float64' + array(points),
  'var regions=map[string]mapLocation{'
];
for (const [, k, iso, lon, lat] of geo.matchAll(/([A-Z]{2}): \{ iso: '(\w+)', lon: ([-.\d]+), lat: ([-.\d]+)/g)) {
  data.push('"' + k + '":{"' + iso + '",' + lon + ',' + lat + '},');
}
data.push('}', 'var cities=map[string]mapLocation{');
for (const [, k, lon, lat, code] of geo.matchAll(/([A-Z]{3}): \{ lon: ([-.\d]+), lat: ([-.\d]+), code: '(\w+)'/g)) {
  data.push('"' + k + '":{"' + code + '",' + lon + ',' + lat + '},');
}
data.push('}', 'var cityHints=[][2]string{');
for (const [, pattern, city] of geo.matchAll(/pattern: \/(.*?)\/i, colo: '(\w+)'/g)) {
  data.push(array(['(?i)' + pattern, city]) + ',');
}
data.push('}');
// The desktop flight is affine in the endpoints. Sample the original
// function on a unit horizontal segment and apply the actual anchors in Go.
for (const expanding of [true, false]) {
  const name = expanding ? 'expandingFlight' : 'compactFlight';
  const keyframes = flight({ x: 0, y: 0 }, { x: 1, y: 0 }, expanding);
  data.push('var ' + name + '=[...]pose{');
  for (const { transform } of keyframes) {
    const match = transform.match(
      /^translate3d\(([^,]+)px,([^,]+)px,0\) rotate\(([^)]+)deg\) scale\(([^,]+),([^)]+)\)$/
    );
    assert(match, transform);
    const [u, arc, angle, sx, sy] = match.slice(1).map(Number);
    assert([u, arc, angle, sx, sy].every(Number.isFinite), name);
    data.push(array([u, arc, sx, sy, angle]) + ',');
  }
  assert(keyframes.length >= 2, name);
  data.push('}');
}
const rate = read('hooks/useThroughput.ts');
const overview = read('components/HomeNetworkOverview.tsx');
const chart = overview.match(/const NICE_STEPS\s*=\s*(\[[^\]]+\])/);
const steps = JSON.parse(chart[1]);
assert(steps.length && steps.every((v, i) => v > 0 && (!i || v > steps[i - 1])));
data.push('var chartSteps=[...]float64' + array(steps));
const motion = read('desktop/modeMotion.ts');
const gather = motion.slice(motion.indexOf('const gather ='), motion.indexOf('const fly ='));
const fly = motion.slice(motion.indexOf('const fly ='));
function literal(src, expr) {
  const m = src.match(expr);
  assert(m, String(expr));
  const n = Number(m[1].replaceAll('_', ''));
  assert(n > 0, String(expr));
  return n;
}
const settle = fly.match(/const duration\s*=\s*expanding\s*\?\s*(\d+)\s*:\s*(\d+)/);
const props = {
  easyPitch: literal(picker, /const pitch = (\d+)/),
  easyVisible: literal(picker, /const visible = (\d+)/),
  easyOverscan: literal(picker, /const overscan = (\d+)/),
  easyAnchorRow: literal(picker, /initialIndex - (\d+)/),
  easyGuardMS: literal(picker, /performance\.now\(\) - opened\.current < (\d+)/),
  easyGuardOffset: literal(picker, /r\.bottom - (\d+)/),
  easyGuardRadius: literal(picker, /r\.bottom - \d+\)\) < (\d+)/),
  previewIntervalMS: literal(links, /setTimeout\(poll, preview \? (\d+)/),
  previewTimeoutMS: literal(links, /const intervalMs = (\d+)/) * literal(links, /const maxGapMs = intervalMs \* (\d+)/),
  rateWindowMS: literal(rate, /RATE_WINDOW_MS\s*=\s*([\d_]+)/),
  rateGapMS: literal(rate, /RATE_GAP_MS\s*=\s*([\d_]+)/),
  rateClockSkewMS: literal(rate, /RATE_CLOCK_SKEW_MS\s*=\s*([\d_]+)/),
  chartWidth: literal(overview, /const WIDTH\s*=\s*(\d+)/),
  chartHeight: literal(overview, /const HEIGHT\s*=\s*(\d+)/),
  chartPadding: literal(overview, /const PAD\s*=\s*(\d+)/),
  railHoldMS: literal(read('desktop/scrollbar.ts'), /classList\.remove\('visible'\),\s*(\d+)/),
  gatherMS: literal(gather, /const duration\s*=\s*(\d+)/),
  flightMS: literal(fly, /const travel\s*=\s*(\d+)/),
  expandSettleMS: Number(settle[1]),
  compactSettleMS: Number(settle[2]),
  revealDelayMS: literal(fly, /delay:\s*Math\.round\((\d+)\s*\*/),
  revealMS: literal(fly, /(\d+)\s*-\s*delay,\s*reveal/),
  openingMS: literal(fly, /play\(shell,\s*opening,\s*(\d+),/)
};
props.contactMS = props.flightMS - literal(fly, /const contact\s*=\s*travel\s*-\s*(\d+)/);
props.openingStartMS = props.flightMS - literal(fly, /const reveal\s*=\s*travel\s*-\s*(\d+)/);
assert(props.contactMS > 0 && props.openingStartMS > 0 && props.revealMS > props.revealDelayMS);
for (const [key, value] of Object.entries(props)) data.push('const ' + key + '=' + value);
function emit(target, bytes) {
  if (process.argv.includes('--check'))
    assert(
      readFileSync(target).equals(Buffer.from(bytes)),
      target + ' 与原版资源不一致，请运行 node native/mygo/product/native-vectors.mjs'
    );
  else writeFileSync(target, bytes);
}
emit('native_vectors.go', execFileSync('gofmt', { input: data.join('\n') }));
const icon = readFileSync(path('assets/youyu-icon.png'));
for (const [name, side] of [
  ['logo', 292],
  ['caption', 46]
]) {
  emit(
    `assets/native-${name}.png`,
    execFileSync('go', ['run', 'product/_mygo/marks.go', String(side)], { input: icon })
  );
}
const land = [
  ...read('components/worldLand.ts')
    .split('LAND_PATH =')[1]
    .matchAll(/'([^']+)'/g)
]
  .map((m) => m[1])
  .join('');
assert(land.length > 14000 && /^[Mlhvz0-9 -]+$/.test(land));
// Normalize sixteenths before rasterization to avoid a 10240×4480 mask.
emit(
  'assets/native-land.txt',
  land.replace(/-?\d+/g, (n) => String(Number(n) / 16))
);
