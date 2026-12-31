import { execFile, execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { promisify } from 'node:util';
import { api, repository, gh, requireOrigin } from './release-actions.mjs';
import { candidate } from './patch-set.mjs';
import { matchAssets } from './release-phase.mjs';
import { maxBases, validBaseVersion } from './desktop-release.mjs';
import { preflightReleaseCdn } from './verify-remote-release.mjs';

const exec = promisify(execFile);
const git = (...args) => execFileSync('git', args, { encoding: 'utf8' }).trim();

async function remote() {
  requireOrigin(git);
  const { stdout } = await exec('git', ['ls-remote', '--exit-code', 'origin', 'refs/heads/main'], {
    timeout: 20000,
    env: { ...process.env, GIT_TERMINAL_PROMPT: '0' }
  }).catch(() => {
    throw new Error('无法连接 GitHub Git 服务，请核对当前终端的 HTTPS_PROXY 或 SSH 连接');
  });
  const main = git('rev-parse', 'refs/heads/main');
  if (stdout.trim() !== main + '\trefs/heads/main') throw new Error('本机发布克隆的 main 尚未与远端同步');
  git('merge-base', '--is-ancestor', main, 'HEAD');
  console.log('Verified main', main);
}

async function archives() {
  const published = JSON.parse(readFileSync('site/published.json')).version;
  const primary = git('worktree', 'list', '--porcelain', '-z').split('\0')[0].slice('worktree '.length);
  const rows = JSON.parse(
    await gh(
      'release',
      'list',
      '--repo',
      repository,
      '--exclude-drafts',
      '--exclude-pre-releases',
      '--limit',
      String(maxBases),
      '--json',
      'tagName,isLatest'
    )
  );
  const versions = rows.map((r) => r.tagName.slice(1));
  if (
    rows.length !== maxBases ||
    !rows[0].isLatest ||
    versions[0] !== published ||
    versions.some(
      (v, i) => !/^v\d+\.\d+\.\d+$/.test(rows[i].tagName) || (i > 0 && !validBaseVersion(v, versions[i - 1]))
    )
  )
    throw new Error('官网版本或 GitHub 正式基底不符');
  for (const version of versions) {
    const releaseDir = join(primary, 'release-archive', version);
    const { manifest } = await candidate({ version, releaseDir });
    await matchAssets(await api('releases/tags/v' + version), releaseDir, version);
    console.log('Verified base', version, manifest);
  }
}

if (import.meta.main) {
  if (!process.env.npm_execpath) throw new Error('请运行 npm run release:preflight');
  const results = await Promise.allSettled([
    remote(),
    archives(),
    preflightReleaseCdn(),
    exec(process.execPath, [process.env.npm_execpath, 'audit'], { timeout: 120000 }).catch((e) => {
      throw new Error(e.stdout || 'npm audit 未完成');
    })
  ]);
  const errors = results.filter((r) => r.status === 'rejected').map((r) => r.reason);
  if (errors.length) throw new AggregateError(errors, '发布前检查失败');
  console.log('Git、历史归档、下载与依赖预检通过');
}
