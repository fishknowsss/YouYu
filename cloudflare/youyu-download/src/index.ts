export interface Env {
  RELEASES?: R2Bucket;
}

const GITHUB_RELEASES_BASE = 'https://github.com/fishknowsss/YouYu/releases/download';

const ALLOWED_ASSET_PATH =
  /^\/(v[1-9]\d*\.\d+\.\d+|mac-v1\.8\.21)\/(YouYu-[1-9]\d*\.\d+\.\d+-(?:x64\.exe|arm64\.dmg|arm64-update\.tar\.gz|Mihomo-v[\d.]+-source\.tar\.gz)|latest-(?:windows-x64|mac-arm64)\.json|SHA256SUMS\.txt)$/;

const CONTENT_TYPES: Record<string, string> = {
  '.exe': 'application/vnd.microsoft.portable-executable',
  '.dmg': 'application/x-apple-diskimage',
  '.gz': 'application/gzip',
  '.json': 'application/json; charset=utf-8',
  '.txt': 'text/plain; charset=utf-8'
};

export function parseReleaseAssetPath(pathname: string): { tag: string; filename: string; key: string } | null {
  const match = pathname.match(ALLOWED_ASSET_PATH);
  if (!match) return null;
  const [, tag, filename] = match;
  return { tag, filename, key: `${tag}/${filename}` };
}

function contentTypeFor(filename: string): string {
  for (const [suffix, type] of Object.entries(CONTENT_TYPES)) {
    if (filename.endsWith(suffix)) return type;
  }
  return 'application/octet-stream';
}

function isMutableMetadata(filename: string): boolean {
  return filename.endsWith('.json');
}

function isDownloadBinary(filename: string): boolean {
  return filename.endsWith('.exe') || filename.endsWith('.dmg') || filename.endsWith('.tar.gz');
}

function buildResponseHeaders(filename: string, source: Headers, origin: string): Headers {
  const headers = new Headers();
  headers.set('Content-Type', contentTypeFor(filename));
  headers.set(
    'Cache-Control',
    isMutableMetadata(filename) ? 'public, max-age=60, must-revalidate' : 'public, max-age=31536000, immutable'
  );
  headers.set('Accept-Ranges', 'bytes');
  headers.set('X-Content-Type-Options', 'nosniff');
  headers.set('X-YouYu-Origin', origin);
  if (isDownloadBinary(filename)) {
    headers.set('Content-Disposition', `attachment; filename="${filename}"`);
  }
  for (const name of ['content-length', 'content-range', 'etag', 'last-modified']) {
    const value = source.get(name);
    if (value) headers.set(name, value);
  }
  return headers;
}

async function serveFromR2(
  bucket: R2Bucket,
  key: string,
  filename: string,
  request: Request
): Promise<Response | null> {
  if (request.method === 'HEAD') {
    const head = await bucket.head(key);
    if (!head) return null;
    const headers = new Headers();
    headers.set('Content-Length', String(head.size));
    headers.set('ETag', head.httpEtag);
    return new Response(null, { status: 200, headers: buildResponseHeaders(filename, headers, 'r2') });
  }
  const rangeHeader = request.headers.get('range');
  const object = await bucket.get(key, rangeHeader ? { range: request.headers } : undefined);
  if (!object) return null;
  const headers = new Headers();
  headers.set('ETag', object.httpEtag);
  let status = 200;
  if (object.range && 'offset' in object.range && typeof object.range.offset === 'number') {
    const start = object.range.offset;
    const length = object.range.length ?? object.size - start;
    const end = start + length - 1;
    headers.set('Content-Range', `bytes ${start}-${end}/${object.size}`);
    headers.set('Content-Length', String(length));
    status = 206;
  } else {
    headers.set('Content-Length', String(object.size));
  }
  return new Response(object.body, { status, headers: buildResponseHeaders(filename, headers, 'r2') });
}

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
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

    if (env.RELEASES) {
      const r2Response = await serveFromR2(env.RELEASES, asset.key, asset.filename, request);
      if (r2Response) return r2Response;
    }

    const upstreamUrl = `${GITHUB_RELEASES_BASE}/${asset.tag}/${asset.filename}`;
    const upstreamHeaders = new Headers({
      'User-Agent': 'YouYu-Download-Edge/1.0',
      'Accept-Encoding': 'identity'
    });
    const rangeHeader = request.headers.get('range');
    if (rangeHeader) upstreamHeaders.set('Range', rangeHeader);

    const upstream = await fetch(upstreamUrl, {
      method: request.method,
      headers: upstreamHeaders,
      redirect: 'follow',
      cf: {
        cacheEverything: !rangeHeader,
        cacheTtlByStatus: {
          '200-299': isMutableMetadata(asset.filename) ? 60 : 31536000,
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

    const headers = buildResponseHeaders(asset.filename, upstream.headers, 'edge');
    return new Response(request.method === 'HEAD' ? null : upstream.body, {
      status: upstream.status,
      headers
    });
  }
};
