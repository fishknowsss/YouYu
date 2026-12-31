import { execFileSync } from 'node:child_process';
import { mkdtemp, readFile, rename, rm, lstat } from 'node:fs/promises';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { candidate, inspectSite, stagePath } from './patch-set.mjs';

import { downloadBuild } from './release-transfer.mjs';

const repository = 'fishknowsss/YouYu';
const git = (...args) => execFileSync('git', args, { encoding: 'utf8' }).trim();
const get = (path, field) =>
  execFileSync('gh', ['api', 'repos/' + repository + path, '--jq', field], { encoding: 'utf8', timeout: 45000 }).trim();

export function artifactName(run, sha, tag) {
  if (
    !/^[a-f0-9]{40}$/.test(sha) ||
    !/^v[1-9]\d*\.\d+\.\d+$/.test(tag) ||
    run.event !== 'push' ||
    run.conclusion !== 'success' ||
    run.status !== 'completed' ||
    run.path !== '.github/workflows/build-desktop.yml' ||
    run.head_sha !== sha ||
    run.head_branch !== tag ||
    run.head_repository?.full_name !== repository ||
    !Number.isSafeInteger(run.run_attempt) ||
    run.run_attempt < 1
  )
    throw new Error('构建来源、标签、尝试次数或结论不符');
  return 'desktop-' + tag + '-' + sha + '-' + run.run_attempt;
}

export function checkStageDiff(changes, names) {
  const additions = new Set(['A\t' + stagePath, ...names.map((file) => 'A\tdocs/updates/' + file)]);
  for (const change of changes.split('\n')) {
    if (!additions.delete(change)) throw new Error('标签后存在非预部署变更 ' + change);
  }
  if (additions.has('A\t' + stagePath)) throw new Error('缺少预部署提交');
}

async function fetchBuild(build) {
  const root = process.cwd();
  const { version } = JSON.parse(await readFile('package.json', 'utf8'));
  const tag = 'v' + version;
  if (!/^[1-9]\d*$/.test(build) || !/^v[1-9]\d*\.\d+\.\d+$/.test(tag)) throw new Error('请指定正式构建运行编号');
  const sha = get('/commits/' + tag, '.sha');
  if (
    git('rev-parse', 'refs/tags/' + tag + '^{commit}') !== sha ||
    JSON.parse(git('show', sha + ':package.json')).version !== version
  )
    throw new Error('本地标签、远端提交或主干版本不一致');
  git('merge-base', '--is-ancestor', sha, 'HEAD');
  const run = JSON.parse(
    get(
      '/actions/runs/' + build,
      '{event,conclusion,status,path,head_sha,head_branch,head_repository:{full_name:.head_repository.full_name},run_attempt}'
    )
  );
  const name = artifactName(run, sha, tag);
  if (process.env.YOUYU_BUILD_ATTEMPT !== undefined && String(run.run_attempt) !== process.env.YOUYU_BUILD_ATTEMPT)
    throw new Error('封存产物与锁定的构建尝试不符');
  const dest = join(root, 'release');
  await lstat(dest).then(
    () => {
      throw new Error('release 目录已存在，拒绝覆盖');
    },
    (error) => {
      if (error.code !== 'ENOENT') throw error;
    }
  );
  const temp = await mkdtemp(join(root, '.sealed-'));
  try {
    await downloadBuild(build, name, temp);
    const next = await candidate({ version, releaseDir: temp });
    if (git('rev-parse', 'HEAD') !== sha) {
      await inspectSite(root, { version, next });
      checkStageDiff(git('diff', '--no-renames', '--name-status', sha, 'HEAD'), next.names);
    }
    await rename(temp, dest);
    console.log(name, next.manifest);
  } finally {
    await rm(temp, { recursive: true, force: true });
  }
}
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await fetchBuild(process.argv[2]);
