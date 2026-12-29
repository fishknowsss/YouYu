import { execFileSync } from 'node:child_process';
import { copyFileSync, existsSync, renameSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { buildCacheDir, hashPaths } from './runtime.mjs';

export function buildPlatform(output, useCache, release = false) {
  const source = join(import.meta.dirname, 'platform.swift');
  const target = 'arm64-apple-macos14.0';
  const flags = ['-target', target, '-O', ...(release ? ['-DYOUYU_RELEASE'] : [])];
  const compile = () => execFileSync('swiftc', [...flags, source, '-o', output], { stdio: 'inherit' });
  if (!useCache) return compile();
  const tool = execFileSync('swiftc', ['--version'], { encoding: 'utf8' }).trim();
  const key = hashPaths({ tool, flags }, [source]).slice(0, 24);
  const cached = join(buildCacheDir(), 'youyu-platform-' + key);
  if (existsSync(cached)) return copyFileSync(cached, output);
  compile();
  const tmp = cached + '.tmp-' + process.pid;
  try {
    copyFileSync(output, tmp);
    if (!existsSync(cached)) renameSync(tmp, cached);
  } finally {
    rmSync(tmp, { force: true });
  }
}
