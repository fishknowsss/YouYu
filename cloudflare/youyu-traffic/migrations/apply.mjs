import { spawnSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const migrationDirectory = dirname(fileURLToPath(import.meta.url));
const workerDirectory = resolve(migrationDirectory, '..');
const configPath = resolve(workerDirectory, 'wrangler.toml');
const databaseName = 'youyu_traffic';
const subscriptionTables = ['remote_config', 'user_remote_config'];

const CREATE_SCHEMA_MIGRATIONS_SQL = `CREATE TABLE IF NOT EXISTS schema_migrations (
  name TEXT PRIMARY KEY,
  applied_at TEXT NOT NULL
) WITHOUT ROWID`;

// D1 blocks PRAGMA table-valued calls on internal _cf_* tables with SQLITE_AUTH.
export const SCHEMA_SNAPSHOT_SQL = `SELECT
  'table_column' AS kind,
  m.name AS tableName,
  ti.name AS itemName,
  NULL AS secondaryName,
  ti.pk AS num1,
  ti.cid AS num2
FROM sqlite_master m
JOIN pragma_table_info(m.name) ti
WHERE m.type = 'table' AND substr(m.name, 1, 7) <> 'sqlite_' AND substr(m.name, 1, 4) <> '_cf_'
UNION ALL
SELECT
  'index_meta' AS kind,
  m.name AS tableName,
  il.name AS itemName,
  il.origin AS secondaryName,
  il."unique" AS num1,
  il.partial AS num2
FROM sqlite_master m
JOIN pragma_index_list(m.name) il
WHERE m.type = 'table' AND substr(m.name, 1, 7) <> 'sqlite_' AND substr(m.name, 1, 4) <> '_cf_'
UNION ALL
SELECT
  'index_column' AS kind,
  m.name AS tableName,
  il.name AS itemName,
  ii.name AS secondaryName,
  ii.seqno AS num1,
  NULL AS num2
FROM sqlite_master m
JOIN pragma_index_list(m.name) il
JOIN pragma_index_info(il.name) ii
WHERE m.type = 'table' AND substr(m.name, 1, 7) <> 'sqlite_' AND substr(m.name, 1, 4) <> '_cf_'`;

const repairableColumns = new Map([
  ['remote_config.subscription_url', 'TEXT'],
  ['user_remote_config.subscription_url', 'TEXT'],
  ['remote_config.preferred_region', 'TEXT'],
  ['remote_config.region_fallback', 'TEXT'],
  ['user_remote_config.preferred_region', 'TEXT'],
  ['user_remote_config.region_fallback', 'TEXT'],
  ['users.can_edit_managed_config', 'INTEGER NOT NULL DEFAULT 0 CHECK (can_edit_managed_config IN (0, 1))'],
  [
    'users.can_edit_managed_config_override',
    'INTEGER DEFAULT NULL CHECK (can_edit_managed_config_override IS NULL OR can_edit_managed_config_override IN (0, 1))'
  ],
  ['remote_config.can_edit_managed_config', 'INTEGER NOT NULL DEFAULT 1 CHECK (can_edit_managed_config IN (0, 1))'],
  ['users.merged_into_user_id', 'TEXT REFERENCES users(id)'],
  ['devices.device_key', 'TEXT'],
  ['admin_settings.traffic_expires_at', "TEXT NOT NULL DEFAULT '2026-09-11T00:25:00.000Z'"],
  ['admin_settings.traffic_period_started_at', "TEXT NOT NULL DEFAULT '2026-08-12T00:25:00.000Z'"]
]);

const migrationSpecs = [
  {
    name: '2026-07-03-add-remote-subscription-url.sql',
    repairableColumns: ['remote_config.subscription_url', 'user_remote_config.subscription_url'],
    requiredTables: ['remote_config', 'user_remote_config', 'traffic_anomalies'],
    requiredColumns: ['remote_config.subscription_url', 'user_remote_config.subscription_url'],
    requiredIndexes: ['idx_traffic_anomalies_user_created']
  },
  {
    name: '2026-07-08-security-and-idempotency.sql',
    repairableColumns: [],
    requiredTables: ['traffic_reports', 'rate_limits'],
    requiredColumns: [],
    requiredIndexes: ['idx_traffic_reports_user_created']
  },
  {
    name: '2026-07-11-retention-cleanup.sql',
    repairableColumns: [],
    requiredTables: [],
    requiredColumns: [],
    requiredIndexes: ['idx_traffic_reports_created_at', 'idx_rate_limits_reset_at']
  },
  {
    name: '2026-07-19-device-identity-and-user-merge.sql',
    repairableColumns: ['users.merged_into_user_id', 'devices.device_key'],
    requiredTables: ['user_merge_audit'],
    requiredColumns: ['users.merged_into_user_id', 'devices.device_key'],
    requiredIndexes: ['idx_devices_device_key', 'idx_users_merged_into']
  },
  {
    name: '2026-07-19-add-admin-traffic-limit.sql',
    repairableColumns: [],
    requiredTables: ['admin_settings'],
    requiredColumns: ['admin_settings.traffic_limit_bytes'],
    requiredIndexes: []
  },
  {
    name: '2026-07-20-add-traffic-expiry-and-trend-index.sql',
    repairableColumns: ['admin_settings.traffic_expires_at'],
    requiredTables: [],
    requiredColumns: ['admin_settings.traffic_expires_at'],
    requiredIndexes: ['idx_traffic_daily_date_user']
  },
  {
    name: '2026-08-01-persist-traffic-report-dedup.sql',
    repairableColumns: [],
    requiredTables: ['traffic_report_dedup'],
    requiredColumns: ['traffic_report_dedup.payload_hash', 'traffic_report_dedup.traffic_date'],
    requiredIndexes: []
  },
  {
    name: '2026-08-02-add-user-profiles-and-notices.sql',
    repairableColumns: [],
    requiredTables: ['user_name_aliases', 'user_profile_audit', 'user_notices', 'user_notice_acknowledgements'],
    requiredColumns: [],
    requiredIndexes: [
      'idx_user_name_aliases_user_id',
      'idx_user_profile_audit_user_renamed',
      'idx_user_notice_acknowledgements_device'
    ]
  },
  {
    name: '2026-08-02-add-user-notice-audit.sql',
    repairableColumns: [],
    requiredTables: ['user_notice_audit'],
    requiredColumns: [],
    requiredIndexes: ['idx_user_notice_audit_user_updated']
  },
  {
    name: '2026-08-10-add-node-region-policy.sql',
    repairableColumns: [
      'remote_config.preferred_region',
      'remote_config.region_fallback',
      'user_remote_config.preferred_region',
      'user_remote_config.region_fallback'
    ],
    requiredTables: [],
    requiredColumns: [
      'remote_config.preferred_region',
      'remote_config.region_fallback',
      'user_remote_config.preferred_region',
      'user_remote_config.region_fallback'
    ],
    requiredIndexes: []
  },
  {
    name: '2026-08-11-add-managed-config-permission.sql',
    repairableColumns: ['users.can_edit_managed_config'],
    requiredTables: [],
    requiredColumns: ['users.can_edit_managed_config'],
    requiredIndexes: []
  },
  {
    name: '2026-08-12-add-traffic-period-start.sql',
    repairableColumns: ['admin_settings.traffic_period_started_at'],
    requiredTables: [],
    requiredColumns: ['admin_settings.traffic_period_started_at'],
    requiredIndexes: []
  },
  {
    name: '2026-08-12-add-managed-config-default.sql',
    repairableColumns: ['remote_config.can_edit_managed_config', 'users.can_edit_managed_config_override'],
    requiredTables: [],
    requiredColumns: ['remote_config.can_edit_managed_config', 'users.can_edit_managed_config_override'],
    requiredIndexes: []
  },
  {
    name: '2026-08-21-add-admin-notice-batches.sql',
    repairableColumns: [],
    requiredTables: ['admin_notice_batches', 'admin_notice_batch_targets'],
    requiredColumns: [],
    requiredIndexes: ['idx_admin_notice_batch_targets_status']
  },
  {
    name: '2026-08-21-add-device-request-nonces.sql',
    repairableColumns: [],
    requiredTables: ['device_request_nonces'],
    requiredColumns: [],
    requiredIndexes: ['idx_device_request_nonces_expires_at']
  }
].map((spec) => ({
  ...spec,
  path: resolve(migrationDirectory, spec.name)
}));

const migrationFiles = migrationSpecs.map((spec) => spec.path);
const migrationSpecByName = new Map(migrationSpecs.map((spec) => [spec.name, spec]));

const requiredTableColumns = {
  users: [
    'id',
    'name',
    'normalized_name',
    'status',
    'can_edit_managed_config',
    'can_edit_managed_config_override',
    'created_at',
    'merged_into_user_id'
  ],
  devices: [
    'id',
    'user_id',
    'device_seed',
    'device_key',
    'device_name',
    'platform',
    'app_version',
    'first_seen_at',
    'last_seen_at'
  ],
  traffic_daily: ['user_id', 'device_id', 'date', 'upload_bytes', 'download_bytes', 'updated_at'],
  traffic_reports: ['id', 'user_id', 'device_id', 'upload_delta', 'download_delta', 'reported_at', 'created_at'],
  traffic_report_dedup: [
    'id',
    'payload_hash',
    'traffic_date',
    'anomaly',
    'legacy_device_id',
    'legacy_upload_delta',
    'legacy_download_delta',
    'legacy_reported_at'
  ],
  rate_limits: ['key', 'attempts', 'reset_at', 'updated_at'],
  remote_config: [
    'id',
    'version',
    'enabled',
    'can_edit_managed_config',
    'subscription_url',
    'rule_profile',
    'preferred_region',
    'region_fallback',
    'preferred_node',
    'preferred_strategy',
    'direct_rules',
    'proxy_rules',
    'anomaly_threshold_bytes',
    'updated_at'
  ],
  admin_settings: ['id', 'traffic_limit_bytes', 'traffic_period_started_at', 'traffic_expires_at', 'updated_at'],
  user_remote_config: [
    'user_id',
    'enabled',
    'subscription_url',
    'rule_profile',
    'preferred_region',
    'region_fallback',
    'preferred_node',
    'preferred_strategy',
    'direct_rules',
    'proxy_rules',
    'updated_at'
  ],
  traffic_anomalies: ['id', 'user_id', 'device_id', 'date', 'upload_delta', 'download_delta', 'reason', 'created_at'],
  user_merge_audit: [
    'id',
    'request_id',
    'source_user_id',
    'target_user_id',
    'source_name',
    'target_name',
    'config_resolution',
    'merged_at'
  ],
  user_name_aliases: ['normalized_name', 'user_id', 'created_at'],
  user_profile_audit: [
    'id',
    'request_id',
    'user_id',
    'old_name',
    'new_name',
    'old_normalized_name',
    'new_normalized_name',
    'renamed_at'
  ],
  user_notices: ['user_id', 'revision', 'enabled', 'message', 'tone', 'expires_at', 'updated_at'],
  user_notice_acknowledgements: ['user_id', 'revision', 'device_id', 'acknowledged_at'],
  user_notice_audit: [
    'id',
    'request_id',
    'user_id',
    'revision',
    'enabled',
    'message',
    'tone',
    'duration_minutes',
    'expires_at',
    'updated_at'
  ],
  admin_notice_batches: ['request_id', 'operation', 'payload_hash', 'target_count', 'created_at', 'updated_at'],
  admin_notice_batch_targets: ['request_id', 'user_id', 'status', 'error', 'result_json', 'updated_at'],
  device_request_nonces: [
    'device_id',
    'request_id',
    'operation',
    'request_hash',
    'claim_token',
    'created_at',
    'expires_at',
    'completed_at',
    'response_json'
  ]
};

const requiredIndexes = {
  idx_devices_user_id: { table: 'devices', columns: ['user_id'] },
  idx_devices_device_key: { table: 'devices', columns: ['device_key'], unique: true, partial: true },
  idx_users_merged_into: { table: 'users', columns: ['merged_into_user_id'] },
  idx_traffic_daily_user_date: { table: 'traffic_daily', columns: ['user_id', 'date'] },
  idx_traffic_daily_date_user: { table: 'traffic_daily', columns: ['date', 'user_id'] },
  idx_traffic_reports_user_created: { table: 'traffic_reports', columns: ['user_id', 'created_at'] },
  idx_traffic_reports_created_at: { table: 'traffic_reports', columns: ['created_at'] },
  idx_rate_limits_reset_at: { table: 'rate_limits', columns: ['reset_at'] },
  idx_traffic_anomalies_user_created: { table: 'traffic_anomalies', columns: ['user_id', 'created_at'] },
  idx_user_name_aliases_user_id: { table: 'user_name_aliases', columns: ['user_id'] },
  idx_user_profile_audit_user_renamed: { table: 'user_profile_audit', columns: ['user_id', 'renamed_at'] },
  idx_user_notice_acknowledgements_device: {
    table: 'user_notice_acknowledgements',
    columns: ['device_id', 'user_id', 'revision']
  },
  idx_user_notice_audit_user_updated: {
    table: 'user_notice_audit',
    columns: ['user_id', 'updated_at']
  },
  idx_admin_notice_batch_targets_status: {
    table: 'admin_notice_batch_targets',
    columns: ['request_id', 'status']
  },
  idx_device_request_nonces_expires_at: {
    table: 'device_request_nonces',
    columns: ['expires_at']
  }
};

const requiredPrimaryKeyColumns = {
  users: ['id'],
  devices: ['id'],
  traffic_daily: ['user_id', 'device_id', 'date'],
  traffic_reports: ['id'],
  traffic_report_dedup: ['id'],
  rate_limits: ['key'],
  remote_config: ['id'],
  admin_settings: ['id'],
  user_remote_config: ['user_id'],
  traffic_anomalies: ['id'],
  user_merge_audit: ['id'],
  user_name_aliases: ['normalized_name'],
  user_profile_audit: ['id'],
  user_notices: ['user_id'],
  user_notice_acknowledgements: ['user_id', 'revision', 'device_id'],
  user_notice_audit: ['id'],
  admin_notice_batches: ['request_id'],
  admin_notice_batch_targets: ['request_id', 'user_id'],
  device_request_nonces: ['device_id', 'request_id']
};

const requiredUniqueConstraintColumns = {
  users: [['normalized_name']],
  devices: [['device_seed']],
  user_merge_audit: [['request_id'], ['source_user_id']],
  user_profile_audit: [['request_id']],
  user_notice_audit: [['request_id']]
};

const baseTableNames = new Set(['users', 'devices', 'traffic_daily']);
const baseIndexNames = new Set(['idx_devices_user_id', 'idx_traffic_daily_user_date']);

export function parseMigrationArgs(args) {
  const knownFlags = new Set(['--local', '--remote', '--check', '--dry-run', '--apply']);
  const flags = [];
  let persistTo;

  for (let index = 0; index < args.length; index += 1) {
    const arg = args[index];
    if (arg === '--persist-to') {
      const value = args[index + 1];
      if (!value || value.startsWith('--')) throw new Error('missing value for --persist-to');
      persistTo = value;
      index += 1;
      continue;
    }
    if (!knownFlags.has(arg)) throw new Error(`unknown argument: ${arg}`);
    flags.push(arg);
  }

  const modes = [flags.includes('--local') ? 'local' : null, flags.includes('--remote') ? 'remote' : null].filter(
    Boolean
  );
  if (modes.length !== 1) throw new Error('choose exactly one explicit target: --local or --remote');

  const operations = [
    flags.includes('--check') ? 'check' : null,
    flags.includes('--dry-run') ? 'dry-run' : null,
    flags.includes('--apply') ? 'apply' : null
  ].filter(Boolean);
  if (operations.length !== 1) {
    throw new Error('choose exactly one explicit operation: --check, --dry-run, or --apply');
  }
  if (persistTo !== undefined && modes[0] !== 'local') {
    throw new Error('--persist-to is only supported with --local');
  }

  return persistTo !== undefined
    ? { mode: modes[0], operation: operations[0], persistTo }
    : { mode: modes[0], operation: operations[0] };
}

export async function planWorkerMigrations(runner) {
  const snapshot = await loadSchemaSnapshot(runner);
  const recordedMigrations = snapshot.hasSchemaMigrationsTable
    ? new Set(
        (await runner.querySql('SELECT name FROM schema_migrations ORDER BY name'))
          .map((row) => row.name)
          .filter((name) => typeof name === 'string')
      )
    : new Set();
  const validation = validateSchemaSnapshot(snapshot, requiredTableColumns, requiredIndexes);
  const columnsToAdd = validation.missingColumns.filter((column) => repairableColumns.has(column));
  const isBootstrap = !snapshot.hasSchemaMigrationsTable || recordedMigrations.size === 0;

  const appliedMigrations = [];
  const migrationsToAdopt = [];
  const migrationsToApply = [];
  for (const spec of migrationSpecs) {
    if (recordedMigrations.has(spec.name)) {
      appliedMigrations.push(spec.name);
    } else if (isBootstrap && isMigrationSatisfiedBySnapshot(spec, snapshot)) {
      migrationsToAdopt.push(spec.name);
    } else {
      migrationsToApply.push(spec.name);
    }
  }

  return {
    migrationFiles: [...migrationFiles],
    hasSchemaMigrationsTable: snapshot.hasSchemaMigrationsTable,
    appliedMigrations,
    migrationsToAdopt,
    migrationsToApply,
    ...validation,
    columnsToAdd,
    subscriptionColumnsToAdd: columnsToAdd.filter((column) =>
      subscriptionTables.some((table) => column === `${table}.subscription_url`)
    )
  };
}

export async function applyWorkerMigrations(runner, options = {}) {
  const onStep = options.onStep ?? (() => undefined);
  const snapshot = await loadSchemaSnapshot(runner);
  const recordedMigrations = snapshot.hasSchemaMigrationsTable
    ? new Set(
        (await runner.querySql('SELECT name FROM schema_migrations ORDER BY name'))
          .map((row) => row.name)
          .filter((name) => typeof name === 'string')
      )
    : new Set();
  const validation = validateSchemaSnapshot(snapshot, requiredTableColumns, requiredIndexes);
  const columnsToAdd = validation.missingColumns.filter((column) => repairableColumns.has(column));
  const isBootstrap = !snapshot.hasSchemaMigrationsTable || recordedMigrations.size === 0;

  const appliedMigrations = [];
  const migrationsToAdopt = [];
  const migrationsToApply = [];
  for (const spec of migrationSpecs) {
    if (recordedMigrations.has(spec.name)) {
      appliedMigrations.push(spec.name);
    } else if (isBootstrap && isMigrationSatisfiedBySnapshot(spec, snapshot)) {
      migrationsToAdopt.push(spec.name);
    } else {
      migrationsToApply.push(spec.name);
    }
  }

  const preflight = {
    migrationFiles: [...migrationFiles],
    hasSchemaMigrationsTable: snapshot.hasSchemaMigrationsTable,
    appliedMigrations,
    migrationsToAdopt,
    migrationsToApply,
    ...validation,
    columnsToAdd,
    subscriptionColumnsToAdd: columnsToAdd.filter((column) =>
      subscriptionTables.some((table) => column === `${table}.subscription_url`)
    )
  };
  assertMigrationPreflight(preflight);

  if (
    preflight.hasSchemaMigrationsTable &&
    migrationsToAdopt.length === 0 &&
    migrationsToApply.length === 0 &&
    !hasSchemaProblems(preflight)
  ) {
    return preflight;
  }

  const now = new Date().toISOString();
  if (!preflight.hasSchemaMigrationsTable || migrationsToAdopt.length > 0) {
    const bootstrapStatements = [];
    if (!preflight.hasSchemaMigrationsTable) {
      onStep('create schema_migrations');
      bootstrapStatements.push(CREATE_SCHEMA_MIGRATIONS_SQL);
    }
    if (migrationsToAdopt.length > 0) {
      for (const name of migrationsToAdopt) onStep(`adopt ${name}`);
      const values = migrationsToAdopt.map((name) => `(${quoteSqlString(name)}, ${quoteSqlString(now)})`).join(', ');
      bootstrapStatements.push(`INSERT OR IGNORE INTO schema_migrations (name, applied_at) VALUES ${values}`);
    }
    await runner.executeSql(`${bootstrapStatements.join(';\n')};`);
  }

  const tableColumns = new Map();
  for (const [tableName, info] of snapshot.tables.entries()) {
    tableColumns.set(tableName, new Set(info.columns));
  }

  for (const name of migrationsToApply) {
    const spec = migrationSpecByName.get(name);
    if (!spec) throw new Error(`unknown migration: ${name}`);

    for (const qualifiedColumn of spec.repairableColumns) {
      const [table, column] = qualifiedColumn.split('.');
      if (!tableColumns.has(table)) {
        const rows = await runner.querySql(`PRAGMA table_info(${quoteIdentifier(table)})`);
        const cols = rows.map((row) => row.name).filter((col) => typeof col === 'string');
        if (cols.length > 0) tableColumns.set(table, new Set(cols));
      }
      const existingColumns = tableColumns.get(table);
      if (existingColumns && !existingColumns.has(column)) {
        const statement = `ALTER TABLE ${quoteIdentifier(table)} ADD COLUMN ${quoteSqlIdentifier(column)} ${repairableColumns.get(qualifiedColumn)}`;
        onStep(`add ${qualifiedColumn}`);
        await runner.executeSql(statement);
        existingColumns.add(column);
      }
    }

    onStep(`execute ${spec.name}`);
    await runner.executeFile(spec.path);
    await runner.executeSql(
      `INSERT OR IGNORE INTO schema_migrations (name, applied_at) VALUES (${quoteSqlString(spec.name)}, ${quoteSqlString(new Date().toISOString())})`
    );
  }

  const finalValidation = await planWorkerMigrations(runner);
  if (hasSchemaProblems(finalValidation)) {
    throw new Error(`schema validation failed: ${formatMissingSchema(finalValidation)}`);
  }
  return finalValidation;
}

export function createWranglerRunner(mode, spawn = spawnSync, options = {}) {
  if (mode !== 'local' && mode !== 'remote') throw new Error('invalid Wrangler target');
  const wranglerBin = resolveWranglerBin();
  const persistArgs = options.persistTo ? ['--persist-to', options.persistTo] : [];

  const runWrangler = (operationArgs) => {
    const args = [
      wranglerBin,
      'd1',
      'execute',
      databaseName,
      '--config',
      configPath,
      `--${mode}`,
      ...persistArgs,
      '--yes',
      '--json',
      ...operationArgs
    ];
    let lastDetail = '';
    for (let attempt = 1; attempt <= 3; attempt += 1) {
      const result = spawn(process.execPath, args, {
        cwd: workerDirectory,
        encoding: 'utf8',
        windowsHide: true
      });
      if (result.error) throw result.error;
      if (result.status === 0) return result.stdout;
      lastDetail = [result.stderr, result.stdout].filter(Boolean).join('\n').trim();
      if (!isRetryableWranglerFailure(lastDetail) || attempt === 3) break;
    }
    throw new Error(`wrangler d1 execute failed${lastDetail ? `: ${lastDetail}` : ''}`);
  };

  return {
    async executeFile(path) {
      runWrangler(['--file', path]);
    },
    async executeSql(sql) {
      runWrangler(['--command', sql]);
    },
    async querySql(sql) {
      return parseWranglerRows(runWrangler(['--command', sql]));
    }
  };
}

function isRetryableWranglerFailure(detail) {
  return /Authentication error \[code: 10000\]|fetch failed|UV_HANDLE_CLOSING|ECONNRESET|ETIMEDOUT/i.test(detail);
}

export async function main(args = process.argv.slice(2)) {
  const { mode, operation, persistTo } = parseMigrationArgs(args);
  const runner = createWranglerRunner(mode, spawnSync, persistTo ? { persistTo } : {});

  if (operation === 'check') {
    const validation = await planWorkerMigrations(runner);
    assertBaseSchema(validation);
    if (hasSchemaProblems(validation)) {
      throw new Error(`schema check failed: ${formatMissingSchema(validation)}`);
    }
    console.log(`[check] ${mode} schema is current`);
    return;
  }

  if (operation === 'dry-run') {
    const plan = await planWorkerMigrations(runner);
    assertMigrationPreflight(plan);
    console.log(`[dry-run] target: ${mode}`);
    if (!plan.hasSchemaMigrationsTable) {
      console.log('- create schema_migrations');
    }
    for (const name of plan.migrationsToAdopt) {
      console.log(`- adopt ${name}`);
    }
    for (const table of plan.missingTables.filter((name) => subscriptionTables.includes(name))) {
      console.log(`- create ${table} with subscription_url`);
    }
    for (const column of plan.columnsToAdd) console.log(`- add ${column}`);
    for (const name of plan.migrationsToApply) console.log(`- execute ${name}`);
    if (plan.migrationsToApply.length === 0) {
      console.log('- skip all migrations (schema already current)');
    }
    console.log('- validate all required tables, columns, indexes, and key constraints');
    return;
  }

  console.log(`[apply] target: ${mode}`);
  await applyWorkerMigrations(runner, { onStep: (step) => console.log(`- ${step}`) });
  console.log('[apply] schema is current');
}

function resolveWranglerBin() {
  const require = createRequire(import.meta.url);
  const packagePath = require.resolve('wrangler/package.json');
  const packageJson = JSON.parse(readFileSync(packagePath, 'utf8'));
  const binPath = typeof packageJson.bin === 'string' ? packageJson.bin : packageJson.bin?.wrangler;
  if (typeof binPath !== 'string') throw new Error('cannot resolve Wrangler CLI');
  return resolve(dirname(packagePath), binPath);
}

function parseWranglerRows(stdout) {
  let payload;
  try {
    payload = JSON.parse(stdout);
  } catch {
    throw new Error('Wrangler returned invalid JSON');
  }
  const envelopes = Array.isArray(payload) ? payload : [payload];
  return envelopes.flatMap((entry) => (Array.isArray(entry?.results) ? entry.results : []));
}

async function loadSchemaSnapshot(runner) {
  const rows = await runner.querySql(SCHEMA_SNAPSHOT_SQL);
  const rawTableColumns = new Map();
  const rawIndexMeta = new Map();
  const rawIndexColumns = new Map();

  for (const row of rows) {
    if (row.kind === 'table_column' && typeof row.tableName === 'string' && typeof row.itemName === 'string') {
      let cols = rawTableColumns.get(row.tableName);
      if (!cols) {
        cols = [];
        rawTableColumns.set(row.tableName, cols);
      }
      cols.push({
        name: row.itemName,
        pk: Number(row.num1) || 0,
        cid: Number(row.num2) || 0
      });
    } else if (row.kind === 'index_meta' && typeof row.tableName === 'string' && typeof row.itemName === 'string') {
      rawIndexMeta.set(row.itemName, {
        tableName: row.tableName,
        unique: parseSqliteFlag(row.num1),
        partial: parseSqliteFlag(row.num2)
      });
    } else if (
      row.kind === 'index_column' &&
      typeof row.itemName === 'string' &&
      typeof row.secondaryName === 'string'
    ) {
      let cols = rawIndexColumns.get(row.itemName);
      if (!cols) {
        cols = [];
        rawIndexColumns.set(row.itemName, cols);
      }
      cols.push({
        name: row.secondaryName,
        seqno: Number(row.num1) || 0
      });
    }
  }

  const indexes = new Map();
  const tableUniqueConstraints = new Map();
  for (const [indexName, meta] of rawIndexMeta.entries()) {
    const cols = (rawIndexColumns.get(indexName) ?? [])
      .sort((left, right) => left.seqno - right.seqno)
      .map((entry) => entry.name);
    indexes.set(indexName, {
      tableName: meta.tableName,
      columns: cols,
      unique: meta.unique,
      partial: meta.partial
    });
    if (meta.unique === true && meta.partial === false && cols.length > 0) {
      let constraints = tableUniqueConstraints.get(meta.tableName);
      if (!constraints) {
        constraints = [];
        tableUniqueConstraints.set(meta.tableName, constraints);
      }
      constraints.push(cols);
    }
  }

  const tables = new Map();
  for (const [tableName, cols] of rawTableColumns.entries()) {
    const ordered = [...cols].sort((left, right) => left.cid - right.cid);
    const primaryKeyColumns = [...cols]
      .filter((col) => col.pk > 0)
      .sort((left, right) => left.pk - right.pk)
      .map((col) => col.name);
    tables.set(tableName, {
      columns: ordered.map((col) => col.name),
      primaryKeyColumns,
      uniqueConstraintColumns: tableUniqueConstraints.get(tableName) ?? []
    });
  }

  return {
    tables,
    indexes,
    hasSchemaMigrationsTable: tables.has('schema_migrations')
  };
}

function isMigrationSatisfiedBySnapshot(spec, snapshot) {
  for (const table of spec.requiredTables) {
    if (!snapshot.tables.has(table)) return false;
  }
  for (const qualifiedColumn of spec.requiredColumns) {
    const [table, column] = qualifiedColumn.split('.');
    const tableInfo = snapshot.tables.get(table);
    if (!tableInfo || !tableInfo.columns.includes(column)) return false;
  }
  for (const index of spec.requiredIndexes) {
    if (!snapshot.indexes.has(index)) return false;
  }
  return true;
}

function validateSchemaSnapshot(snapshot, tableColumns, indexes) {
  const missingTables = [];
  const missingColumns = [];
  const missingIndexes = [];
  const invalidIndexes = [];
  const invalidPrimaryKeys = [];
  const missingUniqueConstraints = [];

  for (const [table, expectedColumns] of Object.entries(tableColumns)) {
    const info = snapshot.tables.get(table);
    if (!info || info.columns.length === 0) {
      missingTables.push(table);
      continue;
    }
    for (const column of expectedColumns) {
      if (!info.columns.includes(column)) missingColumns.push(`${table}.${column}`);
    }

    const expectedPrimaryKey = requiredPrimaryKeyColumns[table];
    if (expectedPrimaryKey && !sameColumns(info.primaryKeyColumns, expectedPrimaryKey)) {
      invalidPrimaryKeys.push(
        `${table} primary key (${info.primaryKeyColumns.join(',')}) expected (${expectedPrimaryKey.join(',')})`
      );
    }

    const expectedUniqueConstraints = requiredUniqueConstraintColumns[table] ?? [];
    for (const expectedConstraint of expectedUniqueConstraints) {
      if (!info.uniqueConstraintColumns.some((actualConstraint) => sameColumns(actualConstraint, expectedConstraint))) {
        missingUniqueConstraints.push(`${table} missing unique (${expectedConstraint.join(',')})`);
      }
    }
  }

  for (const [index, expected] of Object.entries(indexes)) {
    const actual = snapshot.indexes.get(index);
    if (!actual) {
      missingIndexes.push(index);
      continue;
    }

    const problems = [];
    if (actual.tableName !== expected.table) problems.push(`table ${actual.tableName} expected ${expected.table}`);
    if (!sameColumns(actual.columns, expected.columns)) {
      problems.push(`columns (${actual.columns.join(',')}) expected (${expected.columns.join(',')})`);
    }
    if (actual.unique !== (expected.unique ?? false)) {
      problems.push(`unique ${String(actual.unique)} expected ${String(expected.unique ?? false)}`);
    }
    if (actual.partial !== (expected.partial ?? false)) {
      problems.push(`partial ${String(actual.partial)} expected ${String(expected.partial ?? false)}`);
    }
    if (problems.length > 0) {
      invalidIndexes.push(`${index}: ${problems.join('; ')}`);
    }
  }

  return {
    missingTables,
    missingColumns,
    missingIndexes,
    invalidIndexes,
    invalidPrimaryKeys,
    missingUniqueConstraints
  };
}

function quoteIdentifier(value) {
  if (!Object.hasOwn(requiredTableColumns, value) && !Object.hasOwn(requiredIndexes, value)) {
    throw new Error(`unsupported identifier: ${value}`);
  }
  return `"${value}"`;
}

function quoteSqlIdentifier(value) {
  if (typeof value !== 'string' || !value) throw new Error('unsupported empty identifier');
  return `"${value.replaceAll('"', '""')}"`;
}

function quoteSqlString(value) {
  if (typeof value !== 'string') throw new Error('unsupported SQL string');
  return `'${value.replaceAll("'", "''")}'`;
}

function parseSqliteFlag(value) {
  const numeric = Number(value);
  if (numeric === 0) return false;
  if (numeric === 1) return true;
  return null;
}

function formatMissingSchema(plan) {
  return [
    ...plan.missingTables.map((table) => `${table} table`),
    ...plan.missingColumns,
    ...plan.missingIndexes.map((index) => `${index} index`),
    ...plan.invalidIndexes,
    ...plan.invalidPrimaryKeys,
    ...plan.missingUniqueConstraints
  ].join(', ');
}

function assertMigrationPreflight(plan) {
  assertBaseSchema(plan);
  const unrepairableColumns = plan.missingColumns.filter((column) => !plan.columnsToAdd.includes(column));
  if (
    unrepairableColumns.length > 0 ||
    plan.invalidIndexes.length > 0 ||
    plan.invalidPrimaryKeys.length > 0 ||
    plan.missingUniqueConstraints.length > 0
  ) {
    throw new Error(
      `schema drift cannot be repaired by these migrations: ${[
        ...unrepairableColumns,
        ...plan.invalidIndexes,
        ...plan.invalidPrimaryKeys,
        ...plan.missingUniqueConstraints
      ].join(', ')}`
    );
  }
}

function assertBaseSchema(plan) {
  const baseProblems = {
    missingTables: plan.missingTables.filter((table) => baseTableNames.has(table)),
    missingColumns: plan.missingColumns.filter(
      (column) => baseTableNames.has(column.split('.')[0]) && !plan.columnsToAdd.includes(column)
    ),
    missingIndexes: plan.missingIndexes.filter((index) => baseIndexNames.has(index)),
    invalidIndexes: plan.invalidIndexes.filter((index) => baseIndexNames.has(index.split(':')[0])),
    invalidPrimaryKeys: plan.invalidPrimaryKeys.filter((constraint) => baseTableNames.has(constraint.split(' ')[0])),
    missingUniqueConstraints: plan.missingUniqueConstraints.filter((constraint) =>
      baseTableNames.has(constraint.split(' ')[0])
    )
  };
  if (hasSchemaProblems(baseProblems)) {
    throw new Error(
      `base schema is incomplete: ${formatMissingSchema(baseProblems)}; initialize the database with schema.sql (or repair these base objects) before running migrations`
    );
  }
}

function hasSchemaProblems(plan) {
  return (
    plan.missingTables.length > 0 ||
    plan.missingColumns.length > 0 ||
    plan.missingIndexes.length > 0 ||
    plan.invalidIndexes.length > 0 ||
    plan.invalidPrimaryKeys.length > 0 ||
    plan.missingUniqueConstraints.length > 0
  );
}

function sameColumns(actual, expected) {
  return actual.join('\u0000') === expected.join('\u0000');
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  main().catch((error) => {
    console.error(error instanceof Error ? error.message : String(error));
    process.exitCode = 1;
  });
}
