import assert from 'node:assert/strict';
import { spawn, execFileSync } from 'node:child_process';
import { createHash, createHmac } from 'node:crypto';
import { once } from 'node:events';
import { constants, existsSync } from 'node:fs';
import { setTimeout as delay } from 'node:timers/promises';
import { copyFile, mkdtemp, readFile, stat, symlink, writeFile, mkdir, open, rm } from 'node:fs/promises';
import { createServer as httpsServer } from 'node:https';
import { createServer as httpServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { createInterface } from 'node:readline';

const { version } = JSON.parse(await readFile(join(import.meta.dirname, '../../../package.json'), 'utf8'));
const nextVersion = version.replace(/\d+$/, (part) => String(Number(part) + 1));
const bundle = resolve(import.meta.dirname, '../.cache/mac/YouYu.app/Contents/Resources');
const dir = await mkdtemp(join(tmpdir(), 'youyu-product-check-'));
const profile = join(dir, 'profile');
const checkBinary = resolve(import.meta.dirname, '../.cache/mac-check/YouYu.app/Contents/MacOS/YouYu');
const calls = new Map();
let sequence = 0,
  child,
  exited,
  accountSeed,
  origin,
  subUrl,
  proxyPort;
let received = 0,
  tunnelDenied = true,
  tunnelFailed = false,
  tunnelOwned = false;
const tunnelSteps = [];
const totals = { totalUpload: 0, totalDownload: 0, todayUpload: 0, todayDownload: 0, date: '2026-12-03' };
const subscription =
  'proxies:\n  - {name: Loopback A, type: direct}\n  - {name: Loopback B, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [Loopback A, Loopback B]}\nrules:\n  - MATCH,节点选择\n';
let providerNode = 'Loopback Fresh B';
let managedURL;
let configVersion = 1;
const local = httpServer((req, res) => {
  if (req.url === '/provider') {
    res.end(`proxies:\n- {name: ${providerNode}, type: direct}\n`);
    return;
  }
  if (req.url === '/sub') {
    res.end(subscription);
    return;
  }
  received++;
  res.end('YouYu loopback');
});
let cloud, networkEvents;
const ownershipFile = join(profile, 'proxy-ownership.plist');
const readConfig = async () => JSON.parse(await readFile(join(profile, 'mihomo/config.yaml'), 'utf8'));
const enableLog = join(profile, 'proxy-ownership.plist.events');
async function enables() {
  return (await readFile(enableLog, 'utf8')).trim().split('\n').length;
}
async function waitForEnable(previous) {
  const until = Date.now() + 5000;
  while ((await enables()) === previous) {
    if (Date.now() >= until) throw new Error('切换网络后未重新接管代理');
    await delay(25);
  }
}

async function start() {
  assert(!existsSync(join(bundle, 'node')), '纯原生 Mac 包不应包含 node 运行时');
  assert(!existsSync(join(bundle, 'business.mjs')), '纯原生 Mac 包不应包含 business.mjs');
  child = spawn(checkBinary, ['-business-stdio', dir, profile, version], {
    env: { ...process.env, SSL_CERT_FILE: join(dir, 'cert.pem') },
    stdio: ['pipe', 'pipe', 'inherit']
  });
  exited = once(child, 'exit');
  createInterface({ input: child.stdout }).on('line', (line) => {
    const r = JSON.parse(line),
      completion = calls.get(r.id);
    if (r.native) {
      tunnelSteps.push(r.native);
      let error;
      if (r.native === 'authorize' && tunnelDenied) error = '测试用户取消了 TUN 授权';
      if (r.native === 'start') {
        if (tunnelFailed) error = '未能建立系统隧道';
        else tunnelOwned = true;
      }
      if (r.native === 'stop') tunnelOwned = false;
      if (r.native === 'status' && !tunnelOwned) error = '系统隧道已断开';
      child.stdin.write(JSON.stringify({ nativeID: r.nativeID, error }) + '\n');
      return;
    }
    if (completion) {
      calls.delete(r.id);
      if (r.error) completion.reject(new Error(r.error));
      else completion.resolve(r.value);
    }
  });
  child.once('exit', () => {
    for (const c of calls.values()) c.reject(new Error('service exited'));
    calls.clear();
  });
}
function call(method, ...args) {
  const id = ++sequence;
  return new Promise((resolve, reject) => {
    calls.set(id, { resolve, reject });
    child.stdin.write(JSON.stringify({ id, method, args }) + '\n');
  });
}
async function stop() {
  if (!child || child.exitCode !== null) return;
  child.stdin.end();
  const [code] = await exited;
  assert.equal(code, 0);
}
try {
  const helper = resolve(bundle, '../Library/LaunchServices/studio.youyu.mac.tunnel');
  const helperStat = await stat(helper);
  assert(helperStat.size < 4 * 1024 * 1024, `TUN 提权服务过大: ${helperStat.size}`);
  const relay = execFileSync(helper, ['--check-config'], { encoding: 'utf8' });
  const relayFile = join(dir, 'relay.yaml');
  await writeFile(relayFile, relay);
  execFileSync(join(bundle, 'mihomo'), ['-t', '-d', dir, '-f', relayFile], { stdio: 'pipe' });
  // Phase 1: verify bundled single-core validation and reject all tamper vectors.
  assert.equal(execFileSync(helper, ['--check-core'], { encoding: 'utf8' }).trim(), 'ok');
  const expectCoreReject = (binPath, label) => {
    assert.throws(() => execFileSync(binPath, ['--check-core'], { stdio: 'pipe' }), `篡改用例未被拒绝: ${label}`);
  };
  // 1) Standalone helper outside Contents/Library/LaunchServices
  const outsideHelper = join(dir, 'studio.youyu.mac.tunnel');
  await copyFile(helper, outsideHelper);
  expectCoreReject(outsideHelper, 'out-of-bundle-path');
  // 2) Missing Contents/Resources/mihomo
  const tamperRoot = join(dir, 'Tamper.app/Contents');
  const tamperHelpers = join(tamperRoot, 'Library/LaunchServices');
  const tamperRes = join(tamperRoot, 'Resources');
  await mkdir(tamperHelpers, { recursive: true });
  await mkdir(tamperRes, { recursive: true });
  const tamperHelper = join(tamperHelpers, 'studio.youyu.mac.tunnel');
  await copyFile(helper, tamperHelper);
  expectCoreReject(tamperHelper, 'missing-core');
  // 3) Symlink pointing to real mihomo (must reject via O_NOFOLLOW)
  const tamperCore = join(tamperRes, 'mihomo');
  await symlink(join(bundle, 'mihomo'), tamperCore);
  expectCoreReject(tamperHelper, 'symlink-core');
  await rm(tamperCore);
  // 4) Fake smaller binary (size mismatch)
  await writeFile(tamperCore, '#!/bin/sh\necho fake\n', { mode: 0o755 });
  expectCoreReject(tamperHelper, 'fake-size-mismatch');
  await rm(tamperCore);
  // 5) Same-size 1-byte flipped binary (SHA256 & signature mismatch)
  const mutated = Buffer.from(await readFile(join(bundle, 'mihomo')));
  mutated[mutated.length - 1] ^= 0xff;
  await writeFile(tamperCore, mutated, { mode: 0o755 });
  expectCoreReject(tamperHelper, 'same-size-sha256-tamper');
  await rm(join(dir, 'Tamper.app'), { recursive: true, force: true });
  execFileSync(join(bundle, 'youyu-platform'), ['verify-restore']);
  execFileSync(join(bundle, 'youyu-platform'), ['verify-preferences']);
  execFileSync(join(bundle, 'youyu-platform'), ['verify-networksetup']);
  assert.equal(
    execFileSync(join(bundle, 'youyu-platform'), ['proxy-session', join(dir, 'absent-journal')], {
      encoding: 'utf8',
      input: 'enable 0\nrebind 65536\nrestore\n'
    }),
    'error 无效的系统代理操作\nerror 无效的系统代理操作\nok\n'
  );
  const ethernetEvents = execFileSync(join(bundle, 'youyu-platform'), ['verify-cross-nic'], { encoding: 'utf8' });
  assert.equal(ethernetEvents, '{"services":["ethernet"],"uplink":"en9"}\n'.repeat(3));
  await mkdir(profile, { mode: 0o700 });
  const uplinkFile = join(dir, 'current-uplink');
  await writeFile(uplinkFile, 'en0\n');
  await writeFile(
    join(dir, 'mihomo'),
    '#!/bin/sh\nif [ "$1" = "-t" ]; then "' +
      join(bundle, 'mihomo') +
      '" "$@" > "' +
      join(dir, 'validation.log') +
      '" 2>&1; exit $?; fi\nexec "' +
      join(bundle, 'mihomo') +
      '" "$@"\n',
    { mode: 0o700 }
  );
  // The watcher emits the same service-ID lines as SystemConfiguration;
  // the preference writer records every takeover without changing the host.
  const fifo = join(dir, 'network-events');
  execFileSync('/usr/bin/mkfifo', ['-m', '600', fifo]);
  networkEvents = await open(fifo, constants.O_RDWR | constants.O_NONBLOCK);
  await writeFile(
    join(dir, 'youyu-platform'),
    `#!/bin/sh
set -e
here=$(/usr/bin/dirname "$0")
case "$1" in
  watch) /usr/bin/printf '{"services":["wifi"],"uplink":"en0"}\\n'; exec /bin/cat "$here/network-events";;
  uplink) /bin/cat "$here/current-uplink";;
  key|read-key) /usr/bin/printf "01234567890123456789012345678901";;
  proxy-fingerprint) /usr/bin/printf "%064d" 1;;
  verify) test "$(/bin/cat "$2")" = "$3";;
  proxy-session)
    while read -r op port fingerprint; do
      if reply=$("$0" "$op" "$2" "$port" "$fingerprint" 2>&1); then
        echo ok
      else
        echo "error $reply"
      fi
    done;;
  rebind|enable|resume)
    current=$(/bin/cat "$here/current-uplink")
    if [ "$1" = rebind ]; then
      test "$(/bin/cat "$2")" = "$3"
      [ "$current" != "$(/bin/cat "$2.service")" ] || exit 0
      if [ "$current" = en9 ] && [ ! -f "$here/interrupted" ]; then
        : > "$here/interrupted"
        echo '系统代理暂不可用' >&2
        exit 1
      fi
    fi
    /usr/bin/printf "%s" "$3" > "$2"
    echo "$current" > "$2.service"
    echo "$3" >> "$2.events";;
  restore) /bin/rm -f "$2" "$2.service";;
  *) exit 1;;
esac
`,
    { mode: 0o700 }
  );
  await writeFile(
    join(dir, 'cert.cfg'),
    '[req]\ndistinguished_name=dn\nx509_extensions=v3\nprompt=no\n[dn]\nCN=localhost\n[v3]\nsubjectAltName=IP:127.0.0.1\nbasicConstraints=critical,CA:TRUE\n'
  );
  execFileSync(
    'openssl',
    [
      'req',
      '-new',
      '-x509',
      '-nodes',
      '-days',
      '1',
      '-newkey',
      'rsa:2048',
      '-config',
      join(dir, 'cert.cfg'),
      '-keyout',
      join(dir, 'key.pem'),
      '-out',
      join(dir, 'cert.pem')
    ],
    { stdio: 'ignore' }
  );
  local.listen(0, '127.0.0.1');
  await once(local, 'listening');
  subUrl = 'http://127.0.0.1:' + local.address().port + '/sub';
  cloud = httpsServer(
    { key: await readFile(join(dir, 'key.pem')), cert: await readFile(join(dir, 'cert.pem')) },
    async (req, res) => {
      let raw = '';
      for await (const chunk of req) raw += chunk;
      if (req.url === '/subscription-provider') {
        const base = 'http://127.0.0.1:' + local.address().port;
        res.end(`proxy-providers:
  airport:
    type: http
    url: ${base}/provider
    path: ./providers/airport.yaml
    interval: 3600
proxy-groups:
  - {name: 节点选择, type: select, use: [airport]}
rules:
  - MATCH,节点选择
`);
        return;
      }
      if (req.url === '/sub') {
        res.end(subscription);
        return;
      }
      const payload = raw ? JSON.parse(raw) : {};
      if (req.url === '/api/activate') {
        assert.equal(payload.name, '本机验收');
        accountSeed = payload.deviceSeed;
        res.end(
          JSON.stringify({ name: payload.name, userId: 'fixture-user', deviceId: 'fixture-device', traffic: totals })
        );
        return;
      }
      const parts = [req.method, req.url, req.headers['x-youyu-timestamp']];
      if (req.headers['x-youyu-request-id']) parts.push(req.headers['x-youyu-request-id']);
      parts.push(createHash('sha256').update(raw).digest('hex'));
      assert.equal(
        req.headers['x-youyu-signature'],
        createHmac('sha256', accountSeed).update(parts.join('\n')).digest('hex')
      );
      if (req.url.startsWith('/api/config')) {
        if (req.method === 'POST' && typeof payload.subscriptionUrl === 'string') {
          managedURL = payload.subscriptionUrl;
          configVersion++;
        }
        res.end(
          JSON.stringify({
            config: {
              version: configVersion,
              enabled: true,
              ruleProfile: 'subscription',
              canEditManagedConfig: true,
              configSource: 'user',
              subscriptionUrl: managedURL ?? origin + '/sub',
              directRules: [],
              proxyRules: []
            }
          })
        );
      } else if (req.url === '/api/traffic/report') res.end(JSON.stringify({ ok: true, traffic: totals }));
      else {
        res.statusCode = 404;
        res.end();
      }
    }
  );
  cloud.listen(0, '127.0.0.1');
  await once(cloud, 'listening');
  origin = 'https://127.0.0.1:' + cloud.address().port;
  await writeFile(join(dir, 'traffic-api-url.txt'), origin);
  await start();
  assert.equal((await call('getSnapshot')).status, 'stopped');
  await assert.rejects(call('start'), /订阅/);
  await assert.rejects(call('registerTrafficIdentity', { name: '验收', passphrase: 'disabled' }), /云服务未启用/);
  await call('setCloudEnabled', true);
  const registered = await call('registerTrafficIdentity', { name: '本机验收', passphrase: 'local-test-only' });
  assert.equal(registered.trafficIdentity.name, '本机验收');
  assert.equal(registered.remoteConfigReady, true);
  let state = await call('start');
  assert.equal(state.status, 'running');
  assert(state.nodes.some((n) => n.name === 'Loopback B'));
  state = await call('selectNode', 'Loopback B');
  assert.equal(state.currentNode, 'Loopback B');
  assert.equal((await call('setMode', 'direct')).mode, 'direct');
  proxyPort = Number(await readFile(join(profile, 'proxy-ownership.plist'), 'utf8'));
  const result = spawn('/usr/bin/curl', [
    '--silent',
    '--fail',
    '--max-time',
    '4',
    '--noproxy',
    '',
    '--proxy',
    'http://127.0.0.1:' + proxyPort,
    subUrl.replace('/sub', '/content')
  ]);
  let text = '';
  result.stdout.on('data', (data) => {
    text += data;
  });
  assert.equal((await once(result, 'exit'))[0], 0);
  assert.equal(text, 'YouYu loopback');
  assert.equal(received, 1);
  await assert.rejects(call('saveSettings', { tunEnabled: true }, 'advanced-save'), /取消/);
  assert.equal((await call('getSnapshot')).features.tunEnabled, false);
  // Reattaching to the same Wi-Fi and a healthy wake must preserve the
  // existing listener. A genuine switch should take over the new service once.
  const beforeSwitch = await enables();
  await networkEvents.write('{"services":[],"uplink":""}\n{"services":["wifi"],"uplink":"en0"}\n');
  await call('resumeNetwork');
  assert.equal(Number(await readFile(ownershipFile, 'utf8')), proxyPort);
  await writeFile(uplinkFile, 'en9\n');
  await networkEvents.write(ethernetEvents);
  await waitForEnable(beforeSwitch);
  assert(existsSync(join(dir, 'interrupted')), '首次接管未触发中断');
  await call('resumeNetwork');
  assert.equal(await enables(), beforeSwitch + 1);
  assert.equal(Number(await readFile(ownershipFile, 'utf8')), proxyPort);
  await writeFile(uplinkFile, 'en0\n');
  await networkEvents.write('{"services":["wifi"],"uplink":"en0"}\n');
  await waitForEnable(beforeSwitch + 1);
  tunnelDenied = false;
  tunnelFailed = true;
  await assert.rejects(call('saveSettings', { tunEnabled: true }, 'advanced-save'), /系统隧道/);
  state = await call('getSnapshot');
  assert.equal(state.features.tunEnabled, false);
  assert.equal(state.status, 'running');
  tunnelFailed = false;
  state = await call('saveSettings', { tunEnabled: true }, 'advanced-save');
  assert.equal(state.status, 'running');
  assert.equal(state.features.tunEnabled, true);
  const routedConfig = await readConfig();
  assert.equal(routedConfig['interface-name'], 'en0');
  assert.notEqual(routedConfig.tun?.enable, true);
  assert.equal((await call('getSnapshot')).status, 'running');
  assert(tunnelSteps.includes('start') && tunnelSteps.includes('status'));

  // Phase 4: Cross-NIC hot switch (Wi-Fi en0 -> USB Ethernet en9) while TUN is active.
  const authorizations = () => tunnelSteps.filter((op) => op === 'authorize').length;
  const granted = authorizations();
  const beforeCrossNic = await enables();
  await writeFile(uplinkFile, 'en9\n');
  await networkEvents.write('{"services":["ethernet"],"uplink":"en9"}\n');
  await waitForEnable(beforeCrossNic);
  assert.equal((await readConfig())['interface-name'], 'en9');
  assert.equal(Number(await readFile(ownershipFile, 'utf8')), proxyPort);
  assert.equal(tunnelOwned, true);
  assert.equal(await enables(), beforeCrossNic + 1);

  // Phase 4: Full Sleep -> Wake closed loop (healthy wake keeps port; uplink change self-heals once).
  const beforeSleepPort = Number(await readFile(ownershipFile, 'utf8'));
  const beforeHealthyWake = await enables();
  await call('prepareSleep');
  await call('resumeNetwork');
  assert.equal(Number(await readFile(ownershipFile, 'utf8')), beforeSleepPort);
  assert.equal(await enables(), beforeHealthyWake);
  // Uplink changed while lid closed (en9 -> en0): must self-heal atomically once.
  await call('prepareSleep');
  await writeFile(uplinkFile, 'en0\n');
  await call('resumeNetwork');
  assert.equal((await readConfig())['interface-name'], 'en0');
  assert.equal(Number(await readFile(ownershipFile, 'utf8')), proxyPort);
  assert.equal(tunnelOwned, true);
  assert.equal(await enables(), beforeHealthyWake + 1);

  const beforeWake = await enables();
  const starts = () => tunnelSteps.filter((op) => op === 'start').length;
  const beforeRepair = starts();
  tunnelOwned = false;
  await call('resumeNetwork');
  assert.equal(tunnelOwned, true);
  assert.equal(await enables(), beforeWake);
  assert.equal(starts(), beforeRepair + 1);
  tunnelOwned = false;
  const [polled] = await Promise.all([call('getSnapshot'), call('resumeNetwork')]);
  assert.equal(polled.status, 'running');
  assert.equal(tunnelOwned, true);
  assert.equal(await enables(), beforeWake);
  assert.equal(starts(), beforeRepair + 2);
  assert.equal(authorizations(), granted);
  assert.equal(Number(await readFile(ownershipFile, 'utf8')), proxyPort);

  assert.equal((await call('saveSettings', { tunEnabled: false }, 'advanced-save')).features.tunEnabled, false);
  assert.equal(tunnelOwned, false);
  proxyPort = Number(await readFile(join(profile, 'proxy-ownership.plist'), 'utf8'));
  await call('prepareUpdate', nextVersion);
  assert.equal((await call('getSnapshot')).status, 'stopped');
  await call('cancelUpdate');
  assert.equal((await call('getSnapshot')).status, 'running');
  proxyPort = Number(await readFile(join(profile, 'proxy-ownership.plist'), 'utf8'));
  assert.equal((await call('stop')).status, 'stopped');
  const beforeStoppedWake = await enables();
  await call('prepareSleep');
  await call('resumeNetwork');
  assert.equal((await call('getSnapshot')).status, 'stopped');
  assert.equal(await enables(), beforeStoppedWake);
  await assert.rejects(fetch('http://127.0.0.1:' + proxyPort, { signal: AbortSignal.timeout(500) }));
  assert((await call('exportDiagnostics')).count > 0);
  await stop();
  await start();
  state = await call('getSnapshot');
  assert.equal(state.status, 'stopped');
  assert.equal(state.trafficIdentity.name, '本机验收');
  assert.equal(state.mode, 'direct');

  // Install a different managed subscription while an old provider cache exists.
  await mkdir(join(profile, 'mihomo/providers'), { recursive: true });
  await writeFile(join(profile, 'mihomo/providers/airport.yaml'), 'proxies:\n- {name: Stale A, type: direct}\n');
  state = await call('start');
  const beforeSubscription = state.subscriptionRevision;
  await assert.rejects(
    call('saveSettings', { subscriptionUrl: origin + '/subscription-provider' }, 'advanced-save'),
    /云服务/
  );
  state = await call('saveCloudConfig', { subscriptionUrl: origin + '/subscription-provider' });
  assert.deepEqual(
    state.nodes.map((node) => node.name),
    ['Loopback Fresh B']
  );
  assert(state.subscriptionRevision > beforeSubscription);
  providerNode = 'Loopback Sync C';
  const beforeSync = state.subscriptionRevision;
  state = await call('syncRemoteConfig');
  assert.deepEqual(
    state.nodes.map((node) => node.name),
    ['Loopback Sync C']
  );
  assert(state.subscriptionRevision > beforeSync);
  providerNode = 'Loopback Refresh D';
  const beforeUpdate = state.subscriptionRevision;
  state = await call('updateSubscription');
  assert.deepEqual(
    state.nodes.map((node) => node.name),
    ['Loopback Refresh D']
  );
  assert(state.subscriptionRevision > beforeUpdate);
  await stop();
  console.log('订阅回归通过：旧缓存隔离，保存 B、Loopback Sync C、Loopback Refresh D。');
  console.log(
    '产品服务验收通过：真实登记协议与 HMAC、订阅同步、Mihomo 启停、选节点、代理转发、切网及唤醒恢复、诊断和重开。系统事件与网络写入使用隔离替身。'
  );
} catch (error) {
  console.error((await readFile(join(dir, 'validation.log'), 'utf8').catch(() => '')).slice(-1500));
  throw error;
} finally {
  await stop();
  await networkEvents?.close();
  local.close();
  cloud?.close();
  await rm(dir, { recursive: true, force: true });
}
