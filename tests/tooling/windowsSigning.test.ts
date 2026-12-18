import { describe, expect, it } from 'vitest';
import {
  createWindowsPowerShellEnvironment,
  createWindowsSigningTargets,
  verifyUnsignedTargets
} from '../../scripts/windows-signing.mjs';

describe('Windows code-signing gate', () => {
  it('starts Windows PowerShell without an inherited PowerShell 7 module path', () => {
    const environment = createWindowsPowerShellEnvironment({
      KEEP: 'preserved',
      PSModulePath: 'PowerShell-7-modules',
      psmodulepath: 'case-variant-must-also-go',
      psmoduleanalysiscachepath: 'shared-cache'
    });

    expect(environment.KEEP).toBe('preserved');
    expect(Object.keys(environment).some((key) => key.toLowerCase() === 'psmodulepath')).toBe(false);
    expect(Object.keys(environment).some((key) => key.toLowerCase() === 'psmoduleanalysiscachepath')).toBe(false);
  });

  it('requires all three unmodified unsigned Windows payloads with exact paths', () => {
    const targets = createWindowsSigningTargets('build', 'installer.exe');
    expect(targets.map((t) => t.role)).toEqual(['mihomo-core', 'application', 'installer']);
    const records = targets.map((t) => ({ ...t, status: 'NotSigned' }));
    expect(() => verifyUnsignedTargets(targets, records)).not.toThrow();
    expect(() => verifyUnsignedTargets(targets, records.slice(1))).toThrow();
    for (const change of [
      { status: 'Valid' },
      { status: 'UnknownError' },
      { status: 'HashMismatch' },
      { status: 'Missing' },
      { path: 'other.exe' },
      { role: 'other' },
      { subject: 'CN=unexpected' },
      { thumbprint: 'A'.repeat(40) },
      { timestampSubject: 'unexpected' }
    ]) {
      for (const index of [0, 1, 2])
        expect(() =>
          verifyUnsignedTargets(
            targets,
            records.map((r, i) => (i === index ? { ...r, ...change } : r))
          )
        ).toThrow();
    }
  });
});
