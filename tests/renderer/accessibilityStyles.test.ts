// @vitest-environment jsdom
import { readdirSync, readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import postcss from 'postcss';
import { describe, expect, it } from 'vitest';

const rendererDir = resolve('src/renderer');
const sheets = new Map(
  [...collectCssFiles(rendererDir), resolve('site/demo-mac.css')].map((file) => [
    file,
    postcss.parse(readFileSync(file, 'utf8'))
  ])
);
const sheet = (name: string) => sheets.get(join(rendererDir, name + '.css'))!;
const style = document.createElement('style');
style.textContent = ['styles/tokens', 'styles/test', 'desktop/material', 'desktop/shell', 'desktop/dark']
  .map((name) => sheet(name).toString())
  .join('\n');
document.head.append(style);
document.body.innerHTML = `<section class="test-panel"><div class="route-test-row">
<span class="test-ip is-empty">-</span><span class="test-region is-empty">-</span>
<span class="test-number is-empty">-</span><span class="test-chain is-empty">-</span>
<span class="test-retry-cell"><button class="test-retry test-retry-icon"><svg stroke="currentColor"></svg></button></span>
</div></section>`;

type Tokens = Record<string, string>;
function theme(mode: 'base' | 'light' | 'dark') {
  const root = document.documentElement;
  root.classList.toggle('youyu-desktop', mode !== 'base');
  root.dataset.theme = mode === 'dark' ? 'dark' : 'light';
  const styles = getComputedStyle(document.querySelector('.test-panel')!);
  return Object.fromEntries(
    [...Array.from(getComputedStyle(root)), ...Array.from(styles)]
      .filter((name) => name.startsWith('--'))
      .map((name) => [name, styles.getPropertyValue(name).trim()])
  );
}

const baseTokens = theme('base');
const lightDesktopTokens = theme('light');
const darkDesktopTokens = theme('dark');

function token(map: Tokens, name: string) {
  const raw = map[name];
  if (!raw) throw new Error('Missing token: ' + name);
  return raw;
}

function resolveVars(value: string, tokens: Tokens) {
  return value.replace(/var\((--[\w-]+)\)/g, (_, key) => token(tokens, key));
}

function color(tokens: Tokens, value: string) {
  const resolved = value.startsWith('--') ? resolveVars(token(tokens, value), tokens) : value;
  const hex = expandHex(resolved);
  if (!hex) throw new Error('Invalid color: ' + resolved);
  return hex;
}

// jsdom resolves the cascade but retains custom property references. Ask its
// CSS engine for the sRGB result of the actual mix and opacity on the panel.
function foreground(element: Element, tokens: Tokens) {
  const computed = getComputedStyle(element);
  const probe = document.createElement('span');
  const ink = resolveVars(computed.color, tokens);
  probe.style.color = `color-mix(in srgb, ${ink} ${Number(computed.opacity) * 100}%, ${tokens['--panel']})`;
  document.body.append(probe);
  const result = getComputedStyle(probe).color;
  probe.remove();
  const channels = result.match(/^color\(srgb ([\d.]+) ([\d.]+) ([\d.]+)\)$/);
  if (!channels) throw new Error('Cannot resolve ' + ink + ' as sRGB: ' + result);
  return (
    '#' +
    channels
      .slice(1)
      .map((n) =>
        Math.round(Number(n) * 255)
          .toString(16)
          .padStart(2, '0')
      )
      .join('')
  );
}

function checkContrast(name: string, tokens: Tokens, pairs: string[][]) {
  describe(name, () => {
    it.each(pairs)('%s text on %s meets WCAG AA', (ink, bg) => {
      expect(contrastRatio(color(tokens, ink), color(tokens, bg))).toBeGreaterThanOrEqual(4.5);
    });
    it.each(['--panel', '--surface'])('scrollbar on %s has non-text contrast', (bg) => {
      expect(contrastRatio(color(tokens, '--scrollbar-thumb'), color(tokens, bg))).toBeGreaterThanOrEqual(3);
    });
  });
}

const desktopPairs = [
  ['--ink', '--panel'],
  ['--ink-soft', '--surface-raised'],
  ['--muted', '--panel'],
  ['--muted', '--surface'],
  ['--muted', '--surface-raised'],
  ['--muted', '--mac-track-bg'],
  ['--mac-idle-status', '--mac-compact-background'],
  ['--success', '--status-ok-bg'],
  ['#ffffff', '--mac-segment-glass'],
  ['--mac-tint-btn-color', '--mac-tint-btn-bg'],
  ['--mac-danger-btn-color', '--mac-danger-btn-bg']
];
describe('renderer accessibility styles', () => {
  checkContrast('base', baseTokens, [
    ['--accent', '--accent-soft'],
    ['--accent', '--surface'],
    ['--accent-strong', '--surface'],
    ['--success', '--pill-ok-bg'],
    ['--warning', '#fffaf0'],
    ['#ffffff', '--warning'],
    ['--danger', '--pill-err-bg'],
    ['--danger', '--danger-soft'],
    ['--ink-soft', '--surface-raised'],
    ['--muted', '#ffffff']
  ]);
  checkContrast('light desktop', lightDesktopTokens, [
    ...desktopPairs,
    ['--accent', '--accent-soft'],
    ['--accent-strong', '--surface'],
    ['--danger', '--status-err-bg']
  ]);
  checkContrast('dark desktop', darkDesktopTokens, [
    ...desktopPairs,
    ['--ink', '--surface'],
    ['--muted', '--accent-soft'],
    ['--accent-strong', '--panel'],
    ['--accent-strong', '--accent-soft'],
    ['--success', '--pill-ok-bg'],
    ['--warning', '--panel'],
    ['--danger', '--danger-soft']
  ]);

  it.each(['light', 'dark'] as const)('keeps empty cells readable and the retry icon unboxed in %s mode', (mode) => {
    const tokens = theme(mode);
    const panel = color(tokens, '--panel');
    const row = document.querySelector('.route-test-row')!;
    for (const cell of row.querySelectorAll('.is-empty')) {
      expect(contrastRatio(foreground(cell, tokens), panel), cell.className).toBeGreaterThanOrEqual(4.5);
    }
    const button = row.querySelector('button')!;
    const retry = getComputedStyle(button);
    expect(contrastRatio(foreground(button, tokens), panel)).toBeGreaterThanOrEqual(3);
    for (const side of ['top', 'right', 'bottom', 'left']) {
      const width = retry.getPropertyValue('border-' + side + '-width');
      const border = retry.getPropertyValue('border-' + side + '-style');
      expect(parseFloat(width) === 0 || border === 'none' || border === 'hidden').toBe(true);
    }
    expect(retry.backgroundColor).toBe('rgba(0, 0, 0, 0)');
    expect(retry.backgroundImage).toBe('none');
    expect(retry.boxShadow || 'none').toBe('none');
  });

  it('preserves the nested radius order and compact controls across themes', () => {
    for (const tokens of [lightDesktopTokens, darkDesktopTokens]) {
      const size = (name: string) => parseFloat(resolveVars(token(tokens, name), tokens));
      const steps = ['--radius-full', '--radius-panel', '--radius-card', '--radius-control', '--radius-pill'].map(size);
      expect(steps.at(-1)).toBeGreaterThan(0);
      for (let i = 1; i < steps.length; i++) expect(steps[i]).toBeLessThan(steps[i - 1]);
      expect(['--mac-panel-radius', '--mac-control-radius', '--mac-inner-radius'].map(size)).toEqual([
        steps[1],
        steps[3],
        steps[4]
      ]);
    }
    const curve = token(baseTokens, '--ease-spring').match(/^cubic-bezier\(([^)]+)\)$/);
    const times = curve?.[1].split(',').map(Number) ?? [];
    expect(times).toHaveLength(4);
    for (const x of [times[0], times[2]]) expect(x >= 0 && x <= 1).toBe(true);
    expect(times[1]).toBeGreaterThan(times[0]);
    expect(times[3]).toBeGreaterThan(times[2]);
  });

  it('keeps one physical pixel hairlines at 1x and 2x in both desktop themes', () => {
    const high = document.createElement('style');
    sheet('desktop/material').walkAtRules('media', (rule) => {
      const dppx = Number(rule.params.match(/min-resolution:\s*([.\d]+)dppx/)?.[1]);
      if (rule.nodes && dppx > 1 && dppx <= 1.5) high.textContent += rule.nodes.map((n) => n.toString()).join('\n');
    });
    const widths = (tokens: Tokens, name: string) =>
      Array.from(token(tokens, name).matchAll(/([.\d]+)px/g), (m) => Number(m[1]));
    document.head.append(high);
    try {
      for (const mode of ['light', 'dark'] as const) {
        const regular = mode === 'light' ? lightDesktopTokens : darkDesktopTokens;
        const retina = theme(mode);
        for (const name of ['--mac-rim', '--mac-inner-stroke', '--mac-floating-rim']) {
          const normal = widths(regular, name);
          expect(normal.length).toBeGreaterThan(0);
          expect(normal.every((w) => w === 1)).toBe(true);
          expect(widths(retina, name).map((w) => 2 * w)).toEqual(normal);
        }
      }
    } finally {
      high.remove();
    }
  });

  it('forbids single-side thick decorative accent stripes, purple focus halos, hard currentColor outlines, and purple-white button gradients', () => {
    const violations: string[] = [];

    for (const [filePath, root] of sheets) {
      root.walkRules((rule) => {
        const selector = rule.selector;
        const decls = new Map<string, string>();
        rule.walkDecls((decl) => {
          const prop = decl.prop.toLowerCase().replace(/^(border-(?:left|right|top|bottom))-width$/, '$1');
          decls.set(prop, decl.value.trim());
        });

        const hasRadius = hasNonZeroBorderRadius(decls.get('border-radius'));
        if (hasRadius) {
          for (const side of ['border-left', 'border-right', 'border-top', 'border-bottom']) {
            const val = decls.get(side);
            if (val && parseLeadingPx(val) >= 2) {
              violations.push(`${filePath}: ${selector} has rounded single-side thick ${side}: ${val}`);
            }
          }
          const shadow = decls.get('box-shadow');
          if (shadow && postcss.list.comma(shadow).some(hasInsetStripe)) {
            violations.push(`${filePath}: ${selector} has fake inset stripe shadow: ${shadow}`);
          }
        }

        if (selector.includes(':focus-visible')) {
          const shadow = decls.get('box-shadow');
          if (shadow && shadow !== 'none' && !isInsetSurfaceOutline(shadow)) {
            violations.push(`${filePath}: ${selector} uses box-shadow focus halo: ${shadow}`);
          }
          const outline = decls.get('outline');
          if (outline && /currentColor/i.test(outline)) {
            violations.push(`${filePath}: ${selector} uses harsh currentColor focus outline: ${outline}`);
          }
        }
      });
    }

    for (const tokenName of [
      '--mac-panel-surface',
      '--mac-btn-bg',
      '--mac-btn-bg-hover',
      '--mac-nav-pill-bg',
      '--mac-tint-btn-bg',
      '--mac-active-node-bg'
    ]) {
      for (const [themeName, tokens] of [
        ['light', lightDesktopTokens],
        ['dark', darkDesktopTokens]
      ] as const) {
        const value = token(tokens, tokenName);
        if (/gradient\(/i.test(value)) {
          violations.push(`material.css (${themeName}): ${tokenName} must use a solid surface, got ${value}`);
        }
      }
    }

    expect(violations).toEqual([]);
  });

  it('forbids combining incompatible vendor pseudo-elements in the same selector list', () => {
    const violations: string[] = [];

    for (const [filePath, root] of sheets) {
      root.walkRules((rule) => {
        const vendors = new Set<string>();
        for (const match of rule.selector.matchAll(/::-(webkit|moz|ms)-/gi)) {
          vendors.add(match[1].toLowerCase());
        }
        if (vendors.size > 1) {
          violations.push(`${filePath}: ${rule.selector} mixes vendor pseudo-elements (${[...vendors].join(', ')})`);
        }
      });
    }

    expect(violations).toEqual([]);
  });
});

function hasInsetStripe(layer: string) {
  const parts = postcss.list.space(layer);
  if (!parts.includes('inset')) return false;
  const [x, y] = parts.filter((p) => /^-?(?:[\d.]+px|0)$/.test(p)).map(parseFloat);
  return (Math.abs(x) >= 2 && y === 0) || (Math.abs(y) >= 2 && x === 0);
}

function isInsetSurfaceOutline(shadow: string) {
  const match = shadow.match(/^inset\s+0(?:px)?\s+0(?:px)?\s+0(?:px)?\s+[\d.]+px\s+(.+)$/i);
  return (
    !!match &&
    [lightDesktopTokens, darkDesktopTokens].every((tokens) => resolveVars(match[1], tokens) === tokens['--surface'])
  );
}

function collectCssFiles(dir: string): string[] {
  const results: string[] = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) results.push(...collectCssFiles(full));
    else if (entry.isFile() && entry.name.endsWith('.css')) results.push(full);
  }
  return results;
}

function hasNonZeroBorderRadius(value: string | undefined): boolean {
  if (!value) return false;
  return value !== '0' && value !== '0px' && value !== 'none';
}

function parseLeadingPx(value: string): number {
  const match = /(?:^|\s)(\d+(?:\.\d+)?)px\b/i.exec(value);
  return match ? Number(match[1]) : 0;
}

function expandHex(value: string): string | undefined {
  if (/^#[0-9a-f]{6}$/i.test(value)) return value.toLowerCase();
  if (/^#[0-9a-f]{3}$/i.test(value)) {
    const [, r, g, b] = value;
    return `#${r}${r}${g}${g}${b}${b}`.toLowerCase();
  }
  return undefined;
}

function hexToRgb(color: string): [number, number, number] {
  return [
    Number.parseInt(color.slice(1, 3), 16),
    Number.parseInt(color.slice(3, 5), 16),
    Number.parseInt(color.slice(5, 7), 16)
  ];
}

function contrastRatio(foreground: string, background: string): number {
  const brighter = Math.max(relativeLuminance(foreground), relativeLuminance(background));
  const darker = Math.min(relativeLuminance(foreground), relativeLuminance(background));
  return (brighter + 0.05) / (darker + 0.05);
}

function relativeLuminance(color: string): number {
  const values = hexToRgb(color).map((channel) => channel / 255);
  const [red, green, blue] = values.map((value) =>
    value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4
  );
  return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
}
