import { lstat, mkdir, mkdtemp, readdir, rename, rm } from 'node:fs/promises';
import { dirname, join, resolve } from 'node:path';

// Never expose a partially built set or put its rollback copy in the served tree.
export async function replaceSiteFiles(directory, allowed, build) {
  const parent = dirname(resolve(directory));
  await mkdir(parent, { recursive: true });
  const work = await mkdtemp(join(dirname(parent), '.youyu-updates-'));
  const staging = join(work, 'verified');
  const backup = join(work, 'previous');
  let saved = false;
  try {
    await mkdir(staging);
    await build(staging);
    try {
      if (!(await lstat(directory)).isDirectory()) throw new Error('更新目录无效');
      const previous = await readdir(directory, { withFileTypes: true });
      if (previous.some((f) => !f.isFile() || !allowed(f.name))) throw new Error('拒绝覆盖含其他文件的更新目录');
      await rename(directory, backup);
      saved = true;
    } catch (error) {
      if (error.code !== 'ENOENT') throw error;
    }
    try {
      await rename(staging, directory);
    } catch (error) {
      if (saved) {
        await rename(backup, directory);
        saved = false;
      }
      throw error;
    }
    saved = false;
  } finally {
    if (!saved) await rm(work, { recursive: true, force: true });
  }
}
