import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { existsSync } from 'node:fs';
import { mkdtemp, rm } from 'node:fs/promises';
import { createServer } from 'node:http';
import { createServer as createSocketServer } from 'node:net';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { expect, it } from 'vitest';
import { saveSubscriptionSettings, updateSubscriptionNodes } from '../../src/main/appActions';
import { createLifecycleController } from '../../src/main/lifecycle';
import { createMihomoApiClient } from '../../src/main/mihomo/api';
import { createMihomoRuntime } from '../../src/main/mihomo/process';
import type { AppSettings } from '../../src/main/storage/settings';
import type { AppSnapshot } from '../../src/shared/ipc';

const binaryPath = resolve('resources/mihomo/win-x64/mihomo.exe');

it.runIf(process.platform === 'win32' && existsSync(binaryPath))(
  'switches isolated providers, rejects broken candidates and refreshes an entire mixed subscription',
  async () => {
    let sourceVersion = 'A';
    let usedProviderOffline = false;
    let baseUrl = '';
    const calls = new Map<string, number>();
    let bPreflightCalls = 0;
    let bProviderServed = false;
    const server = createServer((request, response) => {
      const path = request.url ?? '';
      calls.set(path, (calls.get(path) ?? 0) + 1);
      response.setHeader('Content-Type', 'text/yaml');
      const preflight = request.headers['sec-fetch-mode'] === 'cors';
      if ((path === '/a' || path === '/b') && preflight) {
        if (path === '/b') bPreflightCalls += 1;
        response.writeHead(503).end();
      } else if (path === '/a' || path === '/b') {
        if (path === '/b') bProviderServed = true;
        response.end(inlineNode(path === '/a' ? 'Fixture-A' : 'Fixture-B'));
      } else if (path === '/invalid') {
        response.end(inlineNode('Broken', 'unknown-proxy-type'));
      } else if (path === '/mixed') {
        const name = 'Inline-' + sourceVersion;
        response.end(
          inlineNode(name) +
            'proxy-providers:\n' +
            '  used: {type: http, url: "' +
            baseUrl +
            '/used", path: ./providers/used.yaml}\n' +
            '  unused: {type: http, url: "' +
            baseUrl +
            '/unused", path: ./providers/unused.yaml}\n' +
            'proxy-groups:\n  - {name: 节点选择, type: select, proxies: [' +
            name +
            '], use: [used]}\n' +
            'rules: ["MATCH,节点选择"]\n'
        );
      } else if (path === '/used' && usedProviderOffline) {
        response.writeHead(503).end();
      } else {
        response.end(inlineNode((path === '/used' ? 'Used-' : 'Unreachable-') + sourceVersion));
      }
    });
    server.listen(0, '127.0.0.1');
    await once(server, 'listening');
    const address = server.address();
    if (!address || typeof address === 'string') throw new Error('test server has no listening port');
    baseUrl = 'http://127.0.0.1:' + address.port;
    const initialUrl = baseUrl + '/a';
    const userDataDir = await mkdtemp(join(tmpdir(), 'youyu-subscription-test-'));
    let settings: AppSettings = {
      settingsVersion: 6,
      subscriptionUrl: initialUrl,
      localSubscriptionUrl: initialUrl,
      controllerSecret: 'fixture-controller-secret',
      mode: 'rule',
      strategy: 'direct',
      ruleProfile: 'subscription',
      selectedNode: '',
      systemProxyEnabled: false,
      dnsEnhanced: false,
      snifferEnabled: false,
      tunEnabled: false,
      strictRouteEnabled: true,
      allowLan: false,
      subscriptionRefreshIntervalHours: 0
    };
    const ports = { mixedPort: await freePort(), controllerPort: await freePort() };
    const launch = (file: string, args: string[]) => spawn(file, args, { windowsHide: true });
    const mihomo = createMihomoRuntime({
      binaryPath,
      userDataDir,
      readSettings: async () => settings,
      getPorts: () => ports,
      spawnProcess: launch,
      spawnValidationProcess: launch
    });
    const noop = async () => undefined;
    const lifecycle = createLifecycleController({ mihomo, proxy: { enable: noop, restore: noop, repair: noop } });
    const api = createMihomoApiClient({ secret: settings.controllerSecret, controllerPort: ports.controllerPort });
    const nodes = async () => (await api.listNodes()).map((node) => node.name).sort();
    const deps = {
      settingsStore: {
        read: async () => settings,
        update: async (next: { subscriptionUrl?: string }) => {
          const url = next.subscriptionUrl ?? settings.localSubscriptionUrl;
          settings = { ...settings, subscriptionUrl: url, localSubscriptionUrl: url };
          return settings;
        }
      },
      lifecycle,
      runtime: lifecycle,
      subscription: {
        usesManagedProvider: mihomo.usesManagedSubscriptionProvider!,
        prepareRefresh: mihomo.prepareSubscriptionRefresh!,
        restore: () => lifecycle.start()
      },
      createMihomoApi: () => api,
      createSnapshot: async () =>
        ({ nodes: await api.listNodes(), subscriptionUrl: settings.subscriptionUrl }) as AppSnapshot
    };

    try {
      await lifecycle.start();
      await expect(nodes()).resolves.toEqual(['Fixture-A']);
      await saveSubscriptionSettings(deps, baseUrl + '/b');
      await expect(nodes()).resolves.toEqual(['Fixture-B']);
      expect(bPreflightCalls).toBe(2);
      expect(bProviderServed).toBe(true);

      await expect(saveSubscriptionSettings(deps, baseUrl + '/invalid')).rejects.toThrow('validation failed');
      expect(settings.subscriptionUrl).toBe(baseUrl + '/b');
      expect(lifecycle.getStatus()).toBe('running');
      await expect(nodes()).resolves.toEqual(['Fixture-B']);

      await saveSubscriptionSettings(deps, baseUrl + '/mixed');
      await expect(nodes()).resolves.toEqual(['Inline-A', 'Used-A']);
      sourceVersion = 'B';
      await updateSubscriptionNodes(deps);
      await expect(nodes()).resolves.toEqual(['Inline-B', 'Used-B']);
      expect(calls.get('/mixed')).toBe(2);

      sourceVersion = 'C';
      usedProviderOffline = true;
      await expect(updateSubscriptionNodes(deps)).rejects.toThrow('503');
      expect(lifecycle.getStatus()).toBe('running');
      await expect(nodes()).resolves.toEqual(['Inline-B', 'Used-B']);
    } finally {
      await mihomo.stop();
      server.closeAllConnections();
      await new Promise<void>((done) => server.close(() => done()));
      await rm(userDataDir, { recursive: true, force: true, maxRetries: 3 });
    }
  },
  20_000
);

function inlineNode(name: string, type = 'socks5'): string {
  return 'proxies:\n  - {name: ' + name + ', type: ' + type + ', server: 127.0.0.1, port: 1}\n';
}

async function freePort(): Promise<number> {
  const socket = createSocketServer();
  socket.listen(0, '127.0.0.1');
  await once(socket, 'listening');
  const address = socket.address();
  await new Promise<void>((done) => socket.close(() => done()));
  if (!address || typeof address === 'string') throw new Error('test socket has no port');
  return address.port;
}
