import { execFileSync } from 'node:child_process';
import { copyFileSync, existsSync, renameSync, rmSync } from 'node:fs';
import { join } from 'node:path';
import { buildCacheDir, hashPaths } from './runtime.mjs';

export function buildPlatform(output, useCache) {
  const source = join(import.meta.dirname, 'platform.swift');
  const target = 'arm64-apple-macos14.0';
  const compile = () => execFileSync('swiftc', ['-target', target, '-O', source, '-o', output], { stdio: 'inherit' });
  if (!useCache) return compile();
  const tool = execFileSync('swiftc', ['--version'], { encoding: 'utf8' }).trim();
  const key = hashPaths({ tool, target }, [source]).slice(0, 24);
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
