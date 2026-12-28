import { execFileSync } from 'node:child_process';
import { readFile, readdir } from 'node:fs/promises';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { candidate, checkIdle, hash, inspectSite, preparePatches } from './patch-set.mjs';
import { verifyPatchOrigins } from './patch-probes.mjs';
import {
  getExpectedPublicAssetNames,
  resolveReleaseSourceArchiveName,
  validateReleaseAssetNames
} from './release-assets.mjs';

const repo = 'repos/fishknowsss/YouYu';
const gh = (path) => JSON.parse(execFileSync('gh', ['api', repo + path], { encoding: 'utf8', timeout: 45000 }));
const latest = () => gh('/releases/latest');
const git = (...args) => execFileSync('git', args, { encoding: 'utf8' }).trim();

export function matchRelease(record, set) {
  const names = record.assets.map((a) => a.name);
  const source = resolveReleaseSourceArchiveName(names, set.version);
  validateReleaseAssetNames(record, getExpectedPublicAssetNames(set.version, source), 'v' + set.version);
  for (const [name, bytes] of set.feeds) {
    const asset = record.assets.find((a) => a.name === name);
    if (asset.size !== bytes.length || asset.digest !== 'sha256:' + hash(bytes))
      throw new Error('已发布签名描述与 GitHub 不一致 ' + name);
  }
}

export async function missingAssets(record, releaseDir, version) {
  if (record.tag_name !== 'v' + version || record.prerelease || !Array.isArray(record.assets))
    throw new Error('发行记录不符');
  const missing = new Set(await readdir(releaseDir));
  if (missing.size !== 7) throw new Error('需要七项封存资产');
  for (const item of record.assets) {
    if (!missing.delete(item.name)) throw new Error('远端含重复或意外资产');
    const bytes = await readFile(join(releaseDir, item.name));
    if (item.state !== 'uploaded' || item.size !== bytes.length || item.digest !== 'sha256:' + hash(bytes))
      throw new Error('远端资产与封存产物不一致 ' + item.name);
  }
  return [...missing];
}

export async function matchAssets(record, releaseDir, version) {
  if ((await missingAssets(record, releaseDir, version)).length) throw new Error('七项资产尚未上传齐全');
}

async function verifyChannels(root, active) {
  for (const origin of ['https://youyu.fishknowsss.com', 'https://fishknowsss.github.io/YouYu']) {
    for (const name of [
      'feeds/latest-windows-x64.json',
      'feeds/latest-mac-arm64.json',
      'mac/latest-mac-arm64.json',
      'demo/version.json'
    ]) {
      const bytes = execFileSync(
        process.platform === 'win32' ? 'curl.exe' : 'curl',
        [
          '-q',
          '--silent',
          '--show-error',
          '--fail',
          '--proto',
          '=https',
          '--max-filesize',
          '16384',
          '--connect-timeout',
          '10',
          '--max-time',
          '30',
          origin + '/' + name
        ],
        { timeout: 32000 }
      );
      if (!bytes.equals(await readFile(join(root, 'docs', name))))
        throw new Error('公开入口内容不一致 ' + origin + '/' + name);
      console.log('Verified public channel', origin, name, active.version);
    }
  }
}

export async function siteState(root, version, next) {
  await checkIdle(root);
  const state = await inspectSite(root, { version, next });
  const demo = JSON.parse(await readFile(join(root, 'docs/demo/version.json'), 'utf8'));
  if (demo.version !== state.active.version) throw new Error('演示与签名公开版本不一致');
  return state;
}

function checkMain() {
  if (
    git('status', '--porcelain', '--untracked-files=all') ||
    git('rev-parse', 'HEAD') !== gh('/git/ref/heads/main').object.sha
  )
    throw new Error('仅可从干净、精确的远端 main 部署');
}

// Re-evaluate the live pointers at the point of use. A local receipt alone
// cannot authorize publication, including a retry of a previously created draft.
export async function runPhase(mode, root = process.cwd()) {
  const version = JSON.parse(await readFile(join(root, 'package.json'), 'utf8')).version;
  const releaseDir = join(root, 'release');
  const options = { root, version, releaseDir, archiveRoot: join(root, 'release-archive') };
  const staging = mode === 'verify-stage';
  const next = staging ? await candidate(options) : undefined;
  const state = await siteState(root, version, next);
  const { active, retained, pending, directory, names } = state;
  console.log(
    'Published',
    active.version,
    'retained',
    retained.version,
    'staged',
    pending?.version ?? '-',
    'patches',
    names.length
  );
  if (mode === 'check') return;
  if (!['stage', 'verify-stage', 'verify-live', 'deploy'].includes(mode)) throw new Error('未知发布阶段');
  if (mode === 'deploy' || staging) checkMain();
  matchRelease(latest(), active);
  matchRelease(gh('/releases/tags/v' + retained.version), retained);
  if (mode === 'stage') return preparePatches(options);
  if (mode === 'deploy') {
    if (pending) await inspectSite(root, { version, next: await candidate(options) });
    return;
  }
  if (!staging && pending) throw new Error('预部署必须核对封存产物');
  const expectedVersion = process.env.YOUYU_SITE_VERSION;
  if (staging && !expectedVersion) throw new Error('缺少目标官网部署版本');
  await verifyChannels(root, active);
  await verifyPatchOrigins({ directory, names, expectedVersion });
  if (staging) {
    checkMain();
    matchRelease(latest(), active);
  }
}

export async function promoteSite({ root, releaseDir, archiveRoot, version }) {
  await checkIdle(root);
  const next = await candidate({ version, releaseDir });
  const record = latest();
  matchRelease(record, next);
  await matchAssets(record, releaseDir, version);
  const { active, pending } = await inspectSite(root, { version });
  if (active.version === version && !pending) {
    matchRelease(record, active);
    return;
  }
  await preparePatches({ root, version, releaseDir, archiveRoot, promote: true });
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await runPhase(process.argv[2]);
