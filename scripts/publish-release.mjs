import { execFileSync } from 'node:child_process';
import { readFile, readdir } from 'node:fs/promises';
import { resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { matchAssets, missingAssets, runPhase } from './release-phase.mjs';

const repo = 'repos/fishknowsss/YouYu';
const api = (path, ...options) =>
  JSON.parse(execFileSync('gh', ['api', repo + path, ...options], { encoding: 'utf8', timeout: 90000 }));
const readDraft = (id) => api('/releases/' + id);
function checkRefs(tag, sha) {
  const tip = api('/git/ref/heads/main').object.sha;
  if (tip !== process.env.GITHUB_SHA || api('/commits/' + tag, '--jq', '.sha|@json') !== sha)
    throw new Error('发布期间 main 或标签已变化');
  const runs = api('/actions/workflows/validate.yml/runs?event=push&branch=main&head_sha=' + tip);
  if (
    !runs.workflow_runs.some(
      (run) => run.head_sha === tip && run.conclusion === 'success' && run.status === 'completed'
    )
  )
    throw new Error('预部署提交尚未通过 Validate');
}

export async function publish({
  tag,
  notes,
  version,
  releaseDir,
  guard,
  verify,
  lookup,
  create,
  upload,
  read,
  promote
}) {
  if (tag !== 'v' + version || !notes.trim()) throw new Error('发布版本或发布说明缺失');
  await guard();
  const existing = await lookup();
  if (existing && !existing.draft) throw new Error('已有公开版本，禁止重复发布');
  const draft = existing ?? (await create());
  const checkIdentity = (item) => {
    if (
      !item?.draft ||
      !Number.isSafeInteger(item.id) ||
      item.id !== draft.id ||
      item.tag_name !== tag ||
      item.name !== 'YouYu ' + tag ||
      item.body?.replaceAll('\r\n', '\n').trim() !== notes.replaceAll('\r\n', '\n').trim()
    )
      throw new Error('发布草稿身份或说明不匹配');
  };
  const check = async () => {
    const current = await read(draft.id);
    checkIdentity(current);
    await matchAssets(current, releaseDir, version);
  };
  checkIdentity(draft);
  const missing = await missingAssets(draft, releaseDir, version);
  if (missing.length) {
    await upload(missing);
    await check();
  }
  // Uploading can take minutes. Require fresh evidence just before making it public.
  await verify();
  await guard();
  await check();
  return promote(draft.id);
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const { TAG: tag, NOTES: notes, TAG_SHA: sha } = process.env;
  const { version } = JSON.parse(await readFile('package.json', 'utf8'));
  if (
    process.env.GITHUB_REPOSITORY !== 'fishknowsss/YouYu' ||
    process.env.GITHUB_REF !== 'refs/heads/main' ||
    !/^[a-f0-9]{40}$/.test(sha)
  )
    throw new Error('仅允许从正式主分支发布');
  const lookup = () => {
    const ids = execFileSync(
      'gh',
      [
        'api',
        repo + '/releases?per_page=100',
        '--paginate',
        '--jq',
        '.[] | select(.tag_name == ' + JSON.stringify(tag) + ') | .id'
      ],
      { encoding: 'utf8', timeout: 90000 }
    ).trim();
    if (!ids) return;
    if (!/^[1-9]\d*$/.test(ids)) throw new Error('发行记录编号无效或重复');
    return readDraft(ids);
  };
  const released = await publish({
    tag,
    notes,
    version,
    releaseDir: 'release',
    lookup,
    guard: () => checkRefs(tag, sha),
    verify: () => runPhase('verify-stage'),
    read: readDraft,
    upload: (names) =>
      execFileSync('gh', ['release', 'upload', tag, ...names.map((name) => 'release/' + name)], { stdio: 'inherit' }),
    create: async () => {
      const files = (await readdir('release')).map((name) => 'release/' + name);
      execFileSync(
        'gh',
        ['release', 'create', tag, '--verify-tag', '--draft', '--title', 'YouYu ' + tag, '--notes', notes, ...files],
        { stdio: 'inherit' }
      );
      return lookup();
    },
    promote: (id) => api('/releases/' + id, '--method', 'PATCH', '-F', 'draft=false', '-f', 'make_latest=true')
  });
  if (released.draft || released.tag_name !== tag) throw new Error('公开状态异常，停止后续操作');
  console.log(released.html_url);
}
