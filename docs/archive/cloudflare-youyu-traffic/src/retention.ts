import { getD1Changes } from './db';
import type { Env } from './env';
import type { RetentionCleanupResult, TrafficReportDedupCapacity } from './types';
import { normalizeBytes } from './validation';

const TRAFFIC_REPORT_RETENTION_DAYS = 90;
const RETENTION_DELETE_BATCH_SIZE = 500;
const RETENTION_MAX_REPORT_BATCHES = 20;
const TRAFFIC_REPORT_DEDUP_ROW_BUDGET = 5_000_000;
const TRAFFIC_REPORT_DEDUP_BYTE_BUDGET = 1024 * 1024 * 1024;
const TRAFFIC_REPORT_DEDUP_ESTIMATED_ROW_BYTES = 160;

export async function cleanupExpiredData(
  env: Env,
  now = Date.now(),
  maxReportBatches = RETENTION_MAX_REPORT_BATCHES
): Promise<RetentionCleanupResult> {
  const safeNow = Number.isFinite(now) && now > 0 ? now : Date.now();
  const safeMaxBatches = Math.max(1, Math.min(Math.floor(maxReportBatches), RETENTION_MAX_REPORT_BATCHES));
  const cutoff = new Date(safeNow - TRAFFIC_REPORT_RETENTION_DAYS * 24 * 60 * 60 * 1000).toISOString();

  const reports = await deleteInBatches(
    env,
    `DELETE FROM traffic_reports
     WHERE id IN (
       SELECT id FROM traffic_reports
       WHERE created_at < ?
       ORDER BY created_at
       LIMIT ?
     )`,
    cutoff,
    safeMaxBatches
  );

  const anomalies = await deleteInBatches(
    env,
    `DELETE FROM traffic_anomalies
     WHERE id IN (
       SELECT id FROM traffic_anomalies
       WHERE created_at < ?
       ORDER BY created_at
       LIMIT ?
     )`,
    cutoff,
    safeMaxBatches
  );

  const rateLimits = await deleteInBatches(
    env,
    `DELETE FROM rate_limits
     WHERE key IN (
       SELECT key FROM rate_limits
       WHERE reset_at <= ?
       ORDER BY reset_at
       LIMIT ?
     )`,
    safeNow,
    safeMaxBatches
  );

  const nowIso = new Date(safeNow).toISOString();
  const nonces = await deleteInBatches(
    env,
    `DELETE FROM device_request_nonces
     WHERE (device_id, request_id) IN (
       SELECT device_id, request_id FROM device_request_nonces
       WHERE expires_at <= ?
       ORDER BY expires_at
       LIMIT ?
     )`,
    nowIso,
    safeMaxBatches
  );

  const dedupCapacity = await getTrafficReportDedupCapacity(env);

  return {
    cutoff,
    deletedReportRows: reports.deletedRows,
    deletedAnomalyRows: anomalies.deletedRows,
    deletedRateLimitRows: rateLimits.deletedRows,
    deletedNonceRows: nonces.deletedRows,
    reportBatchLimitReached: reports.batchLimitReached,
    anomalyBatchLimitReached: anomalies.batchLimitReached,
    rateLimitBatchLimitReached: rateLimits.batchLimitReached,
    nonceBatchLimitReached: nonces.batchLimitReached,
    dedupCapacity
  };
}

async function deleteInBatches(
  env: Env,
  sql: string,
  threshold: string | number,
  maxBatches: number
): Promise<{ deletedRows: number; batchLimitReached: boolean }> {
  let deletedRows = 0;
  let completedBatches = 0;
  let lastBatchChanges = 0;

  for (let batch = 0; batch < maxBatches; batch += 1) {
    const result = await env.DB.prepare(sql).bind(threshold, RETENTION_DELETE_BATCH_SIZE).run();
    lastBatchChanges = getD1Changes(result);
    deletedRows += lastBatchChanges;
    completedBatches += 1;
    if (lastBatchChanges < RETENTION_DELETE_BATCH_SIZE) break;
  }

  return {
    deletedRows,
    batchLimitReached: completedBatches === maxBatches && lastBatchChanges === RETENTION_DELETE_BATCH_SIZE
  };
}

async function getTrafficReportDedupCapacity(env: Env): Promise<TrafficReportDedupCapacity> {
  const row = await env.DB.prepare(
    `SELECT
       COUNT(*) AS rowCount,
       MIN(traffic_date) AS oldestTrafficDate,
       MAX(traffic_date) AS newestTrafficDate
     FROM traffic_report_dedup`
  ).first<{
    rowCount?: number | null;
    oldestTrafficDate?: string | null;
    newestTrafficDate?: string | null;
  }>();
  const rowCount = normalizeBytes(row?.rowCount);
  const estimatedBytes = rowCount * TRAFFIC_REPORT_DEDUP_ESTIMATED_ROW_BYTES;
  return {
    rowCount,
    estimatedBytes,
    oldestTrafficDate: row?.oldestTrafficDate ?? null,
    newestTrafficDate: row?.newestTrafficDate ?? null,
    rowBudget: TRAFFIC_REPORT_DEDUP_ROW_BUDGET,
    byteBudget: TRAFFIC_REPORT_DEDUP_BYTE_BUDGET,
    overBudget: rowCount > TRAFFIC_REPORT_DEDUP_ROW_BUDGET || estimatedBytes > TRAFFIC_REPORT_DEDUP_BYTE_BUDGET
  };
}
