import { spawn } from 'node:child_process';
import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { resolve } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';

const here = fileURLToPath(new URL('.', import.meta.url));
const root = resolve(here, '../..');
const command = process.argv[2];
if (!['dev', 'dev:core', 'check', 'check:focused', 'core:check', 'interact'].includes(command))
  throw new Error('Unknown development command');
const children = new Set();
function start(file, args, options = {}) {
  const child = spawn(file, args, { cwd: here, stdio: 'inherit', ...options });
  const done = new Promise((accept, reject) => {
    child.once('error', reject);
    child.once('close', (code, signal) => accept(code ?? (signal ? 1 : 0)));
  });
  // Retain startup failures until their owning step awaits them.
  done.catch(() => undefined);
  children.add(child);
  child.once('close', () => children.delete(child));
  return { child, done };
}
for (const signal of ['SIGINT', 'SIGTERM']) {
  process.once(signal, () => {
    for (const child of children) child.kill(signal);
    process.exitCode = signal === 'SIGINT' ? 130 : 143;
  });
}
async function step(file, args, options) {
  const code = await start(file, args, options).done;
  if (code !== 0) throw new Error(`${file} exited with code ${code}`);
}

mkdirSync(resolve(here, '.cache'), { recursive: true });
rmSync(resolve(here, '.cache/launcher-error.txt'), { force: true });
if (command === 'check') rmSync(resolve(here, '.cache/result.json'), { force: true });
try {
  await step(process.execPath, ['audit.mjs']);
  await step(process.execPath, [resolve(root, 'node_modules/typescript/bin/tsc'), '-p', 'tsconfig.json']);
  if (command === 'dev' || command === 'dev:core' || command === 'interact') {
    await step('go', ['tool', 'mygo', 'dev'], {
      env: {
        ...process.env,
        YOUYU_SMOKE_INTERACTION: command === 'interact' ? '1' : '0',
        YOUYU_SMOKE_CORE: command === 'dev:core' ? '1' : '0'
      }
    });
  } else {
    if (command === 'check') await step('go', ['test', './...']);
    // Run the checker directly: mygo dev stays watching after an app failure.
    const executable = resolve(here, '.cache', process.platform === 'win32' ? 'native-check.exe' : 'native-check');
    await step('go', ['build', '-o', executable, '.']);
    if (command === 'core:check') {
      await step(executable, ['-core-check'], { timeout: 45_000 });
      process.exitCode = 0;
    } else {
      const web = start(
        process.execPath,
        [resolve(root, 'node_modules/vite/bin/vite.js'), '--config', resolve(here, 'vite.config.ts')],
        { cwd: root }
      );
      const deadline = Date.now() + 10_000;
      for (;;) {
        const exited = await Promise.race([web.done.then(() => true), delay(100).then(() => false)]);
        if (exited) throw new Error('Vite stopped; check whether port 5173 is already occupied');
        try {
          const response = await fetch('http://127.0.0.1:5173/', { signal: AbortSignal.timeout(500) });
          if (response.ok) break;
        } catch {
          /* Vite is still starting. */
        }
        if (Date.now() >= deadline) throw new Error('Vite did not become ready in 10 seconds');
      }
      await step(executable, [command === 'check:focused' ? '-check-focused' : '-check'], {
        env: { ...process.env, MYGO_DEV_URL: 'http://127.0.0.1:5173' },
        timeout: 120_000
      });
      const result = JSON.parse(
        readFileSync(
          resolve(here, command === 'check:focused' ? '.cache/focused-result.json' : '.cache/result.json'),
          'utf8'
        )
      );
      if (!result.passed) throw new Error('Native check did not pass');
    }
  }
} catch (error) {
  writeFileSync(resolve(here, '.cache/launcher-error.txt'), `${error.message}\n`);
  console.error(error.message);
  process.exitCode = 1;
} finally {
  const remaining = [...children];
  for (const child of remaining) child.kill('SIGTERM');
  await Promise.all(
    remaining.map((child) =>
      child.exitCode !== null || child.signalCode !== null
        ? undefined
        : new Promise((accept) => child.once('close', accept))
    )
  );
}
