import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import ts from 'typescript';
import { describe, expect, it } from 'vitest';
import preferences from '../../native/mygo/testdata/preferences.json';

const ROOT = resolve('.');
const GO_TYPES_PATH = resolve(ROOT, 'native/mygo/internal/biz/types.go');
const GO_WINDOW_REQUEST_PATH = resolve(ROOT, 'native/mygo/internal/biz/window_request.go');
const TS_IPC_PATH = resolve(ROOT, 'src/shared/ipc.ts');

function stripGoComments(source: string): string {
  return source.replace(/\/\*[\s\S]*?\*\//g, '').replace(/\/\/[^\n]*/g, '');
}

function extractBraceBlock(source: string, openBraceIndex: number): string {
  let depth = 0;
  let inString: '"' | '`' | "'" | null = null;
  let escaped = false;
  for (let i = openBraceIndex; i < source.length; i++) {
    const ch = source[i];
    if (inString) {
      if (inString !== '`' && escaped) {
        escaped = false;
        continue;
      }
      if (inString !== '`' && ch === '\\') {
        escaped = true;
        continue;
      }
      if (ch === inString) inString = null;
      continue;
    }
    if (ch === '"' || ch === '`' || ch === "'") {
      inString = ch;
      continue;
    }
    if (ch === '{') {
      depth++;
    } else if (ch === '}') {
      depth--;
      if (depth === 0) return source.slice(openBraceIndex + 1, i);
    }
  }
  throw new Error('Unbalanced brace block in Go source');
}

function extractGoFunctionBody(source: string, funcName: string): string {
  const clean = stripGoComments(source);
  const re = new RegExp(`func\\s+${funcName}\\s*\\([^)]*\\)[^{]*\\{`);
  const match = re.exec(clean);
  if (!match) throw new Error(`Go function not found: ${funcName}`);
  return extractBraceBlock(clean, match.index + match[0].length - 1);
}

function extractTopLevelSwitchCaseStrings(body: string, switchExpr: string): string[] {
  const re = new RegExp(`switch\\s+${switchExpr}\\s*\\{`);
  const match = re.exec(body);
  if (!match) throw new Error(`Go switch not found: switch ${switchExpr}`);
  const switchBlock = extractBraceBlock(body, match.index + match[0].length - 1);

  const values: string[] = [];
  let depth = 0;
  for (const rawLine of switchBlock.split('\n')) {
    const line = rawLine.trim();
    if (depth === 0 && line.startsWith('case ')) {
      const colonIdx = line.indexOf(':');
      const header = colonIdx >= 0 ? line.slice(5, colonIdx) : line.slice(5);
      for (const m of header.matchAll(/"([^"]+)"/g)) {
        values.push(m[1]);
      }
    }
    for (const ch of line) {
      if (ch === '{') depth++;
      else if (ch === '}') depth--;
    }
  }
  return [...new Set(values)].sort();
}

function extractGoStructJsonFields(source: string, structName: string): string[] {
  const clean = stripGoComments(source);
  const re = new RegExp(`type\\s+${structName}\\s+struct\\s*\\{`);
  const match = re.exec(clean);
  if (!match) throw new Error(`Go struct not found: ${structName}`);
  const block = extractBraceBlock(clean, match.index + match[0].length - 1);

  const fields: string[] = [];
  for (const rawLine of block.split('\n')) {
    const line = rawLine.trim();
    if (!line) continue;
    const tagMatch = line.match(/`[^`]*json:"([^"]+)"[^`]*`/);
    if (!tagMatch) continue;
    const jsonName = tagMatch[1].split(',')[0];
    if (!jsonName || jsonName === '-') continue;
    fields.push(jsonName);
  }
  return [...new Set(fields)].sort();
}

function extractOneOfArgsInCase(body: string, caseName: string): string[] {
  const re = new RegExp(`case\\s+"${caseName}"\\s*:([\\s\\S]*?)(?=\\n\\s*(?:case\\s+|default\\s*:|$))`);
  const match = re.exec(body);
  if (!match) throw new Error(`Go case not found: ${caseName}`);
  const start = match[1].indexOf('oneOf(');
  if (start < 0) throw new Error(`oneOf(...) not found in case ${caseName}`);

  let depth = 0;
  let end = -1;
  for (let i = start + 5; i < match[1].length; i++) {
    const ch = match[1][i];
    if (ch === '(') depth++;
    else if (ch === ')') {
      depth--;
      if (depth === 0) {
        end = i;
        break;
      }
    }
  }
  if (end < 0) throw new Error(`Unbalanced oneOf(...) in case ${caseName}`);
  const inner = match[1].slice(start + 6, end);
  const args = [...inner.matchAll(/"([^"]+)"/g)].map((m) => m[1]);
  return [...new Set(args)].sort();
}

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

  function getTypePropertyNames(typeName: string): string[] {
    const decl = typeDecls.get(typeName);
    if (!decl) throw new Error(`TS type not found: ${typeName}`);
    const type = checker.getTypeAtLocation(decl);
    return checker
      .getPropertiesOfType(type)
      .map((sym) => sym.getName())
      .sort();
  }

  function getUnionLiteralStrings(typeName: string): string[] {
    const decl = typeDecls.get(typeName);
    if (!decl) throw new Error(`TS union type not found: ${typeName}`);
    const type = checker.getTypeAtLocation(decl);
    const members = type.isUnion() ? type.types : [type];
    const literals: string[] = [];
    for (const member of members) {
      if (member.isStringLiteral()) literals.push(member.value);
      else if (member.isNumberLiteral()) literals.push(String(member.value));
    }
    return [...new Set(literals)].sort();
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

  return { getTypePropertyNames, getUnionLiteralStrings, getConstObjectKeys, checkPreferences };
}

describe('Go biz <-> TypeScript IPC cross-layer contract', () => {
  const goTypes = readFileSync(GO_TYPES_PATH, 'utf8');
  const goWindowRequest = readFileSync(GO_WINDOW_REQUEST_PATH, 'utf8');
  const tsIpc = loadTsIpcInspector();

  it('exercises every writable feature with a typed non-default value in Go', tsIpc.checkPreferences);

  it('keeps window_request.go RPC method allowlist identical to TS businessOperations', () => {
    const validateBody = extractGoFunctionBody(goWindowRequest, 'validateWindowArgs');
    const goMethods = extractTopLevelSwitchCaseStrings(validateBody, 'method');
    const tsMethods = tsIpc.getConstObjectKeys('businessOperations');

    expect(goMethods).toEqual(tsMethods);
  });

  it('keeps mirrored Go biz structs and TS IPC types field-for-field aligned', () => {
    const mirroredTypes = [
      'ServiceExit',
      'RuntimeEvent',
      'BackupPreview',
      'SubscriptionDiff',
      'FeatureSettings',
      'SubscriptionUserinfo',
      'SubscriptionProfile',
      'SubscriptionProfileInput',
      'UserRule',
      'UserRuleInput',
      'ActiveConnection',
      'ConnectionCounters',
      'ConnectionsSnapshot',
      'ProxyNode',
      'NodeAvailabilitySnapshot',
      'CurrentNodeHealth',
      'StrategyGroup',
      'RuntimeStats',
      'RateSample',
      'NetworkOverview',
      'TrafficNodeUsageSummary',
      'TrafficNodeUsageStats',
      'PersistentTrafficStats',
      'ConnectivityTimings',
      'ConnectivityResult',
      'NodeDelayResult',
      'NodeBandwidthResult',
      'TestTask',
      'TestSession',
      'RepairProgress',
      'AppDiagnostics',
      'AppSnapshot',
      'OperationRequest',
      'KernelLogEntry',
      'KernelLogsSnapshot',
      'RuleMatchInput',
      'RuleMatchResult'
    ];

    for (const name of mirroredTypes) {
      const goFields = extractGoStructJsonFields(goTypes, name);
      const tsFields = tsIpc.getTypePropertyNames(name);
      expect(goFields, `${name} Go JSON fields must match TS IPC fields`).toEqual(tsFields);
    }

    // Go AppUpdateSnapshot fields are a strict subset of TS AppUpdateSnapshot
    // (TS keeps optional presentation fields for site demo and update helpers).
    const goUpdateFields = extractGoStructJsonFields(goTypes, 'AppUpdateSnapshot');
    const tsUpdateFields = new Set(tsIpc.getTypePropertyNames('AppUpdateSnapshot'));
    for (const field of goUpdateFields) {
      expect(tsUpdateFields.has(field), `AppUpdateSnapshot.${field} missing in TS`).toBe(true);
    }
  });

  it('keeps writable settings, subscription, and user rule keys aligned across Go and TS', () => {
    const localBody = extractGoFunctionBody(goWindowRequest, 'localField');
    const subProfileBody = extractGoFunctionBody(goWindowRequest, 'validSubscriptionProfileInput');
    const userRuleBody = extractGoFunctionBody(goWindowRequest, 'validUserRuleInput');

    const goAllowedSettingsKeys = extractTopLevelSwitchCaseStrings(localBody, 'k');
    const tsSettingsKeys = tsIpc.getTypePropertyNames('AppSettingsInput');
    const goSettingsStructKeys = extractGoStructJsonFields(goTypes, 'AppSettingsInput');

    expect(goAllowedSettingsKeys, 'localField allowlist must match TS AppSettingsInput').toEqual(tsSettingsKeys);
    expect(goAllowedSettingsKeys, 'Go AppSettingsInput public keys must match window_request allowlist').toEqual(
      goSettingsStructKeys
    );

    expect(extractTopLevelSwitchCaseStrings(subProfileBody, 'k')).toEqual(
      tsIpc.getTypePropertyNames('SubscriptionProfileInput')
    );
    expect(extractTopLevelSwitchCaseStrings(userRuleBody, 'k')).toEqual(tsIpc.getTypePropertyNames('UserRuleInput'));
  });

  it('keeps window_request enum values aligned with TS literal unions', () => {
    const validateBody = extractGoFunctionBody(goWindowRequest, 'validateWindowArgs');
    const localBody = extractGoFunctionBody(goWindowRequest, 'localField');
    const userRuleBody = extractGoFunctionBody(goWindowRequest, 'validUserRuleInput');

    expect(extractOneOfArgsInCase(validateBody, 'setMode')).toEqual(tsIpc.getUnionLiteralStrings('MihomoMode'));
    expect(extractOneOfArgsInCase(validateBody, 'saveSettings')).toEqual(
      tsIpc.getUnionLiteralStrings('SettingsSaveIntent')
    );
    expect(extractOneOfArgsInCase(localBody, 'aiExit')).toEqual(tsIpc.getUnionLiteralStrings('AIExit'));
    expect(extractOneOfArgsInCase(localBody, 'mode')).toEqual(tsIpc.getUnionLiteralStrings('MihomoMode'));
    expect(extractOneOfArgsInCase(validateBody, 'selectStrategy')).toEqual(tsIpc.getUnionLiteralStrings('StrategyKey'));
    expect(extractOneOfArgsInCase(localBody, 'strategy')).toEqual(tsIpc.getUnionLiteralStrings('StrategyKey'));
    expect(extractOneOfArgsInCase(localBody, 'ruleProfile')).toEqual(tsIpc.getUnionLiteralStrings('RuleProfile'));
    expect(extractOneOfArgsInCase(localBody, 'closeBehavior')).toEqual(tsIpc.getUnionLiteralStrings('CloseBehavior'));
    expect(extractOneOfArgsInCase(localBody, 'menuBarDisplay')).toEqual(tsIpc.getUnionLiteralStrings('MenuBarDisplay'));
    expect(extractOneOfArgsInCase(localBody, 'themePreference')).toEqual(
      tsIpc.getUnionLiteralStrings('ThemePreference')
    );
    expect(extractOneOfArgsInCase(localBody, 'delayTestTarget')).toEqual(
      tsIpc.getUnionLiteralStrings('DelayTestTarget')
    );
    expect(extractOneOfArgsInCase(localBody, 'delayTestTimeoutMs')).toEqual(
      tsIpc.getUnionLiteralStrings('DelayTestTimeoutMs')
    );
    expect(extractOneOfArgsInCase(userRuleBody, 'type')).toEqual(tsIpc.getUnionLiteralStrings('UserRuleType'));
    expect(extractOneOfArgsInCase(userRuleBody, 'action')).toEqual(tsIpc.getUnionLiteralStrings('UserRuleAction'));
    expect(extractOneOfArgsInCase(validateBody, 'setKernelLogLevel')).toEqual(
      tsIpc.getUnionLiteralStrings('KernelLogLevel')
    );
  });
});
