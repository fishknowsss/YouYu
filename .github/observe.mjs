import cp from 'node:child_process';
import { syncBuiltinESMExports } from 'node:module';
import { readFileSync, existsSync } from 'node:fs';
import { join } from 'node:path';
const { spawn } = cp;
cp.spawn = function (file, args, opts) {
  if (!args?.includes('--remote-debugging-port=0')) return spawn(file, args, opts);
  const start = performance.now(),
    now = () => Math.round(performance.now() - start);
  const p = spawn(file, args, opts);
  const profile = args
    .find((a) => a.startsWith('--user-data-dir='))
    .split('=')
    .slice(1)
    .join('=');
  const port = join(profile, 'DevToolsActivePort');
  let msg = '',
    first,
    dbus = 0,
    portAt,
    announced;
  const t = setInterval(() => {
    if (!portAt && existsSync(port)) portAt = now();
  }, 25);
  p.stderr.on('data', (buf) => {
    first ??= now();
    msg += buf;
    dbus += (buf.toString().match(/Could not parse server address/g) || []).length;
    if (!announced && msg.includes('DevTools listening on')) {
      announced = now();
      console.log('FIRST', JSON.stringify({ announced, first, dbus, file: existsSync(port) }));
    }
  });
  p.once('exit', () => {
    clearInterval(t);
    console.log('FINISHED', JSON.stringify({ first, announced, dbus, portAt, duration: now() }));
  });
  if (process.platform === 'linux') {
    for (const sec of [1, 4, 8, 14])
      setTimeout(() => {
        if (!announced && p.exitCode === null && p.signalCode === null) {
          for (const name of ['stat', 'io', 'wchan']) {
            try {
              console.log('BOOT', sec, name, readFileSync('/proc/' + p.pid + '/' + name, 'utf8').slice(0, 350));
            } catch (e) {
              console.log('unavailable', name, e.code);
            }
          }
        }
      }, sec * 1000).unref();
  }
  return p;
};
syncBuiltinESMExports();
