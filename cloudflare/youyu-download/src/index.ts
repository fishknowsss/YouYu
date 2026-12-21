const GITHUB_RELEASES_BASE = 'https://github.com/fishknowsss/YouYu/releases/download';
const GITHUB_LATEST_BASE = 'https://github.com/fishknowsss/YouYu/releases/latest/download';
const GITHUB_RULESETS_BASE = 'https://raw.githubusercontent.com/blackmatrix7/ios_rule_script/master/rule/Clash';

const VERSIONED_ASSET_PATH =
  /^\/(v[1-9]\d*\.\d+\.\d+|mac-v1\.8\.21)\/(YouYu-[1-9]\d*\.\d+\.\d+-(?:x64\.exe|arm64\.dmg|arm64-update\.tar\.gz|Mihomo-v[\d.]+-source\.tar\.gz)|latest-(?:windows-x64|mac-arm64)\.json|SHA256SUMS\.txt)$/;
const LATEST_FEED_PATH = /^\/latest\/(latest-(?:windows-x64|mac-arm64)\.json)$/;
const RULESET_PATH = /^\/rulesets\/([A-Za-z]+\.yaml)$/;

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

const CONTENT_TYPES: Record<string, string> = {
  '.exe': 'application/vnd.microsoft.portable-executable',
  '.dmg': 'application/x-apple-diskimage',
  '.gz': 'application/gzip',
  '.json': 'application/json; charset=utf-8',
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
  if (!Object.hasOwn(RULESET_UPSTREAMS, filename)) return null;
  const subpath = RULESET_UPSTREAMS[filename];
  return {
    upstreamUrl: `${GITHUB_RULESETS_BASE}/${subpath}`,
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

function buildRulesetHeaders(source: Headers): Headers {
  const headers = new Headers();
  headers.set('Content-Type', 'text/yaml; charset=utf-8');
  headers.set('Cache-Control', 'public, max-age=3600');
  headers.set('X-Content-Type-Options', 'nosniff');
  headers.set('X-YouYu-Origin', 'edge');
  for (const name of ['content-length', 'etag', 'last-modified']) {
    const value = source.get(name);
    if (value) headers.set(name, value);
  }
  return headers;
}

async function fetchRuleset(request: Request, ruleset: RulesetAsset): Promise<Response> {
  const upstream = await fetch(ruleset.upstreamUrl, {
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
        '404': 60
      }
    }
  });

  if (upstream.status !== 200) {
    await upstream.body?.cancel();
    return new Response(upstream.status === 404 ? 'Not Found' : 'Upstream Error', {
      status: upstream.status === 404 ? 404 : 502,
      headers: { 'Cache-Control': upstream.status === 404 ? 'public, max-age=60' : 'public, max-age=30' }
    });
  }

  return new Response(request.method === 'HEAD' ? null : upstream.body, {
    status: 200,
    headers: buildRulesetHeaders(upstream.headers)
  });
}

export default {
  async fetch(request: Request): Promise<Response> {
    if (request.method !== 'GET' && request.method !== 'HEAD') {
      return new Response('Method Not Allowed', { status: 405, headers: { Allow: 'GET, HEAD' } });
    }

    const url = new URL(request.url);
    if (url.pathname === '/' || url.pathname === '/health') {
      return new Response('ok\n', {
        status: 200,
        headers: { 'Content-Type': 'text/plain; charset=utf-8', 'Cache-Control': 'no-store' }
      });
    }

    const raw = extractRawPathAndQuery(request.url);
    if (url.pathname.startsWith('/rulesets/') || raw?.rawPath.startsWith('/rulesets/')) {
      if (!raw || raw.hasQuery || url.search !== '' || raw.rawPath !== url.pathname) {
        return new Response('Not Found', { status: 404, headers: { 'Cache-Control': 'public, max-age=60' } });
      }
      const ruleset = parseRulesetPath(raw.rawPath);
      if (!ruleset) {
        return new Response('Not Found', { status: 404, headers: { 'Cache-Control': 'public, max-age=60' } });
      }
      return fetchRuleset(request, ruleset);
    }

    const asset = parseReleaseAssetPath(url.pathname);
    if (!asset) {
      return new Response('Not Found', { status: 404, headers: { 'Cache-Control': 'public, max-age=60' } });
    }

    const upstreamHeaders = new Headers({
      'User-Agent': 'YouYu-Download-Edge/1.0',
      'Accept-Encoding': 'identity'
    });
    const rangeHeader = request.headers.get('range');
    if (rangeHeader) upstreamHeaders.set('Range', rangeHeader);

    const upstream = await fetch(asset.upstreamUrl, {
      method: request.method,
      headers: upstreamHeaders,
      redirect: 'follow',
      cf: {
        cacheEverything: !rangeHeader,
        cacheTtlByStatus: {
          '200-299': asset.mutable ? 60 : 31536000,
          '404': 60
        }
      }
    });

    if (upstream.status !== 200 && upstream.status !== 206) {
      await upstream.body?.cancel();
      return new Response(upstream.status === 404 ? 'Not Found' : 'Upstream Error', {
        status: upstream.status === 404 ? 404 : 502,
        headers: { 'Cache-Control': 'public, max-age=30' }
      });
    }

    const headers = buildResponseHeaders(asset, upstream.headers);
    return new Response(request.method === 'HEAD' ? null : upstream.body, {
      status: upstream.status,
      headers
    });
  }
};
