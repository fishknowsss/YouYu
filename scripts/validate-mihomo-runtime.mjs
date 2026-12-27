import assert from 'node:assert/strict';
import { execFileSync, spawnSync } from 'node:child_process';
import { createHash, generateKeyPairSync, randomBytes, randomUUID } from 'node:crypto';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { rootCertificates } from 'node:tls';
import { join, resolve } from 'node:path';
import { verifiedRuntime } from '../native/mygo/product/runtime.mjs';

const root = resolve(import.meta.dirname, '..');
const manifest = JSON.parse(readFileSync(join(root, 'resources/mihomo/manifest.json')));
const dir = join(root, 'native/mygo/.cache/runtime');
const cachedSource = process.env.YOUYU_TEST_CACHED_SOURCE === 'true';
const info = verifiedRuntime(!cachedSource);
const core = join(dir, process.platform === 'win32' ? 'mihomo-lean.exe' : 'mihomo-lean');
const source = join(dir, 'mihomo-source.tar.gz');
const run = (cmd, args) => execFileSync(cmd, args, { cwd: dir, windowsHide: true });
const member = (name) => run('tar', ['-xOzf', source, 'mihomo/' + name]);
assert.deepEqual(manifest.targets, ['windows/amd64', 'darwin/arm64']);
assert.deepEqual(manifest.buildTags, ['with_gvisor']);
assert.deepEqual(info.buildTags, manifest.buildTags);
assert.deepEqual(info.prunedOutbounds, []);
assert.equal(manifest.license.spdx, 'GPL-3.0-only');
assert.equal(manifest.tag, 'v' + info.version);
assert.equal(
  manifest.sourceArchive.upstreamUrl,
  'https://codeload.github.com/MetaCubeX/mihomo/tar.gz/' + manifest.tagCommit
);
assert.equal(info.versionOutput, run(core, ['-v']).toString().trim());
assert.match(info.versionOutput, /Use tags: with_gvisor$/);
assert.equal(createHash('sha256').update(member('YouYu-build.mjs')).digest('hex'), info.recipeSha256);
assert.deepEqual(JSON.parse(member('YouYu-manifest.json')), manifest);
const deps = join(root, 'resources/mihomo/deps');
for (const name of manifest.dependencyFiles)
  assert.deepEqual(member(name), readFileSync(join(deps, name)), '内核源码包依赖不一致: ' + name);
const lock = JSON.parse(run('go', ['mod', 'edit', '-json', join(deps, 'go.mod')]));
const sums = new Set(readFileSync(join(deps, 'go.sum'), 'utf8').trim().split(/\r?\n/));
const linked = JSON.parse(run('go', ['version', '-m', '-json', core]));
assert.equal(linked.Main.Path, lock.Module.Path);
assert.ok(linked.Deps.length > 0);
for (const dep of linked.Deps) {
  assert.doesNotMatch(dep.Path, /^github\.com\/(?:moby\/moby|docker\/docker)(?:\/|$)/, 'Docker SDK 仅供独立测试使用');
  const expected = lock.Require.find((entry) => entry.Path === dep.Path);
  assert.equal(dep.Version, expected?.Version, '内核依赖版本不符: ' + dep.Path);
  const replacement = lock.Replace?.find(
    ({ Old }) => Old.Path === dep.Path && (!Old.Version || Old.Version === dep.Version)
  );
  const target = replacement?.New ?? expected;
  const actual = dep.Replace ?? dep;
  assert.equal(actual.Path, target.Path);
  assert.equal(actual.Version, target.Version);
  assert.ok(sums.has([actual.Path, actual.Version, actual.Sum].join(' ')), '内核依赖摘要不符: ' + actual.Path);
}
console.log('Verified %d linked Mihomo modules against go.mod and go.sum', linked.Deps.length);
for (const name of manifest.controllerSources)
  assert.equal(createHash('sha256').update(member(name)).digest('hex'), info.controllerSha256[name]);
assert.equal(
  member('LICENSE').toString().replaceAll('\r\n', '\n').trim(),
  readFileSync(join(root, 'resources/mihomo', manifest.license.file), 'utf8')
    .replaceAll('\r\n', '\n')
    .trim()
);

// Pin the upstream parser, then exercise every case against the actual executable.
const parser = member('adapter/parser.go');
assert.equal(
  createHash('sha256').update(parser).digest('hex'),
  'a66a628665cb2b28df61e9b352b4fe9f2c9cd75a861e743d77a5a533d9502496'
);
const cases = (text) => Array.from(text.matchAll(/^\s*case "([^"]+)":/gm), (m) => m[1]);
const listeners = member('listener/parse.go').toString();
assert.deepEqual(
  cases(listeners)
    .filter((type) => !info.prunedInbounds.includes(type))
    .sort(),
  ['http', 'mixed', 'redir', 'socks', 'tproxy', 'tun', 'tunnel']
);
for (const type of info.prunedInbounds)
  assert.ok(
    listeners.includes('case "' + type + '":\n\t\terr = fmt.Errorf("unsupport proxy type: %s", proxyType)'),
    'Missing server listener change for ' + type
  );

const uuid = randomUUID();
const password = randomBytes(16).toString('hex');
const login = { username: 'fixture', password };
const key = () => randomBytes(32).toString('base64');
const ec = generateKeyPairSync('ec', { namedCurve: 'prime256v1' });
const clients = {
  http: {},
  socks5: {},
  ss: { cipher: 'aes-128-gcm', password },
  ssr: { cipher: 'aes-128-cfb', obfs: 'plain', protocol: 'origin', password },
  vmess: { uuid, alterId: 0, cipher: 'auto' },
  vless: { uuid },
  snell: { psk: password },
  trojan: { password },
  hysteria: { up: '10 Mbps', down: '10 Mbps', 'auth-str': password },
  hysteria2: { password },
  wireguard: { ip: '10.23.0.2', 'private-key': key(), 'public-key': key() },
  tuic: { uuid, password },
  'gost-relay': {},
  direct: {},
  dns: {},
  reject: {},
  rematch: { 'target-rematch-name': 'fixture' },
  ssh: login,
  mieru: { ...login, transport: 'TCP' },
  anytls: { password },
  sudoku: { key: password },
  masque: {
    ip: '10.23.0.3',
    'private-key': ec.privateKey.export({ type: 'sec1', format: 'der' }).toString('base64'),
    'public-key': ec.publicKey.export({ type: 'spki', format: 'der' }).toString('base64')
  },
  trusttunnel: login,
  openvpn: { ...login, ca: rootCertificates[0], proto: 'udp', cipher: 'AES-256-GCM', auth: 'SHA256' },
  tailscale: { hostname: 'youyu-test', 'control-url': 'http://127.0.0.1:1' }
};
assert.deepEqual(Object.keys(clients).sort(), cases(parser.toString()).sort());
const temp = mkdtempSync(join(tmpdir(), 'youyu-clients-'));
try {
  const path = join(temp, 'config.json');
  function check(types, valid) {
    const proxies = types.map((type) => ({
      name: 'node-' + type,
      type,
      server: '127.0.0.1',
      port: 51820,
      ...clients[type]
    }));
    const config = {
      proxies,
      'proxy-groups': [{ name: 'select-node', type: 'select', proxies: proxies.map((p) => p.name) }],
      rules: ['MATCH,select-node']
    };
    writeFileSync(path, JSON.stringify(config), { mode: 0o600 });
    const result = spawnSync(core, ['-t', '-d', temp, '-f', path], {
      cwd: temp,
      windowsHide: true,
      encoding: 'utf8',
      timeout: 15000
    });
    if (result.error) throw result.error;
    // Do not copy parser diagnostics containing generated credentials to CI logs.
    const output = result.stdout + result.stderr;
    const index = output.match(/proxy (\d+)/i)?.[1];
    if (valid) assert.equal(result.status, 0, 'Rejected client configuration: ' + (types[index] ?? types.join(', ')));
    else {
      assert.equal(result.status, 1);
      assert.ok(
        output.includes('unsupport proxy type: unknown-fixture'),
        'Unexpected reason for invalid fixture rejection'
      );
    }
  }
  check(['http', 'wireguard', 'tailscale'], true);
  check(Object.keys(clients), true);
  check(['http', 'unknown-fixture'], false);
  console.log(
    'Validated %d upstream outbound types, mixed profiles and invalid-node rejection',
    Object.keys(clients).length
  );
} finally {
  rmSync(temp, { recursive: true, force: true });
}
console.log(
  'Mihomo %s %s, %d bytes, SHA256 %s, patched source SHA256 %s',
  info.version,
  info.buildProfile,
  info.binarySize,
  info.binarySha256,
  info.correspondingSourceSha256
);

// The producer validates the executable before making it available to sibling jobs.
// The full source and integration checks remain mandatory on every run.
if (process.argv.includes('--binary-only')) process.exit(0);

const work = mkdtempSync(join(tmpdir(), 'youyu-mihomo-tests-'));
try {
  execFileSync('tar', ['-xzf', source, '-C', work]);
  const testDir = join(work, 'mihomo', 'test');
  const options = { cwd: testDir, stdio: 'inherit', env: { ...process.env, CGO_ENABLED: '0', GOWORK: 'off' } };
  execFileSync('go', ['test', '-mod=readonly', '-count=1', '.'], options);
  execFileSync(
    'go',
    ['test', '-mod=readonly', '-tags=integration', '-c', '-o', join(work, 'integration.test'), '.'],
    options
  );
  // Both warm and fresh Validate jobs test the exact sources sent with the binary.
  if (cachedSource || process.env.GITHUB_WORKFLOW === 'Validate')
    execFileSync(
      'go',
      [
        'test',
        '-count=1',
        '-tags',
        'with_gvisor',
        '-mod=readonly',
        '-trimpath',
        '-run',
        '^TestYouYu',
        './component/fakeip',
        './hub/route',
        './tunnel',
        './tunnel/statistic',
        './config'
      ],
      { cwd: join(work, 'mihomo'), stdio: 'inherit', env: { ...process.env, CGO_ENABLED: '0' } }
    );
} finally {
  rmSync(work, { recursive: true, force: true });
}
