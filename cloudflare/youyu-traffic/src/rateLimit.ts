import type { Env } from './env';
import { HttpError } from './http';

export function getClientIp(request: Request): string {
  return (
    request.headers.get('cf-connecting-ip')?.trim() ||
    request.headers.get('x-forwarded-for')?.split(',')[0]?.trim() ||
    'unknown'
  );
}

export async function assertNotRateLimited(
  env: Env,
  key: string,
  maxAttempts: number,
  _windowMs: number,
  now = Date.now()
): Promise<boolean> {
  const row = await env.DB.prepare('SELECT attempts, reset_at AS resetAt FROM rate_limits WHERE key = ?')
    .bind(key)
    .first<{ attempts: number; resetAt: number }>();
  if (!row || row.resetAt <= now) return false;
  if (row.attempts >= maxAttempts) throw new HttpError(429, 'too many attempts');
  return row.attempts > 0;
}

export async function recordRateLimitFailure(
  env: Env,
  key: string,
  maxAttempts: number,
  windowMs: number,
  now = Date.now()
): Promise<void> {
  const row = await env.DB.prepare(
    `INSERT INTO rate_limits (key, attempts, reset_at, updated_at)
     VALUES (?, 1, ?, ?)
     ON CONFLICT(key) DO UPDATE SET
       attempts = CASE WHEN rate_limits.reset_at > ? THEN MIN(rate_limits.attempts + 1, ?) ELSE 1 END,
       reset_at = CASE WHEN rate_limits.reset_at > ? THEN rate_limits.reset_at ELSE excluded.reset_at END,
       updated_at = excluded.updated_at
     RETURNING attempts`
  )
    .bind(key, now + windowMs, new Date(now).toISOString(), now, maxAttempts + 1, now)
    .first<{ attempts: number }>();
  if (!row || row.attempts > maxAttempts) throw new HttpError(429, 'too many attempts');
}

export async function clearRateLimit(env: Env, key: string): Promise<void> {
  await env.DB.prepare('DELETE FROM rate_limits WHERE key = ?').bind(key).run();
}
