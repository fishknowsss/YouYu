import { it, expect } from 'vitest';
import { deploymentPins, diagnosticEnvironment, diagnose } from '../../scripts/release-phase.mjs';
import { downloadVersion } from '../../scripts/check-download-worker.mjs';
import { transferReport } from '../../scripts/release-http.mjs';
import { describeEffectiveProxy } from '../../scripts/verify-remote-release.mjs';

const site = '12345678-1234-1234-1234-123456789abc';
const download = 'bbbbbbbb-4321-4321-4321-0123456789ab';

it('requires separate exact Worker versions before publication', () => {
  const env = { YOUYU_SITE_VERSION: site, YOUYU_DOWNLOAD_VERSION: download };
  expect(deploymentPins(env, true)).toEqual({ expectedVersion: site, expectedDownloadVersion: download });
  expect(deploymentPins({}, false)).toEqual({});
  for (const wrong of [
    {},
    { YOUYU_DOWNLOAD_VERSION: download },
    { YOUYU_SITE_VERSION: site },
    { ...env, YOUYU_SITE_VERSION: download },
    { ...env, YOUYU_SITE_VERSION: 'invalid' }
  ])
    expect(() => deploymentPins(wrong, true)).toThrow();
});

it('matches one download deployment, never an older one or the site Worker', () => {
  const entry = JSON.stringify({ type: 'deploy', worker_name: 'youyu-download', version_id: download });
  expect(downloadVersion('{}\n' + entry + '\n')).toBe(download);
  for (const bad of [
    '',
    entry + '\n' + entry,
    entry.replace('youyu-download', 'youyu-site'),
    entry.replace(download, 'invalid')
  ])
    expect(() => downloadVersion(bad)).toThrow();
});

it('keeps byte and phase diagnostics without echoing addresses, redirects or curl stderr', () => {
  const row = transferReport(
    'https://github.com/repo?secret',
    'curl: bad secret\nyouyu-transfer 200 0.005 0.205 0.500 0.900 60.000 5000 2 300000 1\n',
    28,
    60300
  );
  expect(row).toMatchObject({
    host: 'github.com',
    stage: 'transfer',
    dnsMs: 5,
    tcpMs: 200,
    tlsMs: 295,
    firstByteMs: 900,
    transferMs: 59100,
    bytes: 300000,
    redirects: 1,
    code: 28
  });
  expect(JSON.stringify(row)).not.toContain('secret');
  expect(transferReport('https://private.invalid/', 'curl: no proxy', 6, 100)).toMatchObject({
    host: 'other',
    stage: 'dns'
  });
  expect(transferReport('https://github.com/', 'youyu-transfer 000 0.001 0.010 0 0 10 0 0 0 0', 28, 10001).stage).toBe(
    'tls'
  );
  expect(describeEffectiveProxy({ HTTPS_PROXY: 'http://private:password@worker.private.invalid:7777' }).label).toBe(
    'HTTPS_PROXY http://[proxy]'
  );
});

it('uses the requested diagnostic path only in subprocesses and preserves both errors', async () => {
  const env = { https_proxy: 'http://proxy', ALL_PROXY: 'other', No_Proxy: 'local', Path: 'system' };
  const direct = diagnosticEnvironment(['--direct'], env);
  expect(direct).toEqual({ NO_PROXY: '*', Path: 'system' });
  expect(diagnosticEnvironment([], env)).toEqual(env);
  expect(env.https_proxy).toBe('http://proxy');
  expect(() => diagnosticEnvironment(['--proxy'], env)).toThrow();
  const steps = [];
  const error = await diagnose([
    async () => {
      await Promise.resolve();
      steps.push('channel');
      throw new Error('first');
    },
    async () => {
      steps.push('patch');
      throw new Error('second');
    }
  ]).catch((e) => e);
  expect(steps).toEqual(['channel', 'patch']);
  expect(error.errors.map((e) => e.message)).toEqual(['first', 'second']);
});

it('retains earlier numeric curl errors even when a later download succeeds', () => {
  const summary = transferReport(
    'https://dl.fishknowsss.com/updates/',
    'curl: (28) private-value\ncurl: (56) token\nyouyu-transfer 200 0.1 0.2 0.3 0.4 0.5 123 2 300 0',
    0,
    1234
  );
  expect(summary.earlierCurlErrors).toEqual([28, 56]);
  expect(summary.status).toBe(200);
  expect(JSON.stringify(summary)).not.toMatch(/private-value|token/);
});
