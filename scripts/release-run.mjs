import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { existsSync, mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { mkdtemp, rm, cp } from 'node:fs/promises';
import { resolve, join } from 'node:path';
import { tmpdir } from 'node:os';
import { isDeepStrictEqual } from 'node:util';
import {
  api,
  repository,
  requireOrigin,
  dispatch,
  findRun,
  waitFor,
  publicationChecks,
  publicationJobs,
  confirmRecheck,
  installerJobs as installers,
  publishedRevision,
  platforms as desktops
} from './release-actions.mjs';
import { candidate, inspectSite, stagePath } from './patch-set.mjs';
import { artifactName, checkStageDiff } from './signed-build.mjs';
import { deploy } from './check-download-worker.mjs';
import { downloadBuild } from './release-transfer.mjs';
import { matchAssets } from './release-phase.mjs';
import { archiveRelease } from './archive-release.mjs';
import { withEarlyChecks } from './release-checks.mjs';
import { hostedTree, stagePrefix } from './stage-bundle.mjs';
import { releaseClock } from './release-clock.mjs';
import { publishedBases } from './update-deltas.mjs';
import { validBaseVersion } from './desktop-release.mjs';

const git = (...args) => execFileSync('git', args, { encoding: 'utf8' }).trimEnd();
const read = (file) => readFileSync(file, 'utf8');
const json = (file) => JSON.parse(read(file));
const probes = desktops.map((os) => 'probe (' + os + ')');
const chrome = desktops.flatMap((os) => ['hero', 'download'].map((entry) => 'chrome (' + os + ', ' + entry + ')'));

export function releaseNotes(changelog, version) {
  const [, entry = ''] = changelog.split(/^## \[/m);
  const [title, ...lines] = entry.split(/\r?\n/);
  const body = lines.join('\n');
  if (title?.split(']')[0] !== version || !body?.trim()) throw new Error('更新说明与发布版本不符');
  return body.trim();
}
export function requireSource(client, head, remote, version, live) {
  if (!/^[a-f0-9]{40}$/.test(client) || head !== client || remote !== client || !validBaseVersion(live, version))
    throw new Error('需要未发布、版本递增且与 main 一致的精确提交');
}

async function npm(name, ...args) {
  const child = spawn(
    process.execPath,
    [process.env.npm_execpath, ...(name === 'audit' ? ['audit'] : ['run', name, ...args])],
    { stdio: 'inherit' }
  );
  const [code] = await once(child, 'exit');
  if (code !== 0) throw new Error('npm ' + name + ' 未通过');
}
const head = () => git('rev-parse', 'HEAD');
const origin = () => git('ls-remote', 'origin', 'refs/heads/main').split(/\s/)[0];
const clean = () => {
  if (git('status', '--porcelain', '--untracked-files=all')) throw new Error('需要干净的发布工作树');
};
function exact(sha) {
  clean();
  if (head() !== sha || origin() !== sha) throw new Error('主干或发布工作树已变化，停止发布');
}
async function together(...work) {
  const results = await Promise.allSettled(work);
  for (const r of results) if (r.status === 'rejected') throw r.reason;
  return results.map((r) => r.value);
}

export async function release(client, dir, clock) {
  const { measure } = clock;
  requireOrigin(git);
  const file = join(dir, 'state.json');
  const version = json('package.json').version,
    tag = 'v' + version;
  const notes = releaseNotes(read('CHANGELOG.md'), version);
  const state = existsSync(file) ? json(file) : { client, version, runs: {} };
  const save = () => {
    writeFileSync(file + '.tmp', JSON.stringify(state, null, 2) + '\n');
    renameSync(file + '.tmp', file);
  };
  const latest = () => api('releases/latest');
  if (state.client !== client || state.version !== version) throw new Error('发布记录与当前客户端不符');
  const primary = git('worktree', 'list', '--porcelain', '-z').split('\0')[0].slice('worktree '.length);
  if (primary === process.cwd() || !git('branch', '--show-current').startsWith('release/'))
    throw new Error('请在独立 release/* 工作树运行');
  const archiveRoot = join(primary, 'release-archive');
  async function prepareLocal() {
    const bases = publishedBases(version, false);
    await together(
      npm('build'),
      ...bases.map(async (base) => {
        const source = join(archiveRoot, base),
          target = join('release-archive', base);
        if (!existsSync(target)) await cp(source, target, { recursive: true, errorOnExist: true, force: false });
        await candidate({ version: base, releaseDir: target });
      })
    );
  }
  const run = (key, workflow, sha, inputs, required = [], branch = 'main') =>
    measure(key, async () => {
      let id = state.runs[key];
      if (!id) {
        if (inputs) exact(sha);
        id = inputs ? await dispatch(workflow, inputs) : await findRun(workflow, sha, branch);
        state.runs[key] = id;
        save();
      }
      const receipt = await waitFor(id, workflow, sha, branch, required);
      if (key === 'validate') clock.include(receipt.created_at);
      return receipt;
    });
  async function push(key, base) {
    const sha = state[key];
    if (head() !== sha || git('rev-parse', sha + '^') !== base) throw new Error('发布提交父级不符');
    const remote = origin();
    if (remote === base) {
      clean();
      git('push', 'origin', sha + ':refs/heads/main');
    }
    exact(sha);
    const main = (...args) => git('-C', primary, ...args);
    if (
      main('branch', '--show-current') === 'main' &&
      main('rev-parse', 'HEAD') === base &&
      !main('status', '--porcelain')
    )
      main('merge', '--ff-only', sha);
    await together(run(key + 'CI', 'validate', sha), run(key + 'Pages', 'pages', sha));
  }
  async function commit(key, base, check = () => npm('check:fast')) {
    const stage = key === 'stage';
    if (!state.pending) {
      await npm('site:build');
      if (!stage) await npm('site:screenshots');
      const paths = stage
        ? ['docs/updates', stagePath]
        : ['docs', 'README.md', 'LOG.md', 'site/published.json', 'site/previous-feeds', stagePath];
      if (git('diff', '--cached', '--name-only')) throw new Error('暂存区含额外变更');
      git('add', '--', ...paths);
      state.pending = { key, base, tree: git('write-tree') };
      save();
    }
    const checkTree = () => {
      if (
        head() !== base ||
        (stage && state.pending.tree !== state.stageTree) ||
        git('write-tree') !== state.pending.tree ||
        git('diff', '--name-only') ||
        git('ls-files', '--others', '--exclude-standard')
      )
        throw new Error('检查期间发布输入已变化');
    };
    checkTree();
    git('diff', '--cached', '--check');
    const sealed = await candidate({ version, releaseDir: 'release' });
    if (sealed.manifest !== state.manifest) throw new Error('原件已变更');
    if (stage) checkStageDiff(git('diff', '--cached', '--name-status', '--no-renames'), sealed.names);
    await together(npm('validate:repo'), check());
    const report = read('.cache/checks/fast.json');
    writeFileSync(join(dir, key + '-checks.json'), report);
    checkTree();
    if (origin() !== base) throw new Error('集成基线已变化');
    git('commit', '-m', (stage ? '预部署签名补丁 ' : '同步官网与公开更新 ') + version);
    state[key] = head();
    delete state.pending;
    save();
  }
  async function workers(key) {
    const sha = state[key],
      pins = (state[key + 'Pins'] ??= {});
    for (const [name, worker] of [
      ['download_version', 'youyu-download'],
      ['site_version', 'youyu-site']
    ]) {
      if (pins[name]) continue;
      exact(sha);
      await npm('site:check');
      pins[name] = await measure(key + '-' + worker, () => deploy(worker));
      save();
    }
    return pins;
  }
  if (state.pending) await commit(state.pending.key, state.pending.base);
  if (!state.stage) {
    requireSource(client, head(), origin(), version, (await inspectSite(process.cwd(), { version })).active.version);
    exact(client);
    if (!state.build) {
      if (existsSync('release')) throw new Error('请使用没有旧 release 的独立发布工作树');
      if ((await latest()).tag_name !== 'v' + json('site/published.json').version)
        throw new Error('公开版本与预期基线不符');
      state.runs.validate ??= await findRun('validate', client, 'main');
      save();
      await together(
        run('validate', 'validate', client, null, ['desktop']),
        run('tun', 'check-mac-tunnel', client, { commit: client, validation: String(state.runs.validate) }, ['tunnel']),
        measure('local', prepareLocal)
      );
      await npm('audit');
      exact(client);
      if (!state.tagging) {
        if (git('tag', '--list', tag) || git('ls-remote', 'origin', 'refs/tags/' + tag)) throw new Error('标签已存在');
        state.tagging = true;
        save();
      }
      if (!git('tag', '--list', tag)) git('tag', tag, client);
      if (git('rev-parse', tag) !== client) throw new Error('标签指向其他提交');
      if (!git('ls-remote', 'origin', 'refs/tags/' + tag)) git('push', 'origin', 'refs/tags/' + tag);
    }
    const build = await run(
      'build',
      'build-desktop',
      client,
      null,
      ['ready', 'validate-gate', 'build (windows-latest, windows-x64)', 'build (macos-15, mac-arm64)', 'assemble'],
      tag
    );
    if (state.build && (state.build !== String(build.id) || state.attempt !== build.run_attempt))
      throw new Error('正式构建尝试已变化');
    state.build = String(build.id);
    state.attempt = build.run_attempt;
    save();
    const tmp = await mkdtemp(join(tmpdir(), 'youyu-stage-'));
    try {
      await withEarlyChecks(async (check) => {
        await together(
          measure('sealed', async () => {
            if (!existsSync('release')) await npm('release:fetch', '--', state.build);
            else if (!state.manifest) throw new Error('已有未绑定的 release 目录，请保留并核查');
            await npm('release:verify');
            const { manifest } = await candidate({ version, releaseDir: 'release' });
            if (state.manifest && manifest !== state.manifest) throw new Error('原件已变更');
            state.manifest = manifest;
            save();
          }),
          measure('patches', async () => {
            const receipt = await run(
              'rebuild',
              'rebuild-patches',
              client,
              { run_id: state.build, build_attempt: String(state.attempt) },
              ['rebuild']
            );
            const prefix = stagePrefix(client, state.build, state.attempt, receipt.run_attempt);
            const { artifacts, total_count } = await api('actions/runs/' + receipt.id + '/artifacts?per_page=100');
            if (artifacts.length !== total_count) throw new Error('预部署产物清单不完整');
            const tree = hostedTree(artifacts, prefix);
            if (state.stageTree && state.stageTree !== tree) throw new Error('托管预部署候选已变化');
            await downloadBuild(receipt.id, prefix + tree, tmp, true);
            state.stageTree = tree;
            save();
          })
        );
        exact(client);
        await measure('stage-checks', async () => {
          await npm('release:stage', '--', tmp);
          await commit('stage', client, check);
        });
      });
    } finally {
      await rm(tmp, { recursive: true, force: true });
    }
  }
  if (!state.final) {
    await push('stage', client);
    const pins = await workers('stage');
    const inputs = { ...pins, run_id: state.build };
    const info = await latest();
    await withEarlyChecks(async (check) => {
      if (info.tag_name !== tag) {
        if (info.tag_name !== 'v' + json('site/published.json').version) throw new Error('准备公开时发现其他版本');
        await run('preflight', 'verify-update-delivery', state.stage, inputs, probes);
        await run('publish', 'publish-github-release', state.stage, { ...inputs, tag, notes }, publicationJobs);
      } else {
        if (!state.runs.publish) throw new Error('未知公开版本，停止自动操作');
        exact(state.stage);
        const sealed = await candidate({ version, releaseDir: 'release' });
        if (sealed.manifest !== state.manifest) throw new Error('原件已变更');
        await inspectSite(process.cwd(), { version, next: sealed });
        await matchAssets(info, 'release', version);
        const [build, remoteTag, pending] = await together(
          api('actions/runs/' + state.build),
          api('commits/' + tag),
          publicationChecks(state, info)
        );
        artifactName(build, client, tag);
        if (
          remoteTag.sha !== client ||
          build.run_attempt !== state.attempt ||
          String(build.id) !== state.build ||
          state.runs.build !== build.id
        )
          throw new Error('正式标签或封存构建已变化');
        console.log('公开后待核验', pending);
        const checks = {
          verify: () =>
            run('verify', 'verify-published-release', state.stage, { tag, run_id: state.build }, ['verify']),
          install: () => run('install', 'verify-installers', state.stage, {}, installers)
        };
        const receipts = await together(...pending.map((key) => checks[key]()));
        for (const receipt of receipts) confirmRecheck(info, receipt);
      }
      exact(state.stage);
      const sealed = await candidate({ version, releaseDir: 'release' });
      if (sealed.manifest !== state.manifest) throw new Error('原件已变更');
      const confirmed = await latest();
      await matchAssets(confirmed, 'release', version);
      if (
        info.tag_name === tag &&
        (info.id !== confirmed.id || publishedRevision(info) !== publishedRevision(confirmed))
      )
        throw new Error('补验期间公开资产已变化');
      await measure('archive', () => npm('release:archive'));
      const github = `https://github.com/${repository}`;
      const link = `[${version}](${github}/releases/tag/${tag})`;
      const history = `- ${link} 通过[构建与签名](${github}/actions/runs/${state.build})和[公开包验收](${github}/actions/runs/${state.runs.install ?? state.runs.verify ?? state.runs.publish})。`;
      const log = read('LOG.md')
        .replace(/^当前公开版本为 .*?\)。/m, `当前公开版本为 ${link}。`)
        .replace(`## ${version} 待发布`, `## ${version} 客户端改动`)
        .replace('## 最近发布\n', `## 最近发布\n\n${history}\n`);
      writeFileSync('LOG.md', log);
      await measure('final-checks', () => commit('final', state.stage, check));
    });
  }
  await push('final', state.stage);
  const pins = await workers('final');
  await together(
    run('origins', 'verify-update-delivery', state.final, pins, probes),
    run('site', 'verify-release-site', state.final, { ...pins, manifest: state.manifest }, [
      'ready',
      'channels',
      'interactions',
      ...chrome
    ])
  );
  exact(state.final);
  await matchAssets(await latest(), 'release', version);
  const info = await inspectSite(process.cwd(), { version });
  if (
    info.pending ||
    info.active.version !== version ||
    !isDeepStrictEqual(info.active.names, (await candidate({ version, releaseDir: 'release' })).names)
  )
    throw new Error('公开补丁与封存版本不一致');
  const stored = join(archiveRoot, version);
  if (!existsSync(stored))
    await measure('store', () => archiveRelease({ releaseDir: 'release', archiveRoot, version }));
  if ((await candidate({ version, releaseDir: stored })).manifest !== state.manifest)
    throw new Error('发布机归档不一致');
  console.log('Verified', tag, state.final, 'Archive:', stored);
  return state;
}

if (import.meta.main) {
  const [mode, sha, ...extra] = process.argv.slice(2);
  if (mode !== '--execute' || extra.length || !process.env.npm_execpath || !/^[0-9a-f]{40}$/.test(sha))
    throw new Error('正式发版需要 npm run release:run -- --execute <精确的客户端 main SHA>');
  const dir = resolve(git('rev-parse', '--absolute-git-dir'), 'release-' + sha);
  mkdirSync(dir, { recursive: true });
  const lock = join(dir, 'running');
  mkdirSync(lock);
  try {
    const clock = releaseClock(dir);
    try {
      await clock.measure('release', () => release(sha, dir, clock));
    } finally {
      clock.close();
    }
  } finally {
    rmSync(lock, { recursive: true });
  }
}
