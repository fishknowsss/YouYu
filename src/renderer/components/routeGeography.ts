import { relayDestination } from '../../shared/regionCatalog';
import { FLAG_REGION_LABELS, resolveNodeFlagCode, type FlagRegionCode } from './FlagIcon';

export type GeoPoint = { lon: number; lat: number };

const REGIONS: Record<FlagRegionCode, GeoPoint & { iso: string }> = {
  HK: { iso: 'HKG', lon: 114.17, lat: 22.32 },
  TW: { iso: 'TWN', lon: 121.56, lat: 25.03 },
  MO: { iso: 'MAC', lon: 113.54, lat: 22.19 },
  CN: { iso: 'CHN', lon: 121.47, lat: 31.23 },
  JP: { iso: 'JPN', lon: 139.69, lat: 35.68 },
  KR: { iso: 'KOR', lon: 126.98, lat: 37.57 },
  SG: { iso: 'SGP', lon: 103.82, lat: 1.35 },
  US: { iso: 'USA', lon: -121.89, lat: 37.34 },
  CA: { iso: 'CAN', lon: -79.38, lat: 43.65 },
  GB: { iso: 'GBR', lon: -0.13, lat: 51.51 },
  DE: { iso: 'DEU', lon: 8.68, lat: 50.11 },
  FR: { iso: 'FRA', lon: 2.35, lat: 48.86 },
  NL: { iso: 'NLD', lon: 4.9, lat: 52.37 },
  RU: { iso: 'RUS', lon: 37.62, lat: 55.76 },
  AU: { iso: 'AUS', lon: 151.21, lat: -33.87 },
  NZ: { iso: 'NZL', lon: 174.76, lat: -36.85 },
  IN: { iso: 'IND', lon: 72.88, lat: 19.08 },
  ID: { iso: 'IDN', lon: 106.85, lat: -6.21 },
  MY: { iso: 'MYS', lon: 101.69, lat: 3.14 },
  TH: { iso: 'THA', lon: 100.5, lat: 13.76 },
  VN: { iso: 'VNM', lon: 106.66, lat: 10.78 },
  PH: { iso: 'PHL', lon: 120.98, lat: 14.6 },
  TR: { iso: 'TUR', lon: 28.98, lat: 41.01 },
  BR: { iso: 'BRA', lon: -46.63, lat: -23.55 },
  AR: { iso: 'ARG', lon: -58.38, lat: -34.6 },
  MX: { iso: 'MEX', lon: -99.13, lat: 19.43 },
  SE: { iso: 'SWE', lon: 18.07, lat: 59.33 },
  NO: { iso: 'NOR', lon: 10.75, lat: 59.91 },
  FI: { iso: 'FIN', lon: 24.94, lat: 60.17 },
  CH: { iso: 'CHE', lon: 8.54, lat: 47.37 },
  IT: { iso: 'ITA', lon: 9.19, lat: 45.46 },
  ES: { iso: 'ESP', lon: -3.7, lat: 40.42 },
  PL: { iso: 'POL', lon: 21.01, lat: 52.23 },
  IE: { iso: 'IRL', lon: -6.26, lat: 53.35 },
  AE: { iso: 'ARE', lon: 55.27, lat: 25.2 },
  ZA: { iso: 'ZAF', lon: 28.05, lat: -26.2 },
  UA: { iso: 'UKR', lon: 30.52, lat: 50.45 },
  IL: { iso: 'ISR', lon: 34.78, lat: 32.09 },
  CL: { iso: 'CHL', lon: -70.67, lat: -33.45 },
  CO: { iso: 'COL', lon: -74.07, lat: 4.71 }
};

const COLO_COORDS: Record<string, GeoPoint & { code: FlagRegionCode }> = {
  HKG: { lon: 114.17, lat: 22.32, code: 'HK' },
  TPE: { lon: 121.56, lat: 25.03, code: 'TW' },
  KHH: { lon: 120.31, lat: 22.62, code: 'TW' },
  MFM: { lon: 113.54, lat: 22.19, code: 'MO' },
  NRT: { lon: 139.69, lat: 35.68, code: 'JP' },
  HND: { lon: 139.78, lat: 35.55, code: 'JP' },
  KIX: { lon: 135.5, lat: 34.69, code: 'JP' },
  FUK: { lon: 130.4, lat: 33.59, code: 'JP' },
  ICN: { lon: 126.98, lat: 37.57, code: 'KR' },
  SEL: { lon: 126.98, lat: 37.57, code: 'KR' },
  SIN: { lon: 103.82, lat: 1.35, code: 'SG' },
  SJC: { lon: -121.89, lat: 37.34, code: 'US' },
  SFO: { lon: -122.42, lat: 37.77, code: 'US' },
  LAX: { lon: -118.24, lat: 34.05, code: 'US' },
  SEA: { lon: -122.33, lat: 47.61, code: 'US' },
  PDX: { lon: -122.68, lat: 45.52, code: 'US' },
  PHX: { lon: -112.07, lat: 33.45, code: 'US' },
  DFW: { lon: -96.8, lat: 32.78, code: 'US' },
  ORD: { lon: -87.63, lat: 41.88, code: 'US' },
  IAD: { lon: -77.46, lat: 38.95, code: 'US' },
  EWR: { lon: -74.17, lat: 40.69, code: 'US' },
  JFK: { lon: -73.78, lat: 40.64, code: 'US' },
  NYC: { lon: -74.01, lat: 40.71, code: 'US' },
  MIA: { lon: -80.19, lat: 25.76, code: 'US' },
  ATL: { lon: -84.39, lat: 33.75, code: 'US' },
  YVR: { lon: -123.12, lat: 49.28, code: 'CA' },
  YYZ: { lon: -79.38, lat: 43.65, code: 'CA' },
  YUL: { lon: -73.57, lat: 45.5, code: 'CA' },
  LHR: { lon: -0.13, lat: 51.51, code: 'GB' },
  MAN: { lon: -2.24, lat: 53.48, code: 'GB' },
  FRA: { lon: 8.68, lat: 50.11, code: 'DE' },
  MUC: { lon: 11.58, lat: 48.14, code: 'DE' },
  BER: { lon: 13.4, lat: 52.52, code: 'DE' },
  CDG: { lon: 2.35, lat: 48.86, code: 'FR' },
  MRS: { lon: 5.37, lat: 43.3, code: 'FR' },
  AMS: { lon: 4.9, lat: 52.37, code: 'NL' },
  ZRH: { lon: 8.54, lat: 47.37, code: 'CH' },
  ARN: { lon: 18.07, lat: 59.33, code: 'SE' },
  OSL: { lon: 10.75, lat: 59.91, code: 'NO' },
  HEL: { lon: 24.94, lat: 60.17, code: 'FI' },
  MXP: { lon: 9.19, lat: 45.46, code: 'IT' },
  MAD: { lon: -3.7, lat: 40.42, code: 'ES' },
  WAW: { lon: 21.01, lat: 52.23, code: 'PL' },
  DUB: { lon: -6.26, lat: 53.35, code: 'IE' },
  SVO: { lon: 37.62, lat: 55.76, code: 'RU' },
  VVO: { lon: 131.89, lat: 43.12, code: 'RU' },
  KHV: { lon: 135.07, lat: 48.48, code: 'RU' },
  SYD: { lon: 151.21, lat: -33.87, code: 'AU' },
  MEL: { lon: 144.96, lat: -37.81, code: 'AU' },
  AKL: { lon: 174.76, lat: -36.85, code: 'NZ' },
  BOM: { lon: 72.88, lat: 19.08, code: 'IN' },
  DEL: { lon: 77.21, lat: 28.61, code: 'IN' },
  CGK: { lon: 106.85, lat: -6.21, code: 'ID' },
  KUL: { lon: 101.69, lat: 3.14, code: 'MY' },
  BKK: { lon: 100.5, lat: 13.76, code: 'TH' },
  SGN: { lon: 106.66, lat: 10.78, code: 'VN' },
  MNL: { lon: 120.98, lat: 14.6, code: 'PH' },
  IST: { lon: 28.98, lat: 41.01, code: 'TR' },
  DXB: { lon: 55.27, lat: 25.2, code: 'AE' },
  GRU: { lon: -46.63, lat: -23.55, code: 'BR' },
  EZE: { lon: -58.38, lat: -34.6, code: 'AR' },
  MEX: { lon: -99.13, lat: 19.43, code: 'MX' },
  JNB: { lon: 28.05, lat: -26.2, code: 'ZA' },
  KBP: { lon: 30.52, lat: 50.45, code: 'UA' },
  TLV: { lon: 34.78, lat: 32.09, code: 'IL' },
  SCL: { lon: -70.67, lat: -33.45, code: 'CL' },
  BOG: { lon: -74.07, lat: 4.71, code: 'CO' }
};

const CITY_GEO_HINTS: Array<{ pattern: RegExp; colo: keyof typeof COLO_COORDS }> = [
  { pattern: /洛杉矶|洛杉磯|los\s*angeles/i, colo: 'LAX' },
  { pattern: /圣何塞|聖何塞|硅谷|san\s*jose|silicon\s*valley/i, colo: 'SJC' },
  { pattern: /旧金山|舊金山|san\s*francisco/i, colo: 'SFO' },
  { pattern: /西雅图|西雅圖|seattle/i, colo: 'SEA' },
  { pattern: /纽约|紐約|new\s*york/i, colo: 'NYC' },
  { pattern: /弗吉尼亚|阿什本|华盛顿|ashburn|virginia/i, colo: 'IAD' },
  { pattern: /芝加哥|chicago/i, colo: 'ORD' },
  { pattern: /达拉斯|達拉斯|dallas/i, colo: 'DFW' },
  { pattern: /迈阿密|miami/i, colo: 'MIA' },
  { pattern: /大阪|osaka/i, colo: 'KIX' },
  { pattern: /东京|東京|tokyo/i, colo: 'NRT' },
  { pattern: /温哥华|溫哥華|vancouver/i, colo: 'YVR' },
  { pattern: /多伦多|多倫多|toronto/i, colo: 'YYZ' },
  { pattern: /墨尔本|melbourne/i, colo: 'MEL' },
  { pattern: /悉尼|sydney/i, colo: 'SYD' },
  { pattern: /海参崴|vladivostok/i, colo: 'VVO' },
  { pattern: /伯力|khabarovsk/i, colo: 'KHV' }
];

function cityHint(text: string) {
  const key =
    CITY_GEO_HINTS.find((h) => h.pattern.test(text))?.colo ??
    /(?<![a-zA-Z])([A-Z]{3})(?![a-zA-Z])/.exec(text.toUpperCase())?.[1];
  return key ? COLO_COORDS[key] : undefined;
}

// A trace reports the exit region and the serving data center separately.
// A nearby data center may be in a different region from the actual exit.
export function resolveMapExit(region: string, colo: string, node: string) {
  const observed = region === '中国' ? 'CN' : region ? resolveNodeFlagCode(region) : null;
  if (region && !observed) return null;
  const measuredCity = cityHint(colo);
  const city = measuredCity ?? cityHint(region || relayDestination(node) || node);
  const code = observed ?? measuredCity?.code ?? resolveNodeFlagCode(node) ?? city?.code;
  if (!code) return null;
  const area = REGIONS[code];
  const point = city?.code === code ? city : area;
  return { point, iso: area.iso, label: FLAG_REGION_LABELS[code] };
}
