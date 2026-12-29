import { execFileSync } from 'node:child_process';
import { resolve } from 'node:path';
import ts from 'typescript';
import { describe, expect, it } from 'vitest';
import preferences from '../../native/mygo/testdata/preferences.json';

const TS_IPC_PATH = resolve('src/shared/ipc.ts');
const { fields, guards } = JSON.parse(
  execFileSync('go', ['-C', 'native/mygo', 'run', '-mod=readonly', '../../tests/tooling/ipc.go'], { encoding: 'utf8' })
) as { fields: Record<string, string[]>; guards: Record<string, Record<string, string[] | null>> };

function loadTsIpcInspector() {
  const program = ts.createProgram([TS_IPC_PATH], {
    target: ts.ScriptTarget.ES2022,
    module: ts.ModuleKind.ESNext,
    moduleResolution: ts.ModuleResolutionKind.Bundler,
    strict: true,
    skipLibCheck: true,
    noEmit: true
  });
  const sourceFile = program.getSourceFile(TS_IPC_PATH);
  if (!sourceFile) throw new Error(`TS source not found: ${TS_IPC_PATH}`);
  const checker = program.getTypeChecker();

  const typeDecls = new Map<string, ts.TypeAliasDeclaration | ts.InterfaceDeclaration>();
  const varDecls = new Map<string, ts.VariableDeclaration>();

  ts.forEachChild(sourceFile, (node) => {
    if (ts.isTypeAliasDeclaration(node) || ts.isInterfaceDeclaration(node)) {
      typeDecls.set(node.name.text, node);
    } else if (ts.isVariableStatement(node)) {
      for (const decl of node.declarationList.declarations) {
        if (ts.isIdentifier(decl.name)) {
          varDecls.set(decl.name.text, decl);
        }
      }
    }
  });

  function lookup(name: string, key?: string) {
    const decl = typeDecls.get(name);
    if (!decl) throw new Error('Missing IPC type: ' + name);
    const type = checker.getTypeAtLocation(decl);
    if (!key) return type;
    const field = type.getProperty(key);
    if (!field) throw new Error('Missing IPC field: ' + name + '.' + key);
    return checker.getNonNullableType(checker.getTypeOfSymbolAtLocation(field, decl));
  }

  function getTypePropertyNames(name: string, key?: string) {
    return lookup(name, key)
      .getProperties()
      .map((sym) => sym.getName())
      .sort();
  }

  function getUnionLiteralStrings(name: string, key?: string) {
    const type = lookup(name, key);
    const members = type.isUnion() ? type.types : [type];
    return members
      .map((member) => {
        if (!member.isStringLiteral() && !member.isNumberLiteral())
          throw new Error('Expected a literal union: ' + name);
        return String(member.value);
      })
      .sort();
  }

  function getConstObjectKeys(varName: string): string[] {
    const decl = varDecls.get(varName);
    if (!decl) throw new Error(`TS const not found: ${varName}`);
    const type = checker.getTypeAtLocation(decl);
    return checker
      .getPropertiesOfType(type)
      .map((sym) => sym.getName())
      .sort();
  }

  function checkPreferences() {
    const decl = typeDecls.get('WritableFeatureSettings')!;
    const writable = checker.getTypeAtLocation(decl);
    expect(Object.keys(preferences).sort()).toEqual(getTypePropertyNames('WritableFeatureSettings'));
    for (const [key, value] of Object.entries(preferences)) {
      const field = checker.getTypeOfSymbolAtLocation(writable.getProperty(key)!, decl);
      const sample =
        typeof value === 'string'
          ? checker.getStringLiteralType(value)
          : typeof value === 'number'
            ? checker.getNumberLiteralType(value)
            : checker.getBooleanType();
      expect(checker.isTypeAssignableTo(sample, field), `Invalid Go round-trip sample for ${key}`).toBe(true);
    }
  }

  const records = [...typeDecls.values()]
    .filter((decl) => ts.isInterfaceDeclaration(decl) || ts.isTypeLiteralNode(decl.type))
    .map((decl) => decl.name.text);
  return { getTypePropertyNames, getUnionLiteralStrings, getConstObjectKeys, checkPreferences, records };
}

describe('Go biz <-> TypeScript IPC cross-layer contract', () => {
  const ipc = loadTsIpcInspector();
  const { validateWindowArgs, localField, validSubscriptionProfileInput, validUserRuleInput } = guards;

  it('exercises every writable feature with a typed non-default value in Go', ipc.checkPreferences);

  it('keeps window RPC methods identical to TS businessOperations', () => {
    expect(Object.keys(validateWindowArgs).sort()).toEqual(ipc.getConstObjectKeys('businessOperations'));
  });

  it('aligns public Go JSON fields with IPC records in both directions', () => {
    // All new records are checked by default. Local storage, native-only inputs
    // and the browser API itself do not cross the bridge as named records.
    const nativeOnly = new Set([
      'PetWindowPosition',
      'AppSettings',
      'NullableString',
      'RemoteControlConfig',
      'DiagnosticExportPayload',
      'RuntimePorts',
      'NodeSelectionPolicy',
      'SubscriptionPreference'
    ]);
    const records = ipc.records.filter((name) => name !== 'YouYuApi' && name !== 'DiagnosticExportResult');
    records.push('AppSettingsInput', 'NodeSelectionNotice');
    expect(
      Object.keys(fields)
        .filter((name) => !nativeOnly.has(name))
        .sort()
    ).toEqual(records.sort());
    for (const name of records) {
      const keys =
        name === 'NodeSelectionNotice'
          ? ipc.getTypePropertyNames('AppSnapshot', 'nodeSelectionNotice')
          : ipc.getTypePropertyNames(name);
      if (name === 'AppUpdateSnapshot') {
        expect(keys.filter((key) => !fields[name].includes(key))).toEqual(['downloadedVersion', 'failureKind']);
        expect(fields[name]).toEqual(keys.filter((key) => key !== 'downloadedVersion' && key !== 'failureKind'));
      } else {
        expect(fields[name], name).toEqual(keys);
      }
    }
  });

  it('checks writable settings, subscription, and rule keys against the window allowlists', () => {
    expect(Object.keys(localField).sort()).toEqual(fields.AppSettingsInput);
    expect(Object.keys(validSubscriptionProfileInput).sort()).toEqual(fields.SubscriptionProfileInput);
    expect(Object.keys(validUserRuleInput).sort()).toEqual(fields.UserRuleInput);
  });

  it('keeps window_request enum values aligned with TS literal unions', () => {
    for (const [name, type] of Object.entries({
      setMode: 'MihomoMode',
      saveSettings: 'SettingsSaveIntent',
      selectStrategy: 'StrategyKey',
      setKernelLogLevel: 'KernelLogLevel'
    }))
      expect(validateWindowArgs[name], name).toEqual(ipc.getUnionLiteralStrings(type));
    for (const [key, type] of Object.entries({
      aiExit: 'AIExit',
      mode: 'MihomoMode',
      strategy: 'StrategyKey',
      ruleProfile: 'RuleProfile',
      closeBehavior: 'CloseBehavior',
      menuBarDisplay: 'MenuBarDisplay',
      themePreference: 'ThemePreference',
      delayTestTarget: 'DelayTestTarget',
      delayTestTimeoutMs: 'DelayTestTimeoutMs'
    }))
      expect(localField[key], key).toEqual(ipc.getUnionLiteralStrings(type));
    expect(validUserRuleInput.type).toEqual(ipc.getUnionLiteralStrings('UserRuleType'));
    expect(validUserRuleInput.action).toEqual(ipc.getUnionLiteralStrings('UserRuleAction'));
    expect(validSubscriptionProfileInput.kind).toEqual(ipc.getUnionLiteralStrings('SubscriptionProfileInput', 'kind'));
  });
});
