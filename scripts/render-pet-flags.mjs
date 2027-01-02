// Reuse the same vector artwork as the node list. Run with node --import tsx.
import { writeFile } from 'node:fs/promises';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { FlagIcon, FLAG_REGION_LABELS } from '../src/renderer/components/FlagIcon.tsx';

const artwork = {};
for (const code of Object.keys(FLAG_REGION_LABELS).sort()) {
  const svg = renderToStaticMarkup(createElement(FlagIcon, { code }));
  artwork[code] = svg
    .replace(/<svg [^>]*>/, '<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 18">')
    // Some flags use the same stroke width in their artwork.
    .replace(
      'stroke="var(--flag-rim, rgb(15 23 42 / 14%))" stroke-width="0.7"',
      'stroke="#161023" stroke-width="0.7" stroke-opacity="0.14"'
    );
}
await writeFile(
  new URL('../native/mygo/assets/node-flags.json', import.meta.url),
  JSON.stringify(artwork, null, 2) + '\n'
);
