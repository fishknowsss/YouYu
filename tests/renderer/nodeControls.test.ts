import { describe, expect, it } from 'vitest';
import { extractNodeRegion, findFastestNodeName, sortNodes } from '../../src/renderer/desktop/NodeControls';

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
      'Rio de Janeiro',
      'Tour de France',
      'hkt 1',
      'user 1',
      'objp 1'
    ];
    for (const name of nonRegionNames) {
      expect(extractNodeRegion(name), `unexpected region match for "${name}"`).toEqual({
        key: 'other',
        label: '其他'
      });
    }
  });

  it('matches standard regional codes with CJK prefixes, digits, or separators', () => {
    const cases: Array<[string, string]> = [
      ['HK01', 'hk'],
      ['node_hk_1', 'hk'],
      ['专线HK02', 'hk'],
      ['TW-01', 'tw'],
      ['台湾 01', 'tw'],
      ['tw02', 'tw'],
      ['专线JP02', 'jp'],
      ['jp-01', 'jp'],
      ['SG01', 'sg'],
      ['sg_01', 'sg'],
      ['US 01', 'us'],
      ['USA-01', 'us'],
      ['us02', 'us'],
      ['DE-01', 'eu'],
      ['DE 01', 'eu'],
      ['de01', 'eu'],
      ['de 01', 'eu'],
      ['专线DE', 'eu'],
      ['UK-01', 'eu'],
      ['Frankfurt 01', 'eu']
    ];
    for (const [name, expectedKey] of cases) {
      expect(extractNodeRegion(name)?.key, `failed to match "${name}"`).toBe(expectedKey);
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
