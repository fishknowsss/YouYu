import { createWorkerAuth } from './auth';
import { findDeviceSeed, resolveCanonicalUserId } from './db';
import type { Env } from './env';
import { HttpError } from './http';
import { assertNotRateLimited, clearRateLimit, getClientIp, recordRateLimitFailure } from './rateLimit';

export const ADMIN_AUTH_FAILURE_LIMIT = 10;
export const ADMIN_AUTH_FAILURE_WINDOW_MS = 15 * 60 * 1000;
export const DEVICE_AUTH_FAILURE_LIMIT = 12;
export const DEVICE_AUTH_FAILURE_WINDOW_MS = 5 * 60 * 1000;
export const DEVICE_AUTH_IP_FAILURE_LIMIT = 60;

const workerAuth = createWorkerAuth<Env>({
  getAdminToken: (env) => env.ADMIN_TOKEN,
  getClientIp,
  assertNotRateLimited,
  recordRateLimitFailure,
  clearRateLimit,
  resolveCanonicalUserId,
  findDeviceSeed,
  createHttpError: (status, message) => new HttpError(status, message),
  getHttpErrorStatus: (error) => (error instanceof HttpError ? error.status : undefined),
  adminFailureLimit: ADMIN_AUTH_FAILURE_LIMIT,
  adminFailureWindowMs: ADMIN_AUTH_FAILURE_WINDOW_MS,
  deviceFailureLimit: DEVICE_AUTH_FAILURE_LIMIT,
  deviceFailureWindowMs: DEVICE_AUTH_FAILURE_WINDOW_MS,
  deviceIpFailureLimit: DEVICE_AUTH_IP_FAILURE_LIMIT,
  deviceIpFailureWindowMs: DEVICE_AUTH_FAILURE_WINDOW_MS
});

export function requireAdmin(request: Request, env: Env): Promise<void> {
  return workerAuth.requireAdmin(request, env);
}

export function verifyDeviceRequest(
  request: Request,
  env: Env,
  userId: string,
  deviceId: string,
  bodyText: string,
  requestId?: string
): Promise<string> {
  return workerAuth.verifyDeviceRequest(request, env, userId, deviceId, bodyText, requestId);
}
