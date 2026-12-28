import { createHash } from 'node:crypto';
import { spawn } from 'node:child_process';
import { mkdir, readFile, readdir, mkdtemp, rm, stat, writeFile } from 'node:fs/promises';
import { join, resolve } from 'node:path';
import { tmpdir } from 'node:os';
import { fileURLToPath } from 'node:url';
import { createRequire } from 'node:module';
import packageJson from '../package.json' with { type: 'json' };
import { deltaFile } from './update-deltas.mjs';
import { fixedPublicAssets, legacyRelease, verifyReleaseSha256Manifest } from './release-sha256-manifest.mjs';

const repository = 'fishknowsss/YouYu';
const apiBaseUrl = `https://api.github.com/repos/${repository}/releases`;
const edgeMirrorBaseUrl = 'https://dl.fishknowsss.com';
const edgeLatestFeeds = ['latest-windows-x64.json', 'latest-mac-arm64.json'];
const sites = ['https://youyu.fishknowsss.com', 'https://fishknowsss.github.io/YouYu'];
const defaultEdgeRetryIntervalMs = 5_000;
const defaultEdgeRetryTimeoutMs = 75_000;
const defaultSleep = (ms) => new Promise((resolvePromise) => setTimeout(resolvePromise, ms));
const preflightBytes = 2 * 1024 * 1024;
const defaultMinimumBytesPerSecond = 64 * 1024;
const expectedChannelAssets = ['latest.yml', 'latest-in.yml', 'latest-no.yml'];

export function getExpectedPublicAssetNames(version, sourceName) {
  assertVersion(version);
  return [...fixedPublicAssets(version), sourceName, 'SHA256SUMS.txt'].sort();
}

export function resolveReleaseSourceArchiveName(names, version) {
  assertVersion(version);
  const pattern = new RegExp(`^YouYu-${escapeRegExp(version)}-Mihomo-v[0-9A-Za-z.-]+-source\\.tar\\.gz$`);
  const matches = names.filter((name) => typeof name === 'string' && pattern.test(name));
  if (matches.length !== 1) throw new Error(`Expected exactly one Mihomo source archive, found ${matches.length}`);
  return matches[0];
}

export function describeEffectiveProxy(environment = process.env) {
  const entry = [
    ['HTTPS_PROXY', environment.HTTPS_PROXY ?? environment.https_proxy],
    ['HTTP_PROXY', environment.HTTP_PROXY ?? environment.http_proxy],
    ['ALL_PROXY', environment.ALL_PROXY ?? environment.all_proxy]
  ].find(([, value]) => typeof value === 'string' && value.trim());
  if (!entry) return { label: '未配置代理环境变量，将使用默认网络路由', proxyConfigured: false };

  const [name, rawValue] = entry;
  try {
    const url = new URL(rawValue);
    const host = url.hostname.replace(/^\[|\]$/g, '');
    const authority = url.port ? `${host}:${url.port}` : host;
    return { label: `${name} ${url.protocol}//${authority}`, proxyConfigured: true };
  } catch {
    return { label: `${name} 已配置（地址格式未识别）`, proxyConfigured: true };
  }
}

export function validateReleaseAssetNames(release, expectedNames, expectedTag) {
  if (!release || typeof release !== 'object' || !Array.isArray(release.assets)) {
    throw new Error('GitHub Release API response does not contain an asset list');
  }
  if (release.draft) throw new Error('GitHub Release is still a draft');
  if (release.prerelease) throw new Error('GitHub Release is marked as a prerelease');
  if (expectedTag && release.tag_name !== expectedTag) {
    throw new Error(`Remote release tag is ${String(release.tag_name)}`);
  }
  const actualNames = release.assets
    .map((asset) => asset?.name)
    .filter((name) => typeof name === 'string')
    .sort();
  if (JSON.stringify(actualNames) !== JSON.stringify([...expectedNames].sort())) {
    throw new Error(
      `Remote release asset list mismatch\nexpected: ${expectedNames.join(', ')}\nactual: ${actualNames.join(', ')}`
    );
  }
  if (expectedTag) {
    for (const asset of release.assets) {
      if (!Number.isSafeInteger(asset.size) || asset.size < 1) {
        throw new Error(`${asset.name} has invalid remote size metadata`);
      }
      let downloadUrl;
      try {
        downloadUrl = new URL(asset.browser_download_url);
      } catch {
        throw new Error(`${asset.name} has invalid download URL`);
      }
      const expectedPath = `/${repository}/releases/download/${expectedTag}/${asset.name}`;
      if (
        downloadUrl.protocol !== 'https:' ||
        downloadUrl.host !== 'github.com' ||
        downloadUrl.username ||
        downloadUrl.password ||
        downloadUrl.pathname !== expectedPath ||
        downloadUrl.search ||
        downloadUrl.hash
      ) {
        throw new Error(`${asset.name} has invalid download URL`);
      }
    }
  }
  return release.assets;
}

export function validateChannelMetadata(name, source, version, expectedInstaller) {
  // Runtime-only CI uses the network preflight without installing the desktop toolchain.
  const metadata = createRequire(import.meta.url)('yaml').parse(source);
  if (!metadata || typeof metadata !== 'object') throw new Error(`${name} is not valid update metadata`);
  if (String(metadata.version) !== version) throw new Error(`${name} points to version ${String(metadata.version)}`);
  const installerName = resolveChannelInstallerName(name, version);
  const files = Array.isArray(metadata.files) ? metadata.files : [];
  const fileUrls = files.map((file) => file?.url);
  if (metadata.path !== installerName) {
    throw new Error(`${name} does not point to ${installerName}`);
  }
  if (JSON.stringify(fileUrls) !== JSON.stringify([installerName])) {
    throw new Error(`${name} files do not contain only ${installerName}`);
  }
  if (
    !expectedInstaller ||
    typeof expectedInstaller.sha512 !== 'string' ||
    !Number.isSafeInteger(expectedInstaller.size)
  ) {
    throw new Error(`${name} expected installer metadata is invalid`);
  }
  if (metadata.sha512 !== expectedInstaller.sha512)
    throw new Error(`${name} top-level SHA512 does not match installer`);
  if (files[0]?.sha512 !== expectedInstaller.sha512) throw new Error(`${name} file SHA512 does not match installer`);
  if (files[0]?.size !== expectedInstaller.size) throw new Error(`${name} file size does not match installer`);
}

export function resolveCurlRuntime(platform = process.platform) {
  return platform === 'win32'
    ? { command: 'curl.exe', platformArgs: ['--ssl-no-revoke'] }
    : { command: 'curl', platformArgs: [] };
}

export function parseCurlMetrics(output) {
  const match = output.trim().match(/http=(\d+) bytes=(\d+) speed=(\d+(?:\.\d+)?)$/);
  if (!match) throw new Error(`Unable to parse curl preflight metrics: ${output.trim() || 'empty output'}`);
  return { httpCode: Number(match[1]), bytes: Number(match[2]), bytesPerSecond: Number(match[3]) };
}

export function resolveGitHubApiEndpoint(value) {
  const url = new URL(value);
  if (url.protocol !== 'https:' || url.hostname !== 'api.github.com' || url.username || url.password) {
    throw new Error('GitHub API URL is invalid');
  }
  return `${url.pathname.replace(/^\/+/, '')}${url.search}`;
}

export async function preflightReleaseCdn({ temporaryDirectory, environment = process.env } = {}) {
  const ownedTemporaryDirectory = temporaryDirectory
    ? undefined
    : await mkdtemp(join(tmpdir(), 'youyu-cdn-preflight-'));
  const directory = temporaryDirectory ?? ownedTemporaryDirectory;
  try {
    const latestPath = join(directory, 'latest-release.json');
    await downloadGitHubApiFile(`${apiBaseUrl}/latest`, latestPath, environment);
    const latestRelease = JSON.parse(await readFile(latestPath, 'utf8'));
    const installer = latestRelease.assets?.find((asset) => /^YouYu-\d+\.\d+\.\d+-x64\.exe$/.test(asset?.name));
    if (!installer?.browser_download_url)
      throw new Error('Latest GitHub Release does not contain the standard installer');

    const probePath = join(directory, 'cdn-probe.bin');
    const result = await runCurl(
      [
        '--silent',
        '--show-error',
        '--fail',
        '--location',
        '--retry',
        '2',
        '--retry-all-errors',
        '--connect-timeout',
        '10',
        '--max-time',
        '35',
        '--max-filesize',
        String(preflightBytes),
        '--range',
        `0-${preflightBytes - 1}`,
        '--output',
        probePath,
        '--write-out',
        'http=%{http_code} bytes=%{size_download} speed=%{speed_download}',
        installer.browser_download_url
      ],
      environment,
      true
    );
    const metrics = parseCurlMetrics(result.stdout);
    const minimumBytesPerSecond = resolveMinimumBytesPerSecond(environment.YOUYU_RELEASE_MIN_CDN_BPS);
    if (metrics.httpCode !== 206 && metrics.httpCode !== 200) {
      throw new Error(`CDN preflight returned HTTP ${metrics.httpCode}`);
    }
    if (metrics.bytes < Math.min(preflightBytes, Number(installer.size) || preflightBytes)) {
      throw new Error(`CDN preflight received only ${metrics.bytes} bytes`);
    }
    if (metrics.bytesPerSecond < minimumBytesPerSecond) {
      throw new Error(
        `CDN route is too slow: ${formatRate(metrics.bytesPerSecond)} (minimum ${formatRate(minimumBytesPerSecond)})`
      );
    }
    return { ...metrics, route: describeEffectiveProxy(environment).label, assetName: installer.name };
  } catch (error) {
    const route = describeEffectiveProxy(environment).label;
    throw new Error(
      `GitHub CDN route preflight failed through ${route}. Keep the verified proxy environment and retry; do not force a direct route. ${formatError(error)}`,
      { cause: error }
    );
  } finally {
    if (ownedTemporaryDirectory) await rm(ownedTemporaryDirectory, { recursive: true, force: true });
  }
}

export async function verifyEdgeMirror({
  version,
  releaseDir,
  localManifest,
  localFeeds,
  temporaryDirectory,
  archive = false,
  downloadEdgeFile: downloadEdge = downloadEdgeFile,
  sleep = defaultSleep,
  now = Date.now,
  retryIntervalMs = defaultEdgeRetryIntervalMs,
  retryTimeoutMs = defaultEdgeRetryTimeoutMs,
  environment = process.env
}) {
  assertVersion(version);
  if (!Number.isFinite(retryIntervalMs) || retryIntervalMs < 0) {
    throw new Error(`Invalid edge retry interval: ${String(retryIntervalMs)}`);
  }
  if (!Number.isFinite(retryTimeoutMs) || retryTimeoutMs < 0) {
    throw new Error(`Invalid edge retry timeout: ${String(retryTimeoutMs)}`);
  }

  const expectedManifest = localManifest ?? (releaseDir ? await readFile(join(releaseDir, 'SHA256SUMS.txt')) : null);
  if (!expectedManifest) {
    throw new Error('Local SHA256SUMS.txt bytes are required to verify edge mirror');
  }

  const expectedFeeds = new Map();
  if (!archive) {
    for (const feedName of edgeLatestFeeds) {
      const provided = localFeeds instanceof Map ? localFeeds.get(feedName) : localFeeds?.[feedName];
      const bytes = provided ?? (releaseDir ? await readFile(join(releaseDir, feedName)) : null);
      if (!bytes) {
        throw new Error(`Local ${feedName} bytes are required to verify edge mirror`);
      }
      expectedFeeds.set(feedName, bytes);
    }
  }

  const edgeDir = join(temporaryDirectory, 'edge');
  await mkdir(edgeDir, { recursive: true });

  const startedAt = now();
  let sleptMs = 0;

  async function retryWithBudget(check) {
    let attempts = 0;
    while (true) {
      attempts += 1;
      try {
        return await check();
      } catch (error) {
        const elapsedMs = Math.max(now() - startedAt, sleptMs);
        const remainingMs = retryTimeoutMs - elapsedMs;
        if (remainingMs <= 0) {
          if (attempts > 1 && retryTimeoutMs > 0) {
            throw new Error(`Edge mirror did not converge within ${retryTimeoutMs}ms: ${formatError(error)}`, {
              cause: error
            });
          }
          throw error;
        }
        const waitMs = Math.min(retryIntervalMs, remainingMs);
        await sleep(waitMs);
        sleptMs += waitMs > 0 ? waitMs : remainingMs;
      }
    }
  }

  const edgeManifestUrl = `${edgeMirrorBaseUrl}/v${version}/SHA256SUMS.txt`;
  const edgeManifestPath = join(edgeDir, 'SHA256SUMS.txt');
  await retryWithBudget(async () => {
    await rm(edgeManifestPath, { force: true });
    await downloadEdge(edgeManifestUrl, edgeManifestPath, environment);
    const edgeManifest = await readFile(edgeManifestPath);
    if (!expectedManifest.equals(edgeManifest)) {
      throw new Error('Edge mirror SHA256SUMS.txt differs from the local manifest');
    }
  });

  const verifiedFeeds = [];
  if (!archive) {
    for (const feedName of edgeLatestFeeds) {
      const feedUrl = `${edgeMirrorBaseUrl}/latest/${feedName}`;
      const feedPath = join(edgeDir, feedName);
      const expectedFeedBytes = expectedFeeds.get(feedName);
      await retryWithBudget(async () => {
        await rm(feedPath, { force: true });
        await downloadEdge(feedUrl, feedPath, environment);
        const remoteFeedBytes = await readFile(feedPath);
        let feed;
        try {
          feed = JSON.parse(remoteFeedBytes.toString('utf8'));
        } catch (error) {
          throw new Error(`Edge mirror ${feedName} is not valid JSON: ${formatError(error)}`, { cause: error });
        }
        if (!feed || typeof feed !== 'object' || feed.version !== version) {
          throw new Error(`Edge mirror ${feedName} points to version ${String(feed?.version)}`);
        }
        if (!expectedFeedBytes.equals(remoteFeedBytes)) {
          throw new Error(`Edge mirror ${feedName} differs from the local signed feed`);
        }
      });
      verifiedFeeds.push(feedName);
    }
  }

  return { version, manifestMatched: true, verifiedFeeds };
}

export async function verifyRemoteRelease({
  version = packageJson.version,
  root = process.cwd(),
  archive = false,
  site = false,
  dependencies = {}
} = {}) {
  assertVersion(version);
  const {
    preflightReleaseCdn: runPreflight = preflightReleaseCdn,
    downloadGitHubApiFile: downloadApiFile = downloadGitHubApiFile,
    downloadLargeFile: downloadAsset = downloadLargeFile,
    verifyDeltaRange: checkRange = verifyDeltaRange,
    downloadEdgeFile: downloadEdge = downloadEdgeFile,
    sleep = defaultSleep,
    now = Date.now,
    retryIntervalMs = defaultEdgeRetryIntervalMs,
    retryTimeoutMs = defaultEdgeRetryTimeoutMs
  } = dependencies;
  const releaseDir = archive ? join(root, 'release-archive', version) : join(root, 'release');
  const { publicKey } = dependencies;
  const sourceName = resolveReleaseSourceArchiveName(await readdir(releaseDir), version);
  const expectedNames = getExpectedPublicAssetNames(version, sourceName);
  await verifyReleaseSha256Manifest({ releaseDir, version, publicKey });

  const temporaryDirectory = await mkdtemp(join(tmpdir(), `youyu-remote-release-${version}-`));
  try {
    const route = describeEffectiveProxy();
    console.log(`CDN route: ${route.label}`);
    const preflight = await runPreflight({ temporaryDirectory });
    console.log(`CDN preflight: ${formatRate(preflight.bytesPerSecond)} via ${preflight.route}`);

    const releaseJsonPath = join(temporaryDirectory, 'release.json');
    await downloadApiFile(`${apiBaseUrl}/tags/v${version}`, releaseJsonPath);
    const release = JSON.parse(await readFile(releaseJsonPath, 'utf8'));
    if (release.tag_name !== `v${version}`) throw new Error(`Remote release tag is ${String(release.tag_name)}`);
    const assets = validateReleaseAssetNames(release, expectedNames, `v${version}`);

    const remoteDirectory = join(temporaryDirectory, 'assets');
    await mkdir(remoteDirectory);
    for (const name of orderAssetDownloads(expectedNames)) {
      const asset = assets.find((candidate) => candidate.name === name);
      const destination = join(remoteDirectory, name);
      console.log(`Downloading ${name}`);
      if (!legacyRelease(version) && asset.size !== (await stat(join(releaseDir, name))).size)
        throw new Error(name + ' size mismatch');
      await downloadAsset(asset.browser_download_url, destination, asset.size);
      const downloaded = await stat(destination);
      if (downloaded.size !== asset.size) {
        throw new Error(`${name} size mismatch: expected ${asset.size}, received ${downloaded.size}`);
      }
    }

    const result = await verifyReleaseSha256Manifest({ releaseDir: remoteDirectory, version, publicKey });
    const localManifest = await readFile(join(releaseDir, 'SHA256SUMS.txt'));
    const remoteManifest = await readFile(join(remoteDirectory, 'SHA256SUMS.txt'));
    if (!localManifest.equals(remoteManifest)) throw new Error('Remote SHA256SUMS.txt differs from the local manifest');
    if (!legacyRelease(version)) {
      await verifyEdgeMirror({
        version,
        releaseDir,
        localManifest,
        temporaryDirectory,
        archive,
        downloadEdgeFile: downloadEdge,
        sleep,
        now,
        retryIntervalMs,
        retryTimeoutMs
      });
    }
    // Publishing the seven release assets precedes the website rollout.
    if (site && !legacyRelease(version)) {
      for (const feed of edgeLatestFeeds) {
        const description = await readFile(join(remoteDirectory, feed));
        if (!archive) {
          for (const [i, origin] of sites.entries()) {
            const url = origin + '/feeds/' + feed;
            const target = join(temporaryDirectory, i + '-' + feed);
            await downloadEdge(url, target);
            if (!description.equals(await readFile(target))) throw new Error('Signed feed mismatch: ' + url);
            console.log('Verified signed feed', url, version);
          }
        }
        const { delta: legacy, deltas = [] } = JSON.parse(description.toString('utf8'));
        for (const delta of legacy ? [legacy, ...deltas] : deltas) {
          const file = deltaFile(delta);
          for (const [i, origin] of sites.entries()) {
            const path = join(temporaryDirectory, i + '-' + file);
            await downloadAsset(origin + '/updates/' + file, path, delta.size);
            const bytes = await readFile(path);
            if (bytes.length !== delta.size || createHash('sha256').update(bytes).digest('hex') !== delta.sha256)
              throw new Error('Delta mismatch: ' + origin + '/' + file);
            await checkRange(origin + '/updates/' + file, path + '.range', bytes);
            console.log('Verified', origin, feed, delta.from, '→', version, delta.algorithm ?? 'legacy', delta.size);
          }
        }
      }
    }
    if (legacyRelease(version))
      for (const name of expectedChannelAssets) {
        const installerName = resolveChannelInstallerName(name, version);
        const installerBytes = await readFile(join(remoteDirectory, installerName));
        validateChannelMetadata(name, await readFile(join(remoteDirectory, name), 'utf8'), version, {
          sha512: createHash('sha512').update(installerBytes).digest('base64'),
          size: installerBytes.length
        });
      }
    console.log(
      'Remote release v' +
        version +
        ' verified: ' +
        expectedNames.length +
        ' assets, ' +
        result.assetCount +
        ' SHA256 entries'
    );
    return { version, assetCount: expectedNames.length, manifestAssetCount: result.assetCount };
  } finally {
    await rm(temporaryDirectory, { recursive: true, force: true });
  }
}

async function downloadSmallFile(url, destination, environment = process.env) {
  await runCurl(
    [
      '--silent',
      '--show-error',
      '--fail',
      '--location',
      '--retry',
      '3',
      '--retry-all-errors',
      '--connect-timeout',
      '10',
      '--max-time',
      '45',
      '--header',
      'Accept: application/vnd.github+json',
      '--header',
      'User-Agent: YouYu-release-verifier',
      '--output',
      destination,
      url
    ],
    environment
  );
}

async function downloadEdgeFile(url, destination, environment = process.env) {
  await runCurl(
    [
      '--silent',
      '--show-error',
      '--fail',
      '--location',
      '--retry',
      '3',
      '--retry-all-errors',
      '--connect-timeout',
      '10',
      '--max-time',
      '45',
      '--header',
      'User-Agent: YouYu-release-verifier',
      '--output',
      destination,
      url
    ],
    environment
  );
}

async function downloadGitHubApiFile(url, destination, environment = process.env) {
  try {
    const result = await runGhApi(resolveGitHubApiEndpoint(url), environment);
    await writeFile(destination, result.stdout, 'utf8');
  } catch {
    await downloadSmallFile(url, destination, environment);
  }
}

async function runGhApi(endpoint, environment = process.env) {
  return new Promise((resolvePromise, reject) => {
    const child = spawn('gh', ['api', endpoint], {
      cwd: process.cwd(),
      env: environment,
      windowsHide: true,
      stdio: ['ignore', 'pipe', 'pipe']
    });
    let stdout = '';
    let stderr = '';
    child.stdout.setEncoding('utf8');
    child.stderr.setEncoding('utf8');
    child.stdout.on('data', (chunk) => {
      if (stdout.length < 8 * 1024 * 1024) stdout += chunk.slice(0, 8 * 1024 * 1024 - stdout.length);
    });
    child.stderr.on('data', (chunk) => {
      if (stderr.length < 4096) stderr += chunk.slice(0, 4096 - stderr.length);
    });
    child.once('error', reject);
    child.once('exit', (code, signal) => {
      if (signal) return reject(new Error(`gh api stopped by ${signal}`));
      if (code) return reject(new Error(`gh api exited with ${code}: ${sanitizeCurlError(stderr)}`));
      if (!stdout.trim()) return reject(new Error('gh api returned an empty response'));
      resolvePromise({ stdout, stderr });
    });
  });
}

async function verifyDeltaRange(url, destination, expected) {
  const total = expected.length;
  const start = Math.max(0, total - Math.min(32768, Math.ceil(total / 2)));
  const { stdout } = await runCurl(
    [
      '--silent',
      '--show-error',
      '--fail',
      '--location',
      '--retry',
      '2',
      '--max-time',
      '35',
      '--range',
      start + '-',
      '--max-filesize',
      String(total - start),
      '--output',
      destination,
      '--write-out',
      '%{http_code} %header{content-range}',
      url
    ],
    process.env,
    true
  );
  if (
    stdout.trim() !== '206 bytes ' + start + '-' + (total - 1) + '/' + total ||
    !(await readFile(destination)).equals(expected.subarray(start))
  )
    throw new Error('Invalid update byte range: ' + url);
}

async function downloadLargeFile(url, destination, maximumBytes) {
  await runCurl([
    '--silent',
    '--show-error',
    '--fail',
    '--location',
    '--retry',
    '3',
    '--retry-all-errors',
    '--connect-timeout',
    '15',
    '--max-filesize',
    String(maximumBytes),
    '--speed-limit',
    '32768',
    '--speed-time',
    '60',
    '--continue-at',
    '-',
    '--output',
    destination,
    url
  ]);
}

async function runCurl(args, environment = process.env, captureOutput = false) {
  return new Promise((resolvePromise, reject) => {
    const runtime = resolveCurlRuntime();
    const child = spawn(runtime.command, [...runtime.platformArgs, ...args], {
      cwd: process.cwd(),
      env: environment,
      windowsHide: true,
      stdio: captureOutput ? ['ignore', 'pipe', 'pipe'] : ['ignore', 'ignore', 'pipe']
    });
    let stdout = '';
    let stderr = '';
    child.stdout?.setEncoding('utf8');
    child.stderr?.setEncoding('utf8');
    child.stdout?.on('data', (chunk) => {
      stdout += chunk;
    });
    child.stderr?.on('data', (chunk) => {
      stderr += chunk;
    });
    child.once('error', reject);
    child.once('exit', (code, signal) => {
      if (signal) return reject(new Error(`curl stopped by ${signal}`));
      if (code) return reject(new Error(`curl exited with ${code}: ${sanitizeCurlError(stderr)}`));
      resolvePromise({ stdout, stderr });
    });
  });
}

function resolveChannelInstallerName(name, version) {
  return name === 'latest-in.yml'
    ? `YouYu-${version}-x64-in.exe`
    : name === 'latest-no.yml'
      ? `YouYu-${version}-x64-no.exe`
      : `YouYu-${version}-x64.exe`;
}

function orderAssetDownloads(names) {
  const priority = (name) => {
    if (name === 'SHA256SUMS.txt') return 0;
    if (name.endsWith('.yml') || name.endsWith('.json')) return 1;
    if (name.endsWith('.blockmap')) return 2;
    if (name.endsWith('.tar.gz')) return 3;
    return 4;
  };
  return [...names].sort((left, right) => priority(left) - priority(right) || left.localeCompare(right));
}

function resolveMinimumBytesPerSecond(value) {
  if (value === undefined || value === '') return defaultMinimumBytesPerSecond;
  const parsed = Number(value);
  if (!Number.isFinite(parsed) || parsed < 16 * 1024 || parsed > 10 * 1024 * 1024) {
    throw new Error('YOUYU_RELEASE_MIN_CDN_BPS must be between 16384 and 10485760');
  }
  return parsed;
}

function sanitizeCurlError(value) {
  return value
    .replace(/https?:\/\/[^\s]+/gi, '[remote]')
    .replace(/[\r\n]+/g, ' ')
    .trim()
    .slice(0, 300);
}

function formatRate(bytesPerSecond) {
  return `${(bytesPerSecond / 1024 / 1024).toFixed(2)} MB/s`;
}

function formatError(error) {
  return error instanceof Error ? error.message : String(error);
}

function escapeRegExp(value) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

function assertVersion(value) {
  if (typeof value !== 'string' || !/^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/.test(value)) {
    throw new Error(`Invalid release version: ${String(value)}`);
  }
}

async function run() {
  if (process.argv.includes('--preflight')) {
    const result = await preflightReleaseCdn();
    console.log(`CDN preflight passed: ${formatRate(result.bytesPerSecond)} via ${result.route}`);
    return;
  }
  const versionIndex = process.argv.indexOf('--version');
  const version = versionIndex >= 0 ? process.argv[versionIndex + 1] : packageJson.version;
  await verifyRemoteRelease({
    version,
    archive: process.argv.includes('--archive'),
    site: process.argv.includes('--site')
  });
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await run();
