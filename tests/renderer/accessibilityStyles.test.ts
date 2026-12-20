import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';

const tokensSource = readFileSync(new URL('../../src/renderer/styles/tokens.css', import.meta.url), 'utf8');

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
});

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
