import { patchName, patchResponse } from '../patch-response.mjs';

/** @satisfies {ExportedHandler<{ ASSETS: Fetcher, VERSION?: WorkerVersionMetadata }>} */
const site = {
  async fetch(request, { ASSETS, VERSION }) {
    const result = await serve(request, ASSETS);
    if (!VERSION || !new URL(request.url).pathname.startsWith('/updates/')) return result;
    const headers = new Headers(result.headers);
    headers.set('X-YouYu-Version', VERSION.id);
    if (result.status >= 400) headers.set('Cache-Control', 'no-store');
    return new Response(result.body, { status: result.status, statusText: result.statusText, headers });
  }
};

/** @param {Request} request @param {Fetcher} ASSETS */
async function serve(request, ASSETS) {
  const path = new URL(request.url).pathname;
  const range = /^bytes=(\d+)-(\d*)$/.exec(request.headers.get('range') ?? '');
  // Assets may omit Content-Length. The signed name carries the exact size.
  const patch = patchName(path);
  if (request.method !== 'GET' || !patch || !range || request.headers.has('if-range')) return ASSETS.fetch(request);
  const asset = await ASSETS.fetch(request.url, { headers: { 'Accept-Encoding': 'identity' } });
  if (asset.status !== 200 || !asset.body) return asset;
  return patchResponse(asset, patch.length, { range: range[0] });
}

export default site;
