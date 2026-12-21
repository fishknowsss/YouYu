const GITHUB_RELEASES_BASE = 'https://github.com/fishknowsss/YouYu/releases/download';
const GITHUB_LATEST_BASE = 'https://github.com/fishknowsss/YouYu/releases/latest/download';

const VERSIONED_ASSET_PATH =
  /^\/(v[1-9]\d*\.\d+\.\d+|mac-v1\.8\.21)\/(YouYu-[1-9]\d*\.\d+\.\d+-(?:x64\.exe|arm64\.dmg|arm64-update\.tar\.gz|Mihomo-v[\d.]+-source\.tar\.gz)|latest-(?:windows-x64|mac-arm64)\.json|SHA256SUMS\.txt)$/;
const LATEST_FEED_PATH = /^\/latest\/(latest-(?:windows-x64|mac-arm64)\.json)$/;

const CONTENT_TYPES: Record<string, string> = {
  '.exe': 'application/vnd.microsoft.portable-executable',
  '.dmg': 'application/x-apple-diskimage',
  '.gz': 'application/gzip',
  '.json': 'application/json; charset=utf-8',
  '.txt': 'text/plain; charset=utf-8'
};

export interface ReleaseAsset {
  upstreamUrl: string;
  filename: string;
  mutable: boolean;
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
