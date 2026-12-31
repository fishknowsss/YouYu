import { execFileSync } from 'node:child_process';
import { appendFile, copyFile, mkdir, readdir } from 'node:fs/promises';
import { join } from 'node:path';
import { candidate, inspectSite, stagePath } from './patch-set.mjs';
import { checkStageDiff } from './signed-build.mjs';
import manifest from '../package.json' with { type: 'json' };

// Only the files in the signed descriptors may cross the job boundary.
export async function exportPatches(root, version, releaseDir, dest) {
  const next = await candidate({ version, releaseDir });
  const { pending, directory } = await inspectSite(root, { version, next });
  if (!pending) throw new Error('缺少预部署清单');
  await mkdir(dest, { recursive: true });
  for (const name of next.names) await copyFile(join(directory, name), join(dest, name));
  return next.names;
}

export function stagePrefix(client, build, attempt, rebuildAttempt) {
  if (!/^[a-f0-9]{40}$/.test(client) || ![build, attempt, rebuildAttempt].every((value) => /^[1-9]\d*$/.test(value)))
    throw new Error('预部署构建来源不完整');
  return ['patches', client, build, attempt, rebuildAttempt, ''].join('-');
}

export function hostedTree(artifacts, prefix) {
  const entries = artifacts.filter((a) => a.name.startsWith(prefix));
  const tree = entries[0]?.name.slice(prefix.length);
  if (entries.length !== 1 || entries[0].expired !== false || !/^[a-f0-9]{40}$/.test(tree))
    throw new Error('托管预部署候选缺失、过期或重复');
  return tree;
}

export function prepareTree(root, client, names) {
  const git = (...args) => execFileSync('git', args, { cwd: root, encoding: 'utf8' }).trimEnd();
  if (git('rev-parse', 'HEAD') !== client || git('diff', '--cached', '--name-only')) throw new Error('预部署基线不符');
  git('add', '--', 'docs/updates', stagePath);
  git('diff', '--cached', '--check');
  checkStageDiff(git('diff', '--cached', '--name-status', '--no-renames'), names);
  if (git('diff', '--name-only') || git('ls-files', '--others', '--exclude-standard'))
    throw new Error('预部署包含额外变更');
  return git('write-tree');
}

export function stagedFiles(source) {
  return async ({ directory }) => {
    await mkdir(directory, { recursive: true });
    for (const file of await readdir(source, { withFileTypes: true })) {
      if (!file.isFile() || !/^[a-f0-9]{64}-[1-9]\d{0,7}\.yyd$/.test(file.name)) throw new Error('托管补丁文件无效');
      await copyFile(join(source, file.name), join(directory, file.name));
    }
  };
}
if (import.meta.main) {
  const { GITHUB_SHA, BUILD, YOUYU_BUILD_ATTEMPT, GITHUB_RUN_ATTEMPT, GITHUB_OUTPUT } = process.env;
  const prefix = stagePrefix(GITHUB_SHA, BUILD, YOUYU_BUILD_ATTEMPT, GITHUB_RUN_ATTEMPT);
  const names = await exportPatches(process.cwd(), manifest.version, 'release', 'out/patches');
  const tree = prepareTree(process.cwd(), GITHUB_SHA, names);
  await appendFile(GITHUB_OUTPUT, 'name=' + prefix + tree + '\n');
}
