import { parseArgs } from 'node:util';
import { changedFiles, changedPlan, fastChecks, fullChecks, workerBuilds } from './check-scope.mjs';

export function localPlan(args, cwd) {
  const { values } = parseArgs({
    args,
    options: {
      full: { type: 'boolean' },
      'no-cache': { type: 'boolean' },
      plan: { type: 'boolean' },
      changed: { type: 'boolean' },
      base: { type: 'string' },
      only: { type: 'string' },
      merge: { type: 'boolean' },
      jobs: { type: 'string' },
      verbose: { type: 'boolean' }
    }
  });
  if ([values.full, values.merge, values.changed, values.only !== undefined].filter(Boolean).length > 1)
    throw new Error('请选择一种检查范围');
  if (values.base !== undefined && !values.changed) throw new Error('--base 仅用于 --changed');
  if (values.jobs !== undefined && !/^[1-9]\d?$/.test(values.jobs)) throw new Error('--jobs 需要 1 到 99 的整数');
  const options = {
    plan: values.plan,
    verbose: values.verbose,
    jobs: values.jobs && Number(values.jobs),
    noCache: values['no-cache'] || values.merge,
    filters: []
  };
  if (values.merge) return { ...options, mode: 'merge', tasks: ['doctor', ...fullChecks, ...workerBuilds] };
  if (values.changed) {
    const files = changedFiles(cwd, values.base);
    return { ...options, mode: 'changed', files, ...changedPlan(files, cwd) };
  }
  if (values.only !== undefined) {
    const tasks = [...new Set(values.only.split(','))];
    for (const name of tasks)
      if (![...fullChecks, ...workerBuilds, 'contracts', 'doctor'].includes(name))
        throw new Error('未知检查项 ' + name);
    return { ...options, mode: 'only', tasks };
  }
  return { ...options, mode: values.full ? 'full' : 'fast', tasks: values.full ? fullChecks : fastChecks };
}
