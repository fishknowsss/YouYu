import { WorkerEntrypoint } from 'cloudflare:workers';
import { downloadOrigin, routeDownload, type PatchBindings } from './index';

export class CachedDownloads extends WorkerEntrypoint {
  fetch(request: Request) {
    return downloadOrigin.fetch(request);
  }
}

export default {
  fetch(request: Request, env: PatchBindings, ctx: { exports: { CachedDownloads: Fetcher } }) {
    return routeDownload(request, env, ctx.exports.CachedDownloads);
  }
};
