import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { appendFile, cp, mkdir, readFile, writeFile } from 'node:fs/promises';
import { join, resolve } from 'node:path';
import { desktopFiles, publicKey } from './desktop-release.mjs';
import { publishedBases, syncSiteDeltas, windowsContent } from './update-deltas.mjs';
import { candidate } from './patch-set.mjs';
import { parallel } from './release-transfer.mjs';
import { goTest } from './go-test.mjs';

const run = promisify(execFile);
const root = resolve('qa');
const current = resolve('release');
const archiveRoot = join(root, 'archive');
const version = JSON.parse(await readFile('package.json')).version;
const { GITHUB_ENV, GITHUB_ACTIONS, RUNNER_ENVIRONMENT } = process.env;
if (GITHUB_ACTIONS !== 'true' || RUNNER_ENVIRONMENT !== 'github-hosted')
  throw new Error('Requires a disposable runner');
const { files } = desktopFiles(version);
switch (process.argv[2]) {
  case 'fetch': {
    const bases = publishedBases(version, true);
    const latest = await run('gh', ['api', 'repos/fishknowsss/YouYu/releases/latest', '--jq', '.tag_name']);
    if (latest.stdout.trim() !== 'v' + version) throw new Error('公开版本不符');
    const revisions = new Set(['2.4.9', '2.4.10', '2.4.11', '2.4.12', '2.4.13', '2.5.0', '2.5.2', ...bases, version]);
    await parallel([...revisions], 3, async (v) => {
      const dir = v === version ? current : join(archiveRoot, v);
      await run('gh', ['release', 'download', 'v' + v, '--dir', dir]);
      const evidence = await candidate({ version: v, releaseDir: dir });
      console.log('Verified public release', v, evidence.manifest);
    });
    const [previous] = bases;
    await writeFile(join(root, 'bases.json'), JSON.stringify(bases));
    await appendFile(GITHUB_ENV, `YOUYU_PUBLIC_VERSION=${version}\nYOUYU_PREVIOUS_VERSION=${previous}\n`);
    break;
  }
  case 'replay': {
    const bases = JSON.parse(await readFile(join(root, 'bases.json')));
    await cp(current, join(root, 'current'), { recursive: true });
    await syncSiteDeltas({ version, releaseDir: current, archiveRoot, directory: join(root, 'updates') });
    for (const from of bases) {
      await cp(join(archiveRoot, from), join(root, 'previous'), { recursive: true });
      await writeFile(join(root, 'channel.json'), JSON.stringify({ publicKey, version, from }));
      await goTest(['-run', '^TestReleaseDelivery$', './internal/update'], ['TestReleaseDelivery'], {
        env: { ...process.env, YOUYU_UPDATE_FIXTURE: root }
      });
      console.log('Replayed public update', from, version);
    }
    break;
  }
  case 'install': {
    const previous = process.env.YOUYU_PREVIOUS_VERSION;
    const win = process.platform === 'win32';
    const source = join(
      archiveRoot,
      previous,
      desktopFiles(previous).files.find((x) => x.target === (win ? 'windows-x64' : 'mac-arm64')).file
    );
    const env = { ...process.env, YOUYU_PREVIOUS_BUNDLE: source };
    if (win) {
      const setup = join(current, files.find((x) => x.target === 'windows-x64').file);
      await writeFile(join(root, 'signed.tar'), windowsContent(await readFile(setup), version));
      const app = resolve('native/mygo/.cache/windows-release');
      await mkdir(app, { recursive: true });
      await run('python3', [
        '-X',
        'utf8',
        '-c',
        `import tarfile,sys
with tarfile.open('qa/signed.tar',mode='r:') as tar:
    assert all(m.isfile() for m in tar)
    tar.extractall(sys.argv[1],filter='data')`,
        app
      ]);
      await appendFile(
        GITHUB_ENV,
        `YOUYU_TEST_APP_DIR=${app}\nYOUYU_TEST_SETUP=${setup}\nYOUYU_PREVIOUS_BUNDLE=${source}\n`
      );
    } else {
      await run('tar', ['-xzf', source, '-C', root]);
      env.YOUYU_PREVIOUS_BUNDLE = join(root, 'YouYu.app');
      await goTest(
        ['-run', '^TestMacDistribution$', '.'],
        ['TestMacDistribution/same', 'TestMacDistribution/upgrade'],
        { env: { ...env, YOUYU_TEST_MAC_DIST: current, YOUYU_TEST_MAC_VERSION: version } }
      );
    }
    break;
  }
  case 'channel':
    await goTest(
      ['-timeout=13m', '-tags', 'releaseqa', '-run', '^TestLivePublicChannel$', './internal/update'],
      [
        'TestLivePublicChannel',
        ...['ordinary', 'midstream', 'mirror-only', 'github-only'].map((m) => 'TestLivePublicChannel/' + m)
      ]
    );
    break;
  default:
    throw new Error('Unknown release acceptance step');
}
