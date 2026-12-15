import assert from 'node:assert/strict';
import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { verifiedRuntime } from '../native/mygo/product/runtime.mjs';

const root = resolve(import.meta.dirname, '..');
const manifest = JSON.parse(readFileSync(join(root, 'resources/mihomo/manifest.json')));
const dir = join(root, 'native/mygo/.cache/runtime');
const info = verifiedRuntime();
const core = join(dir, process.platform === 'win32' ? 'mihomo-lean.exe' : 'mihomo-lean');
const source = join(dir, 'mihomo-source.tar.gz');
const run = (cmd, args) => execFileSync(cmd, args, { cwd: dir, windowsHide: true });
const member = (name) => run('tar', ['-xOzf', source, 'mihomo/' + name]);
assert.deepEqual(manifest.targets, ['windows/amd64', 'darwin/arm64']);
assert.deepEqual(manifest.buildTags, []);
assert.equal(manifest.license.spdx, 'GPL-3.0-only');
assert.equal(manifest.tag, 'v' + info.version);
assert.equal(
  manifest.sourceArchive.upstreamUrl,
  'https://codeload.github.com/MetaCubeX/mihomo/tar.gz/' + manifest.tagCommit
);
assert.equal(info.versionOutput, run(core, ['-v']).toString().trim());
assert.ok(!info.versionOutput.includes('with_gvisor'));
assert.equal(createHash('sha256').update(member('YouYu-build.mjs')).digest('hex'), info.recipeSha256);
assert.deepEqual(JSON.parse(member('YouYu-manifest.json')), manifest);
for (const name of manifest.controllerSources)
  assert.equal(createHash('sha256').update(member(name)).digest('hex'), info.controllerSha256[name]);
assert.equal(
  member('LICENSE').toString().replaceAll('\r\n', '\n').trim(),
  readFileSync(join(root, 'resources/mihomo', manifest.license.file), 'utf8')
    .replaceAll('\r\n', '\n')
    .trim()
);
for (const [file, methods] of [
  ['adapter/parser.go', info.prunedOutbounds],
  ['listener/parse.go', info.prunedInbounds]
]) {
  const text = member(file).toString();
  for (const method of methods)
    assert.ok(
      text.includes('case "' + method + '":\n\t\terr = fmt.Errorf("unsupport proxy type: %s", proxyType)'),
      'Missing change in ' + file + ' for ' + method
    );
}
console.log(
  'Mihomo %s %s, %d bytes, SHA256 %s, patched source SHA256 %s',
  info.version,
  info.buildProfile,
  info.binarySize,
  info.binarySha256,
  info.correspondingSourceSha256
);
