import { execFileSync } from 'node:child_process';
import { describe, expect, it } from 'vitest';

// The Worker uses a separate TS environment. Load its public runtime API
// without introducing Worker globals into the desktop type checker.
const { RULESET_MRS_UPSTREAMS, parseRulesetPath } = (await import(
  new URL('../../cloudflare/youyu-download/src/index.ts', import.meta.url).href
)) as {
  RULESET_MRS_UPSTREAMS: Record<string, string>;
  parseRulesetPath(path: string): { filename: string; subpath: string; upstreamUrl: string } | null;
};

type Config = {
  'rule-providers': Record<string, { format: string; behavior: string; path: string; url: string }>;
  rules: string[];
};
const names = Object.keys(RULESET_MRS_UPSTREAMS)
  .map((file) => file.replace(/\.mrs$/, ''))
  .sort();
const { count, edge, fallback, plain } = JSON.parse(
  execFileSync('go', ['-C', 'native/mygo', 'run', '-mod=readonly', './testdata/contracts.go', ...names], {
    encoding: 'utf8'
  })
) as { count: number; edge: Config; fallback: Config; plain: Config };

describe('Generated Mihomo rules and the download Worker', () => {
  it('exposes one provider per definition and Worker entry', () => {
    expect(count).toBeGreaterThan(0);
    expect(count).toBe(names.length);
    for (const cfg of [edge, fallback]) expect(Object.keys(cfg['rule-providers']).sort()).toEqual(names);
    expect(Object.keys(plain['rule-providers']).sort()).toEqual(names.filter((name) => name !== 'Advertising'));
  });

  it('resolves all generated edge URLs to their exact fallback, local file and behavior', () => {
    for (const name of names) {
      const file = name + '.mrs';
      const provider = edge['rule-providers'][name];
      const upstream = RULESET_MRS_UPSTREAMS[file];
      expect(upstream).toMatch(/^(?:geosite|geoip)\/.+\.mrs$/);
      expect(provider).toMatchObject({
        format: 'mrs',
        behavior: upstream.startsWith('geosite/') ? 'domain' : 'ipcidr',
        path: './rulesets/' + file,
        url: 'https://dl.fishknowsss.com/rulesets/' + file
      });
      const destination = parseRulesetPath(new URL(provider.url).pathname);
      expect(destination).toEqual({
        filename: file,
        subpath: upstream,
        upstreamUrl: fallback['rule-providers'][name].url
      });
      expect(fallback['rule-providers'][name]).toEqual({ ...provider, url: destination!.upstreamUrl });
    }
  });

  it('orders LAN exemptions before ad blocking and checks the resolver policy on every generated rule', () => {
    const rules = edge.rules;
    expect(fallback.rules).toEqual(rules);
    const ads = rules.indexOf('RULE-SET,Advertising,REJECT');
    for (const local of ['DOMAIN-SUFFIX,localhost,DIRECT', 'IP-CIDR,192.168.0.0/16,DIRECT,no-resolve']) {
      const index = rules.indexOf(local);
      expect(index, local).toBeGreaterThanOrEqual(0);
      expect(ads).toBeGreaterThan(index);
    }
    expect(rules.indexOf('RULE-SET,China,DIRECT')).toBeGreaterThan(ads);
    expect(plain.rules).toEqual(rules.filter((_, index) => index !== ads));
    const usages = rules.filter((r) => r.startsWith('RULE-SET,')).map((rule) => rule.split(','));
    expect(usages.map((parts) => parts[1]).sort()).toEqual(names);
    for (const [, name, policy, ...flags] of usages) {
      expect(policy, name).toBeTruthy();
      expect(flags, name).toEqual(edge['rule-providers'][name].behavior === 'ipcidr' ? ['no-resolve'] : []);
    }
  });
});
