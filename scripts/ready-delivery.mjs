import { setTimeout as delay } from 'node:timers/promises';
import { readFile, appendFile } from 'node:fs/promises';
import { candidate, inspectSite } from './patch-set.mjs';
import { verifyChannels, deploymentPins } from './release-phase.mjs';
import { patchOrigins, smokeDownload } from './patch-probes.mjs';
import { published } from './publication.mjs';

export async function ready(check, wait = delay) {
  for (let attempt = 1; ; attempt++) {
    try {
      return await check();
    } catch (error) {
      console.error('Deployment readiness attempt', attempt, error);
      if (attempt === 5) throw error;
      await wait(5000);
    }
  }
}

async function main() {
  const root = process.cwd();
  const { expectedDownloadVersion, expectedVersion } = deploymentPins(process.env, true);
  const { active, pending, directory } = await inspectSite(root);
  const name = (pending?.files ?? active.names).toSorted(
    (a, b) => parseInt(a.split('-')[1]) - parseInt(b.split('-')[1])
  )[0];
  await Promise.all(
    [expectedVersion, expectedDownloadVersion].map((version, i) =>
      smokeDownload({ directory, name, version, origin: patchOrigins[i] })
    )
  );
  await ready(async () => {
    await verifyChannels(root, active);
    const page = await fetch(patchOrigins[0] + '/', { signal: AbortSignal.timeout(10000), redirect: 'error' });
    const html = await page.text();
    if (
      !page.ok ||
      ![published.macDownload, published.macFile, published.winDownload, published.winMirror].every((url) =>
        html.includes(url)
      )
    )
      throw new Error('Primary and backup installer links have not converged');
  });
  console.log('Ready', process.env.GITHUB_SHA, expectedVersion, expectedDownloadVersion);
  if (process.argv.includes('--installers')) {
    if (pending) throw new Error('Promotion incomplete');
    const releaseDir = 'release',
      version = active.version;
    const signed = await candidate({ version, releaseDir });
    if (signed.manifest !== process.env.MANIFEST) throw new Error('Unexpected sealed manifest');
    const manifest = await readFile(releaseDir + '/SHA256SUMS.txt', 'utf8');
    for (const [os, suffix] of [
      ['mac', 'arm64.dmg'],
      ['win', 'x64.exe']
    ]) {
      const line = manifest.split('\n').find((l) => l.endsWith('  YouYu-' + version + '-' + suffix));
      if (!line || !/^[a-f0-9]{64} {2}/.test(line)) throw new Error('Missing installer hash');
      await appendFile(process.env.GITHUB_OUTPUT, os + '=' + line.slice(0, 64) + '\n');
    }
  }
}
if (import.meta.main) await main();
