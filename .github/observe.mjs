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
  let total = 0,
    blocked = 0,
    active = 0;
  const holds = {};
  const sample = () => {
    if (announced) return;
    try {
      const read = (k) => readFileSync('/proc/' + p.pid + '/' + k, 'utf8');
      const stat = read('stat').split(' ');
      const io = read('io');
      const channel = read('wchan').trim();
      holds[channel] = (holds[channel] ?? 0) + 1;
      total++;
      if (stat[2] === 'D') blocked++;
      if (stat[2] === 'R') active++;
      if (total % 20 === 1)
        console.log(
          'SAMPLE',
          JSON.stringify({
            ms: now(),
            blocked,
            active,
            stat: stat[2],
            major: +stat[11],
            read: +io.match(/read_bytes: (\d+)/)?.[1],
            cpu: +stat[13] + +stat[14],
            channel
          })
        );
    } catch (e) {
      if (e.code !== 'ENOENT') console.log('unavailable', e.code);
    }
  };
  const t = setInterval(() => {
    sample();
    if (!portAt && existsSync(port)) portAt = now();
  }, 25);
  p.stderr.on('data', (buf) => {
    first ??= now();
    msg += buf;
    dbus += (buf.toString().match(/Could not parse server address/g) || []).length;
    if (!announced && msg.includes('DevTools listening on')) {
      announced = now();
      console.log(
        'FIRST',
        JSON.stringify({ announced, first, dbus, file: existsSync(port), total, blocked, active, holds })
      );
    }
  });
  p.once('exit', () => {
    clearInterval(t);
    console.log('FINISHED', JSON.stringify({ first, announced, dbus, portAt, duration: now() }));
  });
  return p;
};
syncBuiltinESMExports();
