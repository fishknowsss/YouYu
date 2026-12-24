import type { ReactNode } from 'react';

export type FlagRegionCode =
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
  | 'CO';

export const FLAG_REGION_LABELS: Record<FlagRegionCode, string> = {
  HK: '中国香港',
  TW: '中国台湾',
  MO: '中国澳门',
  CN: '中国大陆',
  JP: '日本',
  KR: '韩国',
  SG: '新加坡',
  US: '美国',
  CA: '加拿大',
  GB: '英国',
  DE: '德国',
  FR: '法国',
  NL: '荷兰',
  RU: '俄罗斯',
  AU: '澳大利亚',
  NZ: '新西兰',
  IN: '印度',
  ID: '印度尼西亚',
  MY: '马来西亚',
  TH: '泰国',
  VN: '越南',
  PH: '菲律宾',
  TR: '土耳其',
  BR: '巴西',
  AR: '阿根廷',
  MX: '墨西哥',
  SE: '瑞典',
  NO: '挪威',
  FI: '芬兰',
  CH: '瑞士',
  IT: '意大利',
  ES: '西班牙',
  PL: '波兰',
  IE: '爱尔兰',
  AE: '阿联酋',
  ZA: '南非',
  UA: '乌克兰',
  IL: '以色列',
  CL: '智利',
  CO: '哥伦比亚'
};

const FLAG_REGION_SET = new Set<string>(Object.keys(FLAG_REGION_LABELS));

const NON_REGION_GROUPS = new Set([
  '自动节点',
  '自动选择',
  '故障转移',
  '负载均衡',
  '节点选择',
  '直连',
  '全球直连',
  '国内直连',
  '漏网之鱼',
  '广告拦截',
  '开发平台',
  '国际媒体',
  'ai',
  'telegram',
  'discord',
  'direct',
  'reject',
  'proxy',
  'auto',
  'fallback',
  'load-balance',
  'select',
  'match',
  'global'
]);

const REGIONAL_FLAG_RE = /[\u{1F1E6}-\u{1F1FF}]{2}\uFE0F?/gu;
const TAG_FLAG_RE = /\u{1F3F4}[\u{E0020}-\u{E007E}]+\u{E007F}/gu;

const REGION_NAME_RULES: Array<{ code: FlagRegionCode; pattern: RegExp }> = [
  // HK / TW / MO must match before CN so "中国香港"/"中国台湾"/"中国澳门" resolve specifically.
  { code: 'HK', pattern: /香港|hong\s*kong|(?<![a-z])hkg(?![a-z])/i },
  {
    code: 'TW',
    pattern:
      /台湾|台灣|台北|臺北|台中|臺中|高雄|新北|taiwan|taipei|taichung|kaohsiung|(?<![a-z])(?:tpe|khh|rmq)(?![a-z])/i
  },
  { code: 'MO', pattern: /澳门|澳門|macau|macao|(?<![a-z])mfm(?![a-z])/i },
  {
    code: 'JP',
    pattern:
      /日本|东京|東京|大阪|埼玉|名古屋|福冈|福岡|札幌|北海道|冲绳|japan|tokyo|osaka|nagoya|fukuoka|saitama|(?<![a-z])(?:nrt|hnd|kix|ngo|fuk|tyo|osa|jpn)(?![a-z])/i
  },
  { code: 'SG', pattern: /新加坡|狮城|獅城|singapore|(?<![a-z])(?:sin|sgp)(?![a-z])/i },
  {
    code: 'KR',
    pattern: /韩国|韓國|首尔|首爾|春川|仁川|釜山|korea|seoul|incheon|busan|(?<![a-z])(?:icn|gmp|sel|pus|kor)(?![a-z])/i
  },
  {
    code: 'US',
    pattern:
      /美国|美國|洛杉矶|洛杉磯|圣何塞|聖何塞|西雅图|西雅圖|旧金山|舊金山|纽约|紐約|达拉斯|達拉斯|芝加哥|硅谷|弗吉尼亚|阿什本|迈阿密|凤凰城|波特兰|亚特兰大|华盛顿|united\s*states|america|los\s*angeles|san\s*jose|silicon\s*valley|seattle|san\s*francisco|new\s*york|dallas|chicago|miami|ashburn|phoenix|portland|virginia|oregon|california|texas|(?<![a-z])(?:usa|lax|sjc|sfo|sea|nyc|jfk|ewr|iad|ord|dfw|mia|atl|phx|pdx|las|den|bos|slc)(?![a-z])/i
  },
  {
    code: 'GB',
    pattern:
      /英国|英國|伦敦|倫敦|曼彻斯特|英格兰|united\s*kingdom|britain|england|london|manchester|(?<![a-z])(?:lhr|lgw|lon|gbr)(?![a-z])/i
  },
  {
    code: 'DE',
    pattern:
      /德国|德國|法兰克福|法蘭克福|柏林|慕尼黑|germany|frankfurt|berlin|munich|(?<![a-z])(?:fra|muc|ber|dus|deu)(?![a-z])/i
  },
  { code: 'FR', pattern: /法国|法國|巴黎|马赛|france|paris|marseille|(?<![a-z])(?:cdg|ory|mrs)(?![a-z])/i },
  { code: 'NL', pattern: /荷兰|荷蘭|阿姆斯特丹|netherlands|holland|amsterdam|(?<![a-z])(?:ams|rtm|nld)(?![a-z])/i },
  {
    code: 'CA',
    pattern:
      /加拿大|多伦多|多倫多|温哥华|溫哥華|蒙特利尔|canada|toronto|vancouver|montreal|(?<![a-z])(?:yyz|yvr|yul|yyc|yow)(?![a-z])/i
  },
  {
    code: 'AU',
    pattern:
      /澳大利亚|澳大利亞|澳洲|悉尼|墨尔本|布里斯班|珀斯|australia|sydney|melbourne|brisbane|perth|(?<![a-z])(?:syd|mel|bne|per|aus)(?![a-z])/i
  },
  { code: 'NZ', pattern: /新西兰|新西蘭|纽西兰|奥克兰|new\s*zealand|auckland|(?<![a-z])(?:akl|wlg|chc|nzl)(?![a-z])/i },
  {
    code: 'RU',
    pattern:
      /俄罗斯|俄羅斯|俄国|莫斯科|圣彼得堡|伯力|海参崴|russia|moscow|petersburg|novosibirsk|(?<![a-z])(?:svo|dme|led|mow|khv|vvo|rus)(?![a-z])/i
  },
  {
    code: 'IN',
    pattern:
      /印度(?!尼西亚)|孟买|新德里|班加罗尔|金奈|india|mumbai|delhi|bangalore|bengaluru|chennai|(?<![a-z])(?:bom|del|blr|maa|hyd|ind)(?![a-z])/i
  },
  { code: 'ID', pattern: /印度尼西亚|印尼|雅加达|巴厘岛|indonesia|jakarta|(?<![a-z])(?:cgk|dps|idn)(?![a-z])/i },
  {
    code: 'MY',
    pattern: /马来西亚|馬來西亞|马来|吉隆坡|新山|malaysia|kuala\s*lumpur|johor|(?<![a-z])(?:kul|pen|jhb|mys)(?![a-z])/i
  },
  { code: 'TH', pattern: /泰国|泰國|曼谷|清迈|thailand|bangkok|(?<![a-z])(?:bkk|dmk|cnx|tha)(?![a-z])/i },
  {
    code: 'VN',
    pattern: /越南|胡志明|河内|vietnam|ho\s*chi\s*minh|hanoi|saigon|(?<![a-z])(?:sgn|han|dad|vnm)(?![a-z])/i
  },
  { code: 'PH', pattern: /菲律宾|菲律賓|马尼拉|philippines|manila|(?<![a-z])(?:mnl|ceb|phl)(?![a-z])/i },
  {
    code: 'TR',
    pattern: /土耳其|伊斯坦布尔|安卡拉|turkey|turkiye|istanbul|ankara|(?<![a-z])(?:ist|saw|esb|tur)(?![a-z])/i
  },
  { code: 'BR', pattern: /巴西|圣保罗|聖保羅|里约|brazil|sao\s*paulo|(?<![a-z])(?:gru|gig|bsb|bra)(?![a-z])/i },
  { code: 'AR', pattern: /阿根廷|布宜诺斯艾利斯|argentina|buenos\s*aires|(?<![a-z])(?:eze|aep|arg)(?![a-z])/i },
  { code: 'MX', pattern: /墨西哥|mexico|(?<![a-z])(?:mex|gdl|mty)(?![a-z])/i },
  { code: 'SE', pattern: /瑞典|斯德哥尔摩|sweden|stockholm|(?<![a-z])(?:arn|got|swe)(?![a-z])/i },
  { code: 'NO', pattern: /挪威|奥斯陆|norway|oslo|(?<![a-z])(?:osl|bgo|nor)(?![a-z])/i },
  { code: 'FI', pattern: /芬兰|芬蘭|赫尔辛基|finland|helsinki|(?<![a-z])(?:hel|fin)(?![a-z])/i },
  { code: 'CH', pattern: /瑞士|苏黎世|日内瓦|switzerland|zurich|geneva|(?<![a-z])(?:zrh|gva|che)(?![a-z])/i },
  { code: 'IT', pattern: /意大利|義大利|米兰|米蘭|罗马|italy|milan|rome|(?<![a-z])(?:mxp|fco|lin|ita)(?![a-z])/i },
  { code: 'ES', pattern: /西班牙|马德里|巴塞罗那|spain|madrid|barcelona|(?<![a-z])(?:mad|bcn|esp)(?![a-z])/i },
  { code: 'PL', pattern: /波兰|波蘭|华沙|poland|warsaw|(?<![a-z])(?:waw|krk|pol)(?![a-z])/i },
  { code: 'IE', pattern: /爱尔兰|愛爾蘭|都柏林|ireland|dublin|(?<![a-z])(?:dub|irl)(?![a-z])/i },
  { code: 'AE', pattern: /阿联酋|阿聯酋|迪拜|杜拜|阿布扎比|uae|dubai|abu\s*dhabi|(?<![a-z])(?:dxb|auh)(?![a-z])/i },
  {
    code: 'ZA',
    pattern: /南非|约翰内斯堡|开普敦|south\s*africa|johannesburg|cape\s*town|(?<![a-z])(?:jnb|cpt|zaf)(?![a-z])/i
  },
  { code: 'UA', pattern: /乌克兰|烏克蘭|基辅|ukraine|kyiv|kiev|(?<![a-z])(?:kbp|iev|ukr)(?![a-z])/i },
  { code: 'IL', pattern: /以色列|特拉维夫|israel|tel\s*aviv|(?<![a-z])(?:tlv|isr)(?![a-z])/i },
  { code: 'CL', pattern: /智利|圣地亚哥|chile|santiago|(?<![a-z])(?:scl|chl)(?![a-z])/i },
  { code: 'CO', pattern: /哥伦比亚|波哥大|colombia|bogota|(?<![a-z])(?:bog|col)(?![a-z])/i },
  {
    code: 'CN',
    pattern:
      /中国大陆|中国内地|中國大陸|北京|上海|广州|深圳|杭州|成都|china|beijing|shanghai|guangzhou|shenzhen|(?<![a-z])(?:pek|pvg|sha|szx|ctu|hgh|chn)(?![a-z])/i
  }
];

// Unambiguous 2-letter ISO tags (matched case-insensitively when isolated from adjacent letters).
const SAFE_ISO2_RE =
  /(?<![a-z])(hk|tw|mo|jp|kr|sg|us|uk|gb|de|fr|nl|ru|au|nz|ca|br|mx|tr|vn|th|my|ph|ch|se|fi|pl|ae|za|ua|il|cn)(?![a-z])/i;

// 2-letter codes that collide with common English words require uppercase tag isolation.
const STRICT_UPPER_ISO2_RE = /(?:^|[\s[\](|_/-])(IN|ID|NO|IT|ES|IE|AR|CL|CO)(?:$|[\s[\])|_/\d-])/;

function decodeRegionalIndicator(name: string): FlagRegionCode | null {
  const match = /[\u{1F1E6}-\u{1F1FF}]{2}/u.exec(name);
  if (match) {
    const chars = Array.from(match[0]);
    if (chars.length === 2) {
      const a = chars[0].codePointAt(0)! - 0x1f1e6 + 65;
      const b = chars[1].codePointAt(0)! - 0x1f1e6 + 65;
      const raw = String.fromCharCode(a, b);
      const code = raw === 'UK' ? 'GB' : raw;
      if (FLAG_REGION_SET.has(code)) return code as FlagRegionCode;
    }
  }
  const tagMatch = TAG_FLAG_RE.exec(name);
  TAG_FLAG_RE.lastIndex = 0;
  if (tagMatch) {
    const decoded = Array.from(tagMatch[0])
      .slice(1, -1)
      .map((ch) => String.fromCharCode(ch.codePointAt(0)! - 0xe0000))
      .join('')
      .toUpperCase();
    if (decoded.startsWith('GB')) return 'GB';
    const prefix = decoded.slice(0, 2);
    if (FLAG_REGION_SET.has(prefix)) return prefix as FlagRegionCode;
  }
  return null;
}

export function resolveNodeFlagCode(name: string): FlagRegionCode | null {
  const trimmed = name.trim();
  if (!trimmed) return null;
  if (NON_REGION_GROUPS.has(trimmed.toLowerCase())) return null;

  const emojiCode = decodeRegionalIndicator(trimmed);
  if (emojiCode) return emojiCode;

  for (const rule of REGION_NAME_RULES) {
    if (rule.pattern.test(trimmed)) return rule.code;
  }

  const iso2 = SAFE_ISO2_RE.exec(trimmed);
  if (iso2) {
    const raw = iso2[1].toUpperCase();
    const normalized = raw === 'UK' ? 'GB' : raw;
    if (FLAG_REGION_SET.has(normalized)) return normalized as FlagRegionCode;
  }

  const strict = STRICT_UPPER_ISO2_RE.exec(trimmed);
  if (strict && FLAG_REGION_SET.has(strict[1])) {
    return strict[1] as FlagRegionCode;
  }

  return null;
}

export function stripRegionalFlagEmojis(name: string): string {
  return name.replace(REGIONAL_FLAG_RE, '').replace(TAG_FLAG_RE, '').replace(/ {2,}/g, ' ').trim();
}

function renderFlagArtwork(code: FlagRegionCode): ReactNode {
  switch (code) {
    case 'HK':
      return (
        <>
          <rect width="24" height="18" fill="#DE2910" />
          <g transform="translate(12 9)" fill="#FFFFFF">
            <path d="M0 -5.1 C1.2 -4.2 1.4 -2.2 0 -0.8 C-1.1 -1.9 -1.1 -3.9 0 -5.1Z" />
            <path d="M0 -5.1 C1.2 -4.2 1.4 -2.2 0 -0.8 C-1.1 -1.9 -1.1 -3.9 0 -5.1Z" transform="rotate(72)" />
            <path d="M0 -5.1 C1.2 -4.2 1.4 -2.2 0 -0.8 C-1.1 -1.9 -1.1 -3.9 0 -5.1Z" transform="rotate(144)" />
            <path d="M0 -5.1 C1.2 -4.2 1.4 -2.2 0 -0.8 C-1.1 -1.9 -1.1 -3.9 0 -5.1Z" transform="rotate(216)" />
            <path d="M0 -5.1 C1.2 -4.2 1.4 -2.2 0 -0.8 C-1.1 -1.9 -1.1 -3.9 0 -5.1Z" transform="rotate(288)" />
            <circle r="0.95" fill="#DE2910" />
          </g>
        </>
      );
    case 'TW':
      return (
        <>
          <rect width="24" height="18" fill="#DE2910" />
          <rect width="12" height="9" fill="#000095" />
          <g transform="translate(6 4.5)">
            <path
              fill="#FFFFFF"
              d="M0 -3.2 L0.55 -1.65 L1.6 -2.77 L1.2 -1.2 L2.77 -1.6 L1.65 -0.55 L3.2 0 L1.65 0.55 L2.77 1.6 L1.2 1.2 L1.6 2.77 L0.55 1.65 L0 3.2 L-0.55 1.65 L-1.6 2.77 L-1.2 1.2 L-2.77 1.6 L-1.65 0.55 L-3.2 0 L-1.65 -0.55 L-2.77 -1.6 L-1.2 -1.2 L-1.6 -2.77 L-0.55 -1.65 Z"
            />
            <circle r="1.45" fill="#000095" />
            <circle r="1.15" fill="#FFFFFF" />
          </g>
        </>
      );
    case 'MO':
      return (
        <>
          <rect width="24" height="18" fill="#00785E" />
          <path d="M7.5 12.2 C9.5 13.8 14.5 13.8 16.5 12.2" fill="none" stroke="#FFFFFF" strokeWidth="1" />
          <path d="M12 6.8 C13.2 8.2 13.1 10.6 12 11.8 C10.9 10.6 10.8 8.2 12 6.8Z" fill="#FFFFFF" />
          <path d="M9.1 8.5 C10.6 9.1 11.4 10.6 11.2 11.7 C9.8 11.5 8.8 10.1 9.1 8.5Z" fill="#FFFFFF" />
          <path d="M14.9 8.5 C13.4 9.1 12.6 10.6 12.8 11.7 C14.2 11.5 15.2 10.1 14.9 8.5Z" fill="#FFFFFF" />
          <circle cx="12" cy="4.2" r="0.85" fill="#F9D649" />
          <circle cx="9.6" cy="5.1" r="0.6" fill="#F9D649" />
          <circle cx="14.4" cy="5.1" r="0.6" fill="#F9D649" />
          <circle cx="7.9" cy="6.8" r="0.55" fill="#F9D649" />
          <circle cx="16.1" cy="6.8" r="0.55" fill="#F9D649" />
        </>
      );
    case 'CN':
      return (
        <>
          <rect width="24" height="18" fill="#DE2910" />
          <polygon
            points="5,2.7 5.65,4.6 7.65,4.6 6.05,5.75 6.65,7.65 5,6.5 3.35,7.65 3.95,5.75 2.35,4.6 4.35,4.6"
            fill="#FFDE00"
          />
          <circle cx="9.4" cy="2.6" r="0.65" fill="#FFDE00" />
          <circle cx="10.8" cy="4.2" r="0.65" fill="#FFDE00" />
          <circle cx="10.8" cy="6.4" r="0.65" fill="#FFDE00" />
          <circle cx="9.4" cy="8.0" r="0.65" fill="#FFDE00" />
        </>
      );
    case 'JP':
      return (
        <>
          <rect width="24" height="18" fill="#FFFFFF" />
          <circle cx="12" cy="9" r="4.8" fill="#BC002D" />
        </>
      );
    case 'KR':
      return (
        <>
          <rect width="24" height="18" fill="#FFFFFF" />
          <circle cx="12" cy="9" r="3.9" fill="#0047A0" />
          <path d="M8.1 9 A3.9 3.9 0 0 1 15.9 9 A1.95 1.95 0 0 1 12 9 A1.95 1.95 0 0 0 8.1 9 Z" fill="#CD2E3A" />
          <g stroke="#1C1C1E" strokeWidth="0.85" strokeLinecap="butt">
            <path d="M4.2 5.4 L6.4 3.2 M5.1 6.3 L7.3 4.1 M6.0 7.2 L8.2 5.0" />
            <path d="M17.6 3.2 L19.8 5.4 M16.7 4.1 L18.9 6.3 M15.8 5.0 L18.0 7.2" />
            <path d="M4.2 12.6 L6.4 14.8 M5.1 11.7 L7.3 13.9 M6.0 10.8 L8.2 13.0" />
            <path d="M17.6 14.8 L19.8 12.6 M16.7 13.9 L18.9 11.7 M15.8 13.0 L18.0 10.8" />
          </g>
        </>
      );
    case 'SG':
      return (
        <>
          <rect width="24" height="9" fill="#EF3340" />
          <rect y="9" width="24" height="9" fill="#FFFFFF" />
          <circle cx="6.1" cy="4.5" r="2.7" fill="#FFFFFF" />
          <circle cx="7.2" cy="4.5" r="2.35" fill="#EF3340" />
          <circle cx="9.0" cy="3.1" r="0.55" fill="#FFFFFF" />
          <circle cx="10.4" cy="4.1" r="0.55" fill="#FFFFFF" />
          <circle cx="9.9" cy="5.7" r="0.55" fill="#FFFFFF" />
          <circle cx="8.1" cy="5.7" r="0.55" fill="#FFFFFF" />
          <circle cx="7.7" cy="4.1" r="0.55" fill="#FFFFFF" />
        </>
      );
    case 'US':
      return (
        <>
          <rect width="24" height="18" fill="#FFFFFF" />
          <path
            fill="#B22234"
            d="M0 0h24v1.4H0zM0 2.8h24v1.4H0zM0 5.6h24v1.4H0zM0 8.4h24v1.4H0zM0 11.2h24v1.4H0zM0 14h24v1.4H0zM0 16.6h24V18H0z"
          />
          <rect width="10.5" height="9.8" fill="#3C3B6E" />
          <g fill="#FFFFFF">
            <circle cx="2.1" cy="2" r="0.55" />
            <circle cx="4.5" cy="2" r="0.55" />
            <circle cx="6.9" cy="2" r="0.55" />
            <circle cx="9.1" cy="2" r="0.55" />
            <circle cx="3.3" cy="3.7" r="0.55" />
            <circle cx="5.7" cy="3.7" r="0.55" />
            <circle cx="8.1" cy="3.7" r="0.55" />
            <circle cx="2.1" cy="5.4" r="0.55" />
            <circle cx="4.5" cy="5.4" r="0.55" />
            <circle cx="6.9" cy="5.4" r="0.55" />
            <circle cx="9.1" cy="5.4" r="0.55" />
            <circle cx="3.3" cy="7.1" r="0.55" />
            <circle cx="5.7" cy="7.1" r="0.55" />
            <circle cx="8.1" cy="7.1" r="0.55" />
          </g>
        </>
      );
    case 'CA':
      return (
        <>
          <rect width="24" height="18" fill="#FFFFFF" />
          <rect width="6" height="18" fill="#D80621" />
          <rect x="18" width="6" height="18" fill="#D80621" />
          <path
            fill="#D80621"
            d="M12 4.1 L13.1 6.6 L14.8 6.0 L14.1 8.5 L16.2 8.2 L15.5 9.6 L16.4 10.6 L13.6 11.4 L13.9 12.6 L12.4 12.3 L12.4 14.4 L11.6 14.4 L11.6 12.3 L10.1 12.6 L10.4 11.4 L7.6 10.6 L8.5 9.6 L7.8 8.2 L9.9 8.5 L9.2 6.0 L10.9 6.6 Z"
          />
        </>
      );
    case 'GB':
      return (
        <>
          <rect width="24" height="18" fill="#012169" />
          <path d="M0 0 L24 18 M24 0 L0 18" stroke="#FFFFFF" strokeWidth="3.4" />
          <path d="M0 0 L24 18 M24 0 L0 18" stroke="#C8102E" strokeWidth="1.4" />
          <path d="M12 0 V18 M0 9 H24" stroke="#FFFFFF" strokeWidth="5.2" />
          <path d="M12 0 V18 M0 9 H24" stroke="#C8102E" strokeWidth="3" />
        </>
      );
    case 'DE':
      return (
        <>
          <rect width="24" height="6" fill="#18181B" />
          <rect y="6" width="24" height="6" fill="#DD0000" />
          <rect y="12" width="24" height="6" fill="#FFCE00" />
        </>
      );
    case 'FR':
      return (
        <>
          <rect width="8" height="18" fill="#002395" />
          <rect x="8" width="8" height="18" fill="#FFFFFF" />
          <rect x="16" width="8" height="18" fill="#ED2939" />
        </>
      );
    case 'NL':
      return (
        <>
          <rect width="24" height="6" fill="#AE1C28" />
          <rect y="6" width="24" height="6" fill="#FFFFFF" />
          <rect y="12" width="24" height="6" fill="#21468B" />
        </>
      );
    case 'RU':
      return (
        <>
          <rect width="24" height="6" fill="#FFFFFF" />
          <rect y="6" width="24" height="6" fill="#0039A6" />
          <rect y="12" width="24" height="6" fill="#D52B1E" />
        </>
      );
    case 'AU':
      return (
        <>
          <rect width="24" height="18" fill="#012169" />
          <path d="M0 0 L11 8.5 M11 0 L0 8.5" stroke="#FFFFFF" strokeWidth="1.7" />
          <path d="M0 0 L11 8.5 M11 0 L0 8.5" stroke="#C8102E" strokeWidth="0.7" />
          <path d="M5.5 0 V8.5 M0 4.25 H11" stroke="#FFFFFF" strokeWidth="2.5" />
          <path d="M5.5 0 V8.5 M0 4.25 H11" stroke="#C8102E" strokeWidth="1.4" />
          <circle cx="5.5" cy="13.4" r="1.45" fill="#FFFFFF" />
          <circle cx="18.2" cy="4.0" r="0.85" fill="#FFFFFF" />
          <circle cx="15.4" cy="7.6" r="0.85" fill="#FFFFFF" />
          <circle cx="20.7" cy="7.0" r="0.85" fill="#FFFFFF" />
          <circle cx="18.2" cy="13.5" r="0.9" fill="#FFFFFF" />
          <circle cx="19.8" cy="10.2" r="0.55" fill="#FFFFFF" />
        </>
      );
    case 'NZ':
      return (
        <>
          <rect width="24" height="18" fill="#012169" />
          <path d="M0 0 L11 8.5 M11 0 L0 8.5" stroke="#FFFFFF" strokeWidth="1.7" />
          <path d="M0 0 L11 8.5 M11 0 L0 8.5" stroke="#C8102E" strokeWidth="0.7" />
          <path d="M5.5 0 V8.5 M0 4.25 H11" stroke="#FFFFFF" strokeWidth="2.5" />
          <path d="M5.5 0 V8.5 M0 4.25 H11" stroke="#C8102E" strokeWidth="1.4" />
          <circle cx="18.2" cy="4.2" r="1.05" fill="#FFFFFF" />
          <circle cx="18.2" cy="4.2" r="0.65" fill="#CC142B" />
          <circle cx="15.5" cy="7.8" r="1.05" fill="#FFFFFF" />
          <circle cx="15.5" cy="7.8" r="0.65" fill="#CC142B" />
          <circle cx="20.7" cy="7.2" r="1.05" fill="#FFFFFF" />
          <circle cx="20.7" cy="7.2" r="0.65" fill="#CC142B" />
          <circle cx="18.2" cy="13.6" r="1.15" fill="#FFFFFF" />
          <circle cx="18.2" cy="13.6" r="0.72" fill="#CC142B" />
        </>
      );
    case 'IN':
      return (
        <>
          <rect width="24" height="6" fill="#FF9933" />
          <rect y="6" width="24" height="6" fill="#FFFFFF" />
          <rect y="12" width="24" height="6" fill="#138808" />
          <circle cx="12" cy="9" r="2.2" fill="none" stroke="#000080" strokeWidth="0.85" />
          <circle cx="12" cy="9" r="0.55" fill="#000080" />
        </>
      );
    case 'ID':
      return (
        <>
          <rect width="24" height="9" fill="#CE1126" />
          <rect y="9" width="24" height="9" fill="#FFFFFF" />
        </>
      );
    case 'MY':
      return (
        <>
          <rect width="24" height="18" fill="#FFFFFF" />
          <path
            fill="#CC0001"
            d="M0 0h24v1.35H0zM0 2.7h24v1.35H0zM0 5.4h24v1.35H0zM0 8.1h24v1.35H0zM0 10.8h24v1.35H0zM0 13.5h24v1.35H0zM0 16.2h24V18H0z"
          />
          <rect width="12" height="9.6" fill="#010066" />
          <circle cx="5.2" cy="4.8" r="2.6" fill="#FFCC00" />
          <circle cx="6.2" cy="4.8" r="2.15" fill="#010066" />
          <circle cx="8.6" cy="4.8" r="1.2" fill="#FFCC00" />
        </>
      );
    case 'TH':
      return (
        <>
          <rect width="24" height="3" fill="#A51931" />
          <rect y="3" width="24" height="3" fill="#FFFFFF" />
          <rect y="6" width="24" height="6" fill="#2D2A4A" />
          <rect y="12" width="24" height="3" fill="#FFFFFF" />
          <rect y="15" width="24" height="3" fill="#A51931" />
        </>
      );
    case 'VN':
      return (
        <>
          <rect width="24" height="18" fill="#DA251D" />
          <polygon
            points="12,4.3 13.15,7.8 16.85,7.8 13.85,9.95 15.0,13.45 12,11.3 9.0,13.45 10.15,9.95 7.15,7.8 10.85,7.8"
            fill="#FFFF00"
          />
        </>
      );
    case 'PH':
      return (
        <>
          <rect width="24" height="9" fill="#0038A8" />
          <rect y="9" width="24" height="9" fill="#CE1126" />
          <polygon points="0,0 11,9 0,18" fill="#FFFFFF" />
          <circle cx="3.8" cy="9" r="1.8" fill="#FCD116" />
          <circle cx="1.8" cy="3.6" r="0.65" fill="#FCD116" />
          <circle cx="1.8" cy="14.4" r="0.65" fill="#FCD116" />
          <circle cx="8.2" cy="9" r="0.65" fill="#FCD116" />
        </>
      );
    case 'TR':
      return (
        <>
          <rect width="24" height="18" fill="#E30A17" />
          <circle cx="9.6" cy="9" r="4.3" fill="#FFFFFF" />
          <circle cx="10.9" cy="9" r="3.45" fill="#E30A17" />
          <polygon
            points="15.3,6.7 15.9,8.4 17.7,8.4 16.25,9.45 16.8,11.15 15.3,10.1 13.8,11.15 14.35,9.45 12.9,8.4 14.7,8.4"
            fill="#FFFFFF"
          />
        </>
      );
    case 'BR':
      return (
        <>
          <rect width="24" height="18" fill="#009B3A" />
          <polygon points="12,2.2 21.2,9 12,15.8 2.8,9" fill="#FEDF00" />
          <circle cx="12" cy="9" r="3.7" fill="#002776" />
          <path d="M8.7 8.4 Q12 7.2 15.4 9.5" fill="none" stroke="#FFFFFF" strokeWidth="0.9" />
        </>
      );
    case 'AR':
      return (
        <>
          <rect width="24" height="6" fill="#74ACDF" />
          <rect y="6" width="24" height="6" fill="#FFFFFF" />
          <rect y="12" width="24" height="6" fill="#74ACDF" />
          <circle cx="12" cy="9" r="1.8" fill="#F6B40E" />
        </>
      );
    case 'MX':
      return (
        <>
          <rect width="8" height="18" fill="#006847" />
          <rect x="8" width="8" height="18" fill="#FFFFFF" />
          <rect x="16" width="8" height="18" fill="#CE1126" />
          <circle cx="12" cy="9" r="1.65" fill="#8C6239" />
          <path d="M10.4 9.8 Q12 11.4 13.6 9.8" fill="none" stroke="#006847" strokeWidth="0.8" />
        </>
      );
    case 'SE':
      return (
        <>
          <rect width="24" height="18" fill="#006AA7" />
          <rect x="7" width="3.2" height="18" fill="#FECC00" />
          <rect y="7.4" width="24" height="3.2" fill="#FECC00" />
        </>
      );
    case 'NO':
      return (
        <>
          <rect width="24" height="18" fill="#BA0C2F" />
          <rect x="6.4" width="4.4" height="18" fill="#FFFFFF" />
          <rect y="6.8" width="24" height="4.4" fill="#FFFFFF" />
          <rect x="7.5" width="2.2" height="18" fill="#00205B" />
          <rect y="7.9" width="24" height="2.2" fill="#00205B" />
        </>
      );
    case 'FI':
      return (
        <>
          <rect width="24" height="18" fill="#FFFFFF" />
          <rect x="6.8" width="3.6" height="18" fill="#003580" />
          <rect y="7.2" width="24" height="3.6" fill="#003580" />
        </>
      );
    case 'CH':
      return (
        <>
          <rect width="24" height="18" fill="#D52B1E" />
          <rect x="10.2" y="4.2" width="3.6" height="9.6" fill="#FFFFFF" />
          <rect x="7.2" y="7.2" width="9.6" height="3.6" fill="#FFFFFF" />
        </>
      );
    case 'IT':
      return (
        <>
          <rect width="8" height="18" fill="#009246" />
          <rect x="8" width="8" height="18" fill="#FFFFFF" />
          <rect x="16" width="8" height="18" fill="#CE2B37" />
        </>
      );
    case 'ES':
      return (
        <>
          <rect width="24" height="4.5" fill="#AA151B" />
          <rect y="4.5" width="24" height="9" fill="#F1BF00" />
          <rect y="13.5" width="24" height="4.5" fill="#AA151B" />
          <rect x="5.4" y="6.8" width="2.8" height="4.2" rx="0.6" fill="#AA151B" />
        </>
      );
    case 'PL':
      return (
        <>
          <rect width="24" height="9" fill="#FFFFFF" />
          <rect y="9" width="24" height="9" fill="#DC143C" />
        </>
      );
    case 'IE':
      return (
        <>
          <rect width="8" height="18" fill="#169B62" />
          <rect x="8" width="8" height="18" fill="#FFFFFF" />
          <rect x="16" width="8" height="18" fill="#FF883E" />
        </>
      );
    case 'AE':
      return (
        <>
          <rect x="6" width="18" height="6" fill="#00732F" />
          <rect x="6" y="6" width="18" height="6" fill="#FFFFFF" />
          <rect x="6" y="12" width="18" height="6" fill="#18181B" />
          <rect width="6.5" height="18" fill="#FF0000" />
        </>
      );
    case 'ZA':
      return (
        <>
          <rect width="24" height="9" fill="#E03C31" />
          <rect y="9" width="24" height="9" fill="#001489" />
          <path d="M0 0 L10.5 9 L0 18 M10.5 9 H24" fill="none" stroke="#FFFFFF" strokeWidth="5.4" />
          <path d="M0 0 L10.5 9 L0 18 M10.5 9 H24" fill="none" stroke="#007749" strokeWidth="3.2" />
          <polygon points="0,2.5 7.4,9 0,15.5" fill="#FFB81C" />
          <polygon points="0,4.5 5.2,9 0,13.5" fill="#18181B" />
        </>
      );
    case 'UA':
      return (
        <>
          <rect width="24" height="9" fill="#0057B7" />
          <rect y="9" width="24" height="9" fill="#FFD700" />
        </>
      );
    case 'IL':
      return (
        <>
          <rect width="24" height="18" fill="#FFFFFF" />
          <rect y="2.2" width="24" height="2.2" fill="#0038B8" />
          <rect y="13.6" width="24" height="2.2" fill="#0038B8" />
          <polygon points="12,5.8 14.8,10.8 9.2,10.8" fill="none" stroke="#0038B8" strokeWidth="0.95" />
          <polygon points="12,12.2 14.8,7.2 9.2,7.2" fill="none" stroke="#0038B8" strokeWidth="0.95" />
        </>
      );
    case 'CL':
      return (
        <>
          <rect width="24" height="9" fill="#FFFFFF" />
          <rect y="9" width="24" height="9" fill="#D52B1E" />
          <rect width="9" height="9" fill="#0039A6" />
          <polygon
            points="4.5,2.3 5.1,4.0 6.9,4.0 5.45,5.0 6.0,6.7 4.5,5.7 3.0,6.7 3.55,5.0 2.1,4.0 3.9,4.0"
            fill="#FFFFFF"
          />
        </>
      );
    case 'CO':
      return (
        <>
          <rect width="24" height="9" fill="#FCD116" />
          <rect y="9" width="24" height="4.5" fill="#003893" />
          <rect y="13.5" width="24" height="4.5" fill="#CE1126" />
        </>
      );
  }
}

export type FlagIconProps = {
  code: FlagRegionCode;
  size?: 'sm' | 'md';
  className?: string;
  title?: string;
};

export function FlagIcon({ code, size = 'sm', className, title }: FlagIconProps) {
  const width = size === 'md' ? 20 : 16;
  const height = size === 'md' ? 15 : 12;
  const label = title ?? FLAG_REGION_LABELS[code];
  const svgClass = ['node-flag-svg', `is-${size}`, className].filter(Boolean).join(' ');

  return (
    <svg
      className={svgClass}
      viewBox="0 0 24 18"
      width={width}
      height={height}
      role={title ? 'img' : undefined}
      aria-label={title ? label : undefined}
      aria-hidden={title ? undefined : true}
      focusable="false"
    >
      {title && <title>{label}</title>}
      {renderFlagArtwork(code)}
      <rect
        x="0.35"
        y="0.35"
        width="23.3"
        height="17.3"
        rx="2.1"
        fill="none"
        stroke="var(--flag-rim, rgb(15 23 42 / 14%))"
        strokeWidth="0.7"
      />
    </svg>
  );
}

function FallbackNodeIcon({ size }: { size: 'sm' | 'md' }) {
  const width = size === 'md' ? 20 : 16;
  const height = size === 'md' ? 15 : 12;
  return (
    <svg
      className={`node-flag-svg node-flag-fallback is-${size}`}
      viewBox="0 0 24 18"
      width={width}
      height={height}
      aria-hidden="true"
      focusable="false"
    >
      <rect
        x="0.5"
        y="0.5"
        width="23"
        height="17"
        rx="2.2"
        fill="var(--flag-fallback-bg, var(--surface-raised))"
        stroke="var(--flag-rim, var(--line))"
        strokeWidth="0.9"
      />
      <circle cx="12" cy="9" r="4.6" fill="none" stroke="currentColor" strokeWidth="1.2" opacity="0.72" />
      <ellipse cx="12" cy="9" rx="2.1" ry="4.6" fill="none" stroke="currentColor" strokeWidth="1" opacity="0.65" />
      <line x1="7.6" y1="9" x2="16.4" y2="9" stroke="currentColor" strokeWidth="1" opacity="0.65" />
    </svg>
  );
}

export type NodeNameWithFlagProps = {
  name: string;
  size?: 'sm' | 'md';
  className?: string;
  textClassName?: string;
  showFallback?: boolean;
};

export function NodeNameWithFlag({
  name,
  size = 'sm',
  className,
  textClassName,
  showFallback = false
}: NodeNameWithFlagProps) {
  const code = resolveNodeFlagCode(name);
  const stripped = stripRegionalFlagEmojis(name);
  const displayName = stripped || name.trim();
  const wrapperClass = className ? `node-flag-name ${className}` : 'node-flag-name';
  const labelClass = textClassName ? `node-flag-text ${textClassName}` : 'node-flag-text';

  return (
    <span className={wrapperClass}>
      {code ? <FlagIcon code={code} size={size} /> : showFallback ? <FallbackNodeIcon size={size} /> : null}
      <span className={labelClass} title={name}>
        {displayName}
      </span>
    </span>
  );
}
