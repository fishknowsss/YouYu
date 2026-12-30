import { describe, expect, it } from 'vitest';
import { resolveMapExit } from '../../src/renderer/components/routeGeography';
import {
  FLAG_REGION_LABELS,
  resolveNodeFlagCode,
  stripRegionalFlagEmojis
} from '../../src/renderer/components/FlagIcon';
import {
  buildRegionTabs,
  extractNodeRegion,
  findFastestNodeName,
  sortNodes
} from '../../src/renderer/desktop/NodeControls';
import { matchRegion, matchRegionByAirport, regionEntries, regionGroups } from '../../src/shared/regionCatalog';

describe('extractNodeRegion word-boundary matching', () => {
  it('avoids false positives on English words containing region substrings', () => {
    const nonRegionNames = [
      'msg 1',
      'msg-01',
      'btw 1',
      'plus-1',
      'status_1',
      'bonus 2',
      'focus-01',
      'code-1',
      'node-1',
      'Casa de Papel',
      'Rio de Janeiro',
      'hkt 1',
      'user 1',
      'objp 1',
      'login-01',
      'got-01',
      'mad-01',
      'del-01'
    ];
    for (const name of nonRegionNames) {
      expect(extractNodeRegion(name), `unexpected region match for "${name}"`).toEqual({
        key: 'other',
        label: '其他'
      });
      expect(resolveNodeFlagCode(name), `unexpected flag match for "${name}"`).toBeNull();
    }
  });

  it('matches standard regional codes, transit prefixes, airport codes, and flag emojis', () => {
    const cases: Array<[string, string, string | null]> = [
      ['HK01', 'hk', 'HK'],
      ['node_hk_1', 'hk', 'HK'],
      ['专线HK02', 'hk', 'HK'],
      ['深港 IPLC 01', 'hk', 'HK'],
      ['中国香港 01', 'hk', 'HK'],
      ['香港中转日本 01', 'jp', 'JP'],
      ['香港中转日本 01 IPLC', 'jp', 'JP'],
      ['香港中转日本 01 [IEPL]', 'jp', 'JP'],
      ['香港中转日本 01 倍率1', 'jp', 'JP'],
      ['香港中转日本 01 [IPLC] 倍率1.5', 'jp', 'JP'],
      ['香港中转日本 01 [IEPL]中转新加坡', 'hk', 'HK'],
      ['香港中转日本 01 [美国]', 'hk', 'HK'],
      ['日本中转俄罗斯IEPL', 'other', 'RU'],
      ['日本中转香港 01', 'hk', 'HK'],
      ['東京 中轉 新加坡 02', 'sg', 'SG'],
      ['香港　中转　UK 01', 'eu', 'GB'],
      ['HK中转JP 03', 'jp', 'JP'],
      ['日本中转CN2', 'jp', 'JP'],
      ['🇹🇼 香港中转日本 01', 'tw', 'TW'],
      ['香港 电信联通中转 01', 'hk', 'HK'],
      ['香港中转日本/新加坡', 'hk', 'HK'],
      ['HKG-01', 'hk', 'HK'],
      ['TW-01', 'tw', 'TW'],
      ['台湾 01', 'tw', 'TW'],
      ['tw02', 'tw', 'TW'],
      ['TPE-01', 'tw', 'TW'],
      ['专线JP02', 'jp', 'JP'],
      ['jp-01', 'jp', 'JP'],
      ['沪日 BGP 01', 'jp', 'JP'],
      ['NRT-01', 'jp', 'JP'],
      ['SG01', 'sg', 'SG'],
      ['sg_01', 'sg', 'SG'],
      ['狮城 01', 'sg', 'SG'],
      ['SIN-01', 'sg', 'SG'],
      ['US 01', 'us', 'US'],
      ['USA-01', 'us', 'US'],
      ['us02', 'us', 'US'],
      ['美西 01', 'us', 'US'],
      ['SJC-01', 'us', 'US'],
      ['沪韩 01', 'kr', 'KR'],
      ['ICN-01', 'kr', 'KR'],
      ['DE-01', 'eu', 'DE'],
      ['DE 01', 'eu', 'DE'],
      ['de01', 'eu', 'DE'],
      ['de 01', 'eu', 'DE'],
      ['专线DE', 'eu', 'DE'],
      ['UK-01', 'eu', 'GB'],
      ['🇺🇰 London', 'eu', 'GB'],
      ['🏴󠁧󠁢󠁥󠁮󠁧󠁿 01', 'eu', 'GB'],
      ['Frankfurt 01', 'eu', 'DE'],
      ['Tour de France', 'eu', 'FR'],
      ['MAD-01', 'eu', 'ES'],
      ['🇪🇺 欧洲 01', 'eu', null],
      ['印度尼西亚 01', 'other', 'ID'],
      ['印度 01', 'other', 'IN'],
      ['DEL-01', 'other', 'IN'],
      ['澳大利亚 01', 'other', 'AU'],
      ['中国大陆 北京 01', 'other', 'CN']
    ];
    for (const [name, expectedKey, expectedFlag] of cases) {
      expect(extractNodeRegion(name)?.key, `failed group match for "${name}"`).toBe(expectedKey);
      expect(resolveNodeFlagCode(name), `failed flag match for "${name}"`).toBe(expectedFlag);
    }
    expect(stripRegionalFlagEmojis('🇭🇰 香港 01')).toBe('香港 01');
  });

  it('uses the relay destination on the map until a measured exit region is available', () => {
    const name = '东京中转新加坡 01 [IEPL] 倍率1';
    expect(resolveMapExit('', '', '香港中转日本 01 IPLC')?.iso).toBe('JPN');
    expect(resolveMapExit('', '', '🇹🇼 ' + name)?.iso).toBe('TWN');
    expect(resolveMapExit('', 'HKG', name)?.iso).toBe('HKG');
    expect(resolveMapExit('', '', name)?.iso).toBe('SGP');
    for (const [name, city] of [
      ['大阪中转东京', '东京'],
      ['东京中转温哥华', '温哥华']
    ]) {
      expect(resolveMapExit('', '', name)?.point).toEqual(resolveMapExit('', '', city)?.point);
    }
    expect(resolveMapExit('台湾', 'NRT', name)?.iso).toBe('TWN');
  });

  it('keeps catalog group order, airport lookup, and flag labels consistent across frontend modules', () => {
    expect(regionGroups.map((group) => group.key)).toEqual(['hk', 'tw', 'jp', 'sg', 'us', 'kr', 'eu', 'other']);
    const tabs = buildRegionTabs([
      { name: '澳大利亚 01' },
      { name: '德国 01' },
      { name: '韩国 01' },
      { name: '美国 01' },
      { name: '新加坡 01' },
      { name: '日本 01' },
      { name: '台湾 01' },
      { name: '香港 01' }
    ]);
    expect(tabs.map((tab) => tab.key)).toEqual(['all', 'hk', 'tw', 'jp', 'sg', 'us', 'kr', 'eu', 'other']);

    expect(matchRegionByAirport('HKG')?.code).toBe('HK');
    expect(matchRegionByAirport('LHR')?.code).toBe('GB');
    expect(matchRegionByAirport('MFM')?.code).toBe('MO');
    expect(matchRegion('未连接')).toBeNull();
    expect(matchRegion('节点选择')).toBeNull();

    const flagEntries = regionEntries.filter((entry) => entry.hasFlag !== false);
    expect(Object.keys(FLAG_REGION_LABELS)).toHaveLength(flagEntries.length);
    for (const entry of flagEntries) {
      expect(FLAG_REGION_LABELS[entry.code as keyof typeof FLAG_REGION_LABELS]).toBe(entry.label);
    }
  });

  it('ranks stable nodes ahead of unstable nodes and excludes unstable nodes from fastest badge', () => {
    const nodes = [
      { name: 'Flaky', delay: 30, unstable: true, testState: 'tested' as const },
      { name: 'StableSlow', delay: 120, testState: 'tested' as const },
      { name: 'StableFast', delay: 65, testState: 'tested' as const },
      { name: 'Dead', testState: 'failed' as const }
    ];
    expect(sortNodes(nodes, 'delay').map((n) => n.name)).toEqual(['StableFast', 'StableSlow', 'Flaky', 'Dead']);
    expect(findFastestNodeName(nodes)).toBe('StableFast');
  });
});
