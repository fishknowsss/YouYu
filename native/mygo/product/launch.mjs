import { existsSync, statSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { join } from 'node:path';

const built = fileURLToPath(new URL('../../../mac-builds/YouYu.app', import.meta.url));
const installed = '/Applications/YouYu.app';
const executable = (app) => join(app, 'Contents/MacOS/YouYu');
const currentInstallation =
  existsSync(executable(installed)) &&
  (!existsSync(executable(built)) || statSync(executable(installed)).mtimeMs >= statSync(executable(built)).mtimeMs);
if (!currentInstallation && !existsSync(executable(built))) await import('./package.mjs');
execFileSync('/usr/bin/open', [currentInstallation ? installed : built]);
