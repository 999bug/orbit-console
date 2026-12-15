import { localInputToMicros } from './format.ts';
import type {
  Job,
  KuduColumnDef,
  KuduCompareBatchResult,
  KuduCompareResult,
  KuduCreateTableRequest,
  KuduHashPartition,
  KuduJobProgress,
  KuduRangeBound,
  KuduTableSummary,
  KuduTestActions,
  KuduTestScheduleActions,
  Worker,
} from '@/types';

export const KUDU_TYPES = [
  'INT8', 'INT16', 'INT32', 'INT64', 'STRING', 'VARCHAR', 'BOOL', 'FLOAT', 'DOUBLE',
  'BINARY', 'DECIMAL', 'DATE', 'UNIXTIME_MICROS',
];

export const KUDU_ENCODINGS = [
  'UNKNOWN', 'AUTO_ENCODING', 'PLAIN_ENCODING', 'PREFIX_ENCODING', 'GROUP_VARINT', 'RLE',
  'DICT_ENCODING', 'BIT_SHUFFLE',
];

export const KUDU_COMPRESSIONS = [
  'UNKNOWN', 'DEFAULT_COMPRESSION', 'NO_COMPRESSION', 'SNAPPY', 'LZ4', 'ZLIB',
];

export const KUDU_TEST_COLUMN_TYPES = ['STRING', 'INT32', 'INT64', 'DOUBLE', 'BOOL'];

export const KUDU_OPERATIONS = {
  truncate: 'kudu.table.truncate',
  tablesDrop: 'kudu.tables.drop',
  dropDb: 'kudu.db.drop',
  dropPrefix: 'kudu.table.drop_prefix',
  dropSuffix: 'kudu.table.drop_suffix',
  replicas: 'kudu.table.replicas',
  testRun: 'kudu.test.run',
  autoCreateTables: 'kudu.tables.autocreate',
  compareRun: 'kudu.compare.run',
} as const;

export interface KuduCreateColumnDraft {
  name: string;
  type: string;
  key: boolean;
  nullable: boolean;
  precision?: number | null;
  scale?: number | null;
  length?: number | null;
  encoding?: string | null;
  compression?: string | null;
  blockSizeBytes?: number | null;
  defaultValue?: string;
  comment?: string;
}

export interface KuduCreateTableDraft {
  name: string;
  numReplicas: number;
  owner?: string;
  comment?: string;
  columns: KuduCreateColumnDraft[];
  hashPartitions: KuduHashPartition[];
  rangePartitionColumns: string[];
  rangePartitions: Array<{ lower: Record<string, string>; upper: Record<string, string> }>;
}

export function isKuduWorker(worker: Worker): boolean {
  return worker.status.toLowerCase() === 'online' && worker.capabilities.some((capability) => {
    const value = capability.toLowerCase();
    return value === 'kudu' || value.startsWith('kudu.');
  });
}

export function stripImpalaPrefix(table: string): string {
  return table.toLowerCase().startsWith('impala::') ? table.slice('impala::'.length) : table;
}

export function tableDb(table: string): string {
  const normalized = stripImpalaPrefix(table);
  const index = normalized.indexOf('.');
  return index > 0 ? normalized.slice(0, index) : 'default';
}

export function tableShortName(table: string): string {
  const normalized = stripImpalaPrefix(table);
  const index = normalized.lastIndexOf('.');
  return index >= 0 && index < normalized.length - 1 ? normalized.slice(index + 1) : normalized;
}

export function isSystemTable(table: string): boolean {
  const db = tableDb(table).toLowerCase();
  return db === 'sys' || db === 'kudu';
}

export function isSystemTableSummary(table: KuduTableSummary): boolean {
  return table.systemTable === true || isSystemTable(table.name);
}

export function matchesTablePrefix(prefix: string, table: string): boolean {
  const value = prefix.trim().toLowerCase();
  if (!value) return false;
  return table.toLowerCase().startsWith(value) || stripImpalaPrefix(table).toLowerCase().startsWith(value);
}

export function matchesTableSuffix(suffix: string, table: string): boolean {
  const value = suffix.trim().toLowerCase();
  return Boolean(value) && table.toLowerCase().endsWith(value);
}

export function previewTablePattern(
  tables: KuduTableSummary[],
  mode: 'prefix' | 'suffix',
  pattern: string,
): { count: number; tables: string[]; systemSkipped: number } {
  const matches = mode === 'prefix' ? matchesTablePrefix : matchesTableSuffix;
  const names = tables.map((table) => table.name).filter((name) => matches(pattern, name));
  const selected = names.filter((name) => !isSystemTable(name)).sort((a, b) => a.localeCompare(b));
  return {
    count: selected.length,
    tables: selected,
    systemSkipped: names.length - selected.length,
  };
}

export function tablesInDb(tables: KuduTableSummary[], db: string): KuduTableSummary[] {
  const normalized = db.trim().toLowerCase();
  return tables.filter((table) => !isSystemTableSummary(table) && tableDb(table.name).toLowerCase() === normalized);
}

export function createIdempotencyKey(prefix = 'kudu'): string {
  const random = typeof crypto !== 'undefined' && 'randomUUID' in crypto
    ? crypto.randomUUID()
    : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`;
  return `${prefix}-${random}`;
}

function compactBound(
  bound: Record<string, string>,
  columns: KuduColumnDef[],
): Record<string, unknown> | null {
  const result: Record<string, unknown> = {};
  for (const column of columns) {
    const raw = bound[column.name]?.trim();
    if (!raw) continue;
    if (column.type === 'UNIXTIME_MICROS') {
      const micros = localInputToMicros(raw);
      if (micros === null) throw new Error(`列 ${column.name} 的 Range 边界时间格式不正确`);
      result[column.name] = micros;
    } else {
      result[column.name] = raw;
    }
  }
  return Object.keys(result).length ? result : null;
}

export function planCreateTable(draft: KuduCreateTableDraft): KuduCreateTableRequest {
  const ordered = [
    ...draft.columns.filter((column) => column.key),
    ...draft.columns.filter((column) => !column.key),
  ];
  const columns: KuduColumnDef[] = ordered.map((column) => ({
    name: column.name.trim(),
    type: column.type,
    key: column.key,
    nullable: column.key ? false : column.nullable,
    precision: column.type === 'DECIMAL' ? column.precision ?? null : null,
    scale: column.type === 'DECIMAL' ? column.scale ?? null : null,
    length: column.type === 'VARCHAR' ? column.length ?? null : null,
    encoding: column.encoding || null,
    compression: column.compression || null,
    blockSizeBytes: column.blockSizeBytes ?? null,
    defaultValue: column.defaultValue?.trim() || null,
    comment: column.comment?.trim() || null,
  }));
  const rangePartitions: KuduRangeBound[] = draft.rangePartitionColumns.length
    ? draft.rangePartitions.map((range) => ({
      lower: compactBound(range.lower, columns),
      upper: compactBound(range.upper, columns),
    }))
    : [];
  return {
    name: draft.name.trim(),
    numReplicas: draft.numReplicas,
    owner: draft.owner?.trim() || undefined,
    comment: draft.comment?.trim() || undefined,
    columns,
    hashPartitions: draft.hashPartitions
      .filter((partition) => partition.columns.length > 0)
      .map((partition) => ({ ...partition, columns: [...partition.columns] })),
    rangePartitionColumns: [...draft.rangePartitionColumns],
    rangePartitions,
  };
}

function ddlString(value: string): string {
  return `'${value.replace(/'/g, "''")}'`;
}

function columnTypeSql(column: KuduColumnDef): string {
  if (column.type === 'DECIMAL') return `DECIMAL(${column.precision ?? '?'}, ${column.scale ?? 0})`;
  if (column.type === 'VARCHAR') return `VARCHAR(${column.length ?? '?'})`;
  return column.type;
}

export function createTableDdl(request: KuduCreateTableRequest): string {
  const columns = request.columns.map((column) => {
    const attributes = [
      column.key ? 'PRIMARY KEY' : '',
      !column.key && !column.nullable ? 'NOT NULL' : '',
      column.defaultValue !== null && column.defaultValue !== undefined ? `DEFAULT ${ddlString(column.defaultValue)}` : '',
      column.encoding ? `ENCODING ${column.encoding}` : '',
      column.compression ? `COMPRESSION ${column.compression}` : '',
      column.blockSizeBytes ? `BLOCKSIZE ${column.blockSizeBytes}` : '',
      column.comment ? `COMMENT ${ddlString(column.comment)}` : '',
    ].filter(Boolean);
    return `  ${column.name} ${columnTypeSql(column)}${attributes.length ? ` ${attributes.join(' ')}` : ''}`;
  });
  const lines = [`CREATE TABLE ${request.name} (`, ...columns.map((column) => `${column},`), ')'];
  lines[lines.length - 2] = lines[lines.length - 2].replace(/,$/, '');
  lines.push(`REPLICAS ${request.numReplicas}`);
  for (const partition of request.hashPartitions ?? []) {
    lines.push(`HASH (${partition.columns.join(', ')}) PARTITIONS ${partition.buckets} SEED ${partition.seed ?? 0}`);
  }
  if (request.rangePartitionColumns?.length) {
    lines.push(`RANGE (${request.rangePartitionColumns.join(', ')})`);
    for (const [index, bound] of (request.rangePartitions ?? []).entries()) {
      lines.push(`  PARTITION ${index + 1}: LOWER ${JSON.stringify(bound.lower)} UPPER ${JSON.stringify(bound.upper)}`);
    }
  }
  if (request.owner) lines.push(`OWNER ${ddlString(request.owner)}`);
  if (request.comment) lines.push(`COMMENT ${ddlString(request.comment)}`);
  return lines.join('\n');
}

export function jobState(job: Job): string {
  return (job.state ?? job.status).toLowerCase();
}

export function isActiveJob(job: Job): boolean {
  return !['success', 'succeeded', 'completed', 'failed', 'error', 'timeout', 'cancelled', 'canceled'].includes(jobState(job));
}

export function isKuduJob(job: Job): boolean {
  return job.operation?.startsWith('kudu.') || ['TRUNCATE', 'DROP_DB', 'DROP_PREFIX', 'DROP_SUFFIX', 'TEST_ACTIONS'].includes(job.type ?? '');
}

export function jobProgress(job: Job): KuduJobProgress {
  const result = job.result && typeof job.result === 'object' && !Array.isArray(job.result)
    ? job.result as Record<string, unknown>
    : undefined;
  const nested = result?.progress && typeof result.progress === 'object' && !Array.isArray(result.progress)
    ? result.progress as Record<string, unknown>
    : undefined;
  const numberFrom = (value: unknown) => typeof value === 'number' && Number.isFinite(value) ? value : undefined;
  return {
    processed: job.processed ?? job.progress?.processed ?? numberFrom(result?.processed) ?? numberFrom(nested?.processed),
    deleted: job.deleted ?? job.progress?.deleted ?? numberFrom(result?.deleted) ?? numberFrom(nested?.deleted),
    failed: job.failed ?? job.progress?.failed ?? numberFrom(result?.failed) ?? numberFrom(nested?.failed),
    totalEstimate: job.totalEstimate ?? job.progress?.totalEstimate ?? job.progress?.total_estimate ?? numberFrom(result?.totalEstimate) ?? numberFrom(result?.total_estimate) ?? numberFrom(nested?.totalEstimate) ?? numberFrom(nested?.total_estimate),
    elapsedMs: job.elapsedMs ?? job.progress?.elapsedMs ?? numberFrom(result?.elapsedMs) ?? numberFrom(result?.elapsed_ms),
    ratePerSec: job.ratePerSec ?? job.progress?.ratePerSec ?? numberFrom(result?.ratePerSec) ?? numberFrom(result?.rate_per_sec),
    message: job.message ?? job.progress?.message ?? (typeof result?.message === 'string' ? result.message : undefined) ?? (typeof nested?.message === 'string' ? nested.message : undefined),
  };
}

export function jobProgressUnit(job: Job): '行' | '表' | '动作' | '项' {
  const kind = (job.type ?? job.operation).toUpperCase();
  if (kind.includes('TRUNCATE')) return '行';
  if (kind.includes('DROP')) return '表';
  if (kind.includes('TEST')) return '动作';
  if (kind.includes('COMPARE')) return '行';
  return '项';
}

export function operationLabel(operation: string): string {
  const labels: Record<string, string> = {
    'kudu.table.truncate': '清空表',
    'kudu.tables.drop': '批量删表',
    'kudu.db.drop': '删除库',
    'kudu.table.drop_prefix': '按前缀删表',
    'kudu.table.drop_suffix': '按后缀删表',
    'kudu.table.replicas': '修改副本数',
    'kudu.test.run': '测试动作',
    'kudu.tables.autocreate': '自动建表',
    'kudu.compare.run': '表比对',
    'kudu.tables.list': '加载表清单',
    'kudu.table.describe': '读取表结构',
    'kudu.table.query': '查询表数据',
    'kudu.table.create': '创建表',
    'kudu.table.drop': '删除表',
    'kudu.table.rename': '重命名表',
    'kudu.table.columns.add': '添加列',
    'kudu.table.columns.drop': '删除列',
    'kudu.rows.mutate': '行变更',
  };
  return labels[operation] ?? operation;
}

function objectRecord(value: unknown): Record<string, unknown> | undefined {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Record<string, unknown> : undefined;
}

function compareNumber(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isFinite(value) ? value : undefined;
}

function compareText(value: unknown): string | undefined {
  return typeof value === 'string' ? value : undefined;
}

/** Worker compare responses use snake_case; the UI keeps a normalized view model. */
export function normalizeCompareResult(value: unknown): KuduCompareResult {
  const root = objectRecord(value);
  const wrapped = objectRecord(root?.data) ?? objectRecord(root?.result);
  const record = wrapped && ('consistent' in wrapped || Array.isArray(wrapped.items)) ? wrapped : root;
  if (!record) throw new Error('比对结果格式无效');
  if (Array.isArray(record.items)) {
    const items = record.items.map((value) => {
      const item = objectRecord(value) ?? {};
      return {
        leftTable: compareText(item.left_table) ?? compareText(item.leftTable),
        rightTable: compareText(item.right_table) ?? compareText(item.rightTable),
        state: compareText(item.state) ?? 'FAILED',
        message: compareText(item.message),
        schemaEqual: typeof item.schema_equal === 'boolean' ? item.schema_equal : typeof item.schemaEqual === 'boolean' ? item.schemaEqual : undefined,
        leftRows: compareNumber(item.left_rows) ?? compareNumber(item.leftRows),
        rightRows: compareNumber(item.right_rows) ?? compareNumber(item.rightRows),
        missing: compareNumber(item.missing),
        extra: compareNumber(item.extra),
        mismatch: compareNumber(item.mismatch),
        elapsedMs: compareNumber(item.elapsed_ms) ?? compareNumber(item.elapsedMs),
      };
    });
    const mode = record.mode;
    return {
      mode: mode === 'table' || mode === 'database' || mode === 'prefix' ? mode : 'database',
      leftCluster: compareText(record.left_cluster) ?? compareText(record.leftCluster) ?? compareNumber(record.left_cluster),
      leftClusterName: compareText(record.left_cluster_name) ?? compareText(record.leftClusterName),
      rightCluster: compareText(record.right_cluster) ?? compareText(record.rightCluster) ?? compareNumber(record.right_cluster),
      rightClusterName: compareText(record.right_cluster_name) ?? compareText(record.rightClusterName),
      leftDb: compareText(record.left_db) ?? compareText(record.leftDb),
      rightDb: compareText(record.right_db) ?? compareText(record.rightDb),
      prefix: compareText(record.prefix),
      allConsistent: record.all_consistent === true || record.allConsistent === true,
      message: compareText(record.message),
      totalTables: compareNumber(record.total_tables) ?? compareNumber(record.totalTables) ?? items.length,
      consistentTables: compareNumber(record.consistent_tables) ?? compareNumber(record.consistentTables) ?? 0,
      inconsistentTables: compareNumber(record.inconsistent_tables) ?? compareNumber(record.inconsistentTables) ?? 0,
      failedTables: compareNumber(record.failed_tables) ?? compareNumber(record.failedTables) ?? 0,
      items,
      elapsedMs: compareNumber(record.elapsed_ms) ?? compareNumber(record.elapsedMs),
    };
  }

  const side = (value: unknown) => {
    const item = objectRecord(value) ?? {};
    const clusterId = compareText(item.cluster_id) ?? compareText(item.clusterId) ?? compareNumber(item.cluster_id) ?? compareNumber(item.clusterId);
    return {
      clusterId,
      clusterName: compareText(item.cluster_name) ?? compareText(item.clusterName),
      table: compareText(item.table) ?? '',
      exists: item.exists === true,
      columns: compareNumber(item.columns) ?? 0,
      rows: compareNumber(item.rows),
    };
  };
  const samples = (value: unknown) => Array.isArray(value) ? value.map((entry) => {
    const sample = objectRecord(entry) ?? {};
    return {
      key: compareText(sample.key) ?? '',
      leftRow: compareText(sample.left_row) ?? compareText(sample.leftRow),
      rightRow: compareText(sample.right_row) ?? compareText(sample.rightRow),
    };
  }) : [];
  const rawData = objectRecord(record.data);
  const rawDiffs = record.column_diffs ?? record.columnDiffs;
  const rawLeftPrimaryKey = record.left_primary_key ?? record.leftPrimaryKey;
  const rawRightPrimaryKey = record.right_primary_key ?? record.rightPrimaryKey;
  const data = rawData ? {
    matched: compareNumber(rawData.matched) ?? 0,
    missing: compareNumber(rawData.missing) ?? 0,
    extra: compareNumber(rawData.extra) ?? 0,
    mismatch: compareNumber(rawData.mismatch) ?? 0,
    missingSamples: samples(rawData.missing_samples ?? rawData.missingSamples),
    extraSamples: samples(rawData.extra_samples ?? rawData.extraSamples),
    mismatchSamples: samples(rawData.mismatch_samples ?? rawData.mismatchSamples),
  } : null;
  return {
    consistent: record.consistent === true,
    message: compareText(record.message),
    left: side(record.left),
    right: side(record.right),
    schemaEqual: record.schema_equal === true || record.schemaEqual === true,
    columnDiffs: Array.isArray(rawDiffs)
      ? rawDiffs.map((value) => {
        const diff = objectRecord(value) ?? {};
        return {
          kind: compareText(diff.kind) ?? '',
          name: compareText(diff.name) ?? '',
          left: compareText(diff.left),
          right: compareText(diff.right),
        };
      })
      : [],
    primaryKeyEqual: record.primary_key_equal === true || record.primaryKeyEqual === true,
    leftPrimaryKey: Array.isArray(rawLeftPrimaryKey) ? rawLeftPrimaryKey.filter((value): value is string => typeof value === 'string') : [],
    rightPrimaryKey: Array.isArray(rawRightPrimaryKey) ? rawRightPrimaryKey.filter((value): value is string => typeof value === 'string') : [],
    data,
    elapsedMs: compareNumber(record.elapsed_ms) ?? compareNumber(record.elapsedMs),
  };
}

export function isBatchCompareResult(result: KuduCompareResult): result is KuduCompareBatchResult {
  return Array.isArray((result as KuduCompareBatchResult).items);
}

export function testActionSummary(actions: KuduTestActions): string[] {
  const parts: string[] = [];
  if (actions.deleteRows) parts.push(`每表删除 ${actions.deleteCount} 行`);
  if (actions.addColumn) parts.push(`每表添加 ${actions.columnType} 测试列（${actions.columnMode === 'REPLACE' ? '替换上轮' : '只加一次'}）`);
  if (actions.addRows) parts.push(`每表新增 ${actions.addCount} 行`);
  if (actions.createTables) {
    const count = actions.createTableCount ?? 1;
    const rows = actions.createTableRows ?? 5;
    const prefix = actions.createTablePrefix?.trim();
    const database = actions.createTableDatabase?.trim();
    parts.push(`自动创建 ${count} 张表并写入 ${rows} 行测试数据${database ? `（库 ${database}）` : ''}${prefix ? `（前缀 ${prefix}）` : ''}`);
  }
  return parts;
}

export function enabledTestActions(actions: KuduTestActions): number {
  return [actions.deleteRows, actions.addColumn, actions.addRows, actions.createTables].filter(Boolean).length;
}

export function testActionsToSchedule(actions: KuduTestActions): KuduTestScheduleActions {
  const result: KuduTestScheduleActions = {
    delete_rows: actions.deleteRows,
    delete_count: actions.deleteCount,
    add_rows: actions.addRows,
    add_count: actions.addCount,
    add_column: actions.addColumn,
    column_type: actions.columnType,
    column_mode: actions.columnMode,
  };
  if (actions.createTables) {
    result.create_tables = true;
    if (actions.createTableDatabase?.trim()) result.create_table_database = actions.createTableDatabase.trim();
    if (actions.createTablePrefix?.trim()) result.create_table_prefix = actions.createTablePrefix.trim();
    if (actions.createTableCount !== undefined && actions.createTableCount !== null) result.create_table_count = actions.createTableCount;
    if (actions.createTableRows !== undefined && actions.createTableRows !== null) result.create_table_rows = actions.createTableRows;
  }
  return result;
}

export function testActionsFromSchedule(actions: KuduTestScheduleActions): KuduTestActions {
  return {
    deleteRows: actions.delete_rows,
    deleteCount: actions.delete_count,
    addRows: actions.add_rows,
    addCount: actions.add_count,
    addColumn: actions.add_column,
    columnType: actions.column_type,
    columnMode: actions.column_mode,
    createTables: Boolean(actions.create_tables),
    createTableDatabase: actions.create_table_database ?? '',
    createTablePrefix: actions.create_table_prefix ?? '',
    createTableCount: actions.create_table_count,
    createTableRows: actions.create_table_rows,
  };
}
