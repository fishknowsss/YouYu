import { copyFile, mkdir, readdir } from 'node:fs/promises';
import { join } from 'node:path';
import { candidate, inspectSite } from './patch-set.mjs';
import manifest from '../package.json' with { type: 'json' };

// Only the files in the signed descriptors may cross the job boundary.
export async function exportPatches(root, version, releaseDir, dest) {
  const next = await candidate({ version, releaseDir });
  const { pending, directory } = await inspectSite(root, { version, next });
  if (!pending) throw new Error('缺少预部署清单');
  await mkdir(dest, { recursive: true });
  for (const name of next.names) await copyFile(join(directory, name), join(dest, name));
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
if (import.meta.main) await exportPatches(process.cwd(), manifest.version, 'release', 'out/patches');
