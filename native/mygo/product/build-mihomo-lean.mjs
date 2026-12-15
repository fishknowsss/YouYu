import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync, renameSync, rmSync, statSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';

const windows = process.platform === 'win32' && process.arch === 'x64';
const mac = process.platform === 'darwin' && process.arch === 'arm64';
if (!windows && !mac) throw new Error('仅支持 Windows x64 和 macOS Apple Silicon');
const here = resolve(import.meta.dirname, '..');
const root = resolve(here, '../..');
const manifestPath = join(root, 'resources/mihomo/win-x64/manifest.json');
const winManifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
const srcInfo = winManifest.sourceArchive;

const cacheDir = join(here, '.cache/mihomo-src');
const tarballPath = join(cacheDir, `mihomo-v${winManifest.version}.tar.gz`);
const outputBin = join(here, windows ? '.cache/runtime/mihomo-lean.exe' : '.cache/runtime/mihomo-lean');
const outputMeta = join(here, '.cache/runtime/mihomo-lean.json');

const sha256File = (path) => createHash('sha256').update(readFileSync(path)).digest('hex');

mkdirSync(cacheDir, { recursive: true, mode: 0o700 });
mkdirSync(join(here, '.cache/runtime'), { recursive: true, mode: 0o700 });

// Covers the source archive as well as dependency downloads by the Go toolchain.
execFileSync(process.execPath, [join(root, 'scripts/verify-remote-release.mjs'), '--preflight'], {
  cwd: root, stdio: 'inherit', windowsHide: true
});
if (!existsSync(tarballPath) || statSync(tarballPath).size !== srcInfo.size || sha256File(tarballPath) !== srcInfo.sha256) {
  const partial = tarballPath + '.partial';
  execFileSync(
    windows ? 'curl.exe' : 'curl',
    [
      '--fail',
      '--location',
      '--silent',
      '--show-error',
      '--connect-timeout',
      '15',
      '--max-time',
      '120',
      '--max-filesize',
      String(srcInfo.size),
      '--output',
      partial,
      srcInfo.upstreamUrl
    ],
    { stdio: 'inherit' }
  );
  if (statSync(partial).size !== srcInfo.size || sha256File(partial) !== srcInfo.sha256) {
    rmSync(partial, { force: true });
    throw new Error('Mihomo 源码包大小或 SHA256 校验失败');
  }
  renameSync(partial, tarballPath);
}

const workSrc = join(cacheDir, 'lean-src');
rmSync(workSrc, { recursive: true, force: true });
mkdirSync(workSrc, { recursive: true });
execFileSync('tar', ['-xzf', tarballPath, '-C', workSrc, '--strip-components=1'], { stdio: 'inherit' });

// Share the same client protocol set on both desktops.
// Keep 100% of mainstream protocols: ss, ssr, vmess, vless (+reality), trojan,
// hysteria, hysteria2, tuic, anytls, snell, wireguard, socks5, http, direct, dns, reject, rematch.
const prunedOutbounds = [
  ['gost-relay', 'gost_relay.go'],
  ['ssh', 'ssh.go'],
  ['mieru', 'mieru.go'],
  ['sudoku', 'sudoku.go'],
  ['masque', 'masque.go'],
  ['trusttunnel', 'trusttunnel.go'],
  ['openvpn', 'openvpn.go']
];

let parserGo = readFileSync(join(workSrc, 'adapter/parser.go'), 'utf8');
for (const [caseName, file] of prunedOutbounds) {
  const re = new RegExp(`\\tcase "${caseName}":[\\s\\S]*?(?=\\n\\tcase "|\\n\\tdefault:)`, 'g');
  const next = parserGo.replace(re, `\tcase "${caseName}":\n\t\terr = fmt.Errorf("unsupport proxy type: %s", proxyType)`);
  if (next === parserGo) throw new Error(`未匹配出站裁剪点: ${caseName}`);
  parserGo = next;
  rmSync(join(workSrc, 'adapter/outbound', file), { force: true });
  rmSync(join(workSrc, 'adapter/outbound', file.replace('.go', '_test.go')), { force: true });
}
writeFileSync(join(workSrc, 'adapter/parser.go'), parserGo);

// 2. Prune server-side inbound listeners (desktop client only uses mixed, http, socks, tun).
const prunedInbounds = [
  ['tproxy', 'tproxy.go'],
  ['redir', 'redir.go'],
  ['tunnel', 'tunnel.go'],
  ['shadowsocks', 'shadowsocks.go'],
  ['snell', 'snell.go'],
  ['vmess', 'vmess.go'],
  ['vless', 'vless.go'],
  ['trojan', 'trojan.go'],
  ['hysteria2', 'hysteria2.go'],
  ['hysteria2-realm', 'hysteria2_realm.go'],
  ['tuic', 'tuic.go'],
  ['anytls', 'anytls.go'],
  ['mieru', 'mieru.go'],
  ['sudoku', 'sudoku.go'],
  ['trusttunnel', 'trusttunnel.go']
];

let parseListenerGo = readFileSync(join(workSrc, 'listener/parse.go'), 'utf8');
for (const [caseName, file] of prunedInbounds) {
  const re = new RegExp(`\\tcase "${caseName}":[\\s\\S]*?(?=\\n\\tcase "|\\n\\tdefault:)`, 'g');
  const next = parseListenerGo.replace(re, `\tcase "${caseName}":\n\t\terr = fmt.Errorf("unsupport proxy type: %s", proxyType)`);
  if (next === parseListenerGo) throw new Error(`未匹配入站裁剪点: ${caseName}`);
  parseListenerGo = next;
  rmSync(join(workSrc, 'listener/inbound', file), { force: true });
  rmSync(join(workSrc, 'listener/inbound', file.replace('.go', '_test.go')), { force: true });
}
writeFileSync(join(workSrc, 'listener/parse.go'), parseListenerGo);

// Also remove legacy top-level server listener hooks in listener/listener.go if unused?
// Keep listener/listener.go untouched if it only references mixed/http/socks/redir/tproxy/tun,
// or let Go dead-code elimination strip unreachable packages automatically!

const buildTmp = outputBin + '.tmp';
const ldflags = `-s -w -buildid= -X github.com/metacubex/mihomo/constant.Version=v${winManifest.version}`;
execFileSync(
  'go',
  ['build', '-mod=readonly', '-buildvcs=false', '-trimpath', '-ldflags', ldflags, '-o', buildTmp, '.'],
  {
    cwd: workSrc,
    stdio: 'inherit',
    env: {
      ...process.env,
      CGO_ENABLED: '0',
      GOOS: windows ? 'windows' : 'darwin',
      GOARCH: windows ? 'amd64' : 'arm64'
    }
  }
);
renameSync(buildTmp, outputBin);
const size = statSync(outputBin).size;
const sha256 = sha256File(outputBin);
const versionOutput = execFileSync(outputBin, ['-v'], { encoding: 'utf8' }).trim();
const meta = {
  version: winManifest.version,
  project: winManifest.project,
  tagCommit: winManifest.tagCommit,
  sourceArchiveUrl: srcInfo.upstreamUrl,
  sourceArchiveSha256: srcInfo.sha256,
  sourceArchiveSize: srcInfo.size,
  buildProfile: windows ? 'windows-x64-lean-no-gvisor' : 'mac-arm64-lean-no-gvisor',
  buildTags: [],
  prunedOutbounds: prunedOutbounds.map(([k]) => k),
  prunedInbounds: prunedInbounds.map(([k]) => k),
  binarySize: size,
  binarySha256: sha256,
  versionOutput,
  license: 'Mihomo-LICENSE.txt',
  recipeSha256: sha256File(import.meta.filename)
};
writeFileSync(outputMeta, JSON.stringify(meta, null, 2) + '\n', { mode: 0o600 });
rmSync(workSrc, { recursive: true, force: true });
console.log(`Lean Mihomo ${winManifest.version} built: ${(size / 1048576).toFixed(2)} MiB (${size} B), sha256=${sha256}`);
