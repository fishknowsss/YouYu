import { execFileSync, spawnSync } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { basename, dirname, join, resolve } from 'node:path';
import { requireOrigin } from './release-actions.mjs';
import { releaseClock } from './release-clock.mjs';
import { release } from './release-run.mjs';

const commands =
  (cwd) =>
  (...args) =>
    execFileSync('git', args, { cwd, encoding: 'utf8', maxBuffer: 8 * 1024 * 1024 }).trimEnd();
const clean = (git) => !git('status', '--porcelain', '--untracked-files=all');
const remote = (git) => git('ls-remote', '--exit-code', 'origin', 'refs/heads/main').split('\t')[0];

function owned(primary, { folder, branch, client }) {
  if (
    dirname(folder) !== dirname(primary) ||
    !basename(folder).startsWith('youyu-release-' + client.slice(0, 12) + '-') ||
    branch !== 'release/' + basename(folder) ||
    realpathSync(folder) !== folder
  )
    throw new Error('发布目录归属不符');
  const git = commands(folder);
  if (
    git('rev-parse', '--show-toplevel') !== folder ||
    git('branch', '--show-current') !== branch ||
    git('rev-parse', '--path-format=absolute', '--git-common-dir') !==
      commands(primary)('rev-parse', '--path-format=absolute', '--git-common-dir')
  )
    throw new Error('发布工作树已变化');
  return git;
}

export function retire(primary, record, state) {
  const { folder, branch, client } = record;
  const main = commands(primary),
    git = owned(primary, record);
  const { final, version } = state;
  if (
    !/^[a-f0-9]{40}$/.test(final) ||
    client !== state.client ||
    main('branch', '--show-current') !== 'main' ||
    main('rev-parse', 'HEAD') !== final ||
    remote(main) !== final ||
    git('rev-parse', 'HEAD') !== final ||
    !clean(main) ||
    !clean(git)
  )
    throw new Error('本机、工作树或远端主干已变化，保留现场');
  main('merge-base', '--is-ancestor', branch, 'main');
  const gitDir = git('rev-parse', '--absolute-git-dir');
  for (const file of [
    'index.lock',
    'locked',
    'MERGE_HEAD',
    'CHERRY_PICK_HEAD',
    'REVERT_HEAD',
    'rebase-apply',
    'rebase-merge',
    'sequencer',
    'BISECT_START'
  ]) {
    if (existsSync(join(gitDir, file))) throw new Error('发布工作树仍在使用');
  }
  const ignored = () => git('ls-files', '--others', '--ignored', '--exclude-standard', '-z');
  const snapshot = ignored();
  const files = snapshot.split('\0').filter(Boolean);
  for (const file of files) {
    if (
      /^(node_modules\/|native\/mygo\/\.cache\/(?:mac|build-cache|web)\/|cloudflare\/youyu-(site|download)\/\.wrangler\/tmp\/)/.test(
        file
      )
    )
      continue;
    if (file === '.cache/checks/fast.json') continue;
    const copy = file.startsWith('release/') ? join('release-archive', version, file.slice(8)) : file;
    if (!/^(release-archive\/\d+\.\d+\.\d+\/|native\/mygo\/\.cache\/runtime\/)/.test(copy))
      throw new Error('发现独有文件，保留发布目录 ' + file);
    execFileSync('cmp', [join(folder, file), join(primary, copy)]);
  }
  const open = spawnSync('/usr/sbin/lsof', ['-nP', '+D', folder], { encoding: 'utf8' });
  if (open.status !== 1 || open.stdout || open.stderr) throw new Error('无法确认发布工作树空闲');
  if (
    remote(main) !== final ||
    main('rev-parse', 'main') !== final ||
    owned(primary, record)('rev-parse', 'HEAD') !== final ||
    !clean(git) ||
    snapshot !== ignored()
  )
    throw new Error('清理前提交或工作树变化');
  main('worktree', 'remove', folder);
  if (main('rev-parse', branch) !== final) throw new Error('临时分支已变化');
  main('branch', '-d', branch);
  if (existsSync(folder) || main('branch', '--list', branch)) throw new Error('工作树或分支尚未清理');
}

async function managed(client) {
  const primary = process.cwd(),
    git = commands(primary);
  requireOrigin(git);
  if (
    process.platform !== 'darwin' ||
    process.arch !== 'arm64' ||
    git('worktree', 'list', '--porcelain', '-z').split('\0')[0] !== 'worktree ' + primary ||
    git('branch', '--show-current') !== 'main' ||
    !clean(git) ||
    remote(git) !== git('rev-parse', 'HEAD')
  )
    throw new Error('需要主干已同步的独立 Mac 发布克隆');
  const dir = resolve(git('rev-parse', '--absolute-git-dir'), 'release-' + client);
  const receipt = join(dir, 'managed.json'),
    lock = join(dir, 'running');
  mkdirSync(dir, { recursive: true });
  mkdirSync(lock);
  try {
    const clock = releaseClock(dir);
    try {
      await clock.measure('release-and-cleanup', async () => {
        let record;
        if (existsSync(receipt)) {
          record = JSON.parse(readFileSync(receipt));
          if (record.client !== client) throw new Error('发布提交不符');
        } else {
          if (git('rev-parse', 'HEAD') !== client) throw new Error('新发布需要精确主干提交');
          const folder = mkdtempSync(join(dirname(primary), 'youyu-release-' + client.slice(0, 12) + '-'));
          const branch = 'release/' + basename(folder);
          git('worktree', 'add', '--no-track', '-b', branch, folder, client);
          record = { folder, branch, client };
          writeFileSync(receipt, JSON.stringify(record) + '\n', { flag: 'wx' });
        }
        owned(primary, record);
        let state;
        try {
          process.chdir(record.folder);
          await clock.measure('setup', () =>
            execFileSync(process.execPath, [process.env.npm_execpath, 'run', 'dev:setup'], { stdio: 'inherit' })
          );
          state = await release(client, dir, clock);
        } finally {
          process.chdir(primary);
        }
        await clock.measure('cleanup', () => retire(primary, record, state));
      });
    } finally {
      clock.close();
    }
  } finally {
    rmSync(lock, { recursive: true });
  }
}

if (import.meta.main) {
  const [mode, sha, ...extra] = process.argv.slice(2);
  if (mode !== '--execute' || extra.length || !/^[0-9a-f]{40}$/.test(sha) || !process.env.npm_execpath)
    throw new Error('正式托管发版需要 --execute 与精确提交');
  await managed(sha);
}
