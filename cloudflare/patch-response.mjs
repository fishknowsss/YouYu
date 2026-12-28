export const maxPatchSize = 16 * 1024 * 1024;

/** @param {string} path */
export function patchName(path) {
  const match = /^\/updates\/([a-f0-9]{64})-([1-9]\d{0,7})\.yyd$/.exec(path);
  if (!match) return null;
  return { sha256: match[1], length: Number(match[2]) };
}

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

/**
 * @param {Response} asset
 * @param {number} length
 * @param {{range?: string | null, headers?: Headers, head?: boolean}} options
 */
export async function patchResponse(asset, length, { range = null, headers = new Headers(), head = false } = {}) {
  headers.set('Content-Type', 'application/octet-stream');
  headers.set('X-Content-Type-Options', 'nosniff');
  headers.set('Accept-Ranges', 'bytes');
  headers.set('Cache-Control', 'no-store');
  if (
    length > maxPatchSize ||
    asset.status !== 200 ||
    (asset.headers.has('Content-Length') && Number(asset.headers.get('Content-Length')) !== length) ||
    asset.headers.has('Content-Encoding')
  ) {
    await asset.body?.cancel();
    return new Response(null, { status: asset.status === 404 ? 404 : 502, headers });
  }
  if (head) await asset.body?.cancel();
  else if (!asset.body) return new Response(null, { status: 502, headers });
  else if (range !== null) return partialPatch(asset.body, length, range, headers);
  headers.set('Cache-Control', 'public, max-age=31536000, immutable');
  headers.set('Content-Length', String(length));
  return new Response(head ? null : asset.body, { headers });
}

/**
 * @param {ReadableStream<Uint8Array>} body
 * @param {number} length
 * @param {string} range
 * @param {Headers} headers
 */
async function partialPatch(body, length, range, headers) {
  const span = /^bytes=(\d*)-(\d*)$/i.exec(range);
  const start = span?.[1] ? Number(span[1]) : Math.max(0, length - Number(span?.[2] ?? 0));
  const end = span?.[1] && span[2] ? Math.min(Number(span[2]), length - 1) : length - 1;
  if (start >= length || start > end) {
    await body.cancel();
    headers.set('Content-Range', `bytes */${length}`);
    return new Response(null, { status: 416, headers });
  }
  headers.set('Content-Range', `bytes ${start}-${end}/${length}`);
  headers.set('Content-Length', String(end - start + 1));
  return new Response(sliceBody(body, start, end), { status: 206, headers });
}
