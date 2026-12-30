import rawCatalog from '../../native/mygo/internal/biz/region-catalog.json';

export type RegionGroupKey = 'hk' | 'tw' | 'jp' | 'sg' | 'us' | 'kr' | 'eu' | 'other';

export type RegionGroup = {
  key: RegionGroupKey;
  label: string;
};

export type RegionCode =
  | 'HK'
  | 'TW'
  | 'MO'
  | 'CN'
  | 'JP'
  | 'KR'
  | 'SG'
  | 'US'
  | 'CA'
  | 'GB'
  | 'DE'
  | 'FR'
  | 'NL'
  | 'RU'
  | 'AU'
  | 'NZ'
  | 'IN'
  | 'ID'
  | 'MY'
  | 'TH'
  | 'VN'
  | 'PH'
  | 'TR'
  | 'BR'
  | 'AR'
  | 'MX'
  | 'SE'
  | 'NO'
  | 'FI'
  | 'CH'
  | 'IT'
  | 'ES'
  | 'PL'
  | 'IE'
  | 'AE'
  | 'ZA'
  | 'UA'
  | 'IL'
  | 'CL'
  | 'CO'
  | 'EU';

export type FlagRegionCode = Exclude<RegionCode, 'EU'>;

export type RegionCatalogEntry = {
  code: RegionCode;
  menuCode?: string;
  label: string;
  group: RegionGroupKey;
  preferredKey?: string;
  hasFlag?: boolean;
  cjk?: readonly string[];
  names?: readonly string[];
  airports?: readonly string[];
  nameTokens?: readonly string[];
  codes?: readonly string[];
  numberedCodes?: readonly string[];
  strictUpperCodes?: readonly string[];
};

type RawRegionCatalog = {
  groups: readonly RegionGroup[];
  strategyGroups: readonly string[];
  nonRegionGroups: readonly string[];
  regions: readonly RegionCatalogEntry[];
};

const catalog = rawCatalog as RawRegionCatalog;

export const regionGroups: readonly RegionGroup[] = catalog.groups;
export const regionEntries: readonly RegionCatalogEntry[] = catalog.regions;

const regionGroupLabels: Record<RegionGroupKey, string> = Object.fromEntries(
  catalog.groups.map((group) => [group.key, group.label])
) as Record<RegionGroupKey, string>;

export const FLAG_REGION_LABELS: Record<FlagRegionCode, string> = Object.fromEntries(
  catalog.regions.filter((entry) => entry.hasFlag !== false).map((entry) => [entry.code, entry.label])
) as Record<FlagRegionCode, string>;

const strategyGroupSet = new Set(catalog.strategyGroups.map((item) => item.trim().toLowerCase()));
const nonRegionGroupSet = new Set(
  [...catalog.nonRegionGroups, ...catalog.strategyGroups].map((item) => item.trim().toLowerCase())
);

const regionByCode = new Map<string, RegionCatalogEntry>(catalog.regions.map((entry) => [entry.code, entry]));
const regionByAirport = new Map<string, RegionCatalogEntry>();
const relayRegions = new Map<string, RegionCatalogEntry>();
for (const entry of catalog.regions) {
  for (const alias of [entry.code, entry.menuCode ?? entry.code, entry.label, ...(entry.cjk ?? [])])
    relayRegions.set(alias, entry);
  for (const airport of entry.airports ?? []) {
    regionByAirport.set(airport.toUpperCase(), entry);
  }
}

const REGIONAL_INDICATOR_PAIR_RE = /[\u{1F1E6}-\u{1F1FF}]{2}/gu;
const REGIONAL_FLAG_STRIP_RE = /[\u{1F1E6}-\u{1F1FF}]{2}\uFE0F?/gu;
const TAG_FLAG_RE = /\u{1F3F4}[\u{E0020}-\u{E007E}]+\u{E007F}/gu;

function escapeRegex(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

type CompiledRegion = {
  entry: RegionCatalogEntry;
  cjk: readonly string[];
  namesRe?: RegExp;
  nameTokensRe?: RegExp;
  strictUpper3Re?: RegExp;
  codesRe?: RegExp;
  numberedUpperRe?: RegExp;
  numberedLowerRe?: RegExp;
  strictUpper2Re?: RegExp;
};

const compiledRegions: readonly CompiledRegion[] = catalog.regions.map((entry) => {
  const names = entry.names ?? [];
  const nameTokens = entry.nameTokens ?? [];
  const strictUpper = entry.strictUpperCodes ?? [];
  const strictUpper3 = strictUpper.filter((code) => code.length >= 3);
  const strictUpper2 = strictUpper.filter((code) => code.length === 2);
  const codes = entry.codes ?? [];
  const numbered = entry.numberedCodes ?? [];

  return {
    entry,
    cjk: entry.cjk ?? [],
    namesRe: names.length
      ? new RegExp(names.map((name) => escapeRegex(name).replace(/\s+/g, '\\s*')).join('|'), 'i')
      : undefined,
    nameTokensRe: nameTokens.length
      ? new RegExp(`(?<![A-Za-z])(?:${nameTokens.map(escapeRegex).join('|')})(?![A-Za-z])`, 'i')
      : undefined,
    strictUpper3Re: strictUpper3.length
      ? new RegExp(
          `(?<![A-Za-z])(?:${strictUpper3.map((code) => escapeRegex(code.toUpperCase())).join('|')})(?![A-Za-z])`
        )
      : undefined,
    codesRe: codes.length
      ? new RegExp(`(?<![A-Za-z])(?:${codes.map(escapeRegex).join('|')})(?![A-Za-z])`, 'i')
      : undefined,
    numberedUpperRe: numbered.length
      ? new RegExp(`(?<![A-Za-z])(?:${numbered.map((code) => escapeRegex(code.toUpperCase())).join('|')})(?![A-Za-z])`)
      : undefined,
    numberedLowerRe: numbered.length
      ? new RegExp(
          `(?<![A-Za-z])(?:${numbered.map((code) => escapeRegex(code.toLowerCase())).join('|')})(?:[-_\\d]|\\s+\\d)`
        )
      : undefined,
    strictUpper2Re: strictUpper2.length
      ? new RegExp(
          `(?<![A-Za-z])(?:${strictUpper2.map((code) => escapeRegex(code.toUpperCase())).join('|')})(?![A-Za-z])`
        )
      : undefined
  };
});

function decodeFlagEmojiRegion(text: string): RegionCatalogEntry | null {
  for (const match of text.matchAll(REGIONAL_INDICATOR_PAIR_RE)) {
    const chars = Array.from(match[0]);
    if (chars.length !== 2) continue;
    const a = chars[0].codePointAt(0)! - 0x1f1e6 + 65;
    const b = chars[1].codePointAt(0)! - 0x1f1e6 + 65;
    const raw = String.fromCharCode(a, b);
    const code = raw === 'UK' ? 'GB' : raw;
    const entry = regionByCode.get(code);
    if (entry) return entry;
  }
  for (const match of text.matchAll(TAG_FLAG_RE)) {
    const decoded = Array.from(match[0])
      .slice(1, -1)
      .map((ch) => String.fromCharCode(ch.codePointAt(0)! - 0xe0000))
      .join('')
      .toUpperCase();
    const code = decoded.startsWith('GB') ? 'GB' : decoded.slice(0, 2);
    const entry = regionByCode.get(code);
    if (entry) return entry;
  }
  return null;
}

export function isStrategyGroupName(name: string): boolean {
  const trimmed = name.trim();
  return trimmed.length > 0 && strategyGroupSet.has(trimmed.toLowerCase());
}

export function isNonRegionGroupName(name: string): boolean {
  const trimmed = name.trim();
  return trimmed.length === 0 || nonRegionGroupSet.has(trimmed.toLowerCase());
}

export function relayDestination(name: string): string | null {
  if (!name.includes('中') || name.includes('CN2')) return null;
  const relay =
    /^([\p{Script=Han}A-Z]+)[\t\p{Zs}]*中[转轉][\t\p{Zs}]*([\p{Script=Han}A-Z]+)(?:[\t\p{Zs}_-]*[0-9]+)?$/u.exec(
      name.trim()
    );
  return relay && relayRegions.has(relay[1]) && relayRegions.has(relay[2]) ? relay[2] : null;
}

export function matchRegion(name: string): RegionCatalogEntry | null {
  const trimmed = name.trim();
  if (!trimmed || nonRegionGroupSet.has(trimmed.toLowerCase())) return null;

  const emojiMatch = decodeFlagEmojiRegion(trimmed);
  if (emojiMatch) return emojiMatch;

  const destination = relayDestination(trimmed);
  if (destination) return relayRegions.get(destination)!;

  for (const compiled of compiledRegions) {
    if (compiled.cjk.some((keyword) => trimmed.includes(keyword))) return compiled.entry;
    if (compiled.namesRe?.test(trimmed)) return compiled.entry;
    if (compiled.nameTokensRe?.test(trimmed)) return compiled.entry;
    if (compiled.strictUpper3Re?.test(trimmed)) return compiled.entry;
  }

  for (const compiled of compiledRegions) {
    if (compiled.codesRe?.test(trimmed)) return compiled.entry;
    if (compiled.numberedUpperRe?.test(trimmed) || compiled.numberedLowerRe?.test(trimmed)) return compiled.entry;
    if (compiled.strictUpper2Re?.test(trimmed)) return compiled.entry;
  }

  return null;
}

export function matchRegionByAirport(airportCode: string): RegionCatalogEntry | null {
  const normalized = airportCode.trim().toUpperCase();
  if (!normalized) return null;
  return regionByAirport.get(normalized) ?? null;
}

export function resolveRegionGroup(name: string): RegionGroup | null {
  if (isStrategyGroupName(name)) return null;
  const matched = matchRegion(name);
  const key: RegionGroupKey = matched?.group ?? 'other';
  return { key, label: regionGroupLabels[key] };
}

export function resolveFlagRegionCode(name: string): FlagRegionCode | null {
  const matched = matchRegion(name);
  if (!matched || matched.hasFlag === false) return null;
  return matched.code as FlagRegionCode;
}

export function stripRegionalFlagEmojis(name: string): string {
  return name.replace(REGIONAL_FLAG_STRIP_RE, '').replace(TAG_FLAG_RE, '').replace(/ {2,}/g, ' ').trim();
}
