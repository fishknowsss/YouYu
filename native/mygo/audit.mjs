import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { existsSync, globSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { resolve, sep } from 'node:path';
import ts from 'typescript';

const root = fileURLToPath(new URL('../../', import.meta.url));
const manifest = JSON.parse(readFileSync(resolve(root, 'docs/mygo-parity.json'), 'utf8'));
const drift = execFileSync(
  'git',
  [
    'diff',
    '--name-only',
    manifest.baselineCommit,
    '--',
    'src',
    'build',
    'AGENTS.md',
    'docs/release-packaging.md',
    'package.json',
    'cloudflare/youyu-traffic/src'
  ],
  { cwd: root, encoding: 'utf8' }
).trim();
const driftPaths = drift ? drift.split('\n').filter(Boolean) : [];
const packageDrift = driftPaths.includes('package.json');
const nonPackageDrift = driftPaths.filter((path) => path !== 'package.json');
assert.equal(
  nonPackageDrift.length,
  0,
  `Review the updated Windows behavior and refresh the baseline inventory:\n${nonPackageDrift.join('\n')}`
);
if (packageDrift) {
  const before = JSON.parse(execFileSync('git', ['show', `${manifest.baselineCommit}:package.json`], { cwd: root, encoding: 'utf8' }));
  const after = JSON.parse(readFileSync(resolve(root, 'package.json'), 'utf8'));
  const allowedMacScripts = [
    'mac',
    'dev:mac',
    'test:mac',
    'test:mac:all',
    'dist:mac',
    'dist:mac:release',
    'verify:mac:release',
    'test:mac:product',
    'test:mac:update',
    'test:mac:recovery',
    'test:mac:suite'
  ];
  for (const name of allowedMacScripts) {
    delete before.scripts?.[name];
    delete after.scripts?.[name];
  }
  assert.deepEqual(after, before, 'Only the approved macOS experiment scripts may change package.json');
}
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
assert.deepEqual(classified.toSorted(), apiMethods('YouYuApi'), 'Update the feature inventory for API changes');
for (const [name, methods] of Object.entries(manifest.windowApis)) {
  assert.deepEqual(methods.toSorted(), apiMethods(name), `Update the ${name} inventory`);
}
const files = manifest.areas.flatMap((area) => area.sources);
assert.equal(new Set(files).size, files.length, 'A main source has multiple owners');
assert.deepEqual(files.toSorted(), globSync('src/main/**/*.ts', { cwd: root }).map((path) => path.split(sep).join('/')).sort(), 'Classify new main modules');
for (const area of manifest.areas) {
  for (const path of [...area.sources, ...area.tests]) assert(existsSync(resolve(root, path)), `Missing ${path}`);
  assert(area.requirements.length > 0, `Missing behavior contract: ${area.id}`);
}
console.log(
  `Parity inventory: ${manifest.areas.length} areas, ${files.length} main sources, ${classified.length} main API members; notice and pet APIs covered.`
);
console.log('Inventory coverage only; implementation and platform acceptance remain separately tracked.');
