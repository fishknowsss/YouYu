import { createHash } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import {
  constants,
  copyFileSync,
  createReadStream,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  realpathSync,
  renameSync,
  rmSync,
  statSync,
  writeFileSync
} from 'node:fs';
import { basename, join, resolve } from 'node:path';

const windows = process.platform === 'win32' && process.arch === 'x64';
const mac = process.platform === 'darwin' && process.arch === 'arm64';
if (!windows && !mac) throw new Error('仅支持 Windows x64 和 macOS Apple Silicon');
const here = resolve(import.meta.dirname, '..');
const root = resolve(here, '../..');
const manifestPath = join(root, 'resources/mihomo/manifest.json');
const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
const srcInfo = manifest.sourceArchive;
if (manifest.buildTags?.length !== 1 || manifest.buildTags[0] !== 'with_gvisor')
  throw new Error('客户端内核必须启用 with_gvisor');
const tags = manifest.buildTags.join(',');

const cacheDir = join(here, '.cache/mihomo-src');
const tarballPath = join(cacheDir, `mihomo-v${manifest.version}.tar.gz`);
const outputBin = join(here, windows ? '.cache/runtime/mihomo-lean.exe' : '.cache/runtime/mihomo-lean');
const outputMeta = join(here, '.cache/runtime/mihomo-lean.json');

async function sha256File(path) {
  const digest = createHash('sha256');
  for await (const chunk of createReadStream(path, { highWaterMark: 512 * 1024 })) digest.update(chunk);
  return digest.digest('hex');
}

mkdirSync(cacheDir, { recursive: true, mode: 0o700 });
mkdirSync(join(here, '.cache/runtime'), { recursive: true, mode: 0o700 });

// Covers the source archive as well as dependency downloads by the Go toolchain.
execFileSync(process.execPath, [join(root, 'scripts/verify-remote-release.mjs'), '--preflight'], {
  cwd: root,
  stdio: 'inherit',
  windowsHide: true
});
// Only the release metadata query needs the runner's read-only credential.
// Never pass it to the upstream source archive, its tests or the built core.
if (process.env.GITHUB_ACTIONS === 'true') delete process.env.GH_TOKEN;
if (
  !existsSync(tarballPath) ||
  statSync(tarballPath).size !== srcInfo.size ||
  (await sha256File(tarballPath)) !== srcInfo.sha256
) {
  const partial = tarballPath + '.partial';
  execFileSync(
    windows ? 'curl.exe' : 'curl',
    [
      '--fail',
      '--location',
      '--proto',
      '=https',
      '--proto-redir',
      '=https',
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
  if (statSync(partial).size !== srcInfo.size || (await sha256File(partial)) !== srcInfo.sha256) {
    rmSync(partial, { force: true });
    throw new Error('Mihomo 源码包大小或 SHA256 校验失败');
  }
  renameSync(partial, tarballPath);
}

const work = mkdtempSync(join(cacheDir, 'lean-'));
const workSrc = join(work, 'source');
mkdirSync(workSrc);
try {
  execFileSync('tar', ['-xzf', tarballPath, '-C', workSrc, '--strip-components=1'], { stdio: 'inherit' });

  // Keep the upstream outbound parser and every client implementation intact.
  // Only remove remote server listeners. Retain all local forwarding modes.
  const prunedInbounds = [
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
    const next = parseListenerGo.replace(
      re,
      `\tcase "${caseName}":\n\t\terr = fmt.Errorf("unsupport proxy type: %s", proxyType)`
    );
    if (next === parseListenerGo) throw new Error(`未匹配入站裁剪点: ${caseName}`);
    parseListenerGo = next;
    rmSync(join(workSrc, 'listener/inbound', file), { force: true });
    rmSync(join(workSrc, 'listener/inbound', file.replace('.go', '_test.go')), { force: true });
  }
  writeFileSync(join(workSrc, 'listener/parse.go'), parseListenerGo);

  const moduleSha256 = {};
  for (const name of manifest.dependencyFiles) {
    const contents = readFileSync(join(root, 'resources/mihomo/deps', name));
    moduleSha256[name] = createHash('sha256').update(contents).digest('hex');
    writeFileSync(join(workSrc, name), contents);
  }
  const controllerSha256 = {};
  for (const name of manifest.controllerSources) {
    const contents = readFileSync(join(root, 'resources/mihomo', name));
    controllerSha256[name] = createHash('sha256').update(contents).digest('hex');
    writeFileSync(join(workSrc, name), contents, { flag: 'wx' });
  }
  // Only the desktop's managed stdin path opts into this handshake. Keep
  // user config out of argv and release the original bytes after startup.
  function patchSource(name, ...changes) {
    const file = join(workSrc, name);
    let code = readFileSync(file, 'utf8');
    for (const [anchor, replacement] of changes) {
      if (code.split(anchor).length !== 2) throw new Error('Mihomo source changed: ' + name);
      code = code.replace(anchor, () => replacement);
    }
    writeFileSync(file, code);
  }
  // Treat upstream decoder diagnostics as text even when input contains %.
  for (const next of ['decodeStruct', 'setInterface']) {
    const joinErrors =
      'return fmt.Errorf(strings.Join(errors, ","))\n\t}\n\n\treturn nil\n}\n\nfunc (d *Decoder) ' + next;
    patchSource('common/structure/structure.go', [joinErrors, joinErrors.replace('fmt.Errorf(', 'fmt.Errorf("%s", ')]);
  }
  const decodeMap = 'func (d *Decoder) decodeStructFromMap(name string, dataVal, val reflect.Value) error {';
  patchSource('common/structure/structure.go', [
    decodeMap,
    decodeMap +
      '\n\tif name == "" {\n\t\tif src, ok := dataVal.Interface().(map[string]any); ok {\n\t\t\tif handled, err := d.decodeProxy(src, val); handled { return err }\n\t\t}\n\t}'
  ]);
  patchSource(
    'dns/resolver.go',
    ['"net/netip"', '"net/netip"\n\t"strconv"'],
    ['type Resolver struct {', 'type Resolver struct {\n\tepoch cacheEpoch'],
    [
      'main:        cacheTransform(config.DirectServer),',
      'main:        directClients(config.DirectServer, cacheTransform(config.DirectServer)),'
    ],
    [
      'retryNum := 0',
      'r.epoch.Lock()\n\tepoch := r.epoch.value\n\tr.epoch.Unlock()\n\tkey := q.String() + "/" + strconv.FormatUint(epoch,10)\n\tretryNum := 0'
    ],
    ['ch := r.group.DoChan(q.String(), fn)', 'ch := r.group.DoChan(key, fn)'],
    ['\n\t\t\t\t\tr.group.DoChan(q.String(), fn)', '\n\t\t\t\t\tr.group.DoChan(key, fn)'],
    ['\n\t\tr.group.DoChan(q.String(), fn)', '\n\t\tr.group.DoChan(key, fn)'],
    [
      'putMsgToCache(r.cache, q, result)',
      'r.epoch.Lock()\n\t\t\t\tif epoch == r.epoch.value { putMsgToCache(r.cache, q, result) }\n\t\t\t\tr.epoch.Unlock()'
    ],
    ['r.cache.Clear()', 'r.clearNetworkCache()']
  );
  patchSource(
    'component/resolver/resolver.go',
    ['go DefaultResolver.ClearCache()', 'DefaultResolver.ClearCache()'],
    ['go SystemResolver.ClearCache()', 'SystemResolver.ClearCache()']
  );
  // Keep upstream integration cases available without Docker or network
  // side effects during discovery. The SDK adapter uses local image IDs.
  for (const suite of ['clash', 'dns', 'hysteria', 'snell', 'ss', 'trojan', 'vless', 'vmess']) {
    const name = 'test/' + suite + '_test.go';
    patchSource(name, ['package main\n', '//go:build integration\n\npackage main\n']);
    if (suite !== 'clash' && suite !== 'dns')
      patchSource(name, ['github.com/docker/docker/api/types/container', 'github.com/moby/moby/api/types/container']);
  }
  patchSource(
    'test/clash_test.go',
    [/\t"github.com\/docker\/docker\/api\/types"[\s\S]*?"github.com\/docker\/go-connections\/nat"\n/, ''],
    [/const \(\n\tImageShadowsocks[\s\S]*?\n\)\n\n/, ''],
    [/\tdefaultExposedPorts = nat.PortSet[\s\S]*?\n\tisDarwin =/, '\tisDarwin ='],
    [/\n\n\tc, err := client.NewClientWithOpts[\s\S]*?\n}\n\nvar clean =/, '\n}\n\nvar clean =']
  );
  patchSource(
    'test/Makefile',
    ['go test -p', 'go test -tags integration -p'],
    ['go test -benchmem', 'go test -tags integration -benchmem']
  );
  patchSource('test/README.md', [
    '## Mihomo testing suit',
    [
      '## Mihomo testing suit',
      '',
      'YouYu: go test . uses only a loopback Docker API fixture. make test and make benchmark opt into the original integration suite, which needs an isolated Linux or macOS Docker environment and external DNS.',
      'No images are pulled. Preload reviewed images and set MIHOMO_IMAGE_<NAME> to each local sha256 image ID. Names: SHADOWSOCKS, SHADOWSOCKS_RUST, VMESS, VMESS_LATEST, VLESS, TROJAN, TROJAN_GO, SNELL, XRAY, HYSTERIA.',
      'The pinned core supports Trojan over TLS and VLESS Vision in place of the retired XTLS Direct fixtures.'
    ].join('\n')
  ]);
  patchSource(
    'test/trojan_test.go',
    ['TestMihomo_TrojanXTLS', 'TestMihomo_TrojanXrayTLS'],
    ['\t\tFlow:           "xtls-rprx-direct",\n\t\tFlowShow:       true,\n', '']
  );
  patchSource('test/vless_test.go', ['xtls-rprx-direct', 'xtls-rprx-vision']);
  for (const protocol of ['trojan', 'vless']) {
    patchSource(
      'test/config/' + protocol + '-xtls.json',
      ['"security": "xtls"', '"security": "tls"'],
      ['"xtlsSettings"', '"tlsSettings"'],
      protocol === 'trojan' ? [/ +"flow": "xtls-rprx-direct",\n/, ''] : ['xtls-rprx-direct', 'xtls-rprx-vision']
    );
  }
  const boot = '\n\tif err := hub.Parse(configBytes, options...); err != nil {';
  patchSource(
    'main.go',
    [
      boot,
      '\n\tmanaged := configFile == "-" && os.Getenv("YOUYU_MANAGED_STDIN") == "1"\n' +
        '\tif managed && len(configBytes) == 0 {\n\t\tos.Exit(78)\n\t}' +
        boot +
        '\n\t\tif managed {\n\t\t\tos.Exit(78)\n\t\t}'
    ],
    [
      '\n\tif updater.GeoAutoUpdate() {',
      '\n\tif managed {\n\t\tconfigBytes = nil\n\t}\n\n\tif updater.GeoAutoUpdate() {'
    ],
    ['\t\tcase <-hupSign:', '\t\tcase <-hupSign:\n\t\t\tif managed {\n\t\t\t\tcontinue\n\t\t\t}']
  );
  patchSource('config/config.go', [
    'yaml.Unmarshal(buf, rawCfg)',
    'yaml.Unmarshal(desktopRuntime(buf, rawCfg), rawCfg)'
  ]);
  // URLTest normally starts one full sweep per group, including lazy groups.
  // A secondary route can read the same proxy histories and still check on failure.
  patchSource(
    'adapter/outboundgroup/parser.go',
    [
      'groupName := groupOption.Name',
      'groupName := groupOption.Name\n\treuseHealth := groupOption.Hidden && groupOption.Type == "url-test" && config["youyu-reuse-health"] == true'
    ],
    ['} else {\n\t\t\taddTestUrlToProviders(', '} else if !reuseHealth {\n\t\t\taddTestUrlToProviders('],
    [
      'if groupOption.Type != "select" && groupOption.Type != "relay" {',
      'if reuseHealth {\n\t\t\tgroupOption.Interval = 0\n\t\t} else if groupOption.Type != "select" && groupOption.Type != "relay" {'
    ]
  );
  patchSource(
    'adapter/outboundgroup/urltest.go',
    [
      'type URLTestOption struct {',
      'type URLTestOption struct {\n\tKeepActive bool `group:"youyu-keep-active,omitempty"`'
    ],
    ['type URLTest struct {', 'type URLTest struct {\n\tkeepActive bool'],
    [
      'tolerance:      urlTestOption.Tolerance,',
      'tolerance:      urlTestOption.Tolerance,\n\t\tkeepActive: urlTestOption.KeepActive,'
    ],
    [
      '\t\t// tolerance',
      '\t\tif u.keepActive && u.fastNode != nil && u.fastNode != fast && u.keepCurrent(proxies) {\n\t\t\treturn u.fastNode, nil\n\t\t}\n\t\t// tolerance'
    ]
  );
  // In this revision StackDevice.Start only queues EventUp. The send worker
  // drops packets until Device.Up has actually started the configured peers.
  patchSource(
    'adapter/outbound/wireguard.go',
    ['type wireguardGoDevice interface {', 'type wireguardGoDevice interface {\n\tUp() error'],
    ['err = w.tunDevice.Start()', 'err = w.device.Up()']
  );
  // Inner loading accepts provider fetches but rejects user traffic. Restore
  // selection only after the first lists and rules have finished loading.
  // The host still verifies port ownership and controller authentication.
  patchSource('hub/executor/executor.go', [
    '\ttunnel.OnRunning()',
    '\ttunnel.OnRunning()\n\tif os.Getenv("YOUYU_MANAGED_STDIN") == "1" {\n\t\tfmt.Println("YouYu listeners ready")\n\t}'
  ]);
  patchSource(
    'transport/anytls/client.go',
    [
      'conn, err := c.dialer.DialContext(ctx, N.NetworkTCP, c.server)',
      'started := time.Now()\n\tconn, err := c.dialer.DialContext(ctx, N.NetworkTCP, c.server)\n\ttraceDial(started,err)'
    ],
    [
      'tlsConn, err := vmess.StreamTLSConn(ctx, conn, c.tlsConfig)',
      'tlsStart:=time.Now()\n\ttlsConn, err := vmess.StreamTLSConn(ctx, conn, c.tlsConfig)\n\ttraceHandshake(tlsStart,"tls",err)'
    ],
    [
      '_, err = b.WriteTo(tlsConn)',
      `prefaceStart := time.Now()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	_, err = b.WriteTo(tlsConn)
	if !stop() || ctx.Err() != nil {
		_ = conn.Close()
		err = ctx.Err()
	}
	traceHandshake(prefaceStart, "preface", err)`
    ]
  );
  patchSource(
    'transport/anytls/session/client.go',
    ['"context"', '"container/list"\n\t"context"'],
    ['idleSessionLock sync.Mutex', 'idleSessionLock sync.Mutex\n\tpending list.List'],
    [
      /\tsession = c\.getIdleSession\(\)\n\tif session == nil \{\n\t\tsession, err = c\.createSession\(ctx\)\n\t\}/,
      '\tfresh := ctx.Value(freshSessionKey{}) == true\n\tsession, err = c.acquire(ctx, fresh)'
    ],
    [
      'stream, err = session.OpenStream()',
      `stream, err = session.openStream(func() {
		if fresh {
			session.Close()
		} else {
			c.recycle(session)
		}
	})`
    ],
    [/\tstream\.dieHook = func\(\) \{[\s\S]*?\n\t\}\n\n\treturn stream, nil/, '\treturn stream, nil'],
    ['getIdleSession() (idle *Session) {\n\tc.idleSessionLock.Lock()', 'getIdleSessionLocked() (idle *Session) {'],
    ['\tc.idleSessionLock.Unlock()\n\treturn\n}', '\treturn\n}'],
    [
      'sessionToClose := make([]*Session, 0, c.idleSession.Len())\n\n\tc.idleSessionLock.Lock()',
      'c.idleSessionLock.Lock()\n\tsessionToClose := make([]*Session, 0, c.idleSession.Len())'
    ]
  );
  // Install the return hook before the receive loop can see the stream.
  patchSource(
    'transport/anytls/session/session.go',
    [
      'func (s *Session) OpenStream() (*Stream, error) {',
      'func (s *Session) OpenStream() (*Stream, error) {\n\treturn s.openStream(nil)\n}\n\nfunc (s *Session) openStream(onClose func()) (*Stream, error) {'
    ],
    [
      '\t\ts.streams[sid] = stream\n\t\treturn stream, nil',
      '\t\tstream.dieHook = onClose\n\t\ts.streams[sid] = stream\n\t\treturn stream, nil'
    ],
    ['peerVersion byte', 'peerVersion atomic.Uint32'],
    ['sid >= 2 && s.peerVersion >= 2', 'sid >= 2 && s.peerVersion.Load() >= 2'],
    [
      's.peerVersion = byte(v)\n\t\t\t\t\t\t\t// send cmdServerSettings',
      's.peerVersion.Store(uint32(byte(v)))\n\t\t\t\t\t\t\t// send cmdServerSettings'
    ],
    ['s.peerVersion = byte(v)', 's.peerVersion.Store(uint32(byte(v)))'],
    [
      "s.buffering = false // proxy Write it's SocksAddr to flush the buffer",
      's.connLock.Lock()\n\ts.buffering = false\n\ts.connLock.Unlock()'
    ]
  );
  // Finish the old stream before handing the session to a waiter or retiring a probe.
  patchSource(
    'transport/anytls/session/stream.go',
    ['"sync"', '"sync"\n\t"sync/atomic"'],
    ['dieErr  error', 'dieErr  atomic.Value'],
    ['s.dieErr = net.ErrClosed', 's.dieErr.Store(net.ErrClosed)'],
    ['s.dieErr = err', 's.dieErr.Store(err)'],
    [
      'if n == 0 && s.dieErr != nil {\n\t\terr = s.dieErr',
      'if n == 0 {\n\t\tif closed, ok := s.dieErr.Load().(error); ok {\n\t\t\terr = closed\n\t\t}'
    ],
    [
      'if s.dieErr != nil {\n\t\treturn 0, s.dieErr',
      'if closed, ok := s.dieErr.Load().(error); ok {\n\t\treturn 0, closed'
    ],
    ['return s.dieErr\n', 'return s.dieErr.Load().(error)\n'],
    ['return s.sess.streamClosed(s.id)', 'return err'],
    [
      /if once \{\n\t\tif s\.dieHook != nil \{\n\t\t\ts\.dieHook\(\)\n\t\t\ts\.dieHook = nil\n\t\t\}\n\t\treturn err/,
      'if once {\n\t\terr = s.sess.streamClosed(s.id)\n\t\tif s.dieHook != nil {\n\t\t\ts.dieHook()\n\t\t\ts.dieHook = nil\n\t\t}\n\t\treturn err'
    ],
    ['err != nil && s.sess.peerVersion >= 2', 'err != nil && s.sess.peerVersion.Load() >= 2'],
    ['once && s.sess.peerVersion >= 2', 'once && s.sess.peerVersion.Load() >= 2']
  );
  patchSource(
    'hub/route/proxies.go',
    [
      '"github.com/metacubex/mihomo/tunnel"',
      '"github.com/metacubex/mihomo/transport/anytls/session"\n\t"github.com/metacubex/mihomo/tunnel"'
    ],
    [
      'func getProxies(w http.ResponseWriter, r *http.Request) {',
      'func getProxies(w http.ResponseWriter, r *http.Request) {\n\tif r.URL.Query().Get("view") == "youyu" {\n\t\tgetDesktopCatalog(w, r)\n\t\treturn\n\t}'
    ],
    [
      'context.WithTimeout(context.Background(), time.Millisecond*time.Duration(timeout))',
      'context.WithTimeout(r.Context(), time.Millisecond*time.Duration(timeout))'
    ],
    [
      '\tdelay, err := proxy.URLTest(ctx, url, expectedStatus)',
      `	if query.Get("view") == "youyu" {
		ctx = session.WithFreshSession(ctx)
		proxy = desktopProbeProxy(proxy, query.Get("ifProviders"))
		if proxy == nil {
			render.Status(r, http.StatusConflict)
			render.JSON(w, r, ErrBadRequest)
			return
		}
	}
	delay, err := proxy.URLTest(ctx, url, expectedStatus)
	if query.Get("view") == "youyu" && err == nil && delay == 0 {
		delay = 1
	}`
    ]
  );
  patchSource('hub/route/provider.go', [
    'func getProviders(w http.ResponseWriter, r *http.Request) {',
    'func getProviders(w http.ResponseWriter, r *http.Request) {\n\tif r.URL.Query().Get("view") == "youyu-http" {\n\t\tgetDesktopHTTPProviders(w, r)\n\t\treturn\n\t}'
  ]);
  // A canceled check must neither leave a TLS handshake running nor mark
  // the outbound as dead. Actual deadline expiry remains a failed probe.
  patchSource(
    'adapter/adapter.go',
    ['\t\talive := err == nil', '\t\tif ctx.Err() == context.Canceled {\n\t\t\treturn\n\t\t}\n\t\talive := err == nil'],
    [
      '\treq, err := http.NewRequest(http.MethodHead, url, nil)',
      '\tstop := context.AfterFunc(ctx, func() { _ = instance.Close() })\n\tdefer stop()\n\treq, err := http.NewRequest(http.MethodHead, url, nil)'
    ]
  );
  const dialStart = '\tremoteConn, err := retry(ctx, func(ctx context.Context) (remoteConn C.Conn, err error) {';
  const dialResult =
    '\t\tlogMetadataErr(metadata, rule, proxy, err)\n\t})\n\tif err != nil {\n\t\treturn\n\t}\n\tlogMetadata(metadata, rule, remoteConn)';
  patchSource(
    'config/config.go',
    ['type RawConfig struct {', 'type RawConfig struct {\n\tYouYuOwner string `yaml:"youyu-owner"`'],
    ['type Config struct {', 'type Config struct {\n\tYouYuOwner string'],
    ['config.Proxies = proxies', 'config.YouYuOwner = rawCfg.YouYuOwner\n\tconfig.Proxies = proxies']
  );
  patchSource(
    'hub/executor/executor.go',
    ['updateProxies(cfg.Proxies, cfg.Providers)', 'updateProxies(cfg.Proxies, cfg.Providers, cfg.YouYuOwner)'],
    [
      'func updateProxies(proxies map[string]C.Proxy, providers map[string]P.ProxyProvider) {',
      'func updateProxies(proxies map[string]C.Proxy, providers map[string]P.ProxyProvider, owner string) {'
    ],
    ['tunnel.UpdateProxies(proxies, providers)', 'tunnel.UpdateProxies(proxies, providers, owner)']
  );
  patchSource('constant/metadata.go', [
    'type Metadata struct {',
    'type Metadata struct {\n\tYouYuOwner string `json:"-"`'
  ]);
  // Stamp the actual first adapter. A named DIRECT alias can sit behind a selector.
  patchSource(
    'adapter/outbound/base.go',
    ['type conn struct {', 'func (c *conn) YouYuProxied() bool {return c.proxied}\ntype conn struct {\n\tproxied bool'],
    [
      'type packetConn struct {',
      'func (c *packetConn) YouYuProxied() bool {return c.proxied}\ntype packetConn struct {\n\tproxied bool'
    ],
    [
      'cc := &conn{N.NewExtendedConn(c)',
      'cc := &conn{a.Type()>=C.Shadowsocks && a.Type()<=C.GostRelay,N.NewExtendedConn(c)'
    ],
    ['cpc := &packetConn{epc,', 'cpc := &packetConn{a.Type()>=C.Shadowsocks && a.Type()<=C.GostRelay,epc,']
  );
  patchSource(
    'tunnel/statistic/tracker.go',
    ['type TrackerInfo struct {', 'type TrackerInfo struct {\n\tusage *desktopMeter'],
    ['manager.Join(t)', 'if pushToManager { t.usage = newDesktopMeter(conn, metadata) }\n\tmanager.Join(t)'],
    ['manager.Join(ut)', 'if pushToManager { ut.usage = newDesktopMeter(conn, metadata) }\n\tmanager.Join(ut)']
  );
  patchSource(
    'tunnel/statistic/manager.go',
    ['type Manager struct {', 'type Manager struct {\n\tusage desktopLedger'],
    ['m.connections.Delete(c.ID())', 'm.connections.Delete(c.ID())\n\tm.usage.count(c.Info(),time.Now().Unix()/3600)']
  );
  const updateProxies = 'func UpdateProxies(newProxies map[string]C.Proxy, newProviders map[string]P.ProxyProvider) {';
  patchSource(
    'tunnel/tunnel.go',
    [dialStart, '\tdesktopDial := beginDesktopDial(proxy)\n' + dialStart],
    [dialResult, dialResult.replace('\n\tif err', '\n\tdesktopDial.finish(proxy, remoteConn, err)\n\tif err')],
    [
      updateProxies,
      updateProxies.replace('Provider) {', 'Provider, owners ...string) {') +
        '\n\tnextGroups := indexDesktopGroups(newProxies)\n\tdesktopFailures.Store(nil)\n\tresetDesktopDials()'
    ],
    [
      '\tproxies = newProxies',
      '\tproxies = newProxies\n\tdesktopGroups = nextGroups\n\tdesktopOwner = ""\n\tif len(owners)>0 {desktopOwner=owners[0]}'
    ],
    ['\tvar rematchChain []string', '\tmetadata.YouYuOwner=desktopOwner\n\tvar rematchChain []string'],
    [
      '\t\tproxy = proxies["GLOBAL"]',
      '\t\tconfigMux.RLock()\n\t\tmetadata.YouYuOwner=desktopOwner\n\t\tproxy = proxies["GLOBAL"]\n\t\tconfigMux.RUnlock()'
    ]
  );
  patchSource(
    'component/fakeip/pool.go',
    ['ip := p.get(host)\n\tp.store.PutByHost(host, ip)\n\treturn ip', 'return p.get(host)'],
    [
      'if p.cycle || p.store.Exist(p.offset) {',
      `if disk, ok := p.store.(*cachefileStore); ok {
		if err := disk.cache.CommitMapping(host, p.offset, offsetKey, cycleKey, p.cycle); err != nil {
			return netip.Addr{}
		}
		return p.offset
	}
	if p.cycle || p.store.Exist(p.offset) {`
    ],
    ['p.store.PutByIP(p.offset, host)', 'p.store.PutByIP(p.offset, host)\n\tp.store.PutByHost(host, p.offset)'],
    ...['FlushFakeIP() error', 'StoreState()'].map((method) => {
      const signature = 'func (p *Pool) ' + method + ' {';
      return [signature, signature + '\n\tp.mux.Lock()\n\tdefer p.mux.Unlock()'];
    })
  );
  for (const pool of ['fakePool', 'fakePool6']) {
    const lookup = 'ip := ' + pool + '.Lookup(host)';
    patchSource('dns/middleware.go', [
      lookup,
      lookup +
        '\n\t\t\t\tif !ip.IsValid() {\n\t\t\t\t\tlog.Warnln("[DNS] fake IP cache commit failed")\n\t\t\t\t\treturn new(D.Msg).SetRcode(r, D.RcodeServerFailure), nil\n\t\t\t\t}'
    ]);
  }
  const rangeManager = 'func (m *Manager) Range(f func(c Tracker) bool) {';
  patchSource('tunnel/statistic/manager.go', [
    rangeManager,
    'func (m *Manager) ActiveCount() int { return m.connections.Size() }\n\n' + rangeManager
  ]);
  patchSource(
    'tunnel/statistic/manager.go',
    ['type Manager struct {', 'type Manager struct {\n\trates rateHistory'],
    [
      'func (m *Manager) ResetStatistic() {',
      'func (m *Manager) ResetStatistic() {\n\tm.rates.Lock()\n\tdefer m.rates.Unlock()\n\tm.rates.at, m.rates.count, m.rates.next = 0, 0, 0'
    ],
    [
      'for range ticker.C {',
      'adjust := m.desktopMemoryController()\n\tm.sampleRates(time.Now().UnixMilli())\n\tfor range ticker.C {\n\t\tm.sampleRates(time.Now().UnixMilli())\n\t\tadjust()'
    ]
  );
  patchSource('tunnel/statistic/manager.go', [
    '\t\tadjust()',
    '\t\tm.rotateUsage(time.Now().Unix()/3600)\n\t\tadjust()'
  ]);
  const outboundRoutes = 'r.Post("/bandwidth", measureBandwidth)\n\t\tr.Post("/region", measureRegion)';
  for (const [file, anchor, extra] of [
    [
      'proxies.go',
      'r.Get("/delay", getProxyDelay)',
      '\t' + outboundRoutes + '\n\t\tr.Post("/update", openDesktopUpdate)'
    ],
    ['provider.go', 'r.Get("/healthcheck", getProxyDelay)', '\t' + outboundRoutes],
    [
      'connections.go',
      'r.Get("/", getConnections)',
      'r.Get("/summary", getConnectionSummary)\n\tr.Get("/route", getProbeRoute)\n\tr.Get("/preview", desktopConnectionHandler(true))\n\tr.Get("/desktop", desktopConnectionHandler(false))\n\tr.Delete("/group", deleteConnectionsByGroup)'
    ]
  ]) {
    patchSource('hub/route/' + file, [anchor, anchor + '\n\t' + extra]);
  }

  // The release contains the source actually compiled, including the changes
  // to both parsers and the controller, with reproducible archive ordering and timestamps.
  const sourceBundle = join(here, '.cache/runtime/mihomo-source.tar.gz');
  const archive = join(work, 'source.tar.gz');
  const recipe = readFileSync(import.meta.filename);
  const recipeHash = createHash('sha256').update(recipe).digest('hex');
  const notes = [
    'Mihomo v' + manifest.version + ' for YouYu',
    'Upstream ' + manifest.repositoryUrl + ' at ' + manifest.tagCommit,
    'Original SHA256 ' + srcInfo.sha256,
    'Use the included go.mod and go.sum from resources/mihomo/deps for both platforms. Go 1.27.5 or newer is required.',
    'The separate test/ module uses pinned Moby SDK dependencies and local image IDs. See test/README.md.',
    'YouYu retains all client outbounds and enables gVisor. Only the following server listeners are removed.',
    'Inbound: ' + prunedInbounds.map(([key]) => key).join(', '),
    'YouYu managed stdin: main.go returns 78 on parse errors and ignores SIGHUP to prevent replay of old data.',
    'On macOS youyu_parent_darwin.go terminates a managed core when its desktop lifetime pipe closes.',
    'AnyTLS returns idle sessions to pending dials on the same client. Desktop latency checks use independent sessions.',
    'adapter/outboundgroup/parser.go lets hidden URLTest groups opt into shared probe history without a second scheduled sweep.',
    'common/structure/youyu_proxy.go caches outbound field metadata for exact keys. Other maps use upstream decoding.',
    'config/youyu_policy.go decodes large managed JSON policies while preserving YAML parsing for runtime settings.',
    'hub/executor/executor.go signals readiness after the tunnel starts handling user traffic. Configuration changes use the authenticated API.',
    'Managed URL tests can retain a healthy outlet while it carries a bidirectional TCP connection in the same group.',
    'YouYu adds compact group, node and versioned HTTP provider views in hub/route/youyu_catalog.go.',
    'dns/youyu_system.go prioritizes system DNS for direct lookups and separates cached or pending answers across network changes.',
    'transport/anytls/youyu_diagnostic.go and session/youyu_pool.go report dial stages and reuse at debug level without identifying endpoints.',
    'URL tests follow request cancellation in hub/route/proxies.go and adapter/adapter.go.',
    'YouYu adds POST /bandwidth and /region beside the proxy delay routes in hub/route/proxies.go and provider.go.',
    'YouYu adds authenticated POST /proxies/{name}/update for fixed official hosts via a concrete non-direct outbound.',
    'YouYu adds summary, single-route, top-24 preview, desktop detail reads and DELETE /connections/group in hub/route/connections.go and youyu_connections.go.',
    'YouYu tags the accepted route with its opaque profile ID and aggregates proxied tracker counters by hour, process, host and leaf for acknowledged desktop samples.',
    'tunnel/youyu_routes.go indexes groups on UpdateProxies. tunnel/statistic/manager.go exposes the active map count, samples 60 seconds of local rates and adjusts the managed memory target on its existing tick.',
    'tunnel/tunnel.go aggregates final TCP outcomes per outbound using tunnel/youyu_health.go. A fixed hint wakes the desktop on a burst. No destination is retained.',
    'component/fakeip commits both directions and its allocation cursor in one durable transaction. DNS returns SERVFAIL if the commit fails.',
    'Source and local TLS tests are in hub/route/youyu_bandwidth*.go.',
    'adapter/outbound/wireguard.go brings the userspace device up synchronously before accepting the first packet.',
    'The client WireGuard round trip in config/youyu_wireguard_test.go uses only loopback sockets.',
    'Rebuild with CGO_ENABLED=0 and GOOS/GOARCH set to windows/amd64 or darwin/arm64.',
    'go build -tags with_gvisor -mod=readonly -buildvcs=false -trimpath -ldflags "-s -w -buildid= -X github.com/metacubex/mihomo/constant.Version=v' +
      manifest.version +
      '" .',
    'The application repository contains the build recipe in native/mygo/product/build-mihomo-lean.mjs.',
    'Recipe SHA256 ' + recipeHash,
    ''
  ];
  writeFileSync(join(workSrc, 'YouYu-build.txt'), notes.join('\n'));
  writeFileSync(join(workSrc, 'YouYu-build.mjs'), recipe);
  writeFileSync(join(workSrc, 'YouYu-manifest.json'), readFileSync(manifestPath));
  execFileSync('go', ['run', '-mod=readonly', './cmd/mihomosource', workSrc, archive], {
    cwd: here,
    windowsHide: true,
    stdio: 'inherit'
  });
  // Validate runs these tests on the verified source archive alongside desktop
  // checks, before the cache can be saved. Independent release builds test here.
  if (process.env.GITHUB_WORKFLOW !== 'Validate')
    execFileSync(
      'go',
      [
        'test',
        '-tags',
        tags,
        '-mod=readonly',
        '-trimpath',
        '-run',
        '^TestYouYu',
        './adapter/outboundgroup',
        './component/fakeip',
        './dns',
        './hub/route',
        './tunnel',
        './tunnel/statistic',
        './config'
      ],
      {
        cwd: workSrc,
        stdio: 'inherit',
        windowsHide: true,
        env: { ...process.env, CGO_ENABLED: '0' }
      }
    );
  const buildTmp = join(work, windows ? 'mihomo-lean.exe' : 'mihomo-lean');
  const ldflags = `-s -w -buildid= -X github.com/metacubex/mihomo/constant.Version=v${manifest.version}`;
  execFileSync(
    'go',
    ['build', '-tags', tags, '-mod=readonly', '-buildvcs=false', '-trimpath', '-ldflags', ldflags, '-o', buildTmp, '.'],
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
  for (const [name, digest] of Object.entries(moduleSha256)) {
    if ((await sha256File(join(workSrc, name))) !== digest) throw new Error('内核构建期间依赖文件发生变化: ' + name);
  }
  const size = statSync(buildTmp).size;
  const sha256 = await sha256File(buildTmp);
  const versionOutput = execFileSync(buildTmp, ['-v'], { encoding: 'utf8', windowsHide: true }).trim();
  const target = windows ? 'windows amd64' : 'darwin arm64';
  if (
    !versionOutput.startsWith('Mihomo Meta v' + manifest.version + ' ' + target + ' ') ||
    !versionOutput.includes('with_gvisor') ||
    versionOutput.includes('no_tailscale')
  )
    throw new Error('构建出的内核与目标不符');
  try {
    renameSync(buildTmp, outputBin);
  } catch (error) {
    // Windows can still hold the image just executed for -v. Keep the old
    // cache intact until a byte-identical, unexecuted file can replace it.
    if (!windows || error.code !== 'EBUSY') throw error;
    const staged = join(work, 'verified.tmp');
    copyFileSync(buildTmp, staged, constants.COPYFILE_EXCL);
    if ((await sha256File(staged)) !== sha256) throw new Error('内核暂存文件校验失败', { cause: error });
    renameSync(staged, outputBin);
  }
  renameSync(archive, sourceBundle);
  const meta = {
    version: manifest.version,
    project: manifest.project,
    tagCommit: manifest.tagCommit,
    sourceArchiveUrl: srcInfo.upstreamUrl,
    sourceArchiveSha256: srcInfo.sha256,
    sourceArchiveSize: srcInfo.size,
    buildProfile: windows ? 'windows-x64-client-gvisor' : 'mac-arm64-client-gvisor',
    buildTags: manifest.buildTags,
    prunedOutbounds: [],
    prunedInbounds: prunedInbounds.map(([k]) => k),
    binarySize: size,
    binarySha256: sha256,
    versionOutput,
    license: 'Mihomo-LICENSE.txt',
    recipeSha256: recipeHash,
    controllerSha256,
    moduleSha256,
    correspondingSourceSha256: await sha256File(sourceBundle),
    correspondingSourceSize: statSync(sourceBundle).size
  };
  writeFileSync(outputMeta, JSON.stringify(meta, null, 2) + '\n', { mode: 0o600 });
  console.log(
    `Lean Mihomo ${manifest.version} built: ${(size / 1048576).toFixed(2)} MiB (${size} B), sha256=${sha256}`
  );
} finally {
  // Keep the original build error if cleanup also fails. Never follow a
  // changed parent or a redirected work directory out of the checkout.
  try {
    const source = realpathSync(work);
    const cache = join(realpathSync(root), 'native', 'mygo', '.cache', 'mihomo-src');
    if (source === join(cache, basename(work))) {
      rmSync(source, { recursive: true, force: true });
    } else {
      console.error('内核临时目录越界，已保留原件');
      process.exitCode = 1;
    }
  } catch (error) {
    console.error('未能清理内核临时目录', error.code || error.message);
    process.exitCode = 1;
  }
}
