import { createHash } from 'node:crypto';
import YAML from 'yaml';
import type { MihomoMode, RemoteControlConfig, RuleProfile, StrategyKey } from '../../shared/ipc';
import {
  buildYouYuCriticalProxyRules,
  buildYouYuPolicyGroups,
  buildYouYuRuleProviders,
  buildYouYuRuleSetRules,
  isYouYuCriticalProxyDomain,
  mergeProxyGroupsByName,
  pickExistingGroupRefs,
  steamDownloadPolicy,
  youYuServiceDnsDomains
} from './rulesets';

const selectorName = '节点选择';
const preferredDefaultNodeKeywords = ['台湾', '08', '家宽'];
const noticeNodeKeywords = [
  '失去支持',
  '更新你的代理客户端',
  '官网公告',
  '代理客户端',
  '剩余',
  '订阅',
  '官网',
  '丛雨云',
  '全部超时',
  'congyu.org'
];
const noticeNodePatterns = [
  /剩余流量[:：]/i,
  /剩余/i,
  /订阅/i,
  /距离下次重置/i,
  /重置剩余/i,
  /套餐到期/i,
  /官网地址/i,
  /官网/i,
  /(?:订阅|官网).*(?:地址|链接)|(?:地址|链接).*(?:订阅|官网)/i,
  /(?:联通|电信|移动).*(?:订阅|地址|官网|链接)|(?:订阅|地址|官网|链接).*(?:联通|电信|移动)/i,
  /失去支持/i,
  /更新.*客户端/i,
  /官网公告/i,
  /congyu\.org/i,
  /\b(?:traffic|remaining|subscription|subscribe|official|address|expire|reset)\b/i
];
const reservedSelectableNodeNames = new Set(['全球直连', '节点选择', '自动选择', '全球拦截']);
const carrierNodeKeywords = ['联通', '电信', '移动', 'unicom', 'telecom', 'mobile'];
const carrierTransitHintPattern = /(?:中转|cf|cloudflare|relay)/i;
const carrierTransitNoticePatterns = [
  /(?:联通|电信|移动|unicom|telecom|mobile).*(?:联通|电信|移动|unicom|telecom|mobile).*(?:中转|cf|cloudflare|relay)/i,
  /(?:中转|cf|cloudflare|relay).*(?:联通|电信|移动|unicom|telecom|mobile).*(?:联通|电信|移动|unicom|telecom|mobile)/i,
  /(?:联通|电信|移动).*(?:用|走|适合).*(?:中转|cf|cloudflare)/i,
  /(?:unicom|telecom|mobile).*(?:use|via|for).*(?:relay|cf|cloudflare)/i
];
const carrierNoticeHints = [
  '订阅',
  '官网',
  '地址',
  '链接',
  '公告',
  '剩余',
  '流量',
  '重置',
  '到期',
  '套餐',
  '失去支持',
  '客户端',
  '更新',
  '通知',
  'traffic',
  'remaining',
  'subscription',
  'subscribe',
  'official',
  'address',
  'expire',
  'reset'
];
const carrierOnlyNodePatterns = [/^(?:中国)?(?:联通|电信|移动)$/i, /^(?:china\s*)?(?:unicom|telecom|mobile)$/i];
const carrierTransitNoticeExcludeFilter =
  '(?:联通|电信|移动|unicom|telecom|mobile).*(?:联通|电信|移动|unicom|telecom|mobile).*(?:中转|cf|cloudflare|relay)|(?:中转|cf|cloudflare|relay).*(?:联通|电信|移动|unicom|telecom|mobile).*(?:联通|电信|移动|unicom|telecom|mobile)|(?:联通|电信|移动).*(?:用|走|适合).*(?:中转|cf|cloudflare)|(?:unicom|telecom|mobile).*(?:use|via|for).*(?:relay|cf|cloudflare)';
const carrierNoticeExcludeFilter =
  '(?:联通|电信|移动|unicom|telecom|mobile).*(?:订阅|官网|地址|链接|公告|剩余|流量|重置|到期|套餐|失去支持|客户端|更新|通知|traffic|remaining|subscription|subscribe|official|address|expire|reset)|(?:订阅|官网|地址|链接|公告|剩余|流量|重置|到期|套餐|失去支持|客户端|更新|通知|traffic|remaining|subscription|subscribe|official|address|expire|reset).*(?:联通|电信|移动|unicom|telecom|mobile)';
const noticeNodeExcludeFilter = `(?i)(剩余流量|剩余|订阅|官网|官网地址|订阅地址|订阅链接|距离下次重置|重置剩余|套餐到期|失去支持|更新.*客户端|丛雨云|全部超时|congyu\\.org|全球直连|节点选择|自动选择|全球拦截|traffic|remaining|subscription|subscribe|official|address|expire|reset|${carrierTransitNoticeExcludeFilter}|${carrierNoticeExcludeFilter})`;
const aiFlowDomains = [
  'openai.com',
  'chatgpt.com',
  'oaistatic.com',
  'oaiusercontent.com',
  'anthropic.com',
  'claude.ai',
  'flow.google.com',
  'labs.google',
  'google.com',
  'google',
  'googleapis.com',
  'googleusercontent.com',
  'gstatic.com',
  'ggpht.com',
  'googlevideo.com',
  'ytimg.com',
  'withgoogle.com',
  'firebaseapp.com',
  'firebaseio.com'
];
const microsoftStoreDirectDomains = [
  'apps.microsoft.com',
  'mp.microsoft.com',
  'delivery.mp.microsoft.com',
  'storeedgefd.dsx.mp.microsoft.com',
  'displaycatalog.mp.microsoft.com',
  'purchase.mp.microsoft.com',
  'licensing.mp.microsoft.com',
  'dl.delivery.mp.microsoft.com',
  'tlu.dl.delivery.mp.microsoft.com',
  'fe3.delivery.mp.microsoft.com',
  'store-images.s-microsoft.com',
  'store-images.microsoft.com',
  'storecatalogrevocation.storequality.microsoft.com',
  'sls.update.microsoft.com',
  'login.live.com',
  'login.microsoftonline.com',
  'windowsupdate.com',
  'update.microsoft.com',
  'xboxlive.com',
  'xboxservices.com',
  'assets1.xboxlive.com',
  'assets2.xboxlive.com'
];
const microsoftStoreDirectProcessNames = [
  'WinStore.App.exe',
  'StoreExperienceHost.exe',
  'StorePurchaseApp.exe',
  'AppInstaller.exe',
  'XboxPcApp.exe',
  'GameBar.exe',
  'GamingServices.exe'
];
const microsoftStoreFakeIpFilterDomains = [
  ...new Set(microsoftStoreDirectDomains.flatMap((domain) => [domain, `*.${domain}`]))
];
const steamAccelerationDomains = [
  'steampowered.com',
  'api.steampowered.com',
  'checkout.steampowered.com',
  'help.steampowered.com',
  'login.steampowered.com',
  'steamcommunity.com',
  'steamstatic.com',
  'steamcontent.com',
  'steamserver.net',
  'steam-chat.com',
  'steamgames.com',
  'steamusercontent.com',
  'valvesoftware.com',
  'cdn.cloudflare.steamstatic.com',
  'community.cloudflare.steamstatic.com',
  'store.cloudflare.steamstatic.com',
  'avatars.cloudflare.steamstatic.com',
  'clan.cloudflare.steamstatic.com',
  'shared.cloudflare.steamstatic.com',
  'steamcdn-a.akamaihd.net',
  'steamstore-a.akamaihd.net',
  'steamuserimages-a.akamaihd.net',
  'shared.akamai.steamstatic.com',
  'clan.akamai.steamstatic.com',
  'steamcloud-ugc.storage.googleapis.com',
  'steamcloud-eu-ams.storage.googleapis.com',
  'steamcloud-eu-fra.storage.googleapis.com',
  'steamcloud-eu.storage.googleapis.com',
  'steamcloud-finland.storage.googleapis.com',
  'steamcloud-saopaulo.storage.googleapis.com',
  'steamcloud-singapore.storage.googleapis.com',
  'steamcloud-sydney.storage.googleapis.com',
  'steamcloud-taiwan.storage.googleapis.com'
];
const stableProxyDnsResolvers = ['https://1.1.1.1/dns-query#RULES', 'https://8.8.8.8/dns-query#RULES'];
// Codex keeps a long-lived response WebSocket on the ChatGPT edge.  Resolve
// just that OpenAI edge family through the same rule-aware public resolvers we
// already use for Steam, rather than letting a domestic resolver pin it to a
// transient or unsuitable edge.  The proxy target remains the user's current
// manual/automatic selection.
const codexDnsDomains = ['openai.com', 'chatgpt.com', 'oaistatic.com', 'oaiusercontent.com'];
const steamDownloadDomains = [
  'steamcontent.com',
  'steamcdn-a.akamaihd.net',
  'steampipe.akamaized.net',
  'steampipe-partner.akamaized.net',
  'dl.steam.clngaa.com'
];
const gamingFakeIpFilterDomains = [
  '*.steampowered.com',
  '*.steamcommunity.com',
  '*.steamstatic.com',
  '*.steamcontent.com',
  '*.steamserver.net',
  '*.steam-chat.com',
  '*.steamgames.com',
  '*.steamusercontent.com',
  '*.valvesoftware.com',
  'steamcdn-a.akamaihd.net',
  'steamstore-a.akamaihd.net',
  'steamuserimages-a.akamaihd.net',
  '*.cloudflare.steamstatic.com',
  '*.akamai.steamstatic.com',
  'steamcloud-ugc.storage.googleapis.com',
  'steamcloud-eu-ams.storage.googleapis.com',
  'steamcloud-eu-fra.storage.googleapis.com',
  'steamcloud-eu.storage.googleapis.com',
  'steamcloud-finland.storage.googleapis.com',
  'steamcloud-saopaulo.storage.googleapis.com',
  'steamcloud-singapore.storage.googleapis.com',
  'steamcloud-sydney.storage.googleapis.com',
  'steamcloud-taiwan.storage.googleapis.com',
  'stun.*.*'
];
const steamProcessNames = [
  'Steam.exe',
  'steam.exe',
  'steamwebhelper.exe',
  'steamservice.exe',
  'steamerrorreporter.exe',
  'GameOverlayUI.exe'
];
const chinaDirectDomains = [
  'local',
  'localhost',
  'cn',
  '12306.cn',
  'gov.cn',
  'edu.cn',
  'baidu.com',
  'baidubce.com',
  'baidupcs.com',
  'bdstatic.com',
  'bcebos.com',
  'qq.com',
  'qpic.cn',
  'weixin.qq.com',
  'wechat.com',
  'tencent.com',
  'tencent-cloud.com',
  'tencentmeeting.com',
  'gtimg.com',
  'myqcloud.com',
  'qcloud.com',
  'alicdn.com',
  'aliyun.com',
  'alipay.com',
  'taobao.com',
  'tmall.com',
  'mmstat.com',
  'dingtalk.com',
  'jd.com',
  'jdl.com',
  '360buyimg.com',
  'pinduoduo.com',
  'yangkeduo.com',
  'bilibili.com',
  'hdslb.com',
  '163.com',
  '126.com',
  'netease.com',
  'music.163.com',
  'douyin.com',
  'douyinpic.com',
  'douyinstatic.com',
  'snssdk.com',
  'bytedance.com',
  'byteimg.com',
  'toutiao.com',
  'kuaishou.com',
  'ksapisrv.com',
  'xiaohongshu.com',
  'xhscdn.com',
  'meituan.com',
  'dianping.com',
  'amap.com',
  'autonavi.com',
  'mi.com',
  'xiaomi.com',
  'huawei.com',
  'hicloud.com',
  'honor.com',
  'oppo.com',
  'vivo.com',
  'iqiyi.com',
  'youku.com',
  'mgtv.com',
  'douban.com',
  'zhihu.com',
  'wps.cn',
  'kingsoft.com',
  'sogou.com',
  '360.cn',
  'gitee.com',
  'csdn.net',
  'feishu.cn',
  'larksuite.com',
  'sina.com.cn',
  'weibo.com'
];
const localDnsSuffixes = ['localhost', 'local', 'lan', 'home.arpa'];
const localIpv6Cidrs = ['::1/128', 'fc00::/7', 'fe80::/10', 'ff02::/16'];
const localIpv4Cidrs = [
  '10.0.0.0/8',
  '100.64.0.0/10',
  '172.16.0.0/12',
  '192.168.0.0/16',
  '127.0.0.0/8',
  '169.254.0.0/16',
  '224.0.0.0/4',
  '255.255.255.255/32'
];
export const remoteDesktopProcessNames = [
  'ToDesk.exe',
  'ToDesk_Service.exe',
  'ToDesk_Lite.exe',
  'SunloginClient.exe',
  'SunloginClient_Desktop.exe',
  'SunloginService.exe',
  'AnyDesk.exe',
  'RustDesk.exe',
  'rustdesk.exe',
  'UU.exe',
  'UURemote.exe',
  'UUDesktop.exe',
  'UURemoteDesktop.exe',
  'UUAccelerator.exe',
  'NeteaseUU.exe'
];
const domesticDirectProcessNames = [
  'WeChat.exe',
  'Weixin.exe',
  'QQ.exe',
  'TIM.exe',
  'WXWork.exe',
  'WeCom.exe',
  'DingTalk.exe',
  'Feishu.exe',
  'Lark.exe',
  'TencentMeeting.exe',
  'wemeetapp.exe',
  'BaiduNetdisk.exe',
  'baidunetdisk.exe',
  'cloudmusic.exe',
  'QQMusic.exe',
  'Douyin.exe'
];
const builtInProxyNames = new Set(['COMPATIBLE', 'DIRECT', 'PASS', 'REJECT', 'REJECT-DROP']);
const routableProxyGroupTypes = new Set(['select', 'url-test', 'fallback', 'load-balance', 'relay']);
const healthCheckProxyGroupTypes = new Set(['url-test', 'fallback', 'load-balance']);
const nodeHealthCheckIntervalSeconds = 1800;
const autoSelectToleranceMs = 150;
const secureHealthCheckUrl = 'https://www.gstatic.com/generate_204';
const insecureGoogleHealthCheckUrl = 'http://www.gstatic.com/generate_204';
const secureCloudflareHealthCheckUrl = 'https://cp.cloudflare.com/generate_204';
const insecureCloudflareHealthCheckUrl = 'http://1.1.1.1/generate_204';
const healthCheckExpectedStatus = 204;
const proxyProviderSizeLimitBytes = 8 * 1024 * 1024;
const ruleProviderSizeLimitBytes = 32 * 1024 * 1024;
const providerRefreshIntervalMinSeconds = 60 * 60;
const providerRefreshIntervalMaxSeconds = 7 * 24 * 60 * 60;
const proxyProviderRefreshIntervalSeconds = 12 * 60 * 60;
const ruleProviderRefreshIntervalSeconds = 24 * 60 * 60;
const providerHealthCheckIntervalMinSeconds = 5 * 60;
const providerHealthCheckIntervalMaxSeconds = 24 * 60 * 60;
const providerHealthCheckTimeoutMinMs = 1000;
const providerHealthCheckTimeoutMaxMs = 10_000;
const providerHealthCheckTimeoutMs = 5000;
const subscriptionClientArrayKeys = ['proxies', 'proxy-groups', 'rules'] as const;
const subscriptionClientRecordKeys = ['proxy-providers', 'rule-providers', 'sub-rules'] as const;

export type MihomoConfigInput = {
  subscriptionUrl: string;
  secret: string;
  mode?: MihomoMode;
  strategy?: StrategyKey;
  ruleProfile?: RuleProfile;
  systemProxyEnabled?: boolean;
  dnsEnhanced?: boolean;
  snifferEnabled?: boolean;
  tunEnabled?: boolean;
  strictRouteEnabled?: boolean;
  allowLan?: boolean;
  subscriptionConfigText?: string;
  manageSubscriptionProviders?: boolean;
  remoteConfig?: RemoteControlConfig;
  mixedPort?: number;
  controllerPort?: number;
  dnsPort?: number;
};

function subscriptionProviderPath(subscriptionUrl: string, name: string, providerUrl: string): string {
  const key = createHash('sha256')
    .update(JSON.stringify([subscriptionUrl, name, providerUrl]))
    .digest('hex');
  return './providers/' + key + '.yaml';
}

export function buildMihomoConfig(input: MihomoConfigInput): string {
  if (input.subscriptionConfigText) {
    const subscriptionConfig = buildSubscriptionConfig(input);
    if (subscriptionConfig) {
      return subscriptionConfig;
    }
  }

  if (input.subscriptionConfigText) {
    const inlineConfig = buildInlineSubscriptionConfig(input);
    if (inlineConfig) {
      return inlineConfig;
    }
  }

  const ruleProfile = input.ruleProfile ?? 'ruleset';
  const useRuleSet = ruleProfile === 'ruleset';
  const config = {
    ...buildRuntimeOptions(input),
    'proxy-providers': {
      airport: {
        type: 'http',
        url: input.subscriptionUrl,
        path: input.manageSubscriptionProviders
          ? subscriptionProviderPath(input.subscriptionUrl, 'airport', input.subscriptionUrl)
          : './providers/airport.yaml',
        interval: input.manageSubscriptionProviders ? 0 : proxyProviderRefreshIntervalSeconds,
        'size-limit': proxyProviderSizeLimitBytes,
        'exclude-filter': noticeNodeExcludeFilter,
        'health-check': {
          enable: true,
          url: secureHealthCheckUrl,
          'expected-status': healthCheckExpectedStatus,
          interval: nodeHealthCheckIntervalSeconds,
          timeout: providerHealthCheckTimeoutMs,
          lazy: true
        }
      }
    },
    ...(useRuleSet ? { 'rule-providers': buildYouYuRuleProviders(selectorName) } : {}),
    'proxy-groups': useRuleSet
      ? [...buildProviderProxyGroups(), ...buildYouYuPolicyGroups({ proxyTarget: selectorName })]
      : buildProviderProxyGroups(),
    rules: useRuleSet
      ? dedupeRules([
          ...buildRulePrefix(),
          ...buildPriorityProxyRules(selectorName, true),
          ...buildYouYuRuleSetRules({ proxyTarget: selectorName, proxyFallbackDomains: aiFlowDomains })
        ])
      : buildManagedRules(selectorName)
  };

  return YAML.stringify(config);
}

function buildInlineSubscriptionConfig(input: MihomoConfigInput): string | null {
  try {
    const parsed = YAML.parse(input.subscriptionConfigText ?? '');
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return null;
    }

    const proxies = (parsed as Record<string, unknown>).proxies;
    if (!Array.isArray(proxies) || proxies.length === 0) {
      return null;
    }

    const validProxies = proxies.filter((proxy) => {
      const name = isRecord(proxy) && typeof proxy.name === 'string' ? proxy.name : '';
      return isDirectlyRoutableInlineProxyName(name);
    });
    const proxyNames = validProxies
      .map((proxy) => (isRecord(proxy) && typeof proxy.name === 'string' ? proxy.name : undefined))
      .filter((name): name is string => Boolean(name));
    if (proxyNames.length === 0) {
      return null;
    }
    const orderedProxyNames = orderProxyNames(proxyNames);

    const ruleProfile = input.ruleProfile ?? 'ruleset';
    const useRuleSet = ruleProfile === 'ruleset';
    const config = {
      ...buildRuntimeOptions(input),
      proxies: validProxies,
      ...(useRuleSet ? { 'rule-providers': buildYouYuRuleProviders(selectorName) } : {}),
      'proxy-groups': useRuleSet
        ? [...buildInlineProxyGroups(orderedProxyNames), ...buildYouYuPolicyGroups({ proxyTarget: selectorName })]
        : buildInlineProxyGroups(orderedProxyNames),
      rules: useRuleSet
        ? dedupeRules([
            ...buildRulePrefix(),
            ...buildPriorityProxyRules(selectorName, true),
            ...buildYouYuRuleSetRules({ proxyTarget: selectorName, proxyFallbackDomains: aiFlowDomains })
          ])
        : buildManagedRules(selectorName)
    };

    return YAML.stringify(config);
  } catch {
    return null;
  }
}

export function isSubscriptionNoticeNodeName(name: string): boolean {
  return (
    isCarrierNoticeNodeName(name) ||
    noticeNodeKeywords.some((keyword) => name.includes(keyword)) ||
    noticeNodePatterns.some((pattern) => pattern.test(name))
  );
}

export function isReservedSelectableNodeName(name: string): boolean {
  return reservedSelectableNodeNames.has(name.trim());
}

export function isBlockedSelectableNodeName(name: string): boolean {
  return isSubscriptionNoticeNodeName(name) || isReservedSelectableNodeName(name);
}

function isCarrierNoticeNodeName(name: string): boolean {
  const normalized = name.trim().toLowerCase();
  if (!normalized) return false;
  if (carrierOnlyNodePatterns.some((pattern) => pattern.test(normalized))) return true;
  if (carrierTransitNoticePatterns.some((pattern) => pattern.test(normalized))) return true;

  const hasCarrier = carrierNodeKeywords.some((keyword) => normalized.includes(keyword.toLowerCase()));
  if (!hasCarrier) return false;
  const carrierKeywordCount = carrierNodeKeywords.filter((keyword) =>
    normalized.includes(keyword.toLowerCase())
  ).length;
  if (carrierKeywordCount >= 2 && carrierTransitHintPattern.test(normalized)) return true;

  return carrierNoticeHints.some((hint) => normalized.includes(hint.toLowerCase()));
}

function orderProxyNames(proxyNames: string[]): string[] {
  const preferred = proxyNames.find((name) => preferredDefaultNodeKeywords.every((keyword) => name.includes(keyword)));
  if (!preferred) {
    return proxyNames;
  }

  return [preferred, ...proxyNames.filter((name) => name !== preferred)];
}

export const strategyTargets: Record<Exclude<StrategyKey, 'manual'>, string> = {
  auto: '自动选择',
  fallback: '故障转移',
  'load-balance': '负载均衡',
  direct: 'DIRECT'
};

export const strategyLabels: Record<StrategyKey, string> = {
  manual: '手动',
  auto: '自动',
  fallback: '故障转移',
  'load-balance': '均衡',
  direct: '直连'
};

function buildProviderProxyGroups() {
  return [
    {
      name: selectorName,
      type: 'select',
      use: ['airport'],
      proxies: [strategyTargets.auto, strategyTargets.fallback, strategyTargets['load-balance'], strategyTargets.direct]
    },
    {
      name: strategyTargets.auto,
      type: 'url-test',
      use: ['airport'],
      url: secureHealthCheckUrl,
      'expected-status': healthCheckExpectedStatus,
      interval: nodeHealthCheckIntervalSeconds,
      tolerance: autoSelectToleranceMs,
      lazy: true
    },
    {
      name: strategyTargets.fallback,
      type: 'fallback',
      use: ['airport'],
      url: secureHealthCheckUrl,
      'expected-status': healthCheckExpectedStatus,
      interval: nodeHealthCheckIntervalSeconds,
      lazy: true
    },
    {
      name: strategyTargets['load-balance'],
      type: 'load-balance',
      strategy: 'consistent-hashing',
      use: ['airport'],
      url: secureHealthCheckUrl,
      'expected-status': healthCheckExpectedStatus,
      interval: nodeHealthCheckIntervalSeconds,
      lazy: true
    }
  ];
}

function buildInlineProxyGroups(orderedProxyNames: string[]) {
  return [
    {
      name: selectorName,
      type: 'select',
      proxies: [
        strategyTargets.auto,
        orderedProxyNames[0],
        strategyTargets.fallback,
        strategyTargets['load-balance'],
        strategyTargets.direct,
        ...orderedProxyNames.slice(1)
      ]
    },
    {
      name: strategyTargets.auto,
      type: 'url-test',
      proxies: orderedProxyNames,
      url: secureHealthCheckUrl,
      'expected-status': healthCheckExpectedStatus,
      interval: nodeHealthCheckIntervalSeconds,
      tolerance: autoSelectToleranceMs,
      lazy: true
    },
    {
      name: strategyTargets.fallback,
      type: 'fallback',
      proxies: orderedProxyNames,
      url: secureHealthCheckUrl,
      'expected-status': healthCheckExpectedStatus,
      interval: nodeHealthCheckIntervalSeconds,
      lazy: true
    },
    {
      name: strategyTargets['load-balance'],
      type: 'load-balance',
      proxies: orderedProxyNames,
      url: secureHealthCheckUrl,
      'expected-status': healthCheckExpectedStatus,
      interval: nodeHealthCheckIntervalSeconds,
      strategy: 'consistent-hashing',
      lazy: true
    }
  ];
}

function buildRuntimeOptions(input: MihomoConfigInput) {
  const options: Record<string, unknown> = {
    'mixed-port': input.mixedPort ?? 7890,
    'allow-lan': input.allowLan ?? false,
    mode: input.mode ?? 'rule',
    'log-level': 'warning',
    'external-controller': `127.0.0.1:${input.controllerPort ?? 9090}`,
    secret: input.secret,
    ipv6: false,
    'unified-delay': true,
    'tcp-concurrent': true,
    'disable-keep-alive': false,
    'keep-alive-idle': 30,
    'keep-alive-interval': 15,
    'find-process-mode': 'strict',
    'geodata-mode': false,
    'geo-auto-update': false,
    'geodata-loader': 'memconservative',
    'global-ua': 'Clash Verge/2.3.2',
    profile: {
      'store-selected': true,
      'store-fake-ip': true
    }
  };

  if (input.dnsEnhanced === true) {
    const proxyDnsDomains =
      input.ruleProfile === 'subscription'
        ? [...steamAccelerationDomains, ...codexDnsDomains]
        : [...steamAccelerationDomains, ...steamDownloadDomains, ...youYuServiceDnsDomains];
    options.dns = {
      enable: true,
      listen: `127.0.0.1:${input.dnsPort ?? 1053}`,
      ipv6: false,
      'cache-algorithm': 'arc',
      'prefer-h3': false,
      'enhanced-mode': 'fake-ip',
      'fake-ip-range': '198.18.0.1/16',
      'fake-ip-filter': [
        ...localDnsSuffixes.map((domain) => '+.' + domain),
        'localhost.ptlogin2.qq.com',
        'dns.msftncsi.com',
        'www.msftconnecttest.com',
        '*.msftconnecttest.com',
        '*.msftncsi.com',
        ...microsoftStoreFakeIpFilterDomains,
        ...gamingFakeIpFilterDomains
      ],
      'default-nameserver': ['223.5.5.5', '119.29.29.29'],
      nameserver: ['https://dns.alidns.com/dns-query', 'https://doh.pub/dns-query'],
      'nameserver-policy': Object.fromEntries(
        [...new Set(proxyDnsDomains)].map((domain) => [`+.${domain}`, [...stableProxyDnsResolvers]])
      ),
      'direct-nameserver': ['https://dns.alidns.com/dns-query', 'https://doh.pub/dns-query'],
      'proxy-server-nameserver': ['https://dns.alidns.com/dns-query', 'https://doh.pub/dns-query'],
      'direct-nameserver-follow-policy': false,
      'respect-rules': true
    };
  }

  if (input.snifferEnabled ?? true) {
    options.sniffer = {
      enable: true,
      'parse-pure-ip': true,
      'force-dns-mapping': true,
      sniff: {
        HTTP: {
          ports: ['80', '8080-8880'],
          'override-destination': true
        },
        TLS: {
          ports: ['443', '8443']
        },
        QUIC: {
          ports: ['443', '8443']
        }
      }
    };
  }

  if (input.tunEnabled) {
    options.tun = {
      enable: true,
      stack: 'mixed',
      'dns-hijack': ['any:53', 'tcp://any:53'],
      'auto-route': true,
      'auto-detect-interface': true,
      'strict-route': input.strictRouteEnabled ?? true
    };
  }

  return options;
}

function buildManagedRules(proxyTarget = selectorName) {
  return dedupeRules([
    ...buildRulePrefix(),
    ...buildChinaDirectRules(),
    ...buildPriorityProxyRules(proxyTarget),
    `MATCH,${proxyTarget}`
  ]);
}

function buildSubscriptionConfig(input: MihomoConfigInput): string | null {
  try {
    const parsed = YAML.parse(input.subscriptionConfigText ?? '');
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return null;
    }

    const config = parsed as Record<string, unknown>;
    const hasProxySource = Array.isArray(config.proxies) || isRecord(config['proxy-providers']);
    const hasRouting = Array.isArray(config.rules) || Array.isArray(config['proxy-groups']);
    if (!hasProxySource || !hasRouting) {
      return null;
    }

    const runtimeOptions = buildRuntimeOptions(input);
    const merged = pickSubscriptionClientConfig(config);
    Object.assign(merged, runtimeOptions);
    sanitizeDnsConfig(merged);
    sanitizeHealthCheckUrls(merged);
    sanitizeProviderResourceBounds(merged);
    if (input.manageSubscriptionProviders && isRecord(merged['proxy-providers'])) {
      for (const [name, provider] of Object.entries(merged['proxy-providers'])) {
        if (isRecord(provider) && String(provider.type).toLowerCase() === 'http' && typeof provider.url === 'string') {
          provider.path = subscriptionProviderPath(input.subscriptionUrl, name, provider.url);
          provider.interval = 0;
        }
      }
    }
    sanitizeSubscriptionNoticeNodes(merged);

    const ruleProfile = input.ruleProfile ?? 'ruleset';
    const proxyTarget = findPrimaryProxyTarget(merged) ?? findFirstUsableInlineProxyName(merged);
    if (!proxyTarget) {
      return null;
    }
    if (ruleProfile === 'ruleset') {
      const existingRuleProviders = isRecord(merged['rule-providers']) ? merged['rule-providers'] : {};
      merged['rule-providers'] = {
        ...existingRuleProviders,
        ...buildYouYuRuleProviders(proxyTarget)
      };
      merged['proxy-groups'] = mergeProxyGroupsByName(
        merged['proxy-groups'],
        buildYouYuPolicyGroups({
          proxyTarget,
          generatedBaseGroupRefs: pickExistingGroupRefs(merged['proxy-groups'])
        })
      );
      merged.rules = dedupeRules([
        ...buildRulePrefix(),
        ...buildPriorityProxyRules(proxyTarget, true),
        ...buildYouYuRuleSetRules({ proxyTarget, proxyFallbackDomains: aiFlowDomains })
      ]);
    } else {
      merged.rules = buildRulesForFullSubscription(merged.rules, proxyTarget);
    }

    return YAML.stringify(merged);
  } catch {
    return null;
  }
}

function sanitizeHealthCheckUrls(config: Record<string, unknown>) {
  const groups = config['proxy-groups'];
  if (Array.isArray(groups)) {
    for (const group of groups) {
      if (isRecord(group)) normalizeKnownHealthCheck(group);
    }
  }

  const providers = config['proxy-providers'];
  if (isRecord(providers)) {
    for (const provider of Object.values(providers)) {
      if (!isRecord(provider) || !isRecord(provider['health-check'])) continue;
      normalizeKnownHealthCheck(provider['health-check']);
    }
  }
}

function normalizeKnownHealthCheck(healthCheck: Record<string, unknown>) {
  if (healthCheck.url === insecureGoogleHealthCheckUrl) {
    healthCheck.url = secureHealthCheckUrl;
    healthCheck['expected-status'] = healthCheckExpectedStatus;
  } else if (healthCheck.url === insecureCloudflareHealthCheckUrl) {
    healthCheck.url = secureCloudflareHealthCheckUrl;
    healthCheck['expected-status'] = healthCheckExpectedStatus;
  }
}

function sanitizeProviderResourceBounds(config: Record<string, unknown>) {
  sanitizeProxyGroupResourceBounds(config['proxy-groups']);
  sanitizeHttpProviders(config['proxy-providers'], {
    sizeLimitBytes: proxyProviderSizeLimitBytes,
    refreshIntervalSeconds: proxyProviderRefreshIntervalSeconds,
    sanitizeHealthCheck: true
  });
  sanitizeHttpProviders(config['rule-providers'], {
    sizeLimitBytes: ruleProviderSizeLimitBytes,
    refreshIntervalSeconds: ruleProviderRefreshIntervalSeconds,
    sanitizeHealthCheck: false
  });
}

function sanitizeProxyGroupResourceBounds(groups: unknown) {
  if (!Array.isArray(groups)) {
    return;
  }

  for (const group of groups) {
    if (!isRecord(group) || typeof group.type !== 'string') {
      continue;
    }
    const type = group.type.trim().toLowerCase();
    const hasHealthCheckUrl = typeof group.url === 'string' && Boolean(group.url.trim());
    if (!healthCheckProxyGroupTypes.has(type) || !hasHealthCheckUrl) {
      continue;
    }

    group.interval = clampInteger(
      group.interval,
      providerHealthCheckIntervalMinSeconds,
      providerHealthCheckIntervalMaxSeconds,
      nodeHealthCheckIntervalSeconds
    );
    group.timeout = clampInteger(
      group.timeout,
      providerHealthCheckTimeoutMinMs,
      providerHealthCheckTimeoutMaxMs,
      providerHealthCheckTimeoutMs
    );
    group.lazy = true;
  }
}

function sanitizeHttpProviders(
  providers: unknown,
  options: {
    sizeLimitBytes: number;
    refreshIntervalSeconds: number;
    sanitizeHealthCheck: boolean;
  }
) {
  if (!isRecord(providers)) {
    return;
  }

  for (const provider of Object.values(providers)) {
    if (!isRecord(provider) || typeof provider.type !== 'string' || provider.type.trim().toLowerCase() !== 'http') {
      continue;
    }

    provider['size-limit'] = clampPositiveInteger(
      provider['size-limit'],
      options.sizeLimitBytes,
      options.sizeLimitBytes
    );
    provider.interval = clampInteger(
      provider.interval,
      providerRefreshIntervalMinSeconds,
      providerRefreshIntervalMaxSeconds,
      options.refreshIntervalSeconds
    );

    if (options.sanitizeHealthCheck && isRecord(provider['health-check'])) {
      const healthCheck = provider['health-check'];
      healthCheck.interval = clampInteger(
        healthCheck.interval,
        providerHealthCheckIntervalMinSeconds,
        providerHealthCheckIntervalMaxSeconds,
        nodeHealthCheckIntervalSeconds
      );
      healthCheck.timeout = clampInteger(
        healthCheck.timeout,
        providerHealthCheckTimeoutMinMs,
        providerHealthCheckTimeoutMaxMs,
        providerHealthCheckTimeoutMs
      );
      healthCheck.lazy = true;
    }
  }
}

function clampPositiveInteger(value: unknown, maximum: number, fallback: number): number {
  if (typeof value !== 'number' || !Number.isFinite(value) || value <= 0) {
    return fallback;
  }
  return Math.min(Math.max(Math.trunc(value), 1), maximum);
}

function clampInteger(value: unknown, minimum: number, maximum: number, fallback: number): number {
  if (typeof value !== 'number' || !Number.isFinite(value)) {
    return fallback;
  }
  return Math.min(Math.max(Math.trunc(value), minimum), maximum);
}

function pickSubscriptionClientConfig(config: Record<string, unknown>) {
  const picked: Record<string, unknown> = {};
  for (const key of subscriptionClientArrayKeys) {
    if (Object.hasOwn(config, key) && Array.isArray(config[key])) {
      picked[key] = config[key];
    }
  }
  for (const key of subscriptionClientRecordKeys) {
    if (Object.hasOwn(config, key) && isRecord(config[key])) {
      picked[key] = config[key];
    }
  }
  return picked;
}

function sanitizeSubscriptionNoticeNodes(config: Record<string, unknown>) {
  const proxies = config.proxies;
  if (!Array.isArray(proxies)) {
    return;
  }

  const blockedProxyNames = new Set<string>();
  const filteredProxies = proxies.filter((proxy) => {
    const name = isRecord(proxy) && typeof proxy.name === 'string' ? proxy.name : '';
    const isBlocked = Boolean(name) && isBlockedSelectableNodeName(name);
    if (isBlocked) {
      blockedProxyNames.add(name);
    }
    return Boolean(name) && !isBlocked;
  });
  config.proxies = filteredProxies;

  if (!Array.isArray(config['proxy-groups'])) {
    return;
  }

  const proxyNames = new Set(
    filteredProxies
      .map((proxy) => (isRecord(proxy) && typeof proxy.name === 'string' ? proxy.name : undefined))
      .filter((name): name is string => Boolean(name))
  );
  const groupNames = new Set(
    config['proxy-groups']
      .map((group) => (isRecord(group) && typeof group.name === 'string' ? group.name : undefined))
      .filter((name): name is string => Boolean(name))
  );

  for (const group of config['proxy-groups']) {
    if (!isRecord(group) || !Array.isArray(group.proxies)) {
      continue;
    }

    group.proxies = group.proxies.filter((name) => {
      if (typeof name !== 'string') return true;
      const reservedGroupReference = isReservedSelectableNodeName(name) && groupNames.has(name);
      return (
        reservedGroupReference ||
        (!blockedProxyNames.has(name) &&
          !isBlockedSelectableNodeName(name) &&
          (proxyNames.has(name) || groupNames.has(name) || builtInProxyNames.has(name)))
      );
    });
  }
}

function normalizeSubscriptionRules(rules: unknown[], proxyTarget: string): unknown[] {
  const buckets = splitSubscriptionRules(rules);
  return dedupeRules([
    ...buildRulePrefix(),
    ...buildChinaDirectRules(),
    ...buildPriorityProxyRules(proxyTarget),
    ...buckets.reject,
    ...buckets.direct,
    ...buckets.other,
    ...buckets.match
  ]);
}

function buildRulesForFullSubscription(rules: unknown, proxyTarget: string): unknown[] {
  if (!Array.isArray(rules) || rules.length === 0) {
    return buildManagedRules(proxyTarget);
  }

  return normalizeSubscriptionRules(rules, proxyTarget);
}

function sanitizeDnsConfig(config: Record<string, unknown>) {
  if (!isRecord(config.dns)) {
    return;
  }

  delete config.dns.fallback;
  delete config.dns['fallback-filter'];
  if (Array.isArray(config.dns['fake-ip-filter'])) {
    const fakeIpFilter = config.dns['fake-ip-filter'].filter((rule) => {
      return typeof rule !== 'string' || !rule.trim().toLowerCase().startsWith('geosite:');
    });
    if (fakeIpFilter.length > 0) {
      config.dns['fake-ip-filter'] = fakeIpFilter;
    } else {
      delete config.dns['fake-ip-filter'];
    }
  }
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object' && !Array.isArray(value);
}

function buildPriorityProxyRules(proxyTarget: string, smartRules = false): string[] {
  const downloadRules = smartRules
    ? steamDownloadDomains.map((domain) => 'DOMAIN-SUFFIX,' + domain + ',' + steamDownloadPolicy)
    : [];
  const steamDomains = smartRules
    ? steamAccelerationDomains.filter((domain) => !steamDownloadDomains.includes(domain))
    : steamAccelerationDomains;
  return [
    ...downloadRules,
    ...steamProcessNames.map((name) => 'PROCESS-NAME,' + name + ',' + proxyTarget),
    ...steamDomains.map((domain) => 'DOMAIN-SUFFIX,' + domain + ',' + proxyTarget),
    ...(smartRules
      ? []
      : [
          ...buildYouYuCriticalProxyRules(proxyTarget),
          ...aiFlowDomains.map((domain) => 'DOMAIN-SUFFIX,' + domain + ',' + proxyTarget)
        ])
  ];
}

function buildRulePrefix(): string[] {
  return dedupeStringRules([
    ...buildRemoteDesktopDirectRules(),
    ...buildDomesticAppDirectRules(),
    ...buildMicrosoftStoreDirectRules(),
    ...localDnsSuffixes.map((domain) => 'DOMAIN-SUFFIX,' + domain + ',DIRECT'),
    ...localIpv4Cidrs.map((cidr) => 'IP-CIDR,' + cidr + ',DIRECT,no-resolve'),
    ...localIpv6Cidrs.map((cidr) => 'IP-CIDR6,' + cidr + ',DIRECT,no-resolve')
  ]);
}

function buildRemoteDesktopDirectRules(): string[] {
  return remoteDesktopProcessNames.map((name) => `PROCESS-NAME,${name},DIRECT`);
}

function buildDomesticAppDirectRules(): string[] {
  return domesticDirectProcessNames.map((name) => `PROCESS-NAME,${name},DIRECT`);
}

function buildMicrosoftStoreDirectRules(): string[] {
  return [
    ...microsoftStoreDirectProcessNames.map((name) => `PROCESS-NAME,${name},DIRECT`),
    ...microsoftStoreDirectDomains.map((domain) => `DOMAIN-SUFFIX,${domain},DIRECT`)
  ];
}

function buildChinaDirectRules(): string[] {
  return chinaDirectDomains.map((domain) => 'DOMAIN-SUFFIX,' + domain + ',DIRECT');
}

function isPriorityProxyRule(normalizedRule: string): boolean {
  const parts = normalizedRule.split(',').map((part) => part.trim().toLowerCase());
  if (parts.length < 2) {
    return false;
  }

  const [type, domain] = parts;
  if (type === 'process-name') {
    return steamProcessNames.map((name) => name.toLowerCase()).includes(domain);
  }

  return (
    (type === 'domain' || type === 'domain-suffix') &&
    ([...aiFlowDomains, ...steamAccelerationDomains].includes(domain) || isYouYuCriticalProxyDomain(domain))
  );
}

function isManagedDirectRule(normalizedRule: string): boolean {
  const parts = normalizedRule.split(',').map((part) => part.trim().toLowerCase());
  if (parts.length < 3) return false;
  return (
    parts[0] === 'process-name' &&
    parts[2] === 'direct' &&
    remoteDesktopProcessNames.map((name) => name.toLowerCase()).includes(parts[1])
  );
}

function splitSubscriptionRules(rules: unknown[]): {
  reject: unknown[];
  direct: unknown[];
  other: unknown[];
  match: unknown[];
} {
  const reject: unknown[] = [];
  const direct: unknown[] = [];
  const other: unknown[] = [];
  const match: unknown[] = [];

  for (const rule of rules) {
    if (typeof rule !== 'string') {
      other.push(rule);
      continue;
    }

    const trimmedRule = rule.trim();
    const normalizedRule = trimmedRule.toUpperCase();
    if (
      normalizedRule.startsWith('GEOIP,') ||
      normalizedRule.startsWith('GEOSITE,') ||
      isPriorityProxyRule(normalizedRule) ||
      isManagedDirectRule(normalizedRule)
    ) {
      continue;
    }

    const target = getRuleTarget(normalizedRule);
    if (normalizedRule.startsWith('MATCH,')) {
      match.push(trimmedRule);
    } else if (target === 'REJECT' || target === 'REJECT-DROP') {
      reject.push(trimmedRule);
    } else if (target === 'DIRECT') {
      direct.push(trimmedRule);
    } else {
      other.push(trimmedRule);
    }
  }

  return { reject, direct, other, match };
}

function getRuleTarget(normalizedRule: string): string | undefined {
  const parts = normalizedRule
    .split(',')
    .map((part) => part.trim())
    .filter(Boolean);
  if (parts.length < 2) {
    return undefined;
  }
  if (parts[0] === 'MATCH') {
    return parts[1];
  }
  return parts[2];
}

function dedupeStringRules(rules: string[]): string[] {
  return dedupeRules(rules) as string[];
}

function dedupeRules<T>(rules: T[]): T[] {
  const seen = new Set<string>();
  return rules.filter((rule) => {
    if (typeof rule !== 'string') {
      return true;
    }

    const key = rule.trim().toLowerCase();
    if (!key || seen.has(key)) {
      return false;
    }

    seen.add(key);
    return true;
  });
}

function findPrimaryProxyTarget(config: Record<string, unknown>): string | null {
  const groups = config['proxy-groups'];
  if (!Array.isArray(groups)) {
    return null;
  }

  for (const group of groups) {
    if (!isRecord(group) || typeof group.name !== 'string' || !group.name.trim()) {
      continue;
    }

    const type = typeof group.type === 'string' ? group.type.trim().toLowerCase() : '';
    const hasProxySource =
      (Array.isArray(group.proxies) && group.proxies.length > 0) || (Array.isArray(group.use) && group.use.length > 0);
    if (hasProxySource && routableProxyGroupTypes.has(type)) {
      return group.name;
    }
  }

  return null;
}

function findFirstUsableInlineProxyName(config: Record<string, unknown>): string | null {
  const proxies = config.proxies;
  if (!Array.isArray(proxies)) {
    return null;
  }

  for (const proxy of proxies) {
    if (!isRecord(proxy) || typeof proxy.name !== 'string') {
      continue;
    }

    if (isDirectlyRoutableInlineProxyName(proxy.name)) {
      return proxy.name;
    }
  }

  return null;
}

function isDirectlyRoutableInlineProxyName(name: string): boolean {
  const normalizedName = name.trim();
  return Boolean(normalizedName) && normalizedName === name && !isBlockedSelectableNodeName(normalizedName);
}
