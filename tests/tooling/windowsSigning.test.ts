import { describe, expect, it } from 'vitest';
import {
  assertWindowsSigningEnvironment,
  createWindowsPowerShellEnvironment,
  createWindowsSigningTargets,
  validateAuthenticodeRecords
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

  it('requires an explicit certificate source and publisher when enforcement is enabled', () => {
    expect(() => assertWindowsSigningEnvironment({ YOUYU_REQUIRE_CODE_SIGNING: '1' })).toThrow(
      /YOUYU_WINDOWS_CERT_SHA1/
    );
    expect(() =>
      assertWindowsSigningEnvironment({ YOUYU_REQUIRE_CODE_SIGNING: '1', YOUYU_WINDOWS_CERT_SHA1: 'A'.repeat(40) })
    ).toThrow(/YOUYU_WINDOWS_PUBLISHER_NAME/);
    expect(
      assertWindowsSigningEnvironment({
        YOUYU_REQUIRE_CODE_SIGNING: '1',
        YOUYU_WINDOWS_CERT_SHA1: 'A'.repeat(40),
        YOUYU_WINDOWS_PUBLISHER_NAME: 'Fishknowsss'
      })
    ).toEqual({ required: true, publisherName: 'Fishknowsss' });
    expect(assertWindowsSigningEnvironment({})).toEqual({ required: false, publisherName: undefined });
  });

  it('fails closed when any signing material is present without explicit enforcement', () => {
    for (const [name, value] of [
      ['YOUYU_WINDOWS_CERT_SHA1', 'A'.repeat(40)],
      ['CSC_LINK', 'certificate.pfx'],
      ['WIN_CSC_LINK', 'certificate.pfx'],
      ['CSC_KEY_PASSWORD', 'secret'],
      ['WIN_CSC_KEY_PASSWORD', 'secret'],
      ['YOUYU_WINDOWS_PUBLISHER_NAME', 'Fishknowsss']
    ]) {
      expect(() => assertWindowsSigningEnvironment({ [name]: value })).toThrow(/YOUYU_REQUIRE_CODE_SIGNING is not 1/);
      expect(() => assertWindowsSigningEnvironment({ YOUYU_REQUIRE_CODE_SIGNING: '0', [name]: value })).toThrow(
        /YOUYU_REQUIRE_CODE_SIGNING is not 1/
      );
    }

    expect(() => assertWindowsSigningEnvironment({ YOUYU_REQUIRE_CODE_SIGNING: 'true' })).toThrow(/either 0 or 1/);
    expect(assertWindowsSigningEnvironment({ CSC_LINK: '  ', YOUYU_REQUIRE_CODE_SIGNING: '0' })).toEqual({
      required: false,
      publisherName: undefined
    });
  });

  it('signs only the offline core, native app and one installer, in that order', () => {
    const targets = createWindowsSigningTargets('C:/stage', 'C:/out/YouYu-2.0.0-x64.exe');
    expect(targets.map((t) => [t.role, t.path.replaceAll('\\', '/')])).toEqual([
      ['mihomo-core', 'C:/stage/resources/mihomo.exe'],
      ['application', 'C:/stage/YouYu.exe'],
      ['installer', 'C:/out/YouYu-2.0.0-x64.exe']
    ]);
  });

  it('requires one valid signer and an RFC3161 timestamp on every target', () => {
    const records = ['installer', 'application', 'mihomo-core'].map((role, index) => ({
      role,
      path: `target-${index}.exe`,
      status: 'Valid',
      subject: 'CN=Fishknowsss, O=Fishknowsss',
      thumbprint: 'A'.repeat(40),
      timestampSubject: 'CN=DigiCert Timestamp 2022'
    }));

    expect(validateAuthenticodeRecords(records, { expectedPublisher: 'Fishknowsss' })).toEqual({
      signerThumbprint: 'A'.repeat(40),
      targetCount: 3
    });
    expect(() =>
      validateAuthenticodeRecords([{ ...records[0], status: 'NotSigned' }, ...records.slice(1)], {
        expectedPublisher: 'Fishknowsss'
      })
    ).toThrow(/NotSigned/);
    expect(() =>
      validateAuthenticodeRecords([{ ...records[0], timestampSubject: undefined }, ...records.slice(1)], {
        expectedPublisher: 'Fishknowsss'
      })
    ).toThrow(/timestamp/);
    expect(() =>
      validateAuthenticodeRecords([{ ...records[0], thumbprint: 'B'.repeat(40) }, ...records.slice(1)], {
        expectedPublisher: 'Fishknowsss'
      })
    ).toThrow(/same certificate/);
  });

  it('matches the exact updater publisher instead of accepting a subject substring', () => {
    const record = {
      role: 'installer',
      path: 'installer.exe',
      status: 'Valid',
      subject: 'CN=Evil Fishknowsss Tools, O=Other Publisher',
      thumbprint: 'A'.repeat(40),
      timestampSubject: 'CN=DigiCert Timestamp 2022'
    };

    expect(() => validateAuthenticodeRecords([record], { expectedPublisher: 'Fishknowsss' })).toThrow(
      /signer does not match/
    );
    expect(() =>
      validateAuthenticodeRecords([{ ...record, subject: 'CN=Fishknowsss, O=Fishknowsss' }], {
        expectedPublisher: 'fishknowsss'
      })
    ).toThrow(/signer does not match/);
    expect(
      validateAuthenticodeRecords([{ ...record, subject: 'CN=Fishknowsss, O=Fishknowsss' }], {
        expectedPublisher: ' Fishknowsss '
      })
    ).toEqual({ signerThumbprint: 'A'.repeat(40), targetCount: 1 });
  });

  it('normalizes DN whitespace, quoting, and escaping while comparing fields exactly', () => {
    const record = {
      role: 'installer',
      path: 'installer.exe',
      status: 'Valid',
      subject: 'CN=Fishknowsss\\, Inc., O=YouYu Studio, C=CN',
      thumbprint: 'A'.repeat(40),
      timestampSubject: 'CN=DigiCert Timestamp 2022'
    };

    expect(
      validateAuthenticodeRecords([record], {
        expectedPublisher: ' CN="Fishknowsss, Inc." ; O = YouYu Studio '
      })
    ).toEqual({ signerThumbprint: 'A'.repeat(40), targetCount: 1 });
    expect(() =>
      validateAuthenticodeRecords([record], {
        expectedPublisher: 'CN=Fishknowsss\\2C Inc., O=Different Studio'
      })
    ).toThrow(/signer does not match/);
  });
});
