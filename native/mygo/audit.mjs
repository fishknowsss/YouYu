import assert from 'node:assert/strict';
import { existsSync, globSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { resolve, sep } from 'node:path';
import ts from 'typescript';

const root = fileURLToPath(new URL('../../', import.meta.url));
const manifest = JSON.parse(readFileSync(resolve(root, 'native/mygo/testdata/acceptance.json'), 'utf8'));
const ipc = resolve(root, 'src/shared/ipc.ts');
const program = ts.createProgram([ipc], { noEmit: true, skipLibCheck: true });
const checker = program.getTypeChecker();
const source = program.getSourceFile(ipc);
const apiMethods = (name) => {
  const alias = source.statements.find((node) => ts.isTypeAliasDeclaration(node) && node.name.text === name);
  assert(alias, `Missing API ${name}`);
  return checker
    .getTypeAtLocation(alias)
    .getProperties()
    .map((symbol) => symbol.name)
    .sort();
};
const classified = manifest.areas.flatMap((area) => area.methods);
assert.equal(new Set(classified).size, classified.length, 'An API method has multiple owners');
assert.deepEqual(
  classified.toSorted(),
  [...apiMethods('YouYuApi'), ...apiMethods('DesktopPetApi')].sort(),
  'Update the feature inventory for API changes'
);
for (const [name, methods] of Object.entries(manifest.windowApis)) {
  assert.deepEqual(methods.toSorted(), apiMethods(name), `Update the ${name} inventory`);
}
const files = manifest.areas.flatMap((area) => area.sources);
assert.equal(new Set(files).size, files.length, 'A main source has multiple owners');
const native = resolve(root, 'native/mygo');
const modules = globSync(['*.go', 'internal/**/*.go', 'cmd/**/*.go'], { cwd: native })
  .filter((name) => !name.endsWith('_test.go'))
  .map((path) => path.split(sep).join('/'))
  .sort();
assert.deepEqual(files.toSorted(), modules, 'Classify new Go modules in the desktop acceptance inventory');
assert.equal(new Set(manifest.areas.map((a) => a.id)).size, manifest.areas.length);
assert(manifest.areas.length >= 25);
for (const area of manifest.areas) {
  const paths = [...area.sources, ...(area.also ?? [])];
  assert(paths.length > 0 && area.requirements.length > 0, 'Missing behavior contract: ' + area.id);
  for (const path of paths) assert(existsSync(resolve(native, path)), 'Missing ' + path);
}
console.log(
  'Desktop inventory: %d areas, %d Go files, %d API members. Native acceptance tracked separately in LOG.md.',
  manifest.areas.length,
  modules.length,
  classified.length
);
