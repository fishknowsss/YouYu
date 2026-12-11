import { readFile, writeFile } from 'node:fs/promises';
import sharp from 'sharp';

// Editable SVG is the source; MyGo's tray API accepts PNG and displays it at
// 18pt. Keep Retina and 3x alpha masks alongside an explicitly white SVG.
const asset = (name) => new URL(`./assets/${name}`, import.meta.url);
const source = await readFile(asset('menubar-template.svg'), 'utf8');
await writeFile(asset('menubar-white.svg'), source.replace('color="#000"', 'color="#fff"'));
for (const size of [36, 54]) {
  await sharp(Buffer.from(source)).resize(size, size).png().toFile(asset(`menubar-template-${size}.png`).pathname);
}
