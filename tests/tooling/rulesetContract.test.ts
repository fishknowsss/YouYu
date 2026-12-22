import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import ts from 'typescript';
import { describe, expect, it } from 'vitest';

const ROOT = resolve('.');
const GO_RULES_PATH = resolve(ROOT, 'native/mygo/internal/biz/mihomo_rules.go');
const WORKER_INDEX_PATH = resolve(ROOT, 'cloudflare/youyu-download/src/index.ts');

type GoRuleSetDef = {
  name: string;
  file: string;
  behavior: string;
};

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

function parseGoRuleSetDefs(source: string): GoRuleSetDef[] {
  const clean = stripGoComments(source);
  const match = /var\s+ruleSetDefs\s*=\s*\[\]ruleSetDef\s*\{/.exec(clean);
  if (!match) throw new Error('ruleSetDefs not found in mihomo_rules.go');
  const block = extractBraceBlock(clean, match.index + match[0].length - 1);

  const defs: GoRuleSetDef[] = [];
  let cursor = 0;
  while (cursor < block.length) {
    const open = block.indexOf('{', cursor);
    if (open < 0) break;
    const entry = extractBraceBlock(block, open).trim();
    cursor = open + entry.length + 2;

    const keyedName = entry.match(/\bName\s*:\s*"([^"]+)"/)?.[1];
    const keyedFile = entry.match(/\bFile\s*:\s*"([^"]+)"/)?.[1];
    const keyedBehavior = entry.match(/\bBehavior\s*:\s*"([^"]+)"/)?.[1];
    if (keyedName && keyedFile && keyedBehavior) {
      defs.push({ name: keyedName, file: keyedFile, behavior: keyedBehavior });
      continue;
    }

    const positional = [...entry.matchAll(/"([^"]+)"/g)].map((m) => m[1]);
    if (positional.length === 3) {
      defs.push({ name: positional[0], file: positional[1], behavior: positional[2] });
      continue;
    }

    throw new Error(`Unable to parse ruleSetDef entry: {${entry}}`);
  }
  return defs;
}

function extractGoFunctionBody(source: string, funcName: string): string {
  const clean = stripGoComments(source);
  const re = new RegExp(`func\\s+${funcName}\\s*\\([^)]*\\)[^{]*\\{`);
  const match = re.exec(clean);
  if (!match) throw new Error(`Go function not found: ${funcName}`);
  return extractBraceBlock(clean, match.index + match[0].length - 1);
}

function parseWorkerMrsConfig(source: string): {
  fallbackBase: string;
  rulesetPathRegex: RegExp;
  upstreams: Record<string, string>;
} {
  const sf = ts.createSourceFile(WORKER_INDEX_PATH, source, ts.ScriptTarget.ES2022, true);
  let fallbackBase = '';
  let rulesetPathRegex: RegExp | null = null;
  let upstreams: Record<string, string> | null = null;

  ts.forEachChild(sf, (node) => {
    if (!ts.isVariableStatement(node)) return;
    for (const decl of node.declarationList.declarations) {
      if (!ts.isIdentifier(decl.name) || !decl.initializer) continue;
      if (decl.name.text === 'GITHUB_MRS_RULESETS_BASE' && ts.isStringLiteral(decl.initializer)) {
        fallbackBase = decl.initializer.text;
      } else if (decl.name.text === 'RULESET_PATH' && ts.isRegularExpressionLiteral(decl.initializer)) {
        const raw = decl.initializer.text;
        const lastSlash = raw.lastIndexOf('/');
        rulesetPathRegex = new RegExp(raw.slice(1, lastSlash), raw.slice(lastSlash + 1));
      } else if (decl.name.text === 'RULESET_MRS_UPSTREAMS') {
        const init =
          ts.isCallExpression(decl.initializer) && decl.initializer.arguments.length === 1
            ? decl.initializer.arguments[0]
            : decl.initializer;
        if (ts.isObjectLiteralExpression(init)) {
          const map: Record<string, string> = {};
          for (const prop of init.properties) {
            if (!ts.isPropertyAssignment(prop)) continue;
            const key = ts.isStringLiteral(prop.name) || ts.isIdentifier(prop.name) ? prop.name.text : '';
            const val = ts.isStringLiteral(prop.initializer) ? prop.initializer.text : '';
            if (key && val) map[key] = val;
          }
          upstreams = map;
        }
      }
    }
  });

  if (!fallbackBase || !rulesetPathRegex || !upstreams) {
    throw new Error('Failed to parse RULESET_MRS_UPSTREAMS config from cloudflare/youyu-download/src/index.ts');
  }
  return { fallbackBase, rulesetPathRegex, upstreams };
}

type RuleSetUsage = {
  name: string;
  hasNoResolve: boolean;
  line: string;
  index: number;
};

function parseBuildRuleSetUsages(fnBody: string): RuleSetUsage[] {
  const usages: RuleSetUsage[] = [];
  const ruleExpr = /"RULE-SET,([A-Za-z0-9-]+),[^"]*"(?:\s*\+\s*[A-Za-z0-9_.]+\s*(?:\+\s*"[^"]*")?)?/g;
  for (const match of fnBody.matchAll(ruleExpr)) {
    const expr = match[0];
    usages.push({
      name: match[1],
      hasNoResolve: expr.includes(',no-resolve'),
      line: expr,
      index: match.index ?? 0
    });
  }
  return usages;
}

describe('Go mihomo_rules.go <-> buildRuleSetRules <-> youyu-download .mrs allowlist', () => {
  const goSource = readFileSync(GO_RULES_PATH, 'utf8');
  const workerSource = readFileSync(WORKER_INDEX_PATH, 'utf8');
  const workerConfig = parseWorkerMrsConfig(workerSource);

  it('aligns .mrs edge and GitHub fallback base URLs with youyu-download', () => {
    const goEdgeBase = goSource.match(/defaultRuleEdgeBaseURL\s*=\s*"([^"]+)"/)?.[1];
    const goFallbackBase = goSource.match(/defaultRuleFallbackBaseURL\s*=\s*"([^"]+)"/)?.[1];

    expect(goEdgeBase).toBe('https://dl.fishknowsss.com/rulesets');
    expect(goFallbackBase).toBe(workerConfig.fallbackBase);
  });

  it('keeps Go ruleSetDefs 1:1 synchronized with youyu-download RULESET_MRS_UPSTREAMS', () => {
    const defs = parseGoRuleSetDefs(goSource);

    const goMap: Record<string, string> = {};
    for (const def of defs) {
      const filename = `${def.name}.mrs`;
      expect(goMap[filename], `Duplicate ruleSetDef name: ${def.name}`).toBeUndefined();
      goMap[filename] = def.file;

      if (def.file.startsWith('geosite/')) {
        expect(def.behavior, `${def.name} geosite ruleset must use domain behavior`).toBe('domain');
      } else if (def.file.startsWith('geoip/')) {
        expect(def.behavior, `${def.name} geoip ruleset must use ipcidr behavior`).toBe('ipcidr');
      } else {
        throw new Error(`Unexpected .mrs upstream path for ${def.name}: ${def.file}`);
      }

      expect(
        workerConfig.rulesetPathRegex.test(`/rulesets/${filename}`),
        `youyu-download RULESET_PATH must accept /rulesets/${filename}`
      ).toBe(true);
    }

    expect(goMap).toEqual(workerConfig.upstreams);

    const providersBody = extractGoFunctionBody(goSource, 'buildRuleProviders');
    expect(providersBody).toContain('"format"');
    expect(/"format"\s*:\s*"mrs"/.test(providersBody) || /=\s*"mrs"/.test(goSource)).toBe(true);
    expect(providersBody.includes('.mrs') || /=\s*"\.mrs"/.test(goSource)).toBe(true);
  });

  it('references every ruleSetDef in buildRuleSetRules with correct ipcidr no-resolve and Advertising REJECT order', () => {
    const defs = parseGoRuleSetDefs(goSource);
    const defByName = new Map(defs.map((d) => [d.name, d]));
    const rulesBody = extractGoFunctionBody(goSource, 'buildRuleSetRules');
    const usages = parseBuildRuleSetUsages(rulesBody);
    const usageByName = new Map(usages.map((u) => [u.name, u]));

    expect([...usageByName.keys()].sort()).toEqual([...defByName.keys()].sort());

    for (const def of defs) {
      const usage = usageByName.get(def.name);
      expect(usage, `buildRuleSetRules missing RULE-SET for ${def.name}`).toBeDefined();
      if (def.behavior === 'ipcidr') {
        expect(usage?.hasNoResolve, `ipcidr ruleset ${def.name} must include no-resolve`).toBe(true);
      } else {
        expect(usage?.hasNoResolve, `domain ruleset ${def.name} should not include no-resolve`).toBe(false);
      }
    }

    const ads = usageByName.get('Advertising');
    const china = usageByName.get('China');
    expect(ads?.line).toContain('RULE-SET,Advertising,REJECT');
    expect(ads && china && ads.index < china.index, 'Advertising must appear before China direct rules').toBe(true);

    const lanIdx = rulesBody.indexOf('buildLANPrivateDirectRules()');
    const adsOffset = rulesBody.indexOf('RULE-SET,Advertising,REJECT');
    expect(lanIdx).toBeGreaterThanOrEqual(0);
    expect(adsOffset).toBeGreaterThan(lanIdx);
  });
});
