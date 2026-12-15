import assert from 'node:assert/strict';
import { spawn, execFileSync } from 'node:child_process';
import { createHash, generateKeyPairSync, sign } from 'node:crypto';
import { once } from 'node:events';
import { createReadStream, createWriteStream } from 'node:fs';
import { mkdtemp, rm, stat, readFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { homedir, tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';

const goEnv = { ...process.env, PATH: `${join(homedir(), '.local/bin')}:${process.env.PATH || ''}` };

const here = resolve(import.meta.dirname, '..'),
  builds = resolve(here, '../../mac-builds');
const dir = await mkdtemp(join(tmpdir(), 'youyu-signed-update-'));
const app = join(dir, 'YouYu.app'),
  binary = join(app, 'Contents/MacOS/YouYu');
const archive = join(dir, 'update.tar.gz'),
  version = JSON.parse(await readFile(join(import.meta.dirname, '../../../package.json'))).version;
const { publicKey, privateKey } = generateKeyPairSync('ed25519');
let signature,
  size,
  downloads = 0,
  endpoint;
const server = createServer((req, res) => {
  if (req.url === '/feed') {
    const wrong = downloads === 0;
    res.end(
      JSON.stringify({
        version,
        size,
        url: endpoint + '/app',
        signature: wrong ? Buffer.alloc(64).toString('base64') : signature
      })
    );
    return;
  }
  if (req.url === '/app') {
    downloads++;
    res.setHeader('content-length', size);
    createReadStream(archive).pipe(res);
    return;
  }
  res.statusCode = 404;
  res.end();
});
try {
  execFileSync('/usr/bin/ditto', [join(builds, 'YouYu.app'), app]);
  execFileSync('/usr/bin/tar', ['--no-xattrs', '--no-mac-metadata', '-czf', archive, '-C', builds, 'YouYu.app']);
  size = (await stat(archive)).size;
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(archive)) hash.update(chunk);
  signature = sign(null, hash.digest(), privateKey).toString('base64');
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  endpoint = 'http://127.0.0.1:' + server.address().port;
  const raw = Buffer.from(publicKey.export({ format: 'jwk' }).x, 'base64url').toString('base64');
  const pkg = 'github.com/egoist/mygo.';
  const params = [
    'main.productVersion=1.8.4',
    'main.updateFixture=1',
    pkg + 'production=1',
    pkg + 'packageVersion=1.8.4',
    pkg + 'packageIdentifier=studio.youyu.updatefixture',
    pkg + 'packageUpdateFeed=' + endpoint + '/feed',
    pkg + 'packageUpdateKey=' + raw
  ];
  execFileSync('go', ['build','-tags','youyucheck', '-ldflags', params.map((p) => '-X ' + p).join(' '), '-o', binary, '.'], {
    cwd: here,
    env: goEnv
  });
  const info = join(app, 'Contents/Info.plist');
  execFileSync('/usr/bin/plutil', ['-replace', 'CFBundleIdentifier', '-string', 'studio.youyu.updatefixture', info]);
  for (const field of ['CFBundleVersion', 'CFBundleShortVersionString'])
    execFileSync('/usr/bin/plutil', ['-replace', field, '-string', '1.8.4', info]);
  execFileSync('/usr/bin/codesign', ['--force', '--sign', '-', app], { stdio: 'ignore' });
  const log = join(dir, 'run.log');
  const out = createWriteStream(log);
  await once(out, 'open');
  const child = spawn(binary, ['-verify-window'], { cwd: dir, stdio: ['ignore', out, out], timeout: 90000 });
  const [code] = await once(child, 'exit');
  out.end();
  if (code !== 0) throw new Error((await readFile(log, 'utf8')).slice(-800));
  assert.equal(downloads, 2);
  execFileSync('codesign', ['--verify', '--deep', '--strict', app]);
  const targetHash = async (path) => {
    const h = createHash('sha256');
    for await (const part of createReadStream(path)) h.update(part);
    return h.digest('hex');
  };
  assert.equal(await targetHash(binary), await targetHash(join(builds, 'YouYu.app/Contents/MacOS/YouYu')));
  // The replacement relaunches with the same isolated profile flag.
  const until = Date.now() + 15000;
  while (!(await readFile(log, 'utf8')).includes('Packaged WKWebView:')) {
    if (Date.now() > until) throw new Error('新版应用未完成重开验收');
    await delay(100);
  }
  console.log('本机签名更新通过：错误签名保留原应用，有效更新替换临时应用并重新启动。');
} finally {
  server.close();
  try {
    execFileSync('/usr/bin/pkill', ['-f', dir], { stdio: 'ignore' });
  } catch {
    /* no remaining fixture process */
  }
  await delay(150);
  await rm(dir, { recursive: true, force: true, maxRetries: 6, retryDelay: 150 }).catch(() => {});
}
