import { activate } from './activate';
import { getAdminUserProfile, listUsers, updateAdminUserProfile } from './admin';
import { adminPage } from './adminPage';
import { ADMIN_SCRIPT } from './adminScript';
import { ADMIN_STYLES } from './adminStyles';
import {
  getAdminConfig,
  getAdminUserConfig,
  getClientConfig,
  resetAdminUserConfig,
  syncGlobalConfigToUsers,
  updateAdminConfig,
  updateAdminManagedConfigPermission,
  updateAdminUserConfig,
  updateClientConfig
} from './config';
import type { Env } from './env';
import { HttpError, json, optionsResponse, requireEmptyBody, staticAsset, withRequestId } from './http';
import { mergeAdminUser, previewAdminUserMerge } from './merge';
import {
  acknowledgeUserNotice,
  broadcastAdminUserNotices,
  getAdminUserNotice,
  resetAdminUserNotice,
  resetAdminUserNotices,
  updateAdminUserNotice
} from './notices';
import { cleanupExpiredData } from './retention';
import { createWorkerRouter } from './router';
import { requireAdmin } from './security';
import {
  getAdminTrafficLimit,
  getAdminTrafficTrend,
  getUserTraffic,
  listAnomalies,
  reportTraffic,
  updateAdminTrafficLimit
} from './traffic';
import {
  ADMIN_ANOMALIES_DEFAULT_PAGE_SIZE,
  ADMIN_TRAFFIC_DEFAULT_PAGE_SIZE,
  ADMIN_USERS_DEFAULT_PAGE_SIZE,
  parseAdminPagination
} from './validation';

export type { Env } from './env';
export type { RetentionCleanupResult } from './types';
export { cleanupExpiredData } from './retention';

const ADMIN_CSP =
  "default-src 'none'; style-src 'self'; style-src-attr 'unsafe-inline'; script-src 'self'; img-src data:; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'; object-src 'none'";

const workerRouter = createWorkerRouter<Env>(
  [
    { method: 'OPTIONS', handle: () => optionsResponse() },
    { method: 'POST', path: '/api/activate', handle: ({ request, env }) => activate(request, env) },
    { method: 'POST', path: '/api/traffic/report', handle: ({ request, env }) => reportTraffic(request, env) },
    {
      method: 'POST',
      path: '/api/notices/acknowledge',
      handle: ({ request, env }) => acknowledgeUserNotice(request, env)
    },
    { method: 'GET', path: '/api/config', handle: ({ request, env }) => getClientConfig(request, env) },
    { method: 'POST', path: '/api/config', handle: ({ request, env }) => updateClientConfig(request, env) },
    {
      method: 'GET',
      path: '/api/admin/users',
      async handle({ request, env, url }) {
        await requireAdmin(request, env);
        return listUsers(env, parseAdminPagination(url, ADMIN_USERS_DEFAULT_PAGE_SIZE));
      }
    },
    {
      method: 'GET',
      path: '/api/admin/config',
      async handle({ request, env }) {
        await requireAdmin(request, env);
        return getAdminConfig(env);
      }
    },
    {
      method: 'POST',
      path: '/api/admin/config',
      async handle({ request, env }) {
        await requireAdmin(request, env);
        return updateAdminConfig(request, env);
      }
    },
    {
      method: 'GET',
      path: '/api/admin/traffic-limit',
      async handle({ request, env }) {
        await requireAdmin(request, env);
        return getAdminTrafficLimit(env);
      }
    },
    {
      method: 'POST',
      path: '/api/admin/traffic-limit',
      async handle({ request, env }) {
        await requireAdmin(request, env);
        return updateAdminTrafficLimit(request, env);
      }
    },
    {
      method: 'GET',
      path: '/api/admin/traffic-trend',
      async handle({ request, env, url }) {
        await requireAdmin(request, env);
        return getAdminTrafficTrend(env, url.searchParams.get('range'));
      }
    },
    {
      method: 'POST',
      path: '/api/admin/config/sync-users',
      async handle({ request, env }) {
        await requireAdmin(request, env);
        await requireEmptyBody(request);
        return syncGlobalConfigToUsers(env);
      }
    },
    {
      method: 'POST',
      path: '/api/admin/maintenance',
      async handle({ request, env }) {
        await requireAdmin(request, env);
        await requireEmptyBody(request);
        return json({ ok: true, cleanup: await cleanupExpiredData(env) });
      }
    },
    {
      method: 'GET',
      path: '/admin/assets/app.css',
      handle: () => staticAsset(ADMIN_STYLES, 'text/css; charset=utf-8')
    },
    {
      method: 'GET',
      path: '/admin/assets/app.js',
      handle: () => staticAsset(ADMIN_SCRIPT, 'text/javascript; charset=utf-8')
    },
    {
      method: 'GET',
      path: /^\/(?:admin)?$/,
      handle: () =>
        new Response(adminPage(), {
          headers: {
            'cache-control': 'no-store, no-transform',
            'content-security-policy': ADMIN_CSP,
            'content-type': 'text/html; charset=utf-8',
            'cross-origin-resource-policy': 'same-origin',
            'referrer-policy': 'no-referrer',
            'x-content-type-options': 'nosniff'
          }
        })
    },
    {
      method: 'POST',
      path: '/api/admin/notices/broadcast',
      async handle({ request, env }) {
        await requireAdmin(request, env);
        return broadcastAdminUserNotices(request, env);
      }
    },
    {
      method: 'POST',
      path: '/api/admin/notices/reset',
      async handle({ request, env }) {
        await requireAdmin(request, env);
        return resetAdminUserNotices(request, env);
      }
    },
    {
      method: 'GET',
      path: /^\/api\/admin\/users\/([^/]+)\/traffic$/,
      async handle({ request, env, url, match }) {
        await requireAdmin(request, env);
        return getUserTraffic(env, match![1], parseAdminPagination(url, ADMIN_TRAFFIC_DEFAULT_PAGE_SIZE));
      }
    },
    {
      path: /^\/api\/admin\/users\/([^/]+)\/profile$/,
      async handle({ request, env, match }) {
        await requireAdmin(request, env);
        if (request.method === 'GET') return getAdminUserProfile(env, match![1]);
        if (request.method === 'POST') return updateAdminUserProfile(request, env, match![1]);
        throw new HttpError(404, 'not found');
      }
    },
    {
      path: /^\/api\/admin\/users\/([^/]+)\/notice$/,
      async handle({ request, env, match }) {
        await requireAdmin(request, env);
        if (request.method === 'GET') return getAdminUserNotice(env, match![1]);
        if (request.method === 'POST') return updateAdminUserNotice(request, env, match![1]);
        throw new HttpError(404, 'not found');
      }
    },
    {
      method: 'POST',
      path: /^\/api\/admin\/users\/([^/]+)\/notice\/reset$/,
      async handle({ request, env, match }) {
        await requireAdmin(request, env);
        await requireEmptyBody(request);
        return resetAdminUserNotice(env, match![1]);
      }
    },
    {
      method: 'GET',
      path: /^\/api\/admin\/users\/([^/]+)\/merge-preview$/,
      async handle({ request, env, match }) {
        await requireAdmin(request, env);
        return previewAdminUserMerge(request, env, match![1]);
      }
    },
    {
      method: 'POST',
      path: /^\/api\/admin\/users\/([^/]+)\/merge$/,
      async handle({ request, env, match }) {
        await requireAdmin(request, env);
        return mergeAdminUser(request, env, match![1]);
      }
    },
    {
      path: /^\/api\/admin\/users\/([^/]+)\/config$/,
      async handle({ request, env, match }) {
        await requireAdmin(request, env);
        if (request.method === 'GET') return getAdminUserConfig(env, match![1]);
        if (request.method === 'POST') return updateAdminUserConfig(request, env, match![1]);
        throw new HttpError(404, 'not found');
      }
    },
    {
      method: 'POST',
      path: /^\/api\/admin\/users\/([^/]+)\/config\/reset$/,
      async handle({ request, env, match }) {
        await requireAdmin(request, env);
        await requireEmptyBody(request);
        return resetAdminUserConfig(env, match![1]);
      }
    },
    {
      method: 'POST',
      path: /^\/api\/admin\/users\/([^/]+)\/config-permission$/,
      async handle({ request, env, match }) {
        await requireAdmin(request, env);
        return updateAdminManagedConfigPermission(request, env, match![1]);
      }
    },
    {
      method: 'GET',
      path: '/api/admin/anomalies',
      async handle({ request, env, url }) {
        await requireAdmin(request, env);
        return listAnomalies(env, parseAdminPagination(url, ADMIN_ANOMALIES_DEFAULT_PAGE_SIZE));
      }
    }
  ],
  () => {
    throw new HttpError(404, 'not found');
  }
);

export default {
  async fetch(request: Request, env: Env): Promise<Response> {
    const url = new URL(request.url);
    const requestId = crypto.randomUUID();
    const startedAt = Date.now();
    let response: Response;
    let errorCode: string | undefined;
    try {
      response = await workerRouter(request, env, url);
    } catch (error) {
      const message = error instanceof HttpError ? error.message : 'internal error';
      const status = error instanceof HttpError ? error.status : 500;
      const code = error instanceof HttpError ? error.code : 'INTERNAL_ERROR';
      errorCode = code;
      response = json({ error: message, code, requestId }, status);
    }
    const finalized = withRequestId(response, requestId);
    logRequestTelemetry(request, url, finalized.status, requestId, Date.now() - startedAt, errorCode);
    return finalized;
  },
  scheduled(controller: ScheduledController, env: Env, ctx: ExecutionContext): void {
    ctx.waitUntil(
      cleanupExpiredData(env, controller.scheduledTime)
        .then((result) => {
          if (!result.dedupCapacity.overBudget) return;
          console.warn({
            event: 'traffic_report_dedup_capacity_warning',
            scheduledTime: controller.scheduledTime,
            rowCount: result.dedupCapacity.rowCount,
            estimatedBytes: result.dedupCapacity.estimatedBytes,
            rowBudget: result.dedupCapacity.rowBudget,
            byteBudget: result.dedupCapacity.byteBudget
          });
        })
        .catch((error) => {
          console.error({
            event: 'retention_cleanup_error',
            scheduledTime: controller.scheduledTime,
            errorCode: 'D1_MAINTENANCE_FAILED'
          });
          throw error;
        })
    );
  }
};

function logRequestTelemetry(
  request: Request,
  url: URL,
  status: number,
  requestId: string,
  durationMs: number,
  errorCode?: string
): void {
  if (status < 500 && durationMs < 1000) return;
  const entry = {
    event: status >= 500 ? 'worker_request_error' : 'worker_request_slow',
    requestId,
    method: request.method,
    route: safeRouteLabel(url.pathname),
    status,
    durationMs,
    ...(errorCode ? { errorCode } : {})
  };
  if (status >= 500) console.error(entry);
  else console.warn(entry);
}

function safeRouteLabel(pathname: string): string {
  if (/^\/api\/admin\/users\/[^/]+\/profile$/.test(pathname)) return '/api/admin/users/:id/profile';
  if (/^\/api\/admin\/users\/[^/]+\/notice\/reset$/.test(pathname)) return '/api/admin/users/:id/notice/reset';
  if (/^\/api\/admin\/users\/[^/]+\/notice$/.test(pathname)) return '/api/admin/users/:id/notice';
  if (/^\/api\/admin\/users\/[^/]+\/merge-preview$/.test(pathname)) return '/api/admin/users/:id/merge-preview';
  if (/^\/api\/admin\/users\/[^/]+\/merge$/.test(pathname)) return '/api/admin/users/:id/merge';
  if (/^\/api\/admin\/users\/[^/]+\/config\/reset$/.test(pathname)) return '/api/admin/users/:id/config/reset';
  if (/^\/api\/admin\/users\/[^/]+\/config-permission$/.test(pathname)) {
    return '/api/admin/users/:id/config-permission';
  }
  if (/^\/api\/admin\/users\/[^/]+\/config$/.test(pathname)) return '/api/admin/users/:id/config';
  if (/^\/api\/admin\/users\/[^/]+\/traffic$/.test(pathname)) return '/api/admin/users/:id/traffic';
  const knownRoutes = new Set([
    '/',
    '/admin',
    '/admin/assets/app.css',
    '/admin/assets/app.js',
    '/api/activate',
    '/api/traffic/report',
    '/api/notices/acknowledge',
    '/api/config',
    '/api/admin/users',
    '/api/admin/config',
    '/api/admin/traffic-limit',
    '/api/admin/traffic-trend',
    '/api/admin/config/sync-users',
    '/api/admin/maintenance',
    '/api/admin/anomalies',
    '/api/admin/notices/broadcast',
    '/api/admin/notices/reset'
  ]);
  return knownRoutes.has(pathname) ? pathname : '/unmatched';
}
