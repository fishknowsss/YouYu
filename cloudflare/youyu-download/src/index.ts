import { maxPatchSize, patchName, patchResponse } from '../../patch-response.mjs';

const GITHUB_RELEASES_BASE = 'https://github.com/fishknowsss/YouYu/releases/download';
const GITHUB_LATEST_BASE = 'https://github.com/fishknowsss/YouYu/releases/latest/download';
const GITHUB_RULESETS_BASE = 'https://raw.githubusercontent.com/blackmatrix7/ios_rule_script/master/rule/Clash';
const GITHUB_MRS_RULESETS_BASE = 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo';

const VERSIONED_ASSET_PATH =
  /^\/(v[1-9]\d*\.\d+\.\d+|mac-v1\.8\.21)\/(YouYu-[1-9]\d*\.\d+\.\d+-(?:x64\.exe|arm64\.dmg|arm64-update\.tar\.gz|Mihomo-v[\d.]+-source\.tar\.gz)|latest-(?:windows-x64|mac-arm64)\.json|SHA256SUMS\.txt)$/;
const LATEST_FEED_PATH = /^\/latest\/(latest-(?:windows-x64|mac-arm64)\.json)$/;
const RULESET_PATH = /^\/rulesets\/([A-Za-z][A-Za-z0-9-]*\.(?:yaml|mrs))$/;

export const RULESET_UPSTREAMS: Readonly<Record<string, string>> = Object.freeze({
  'Advertising.yaml': 'Advertising/Advertising_Classical.yaml',
  'Privacy.yaml': 'Privacy/Privacy_Classical.yaml',
  'OpenAI.yaml': 'OpenAI/OpenAI.yaml',
  'Claude.yaml': 'Claude/Claude.yaml',
  'Gemini.yaml': 'Gemini/Gemini.yaml',
  'Telegram.yaml': 'Telegram/Telegram.yaml',
  'Discord.yaml': 'Discord/Discord.yaml',
  'GitHub.yaml': 'GitHub/GitHub.yaml',
  'Google.yaml': 'Google/Google.yaml',
  'YouTube.yaml': 'YouTube/YouTube.yaml',
  'Netflix.yaml': 'Netflix/Netflix.yaml',
  'GlobalMedia.yaml': 'GlobalMedia/GlobalMedia_Classical.yaml',
  'Steam.yaml': 'Steam/Steam.yaml',
  'Apple.yaml': 'Apple/Apple_Classical.yaml',
  'Microsoft.yaml': 'Microsoft/Microsoft.yaml',
  'China.yaml': 'China/China_Classical_No_Resolve.yaml',
  'Proxy.yaml': 'Proxy/Proxy_Classical_No_Resolve.yaml'
});

export const RULESET_MRS_UPSTREAMS: Readonly<Record<string, string>> = Object.freeze({
  'Advertising.mrs': 'geosite/category-ads-all.mrs',
  'Media.mrs': 'geosite/category-porn.mrs',
  'AI-Global.mrs': 'geosite/category-ai-!cn.mrs',
  'OpenAI.mrs': 'geosite/openai.mrs',
  'Claude.mrs': 'geosite/anthropic.mrs',
  'Gemini.mrs': 'geosite/google-gemini.mrs',
  'Telegram.mrs': 'geosite/telegram.mrs',
  'Telegram-IP.mrs': 'geoip/telegram.mrs',
  'Discord.mrs': 'geosite/discord.mrs',
  'GitHub.mrs': 'geosite/github.mrs',
  'Google.mrs': 'geosite/google.mrs',
  'Google-IP.mrs': 'geoip/google.mrs',
  'YouTube.mrs': 'geosite/youtube.mrs',
  'Netflix.mrs': 'geosite/netflix.mrs',
  'Netflix-IP.mrs': 'geoip/netflix.mrs',
  'Steam.mrs': 'geosite/steam.mrs',
  'Apple.mrs': 'geosite/apple.mrs',
  'Microsoft.mrs': 'geosite/microsoft.mrs',
  'China.mrs': 'geosite/cn.mrs',
  'China-IP.mrs': 'geoip/cn.mrs',
  'Proxy.mrs': 'geosite/geolocation-!cn.mrs'
});

const CONTENT_TYPES: Record<string, string> = {
  '.exe': 'application/vnd.microsoft.portable-executable',
  '.dmg': 'application/x-apple-diskimage',
  '.gz': 'application/gzip',
  '.json': 'application/json; charset=utf-8',
  '.mrs': 'application/octet-stream',
  '.txt': 'text/plain; charset=utf-8',
  '.yaml': 'text/yaml; charset=utf-8'
};

export interface ReleaseAsset {
  upstreamUrl: string;
  filename: string;
  mutable: boolean;
}

export interface RulesetAsset {
  upstreamUrl: string;
  filename: string;
  subpath: string;
}

export function parseReleaseAssetPath(pathname: string): ReleaseAsset | null {
  const latest = pathname.match(LATEST_FEED_PATH);
  if (latest) {
    const [, filename] = latest;
    return {
      upstreamUrl: `${GITHUB_LATEST_BASE}/${filename}`,
      filename,
      mutable: true
    };
  }
  const match = pathname.match(VERSIONED_ASSET_PATH);
  if (!match) return null;
  const [, tag, filename] = match;
  return {
    upstreamUrl: `${GITHUB_RELEASES_BASE}/${tag}/${filename}`,
    filename,
    mutable: filename.endsWith('.json')
  };
}

export function parseRulesetPath(pathname: string): RulesetAsset | null {
  const match = pathname.match(RULESET_PATH);
  if (!match) return null;
  const [, filename] = match;
  if (filename.endsWith('.yaml')) {
    if (!Object.hasOwn(RULESET_UPSTREAMS, filename)) return null;
    const subpath = RULESET_UPSTREAMS[filename];
    return {
      upstreamUrl: `${GITHUB_RULESETS_BASE}/${subpath}`,
      filename,
      subpath
    };
  }
  if (!Object.hasOwn(RULESET_MRS_UPSTREAMS, filename)) return null;
  const subpath = RULESET_MRS_UPSTREAMS[filename];
  return {
    upstreamUrl: `${GITHUB_MRS_RULESETS_BASE}/${subpath}`,
    filename,
    subpath
  };
}

function extractRawPathAndQuery(rawUrl: string): { rawPath: string; hasQuery: boolean } | null {
  const schemeEnd = rawUrl.indexOf('://');
  if (schemeEnd < 0) return null;
  const pathStart = rawUrl.indexOf('/', schemeEnd + 3);
  const rest = pathStart < 0 ? '/' : rawUrl.slice(pathStart);
  const hashIdx = rest.indexOf('#');
  const withoutHash = hashIdx < 0 ? rest : rest.slice(0, hashIdx);
  const queryIdx = withoutHash.indexOf('?');
  if (queryIdx < 0) {
    return { rawPath: withoutHash, hasQuery: false };
  }
  return { rawPath: withoutHash.slice(0, queryIdx), hasQuery: true };
}

function contentTypeFor(filename: string): string {
  for (const [suffix, type] of Object.entries(CONTENT_TYPES)) {
    if (filename.endsWith(suffix)) return type;
  }
  return 'application/octet-stream';
}

function isDownloadBinary(filename: string): boolean {
  return filename.endsWith('.exe') || filename.endsWith('.dmg') || filename.endsWith('.tar.gz');
}

function buildResponseHeaders(asset: ReleaseAsset, source: Headers): Headers {
  const headers = new Headers();
  headers.set('Content-Type', contentTypeFor(asset.filename));
  headers.set(
    'Cache-Control',
    asset.mutable ? 'public, max-age=60, must-revalidate' : 'public, max-age=31536000, immutable'
  );
  headers.set('Accept-Ranges', 'bytes');
  headers.set('X-Content-Type-Options', 'nosniff');
  headers.set('X-YouYu-Origin', 'edge');
  if (isDownloadBinary(asset.filename)) {
    headers.set('Content-Disposition', `attachment; filename="${asset.filename}"`);
  }
  for (const name of ['content-length', 'content-range', 'etag', 'last-modified']) {
    const value = source.get(name);
    if (value) headers.set(name, value);
  }
  return headers;
}

function notFoundResponse(): Response {
  return new Response('Not Found', {
    status: 404,
    headers: {
      'Cache-Control': 'public, max-age=60',
      'X-Content-Type-Options': 'nosniff'
    }
  });
}

function upstreamErrorResponse(): Response {
  return new Response('Upstream Error', {
    status: 502,
    headers: {
      'Cache-Control': 'no-store',
      'X-Content-Type-Options': 'nosniff'
    }
  });
}

function buildRulesetHeaders(ruleset: RulesetAsset, source: Headers): Headers {
  const headers = new Headers();
  headers.set('Content-Type', contentTypeFor(ruleset.filename));
  headers.set('Cache-Control', 'public, max-age=3600, stale-while-revalidate=86400, stale-if-error=604800');
  headers.set('X-Content-Type-Options', 'nosniff');
  headers.set('X-YouYu-Origin', 'edge');
  for (const name of ['content-length', 'etag', 'last-modified']) {
    const value = source.get(name);
    if (value) headers.set(name, value);
  }
  return headers;
}

async function fetchRuleset(request: Request, ruleset: RulesetAsset): Promise<Response> {
  let upstream: Response;
  try {
    upstream = await fetch(ruleset.upstreamUrl, {
      method: request.method,
      headers: {
        'User-Agent': 'YouYu-Download-Edge/1.0',
        'Accept-Encoding': 'identity'
      },
      redirect: 'follow',
      cf: {
        cacheEverything: true,
        cacheTtlByStatus: {
          '200-299': 3600,
          '404': 60,
          '500-599': 0
        }
      }
    });
  } catch {
    return upstreamErrorResponse();
  }

  if (upstream.status === 404) {
    await upstream.body?.cancel();
    return notFoundResponse();
  }
  if (upstream.status !== 200) {
    await upstream.body?.cancel();
    return upstreamErrorResponse();
  }

  return new Response(request.method === 'HEAD' ? null : upstream.body, {
    status: 200,
    headers: buildRulesetHeaders(ruleset, upstream.headers)
  });
}

export interface PatchBindings {
  ASSETS: Fetcher;
  VERSION: WorkerVersionMetadata;
}

async function servePatch(request: Request, url: URL, env: PatchBindings): Promise<Response> {
  const headers = new Headers({
    'X-Content-Type-Options': 'nosniff',
    'X-YouYu-Origin': 'edge',
    'Cache-Control': 'no-store'
  });
  if (env?.VERSION) headers.set('X-YouYu-Version', env.VERSION.id);
  const problem = (status: number) => new Response(null, { status, headers });
  if (request.method !== 'GET' && request.method !== 'HEAD') {
    headers.set('Allow', 'GET, HEAD');
    return problem(405);
  }
  const patch = patchName(url.pathname);
  if (!patch || patch.length > maxPatchSize || request.url !== 'https://dl.fishknowsss.com' + url.pathname)
    return problem(404);
  if (!env?.ASSETS || !env.VERSION) return problem(503);
  // The binding contains only the signed patch files. Never send credentials,
  // ranges or conditional headers to it, or fall through to GitHub on a miss.
  let asset: Response;
  try {
    asset = await env.ASSETS.fetch(url.origin + url.pathname.slice('/updates'.length), {
      method: request.method,
      headers: { 'Accept-Encoding': 'identity' },
      redirect: 'manual'
    });
  } catch {
    return problem(502);
  }
  const etag = '"' + patch.sha256 + '"';
  headers.set('ETag', etag);
  const condition = request.headers.get('If-Range');
  return patchResponse(asset, patch.length, {
    head: request.method === 'HEAD',
    range: condition === null || condition === etag ? request.headers.get('Range') : null,
    headers
  });
}

// Workers Caching consumes Range before calling a cached entrypoint. Keep
// the patch policy outside it, with the original still cached by ASSETS.
export function routeDownload(request: Request, env: PatchBindings, cached: typeof downloadOrigin): Promise<Response> {
  const url = new URL(request.url);
  if (url.pathname.startsWith('/updates/') || url.pathname.endsWith('.yyd')) return servePatch(request, url, env);
  return cached.fetch(request);
}

export const downloadOrigin = {
  async fetch(request: Request): Promise<Response> {
    const url = new URL(request.url);
    if (request.method !== 'GET' && request.method !== 'HEAD') {
      return new Response('Method Not Allowed', {
        status: 405,
        headers: {
          Allow: 'GET, HEAD',
          'X-Content-Type-Options': 'nosniff'
        }
      });
    }

    if (url.pathname === '/' || url.pathname === '/health') {
      return new Response('ok\n', {
        status: 200,
        headers: {
          'Content-Type': 'text/plain; charset=utf-8',
          'Cache-Control': 'no-store',
          'X-Content-Type-Options': 'nosniff'
        }
      });
    }

    const raw = extractRawPathAndQuery(request.url);
    if (!raw || raw.hasQuery || url.search !== '' || raw.rawPath !== url.pathname) {
      return notFoundResponse();
    }

    if (raw.rawPath.startsWith('/rulesets/')) {
      const ruleset = parseRulesetPath(raw.rawPath);
      if (!ruleset) return notFoundResponse();
      return fetchRuleset(request, ruleset);
    }

    const asset = parseReleaseAssetPath(raw.rawPath);
    if (!asset) return notFoundResponse();

    const upstreamHeaders = new Headers({
      'User-Agent': 'YouYu-Download-Edge/1.0',
      'Accept-Encoding': 'identity'
    });
    const rangeHeader = request.headers.get('range');
    if (rangeHeader) upstreamHeaders.set('Range', rangeHeader);

    const bypassCache = asset.mutable && Boolean(rangeHeader);
    let upstream: Response;
    try {
      upstream = await fetch(asset.upstreamUrl, {
        method: request.method,
        headers: upstreamHeaders,
        redirect: 'follow',
        ...(bypassCache
          ? {}
          : {
              cf: {
                cacheEverything: true,
                cacheTtlByStatus: {
                  '200-299': asset.mutable ? 60 : 31536000,
                  '404': 60,
                  '500-599': 0
                }
              }
            })
      });
    } catch {
      return upstreamErrorResponse();
    }

    if (upstream.status === 404) {
      await upstream.body?.cancel();
      return notFoundResponse();
    }

    if (upstream.status === 416) {
      await upstream.body?.cancel();
      const rangeHeaders = new Headers({
        'Cache-Control': 'no-store',
        'X-Content-Type-Options': 'nosniff'
      });
      const contentRange = upstream.headers.get('content-range');
      if (contentRange) rangeHeaders.set('Content-Range', contentRange);
      return new Response('Range Not Satisfiable', { status: 416, headers: rangeHeaders });
    }

    if (upstream.status !== 200 && upstream.status !== 206) {
      await upstream.body?.cancel();
      return upstreamErrorResponse();
    }

    const headers = buildResponseHeaders(asset, upstream.headers);
    return new Response(request.method === 'HEAD' ? null : upstream.body, {
      status: upstream.status,
      headers
    });
  }
};
