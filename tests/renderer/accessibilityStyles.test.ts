import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import postcss from 'postcss';
import { describe, expect, it } from 'vitest';

const tokensSource = readFileSync(new URL('../../src/renderer/styles/tokens.css', import.meta.url), 'utf8');
const materialSource = readFileSync(new URL('../../src/renderer/desktop/material.css', import.meta.url), 'utf8');
const shellCssSource = readFileSync(new URL('../../src/renderer/desktop/shell.css', import.meta.url), 'utf8');
const darkCssSource = readFileSync(new URL('../../src/renderer/desktop/dark.css', import.meta.url), 'utf8');
const testCssSource = readFileSync(new URL('../../src/renderer/styles/test.css', import.meta.url), 'utf8');
const rendererDir = fileURLToPath(new URL('../../src/renderer', import.meta.url));
const demoMacCssPath = fileURLToPath(new URL('../../site/demo-mac.css', import.meta.url));

const baseTokens = parseBlockTokens(tokensSource, (selector) => selector.trim() === ':root');
const lightDesktopTokens = {
  ...baseTokens,
  ...parseBlockTokens(
    materialSource,
    (selector) => selector.includes('youyu-desktop') && !selector.includes("data-theme='dark'")
  )
};
const darkDesktopTokens = {
  ...lightDesktopTokens,
  ...parseBlockTokens(
    materialSource,
    (selector) => selector.includes("data-theme='dark'") && selector.includes('youyu-desktop')
  )
};

function token(map: Record<string, string>, name: string): string {
  const raw = map[name];
  if (!raw) throw new Error(`Missing color token: ${name}`);
  const expanded = expandHex(raw);
  if (!expanded) throw new Error(`Expected hex color for ${name}, got: ${raw}`);
  return expanded;
}

describe('renderer accessibility styles', () => {
  it.each([
    ['base: accent text on soft accent', token(baseTokens, '--accent'), token(baseTokens, '--accent-soft')],
    ['base: accent text on surface', token(baseTokens, '--accent'), token(baseTokens, '--surface')],
    ['base: focus ring on surface', token(baseTokens, '--accent-strong'), token(baseTokens, '--surface')],
    ['base: success text on success pill', token(baseTokens, '--success'), '#e3f4ee'],
    ['base: warning text on warning surface', token(baseTokens, '--warning'), '#fffaf0'],
    ['base: white text on warning action', '#ffffff', token(baseTokens, '--warning')],
    ['base: danger text on danger pill', token(baseTokens, '--danger'), '#ffe7f0'],
    ['base: danger text on danger surface', token(baseTokens, '--danger'), token(baseTokens, '--danger-soft')],
    ['base: secondary text on raised surface', token(baseTokens, '--ink-soft'), token(baseTokens, '--surface-raised')],
    ['base: muted text on white', token(baseTokens, '--muted'), '#ffffff']
  ])('%s meets WCAG AA text contrast', (_name, foreground, background) => {
    expect(contrastRatio(foreground, background)).toBeGreaterThanOrEqual(4.5);
  });

  it.each([
    ['light desktop: ink on panel', token(lightDesktopTokens, '--ink'), token(lightDesktopTokens, '--panel')],
    [
      'light desktop: ink-soft on surface-raised',
      token(lightDesktopTokens, '--ink-soft'),
      token(lightDesktopTokens, '--surface-raised')
    ],
    ['light desktop: muted on panel', token(lightDesktopTokens, '--muted'), token(lightDesktopTokens, '--panel')],
    ['light desktop: muted on surface', token(lightDesktopTokens, '--muted'), token(lightDesktopTokens, '--surface')],
    [
      'light desktop: muted on surface-raised',
      token(lightDesktopTokens, '--muted'),
      token(lightDesktopTokens, '--surface-raised')
    ],
    [
      'light desktop: muted on track',
      token(lightDesktopTokens, '--muted'),
      token(lightDesktopTokens, '--mac-track-bg')
    ],
    [
      'light desktop: accent on accent-soft',
      token(lightDesktopTokens, '--accent'),
      token(lightDesktopTokens, '--accent-soft')
    ],
    [
      'light desktop: accent-strong on surface',
      token(lightDesktopTokens, '--accent-strong'),
      token(lightDesktopTokens, '--surface')
    ],
    ['light desktop: success on running pill', token(lightDesktopTokens, '--success'), '#e8f6ef'],
    ['light desktop: danger on failed pill', token(lightDesktopTokens, '--danger'), '#fdeef3'],
    ['light desktop: white on segment pill', '#ffffff', token(lightDesktopTokens, '--mac-segment-glass')],
    [
      'light desktop: idle status on compact surface',
      token(lightDesktopTokens, '--mac-idle-status'),
      token(lightDesktopTokens, '--mac-compact-background')
    ],
    [
      'light desktop: tint button text',
      token(lightDesktopTokens, '--mac-tint-btn-color'),
      token(lightDesktopTokens, '--mac-tint-btn-bg')
    ],
    [
      'light desktop: danger button text',
      token(lightDesktopTokens, '--mac-danger-btn-color'),
      token(lightDesktopTokens, '--mac-danger-btn-bg')
    ]
  ])('%s meets WCAG AA text contrast', (_name, foreground, background) => {
    expect(contrastRatio(foreground, background)).toBeGreaterThanOrEqual(4.5);
  });

  it.each([
    ['dark desktop: ink on panel', token(darkDesktopTokens, '--ink'), token(darkDesktopTokens, '--panel')],
    ['dark desktop: ink on surface', token(darkDesktopTokens, '--ink'), token(darkDesktopTokens, '--surface')],
    [
      'dark desktop: ink-soft on surface-raised',
      token(darkDesktopTokens, '--ink-soft'),
      token(darkDesktopTokens, '--surface-raised')
    ],
    ['dark desktop: muted on surface', token(darkDesktopTokens, '--muted'), token(darkDesktopTokens, '--surface')],
    [
      'dark desktop: muted on surface-raised',
      token(darkDesktopTokens, '--muted'),
      token(darkDesktopTokens, '--surface-raised')
    ],
    ['dark desktop: muted on panel', token(darkDesktopTokens, '--muted'), token(darkDesktopTokens, '--panel')],
    ['dark desktop: muted on track', token(darkDesktopTokens, '--muted'), token(darkDesktopTokens, '--mac-track-bg')],
    [
      'dark desktop: muted on accent-soft',
      token(darkDesktopTokens, '--muted'),
      token(darkDesktopTokens, '--accent-soft')
    ],
    [
      'dark desktop: idle status on compact surface',
      token(darkDesktopTokens, '--mac-idle-status'),
      token(darkDesktopTokens, '--mac-compact-background')
    ],
    [
      'dark desktop: accent-strong on panel',
      token(darkDesktopTokens, '--accent-strong'),
      token(darkDesktopTokens, '--panel')
    ],
    [
      'dark desktop: accent-strong on accent-soft',
      token(darkDesktopTokens, '--accent-strong'),
      token(darkDesktopTokens, '--accent-soft')
    ],
    ['dark desktop: success on running badge', token(darkDesktopTokens, '--success'), '#1f3b30'],
    ['dark desktop: success on test available pill', token(darkDesktopTokens, '--success'), '#244638'],
    ['dark desktop: warning on panel', token(darkDesktopTokens, '--warning'), token(darkDesktopTokens, '--panel')],
    [
      'dark desktop: danger on danger-soft',
      token(darkDesktopTokens, '--danger'),
      token(darkDesktopTokens, '--danger-soft')
    ],
    ['dark desktop: white on segment pill', '#ffffff', token(darkDesktopTokens, '--mac-segment-glass')],
    [
      'dark desktop: tint button text',
      token(darkDesktopTokens, '--mac-tint-btn-color'),
      token(darkDesktopTokens, '--mac-tint-btn-bg')
    ],
    [
      'dark desktop: danger button text',
      token(darkDesktopTokens, '--mac-danger-btn-color'),
      token(darkDesktopTokens, '--mac-danger-btn-bg')
    ]
  ])('%s meets WCAG AA text contrast', (_name, foreground, background) => {
    expect(contrastRatio(foreground, background)).toBeGreaterThanOrEqual(4.5);
  });

  it('keeps .route-test-row .is-empty readable at WCAG AA contrast in both light and dark desktop themes', () => {
    const root = postcss.parse(testCssSource);
    let emptyColor: string | undefined;
    let emptyOpacity = 1;
    root.walkRules((rule) => {
      if (rule.selector.trim() === '.route-test-row .is-empty') {
        rule.walkDecls((decl) => {
          const prop = decl.prop.toLowerCase();
          if (prop === 'color') emptyColor = decl.value.trim();
          if (prop === 'opacity') emptyOpacity = Number(decl.value.trim());
        });
      }
    });
    expect(emptyColor).toBe('var(--muted)');

    const lightEffective = blendOver(
      token(lightDesktopTokens, '--muted'),
      token(lightDesktopTokens, '--panel'),
      emptyOpacity
    );
    const darkEffective = blendOver(
      token(darkDesktopTokens, '--muted'),
      token(darkDesktopTokens, '--panel'),
      emptyOpacity
    );
    expect(contrastRatio(lightEffective, token(lightDesktopTokens, '--panel'))).toBeGreaterThanOrEqual(4.5);
    expect(contrastRatio(darkEffective, token(darkDesktopTokens, '--panel'))).toBeGreaterThanOrEqual(4.5);
  });

  it('keeps desktop .test-retry borderless and icon-only with subdued >= 3:1 contrast in light and dark themes', () => {
    const shellRoot = postcss.parse(shellCssSource);
    const desktopRetryDecls = new Map<string, string>();
    shellRoot.walkRules((rule) => {
      if (rule.selector.trim() === '.youyu-desktop .test-retry') {
        rule.walkDecls((decl) => {
          desktopRetryDecls.set(decl.prop.toLowerCase(), decl.value.trim());
        });
      }
    });
    expect(desktopRetryDecls.get('border')).toBe('0');
    expect(desktopRetryDecls.get('background')).toBe('transparent');
    expect(desktopRetryDecls.get('box-shadow')).toBe('none');

    const darkRoot = postcss.parse(darkCssSource);
    let darkRetryColor: string | undefined;
    darkRoot.walkRules((rule) => {
      if (rule.selector.trim() === ":where([data-theme='dark']).youyu-desktop .test-retry") {
        rule.walkDecls((decl) => {
          if (decl.prop.toLowerCase() === 'color') darkRetryColor = decl.value.trim();
        });
      }
    });
    expect(darkRetryColor).toContain('oklab');

    const lightSoftIcon = blendOver(token(lightDesktopTokens, '--muted'), token(lightDesktopTokens, '--panel'), 0.74);
    const darkSoftIcon = blendOver(token(darkDesktopTokens, '--muted'), token(darkDesktopTokens, '--panel'), 0.72);
    expect(contrastRatio(lightSoftIcon, token(lightDesktopTokens, '--panel'))).toBeGreaterThanOrEqual(3);
    expect(contrastRatio(darkSoftIcon, token(darkDesktopTokens, '--panel'))).toBeGreaterThanOrEqual(3);
  });

  it.each([
    ['base: scrollbar thumb on panel', token(baseTokens, '--scrollbar-thumb'), token(baseTokens, '--panel')],
    ['base: scrollbar thumb on surface', token(baseTokens, '--scrollbar-thumb'), token(baseTokens, '--surface')],
    [
      'light desktop: scrollbar thumb on panel',
      token(lightDesktopTokens, '--scrollbar-thumb'),
      token(lightDesktopTokens, '--panel')
    ],
    [
      'light desktop: scrollbar thumb on surface',
      token(lightDesktopTokens, '--scrollbar-thumb'),
      token(lightDesktopTokens, '--surface')
    ],
    [
      'dark desktop: scrollbar thumb on panel',
      token(darkDesktopTokens, '--scrollbar-thumb'),
      token(darkDesktopTokens, '--panel')
    ],
    [
      'dark desktop: scrollbar thumb on surface',
      token(darkDesktopTokens, '--scrollbar-thumb'),
      token(darkDesktopTokens, '--surface')
    ]
  ])('%s meets WCAG 1.4.11 non-text contrast (>= 3:1)', (_name, foreground, background) => {
    expect(contrastRatio(foreground, background)).toBeGreaterThanOrEqual(3);
  });

  it('defines concentric radius ladder and DPI-tiered hairline tokens', () => {
    expect(baseTokens['--radius-panel']).toBe('16px');
    expect(baseTokens['--radius-card']).toBe('12px');
    expect(baseTokens['--radius-control']).toBe('8px');
    expect(baseTokens['--radius-pill']).toBe('6px');
    expect(baseTokens['--radius-full']).toBe('999px');
    expect(baseTokens['--ease-spring']).toBe('cubic-bezier(0.22, 1, 0.36, 1)');

    expect(lightDesktopTokens['--mac-panel-radius']).toBe('var(--radius-panel)');
    expect(lightDesktopTokens['--mac-control-radius']).toBe('var(--radius-control)');
    expect(lightDesktopTokens['--mac-inner-radius']).toBe('var(--radius-pill)');

    for (const hairlineToken of ['--mac-rim', '--mac-inner-stroke', '--mac-floating-rim']) {
      expect(lightDesktopTokens[hairlineToken]).not.toContain('0.5px');
      expect(darkDesktopTokens[hairlineToken]).not.toContain('0.5px');
    }
    expect(materialSource).toMatch(/@media\s*\(min-resolution:\s*1\.5dppx\)/);
  });

  it('forbids single-side thick decorative accent stripes, purple focus halos, hard currentColor outlines, and purple-white button gradients', () => {
    const cssFiles = [...collectCssFiles(rendererDir), demoMacCssPath];
    expect(cssFiles.length).toBeGreaterThan(0);
    const violations: string[] = [];

    for (const filePath of cssFiles) {
      const source = readFileSync(filePath, 'utf8');
      const root = postcss.parse(source);
      root.walkRules((rule) => {
        const selector = rule.selector;
        const decls = new Map<string, string>();
        rule.walkDecls((decl) => {
          decls.set(decl.prop.toLowerCase(), decl.value.trim());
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
          if (shadow && /inset\s+[2-9]\d*px\s+0|inset\s+0\s+[2-9]\d*px/i.test(shadow)) {
            violations.push(`${filePath}: ${selector} has fake inset stripe shadow: ${shadow}`);
          }
        }

        if (selector.includes(':focus-visible')) {
          const shadow = decls.get('box-shadow');
          if (shadow && shadow !== 'none' && !/^inset\s+0\s+0\s+0\s+\d+px\s+var\(--surface\)$/i.test(shadow)) {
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
        const value = tokens[tokenName] ?? '';
        if (/gradient\(/i.test(value)) {
          violations.push(`material.css (${themeName}): ${tokenName} must use a solid surface, got ${value}`);
        }
      }
    }

    expect(violations).toEqual([]);
  });

  it('forbids combining incompatible vendor pseudo-elements in the same selector list', () => {
    const cssFiles = [...collectCssFiles(rendererDir), demoMacCssPath];
    expect(cssFiles.length).toBeGreaterThan(0);
    const violations: string[] = [];

    for (const filePath of cssFiles) {
      const source = readFileSync(filePath, 'utf8');
      const root = postcss.parse(source);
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

function parseBlockTokens(source: string, matchSelector: (selector: string) => boolean): Record<string, string> {
  const tokens: Record<string, string> = {};
  const root = postcss.parse(source);
  root.walkRules((rule) => {
    if (rule.parent?.type === 'atrule') return;
    if (!matchSelector(rule.selector)) return;
    rule.walkDecls((decl) => {
      if (decl.prop.startsWith('--')) tokens[decl.prop] = decl.value.trim();
    });
  });
  return tokens;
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
  const match = /^(\d+(?:\.\d+)?)px\b/i.exec(value);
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

function blendOver(foreground: string, background: string, alpha: number): string {
  const [fr, fg, fb] = hexToRgb(foreground);
  const [br, bg, bb] = hexToRgb(background);
  const clamp = (n: number) => Math.max(0, Math.min(255, Math.round(n)));
  const r = clamp(fr * alpha + br * (1 - alpha));
  const g = clamp(fg * alpha + bg * (1 - alpha));
  const b = clamp(fb * alpha + bb * (1 - alpha));
  return `#${[r, g, b].map((c) => c.toString(16).padStart(2, '0')).join('')}`;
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
