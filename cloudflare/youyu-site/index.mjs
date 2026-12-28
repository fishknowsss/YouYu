// The static asset binding can return 200 even for a byte range. Keep the
// immutable original cached and stream just the requested bytes to the client.
/**
 * @param {ReadableStream<Uint8Array>} body
 * @param {number} start
 * @param {number} end
 */
function sliceBody(body, start, end) {
  const reader = body.getReader();
  let offset = 0;
  return new ReadableStream({
    async pull(controller) {
      while (offset <= end) {
        const { value, done } = await reader.read();
        if (done) throw new Error('Incomplete update asset');
        const before = offset;
        offset += value.byteLength;
        if (offset <= start) continue;
        controller.enqueue(value.subarray(Math.max(0, start - before), end + 1 - before));
        if (offset > end) {
          controller.close();
          await reader.cancel();
        }
        return;
      }
    },
    cancel(reason) {
      return reader.cancel(reason);
    }
  });
}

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
  const assetName = /^\/updates\/[a-f0-9]{64}-([1-9]\d{0,7})\.yyd$/.exec(path);
  if (request.method !== 'GET' || !assetName || !range || request.headers.has('if-range')) return ASSETS.fetch(request);
  const asset = await ASSETS.fetch(request.url, { headers: { 'Accept-Encoding': 'identity' } });
  if (asset.status !== 200 || !asset.body) return asset;
  const length = Number(assetName[1]);
  if (
    (asset.headers.has('Content-Length') && Number(asset.headers.get('Content-Length')) !== length) ||
    length > 16 * 1024 * 1024 ||
    asset.headers.has('Content-Encoding')
  ) {
    await asset.body.cancel();
    return new Response(null, { status: 502 });
  }
  const start = Number(range[1]);
  const end = range[2] ? Math.min(Number(range[2]), length - 1) : length - 1;
  const headers = new Headers({
    'Content-Type': 'application/octet-stream',
    'X-Content-Type-Options': 'nosniff',
    'Accept-Ranges': 'bytes',
    'Cache-Control': 'no-store'
  });
  if (start >= length || start > end) {
    await asset.body.cancel();
    headers.set('Content-Range', 'bytes */' + length);
    return new Response(null, { status: 416, headers });
  }
  headers.set('Content-Range', `bytes ${start}-${end}/${length}`);
  return new Response(sliceBody(asset.body, start, end), { status: 206, headers });
}

export default site;
