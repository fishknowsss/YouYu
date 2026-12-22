import type { Env } from './env';
import { HttpError } from './http';

export function getD1Changes(result: unknown): number {
  const changes = (result as { meta?: { changes?: unknown } } | null)?.meta?.changes;
  return typeof changes === 'number' && Number.isFinite(changes) && changes > 0 ? Math.floor(changes) : 0;
}

export function isUniqueConstraintError(error: unknown): boolean {
  const message = error instanceof Error ? error.message : String(error);
  return /unique|constraint/i.test(message);
}

export function chunkItems<T>(items: readonly T[], chunkSize: number): T[][] {
  const chunks: T[][] = [];
  for (let index = 0; index < items.length; index += chunkSize) {
    chunks.push(items.slice(index, index + chunkSize));
  }
  return chunks;
}

export async function requireKnownUser(env: Env, userId: string): Promise<void> {
  const user = await env.DB.prepare(
    "SELECT id FROM users WHERE id = ? AND status = 'active' AND merged_into_user_id IS NULL"
  )
    .bind(userId)
    .first<{ id: string }>();
  if (!user) throw new HttpError(404, 'unknown user');
}

export async function resolveCanonicalUserId(env: Env, requestedUserId: string): Promise<string> {
  let userId = requestedUserId;
  const visited = new Set<string>();
  for (let depth = 0; depth < 8; depth += 1) {
    if (!userId || visited.has(userId)) throw new HttpError(409, 'invalid user merge');
    visited.add(userId);
    const user = await env.DB.prepare(
      'SELECT id, status, merged_into_user_id AS mergedIntoUserId FROM users WHERE id = ?'
    )
      .bind(userId)
      .first<{ id: string; status: string; mergedIntoUserId: string | null }>();
    if (!user) throw new HttpError(403, 'unknown device');
    if (!user.mergedIntoUserId) {
      if (user.status !== 'active') throw new HttpError(403, 'unknown device');
      return user.id;
    }
    userId = user.mergedIntoUserId;
  }
  throw new HttpError(409, 'invalid user merge');
}

export async function findDeviceSeed(env: Env, deviceId: string, canonicalUserId: string): Promise<string | undefined> {
  const device = await env.DB.prepare('SELECT id, device_seed AS deviceSeed FROM devices WHERE id = ? AND user_id = ?')
    .bind(deviceId, canonicalUserId)
    .first<{ id: string; deviceSeed: string }>();
  return device?.deviceSeed;
}
