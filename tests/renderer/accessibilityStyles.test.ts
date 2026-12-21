import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import postcss from 'postcss';
import { describe, expect, it } from 'vitest';

const tokensSource = readFileSync(new URL('../../src/renderer/styles/tokens.css', import.meta.url), 'utf8');
const rendererDir = fileURLToPath(new URL('../../src/renderer', import.meta.url));

const namedColors = {
  accent: readToken('--accent'),
  accentStrong: readToken('--accent-strong'),
  accentSoft: readToken('--accent-soft'),
  surface: readToken('--surface'),
  surfaceRaised: readToken('--surface-raised'),
  inkSoft: readToken('--ink-soft'),
  muted: readToken('--muted'),
  success: readToken('--success'),
  warning: readToken('--warning'),
  danger: readToken('--danger'),
  dangerSoft: readToken('--danger-soft')
};

describe('renderer accessibility styles', () => {
  it.each([
    ['accent text on soft accent', namedColors.accent, namedColors.accentSoft],
    ['accent text on surface', namedColors.accent, namedColors.surface],
    ['focus ring on surface', namedColors.accentStrong, namedColors.surface],
    ['success text on success pill', namedColors.success, '#e3f4ee'],
    ['warning text on warning surface', namedColors.warning, '#fffaf0'],
    ['white text on warning action', '#ffffff', namedColors.warning],
    ['danger text on danger pill', namedColors.danger, '#ffe7f0'],
    ['danger text on danger surface', namedColors.danger, namedColors.dangerSoft],
    ['secondary text on raised surface', namedColors.inkSoft, namedColors.surfaceRaised],
    ['muted text on white', namedColors.muted, '#ffffff']
  ])('%s meets WCAG AA text contrast', (_name, foreground, background) => {
    expect(contrastRatio(foreground, background)).toBeGreaterThanOrEqual(4.5);
  });

  it('forbids single-side thick decorative accent stripes on rounded containers and purple focus halos', () => {
    const cssFiles = collectCssFiles(rendererDir);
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
        }
      });
    }

    expect(violations).toEqual([]);
  });
});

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

function readToken(name: string): string {
  const value = tokensSource.match(new RegExp(`${name}:\\s*(#[0-9a-f]{6})`, 'i'))?.[1];
  if (!value) throw new Error(`Missing color token: ${name}`);
  return value;
}

function contrastRatio(foreground: string, background: string): number {
  const brighter = Math.max(relativeLuminance(foreground), relativeLuminance(background));
  const darker = Math.min(relativeLuminance(foreground), relativeLuminance(background));
  return (brighter + 0.05) / (darker + 0.05);
}

function relativeLuminance(color: string): number {
  const values = [1, 3, 5].map((offset) => Number.parseInt(color.slice(offset, offset + 2), 16) / 255);
  const [red, green, blue] = values.map((value) =>
    value <= 0.04045 ? value / 12.92 : ((value + 0.055) / 1.055) ** 2.4
  );
  return 0.2126 * red + 0.7152 * green + 0.0722 * blue;
}
