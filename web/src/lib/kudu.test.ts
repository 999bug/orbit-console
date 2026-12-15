import assert from 'node:assert/strict';
import test from 'node:test';
import { formatMicros, localInputToMicros, microsToLocalInput } from './format.ts';
import {
  createTableDdl, jobProgress, jobProgressUnit, matchesTablePrefix, matchesTableSuffix, normalizeCompareResult,
  planCreateTable, previewTablePattern, testActionsFromSchedule, testActionsToSchedule,
} from './kudu.ts';
import type { Job, KuduTableSummary } from '@/types';

test('UNIXTIME_MICROS round-trips without losing microsecond precision', () => {
  const micros = '1767329045123456';
  assert.equal(microsToLocalInput(micros).length, 26);
  assert.equal(localInputToMicros(microsToLocalInput(micros)), micros);
  assert.equal(localInputToMicros('9007199254740993'), '9007199254740993');
  assert.match(formatMicros(micros), /\.123456$/);
});

test('prefix and suffix patterns treat wildcard characters literally', () => {
  assert.equal(matchesTablePrefix('tmp_*', 'tmp_*'), true);
  assert.equal(matchesTablePrefix('tmp_*', 'tmp_orders'), false);
  assert.equal(matchesTableSuffix('%bak', 'db.orders%bak'), true);
  assert.equal(matchesTableSuffix('%bak', 'db.ordersbak'), false);
});

test('pattern preview excludes system tables and counts them separately', () => {
  const tables: KuduTableSummary[] = [
    { name: 'impala::db.tmp_b' },
    { name: 'impala::sys.tmp_system' },
  ];
  assert.deepEqual(previewTablePattern(tables, 'prefix', 'impala::'), {
    count: 1,
    tables: ['impala::db.tmp_b'],
    systemSkipped: 1,
  });
});

test('create-table plan preserves multiple hash groups and exact range bounds', () => {
  const request = planCreateTable({
    name: 'db.events',
    numReplicas: 3,
    owner: 'orbit',
    comment: 'test',
    columns: [
      { name: 'id', type: 'INT64', key: true, nullable: false },
      { name: 'ts', type: 'UNIXTIME_MICROS', key: true, nullable: false, encoding: 'PLAIN_ENCODING', compression: 'LZ4', blockSizeBytes: 4096 },
    ],
    hashPartitions: [
      { columns: ['id'], buckets: 4, seed: 7 },
      { columns: ['ts'], buckets: 8, seed: 0 },
    ],
    rangePartitionColumns: ['id', 'ts'],
    rangePartitions: [{ lower: { id: '1', ts: '1767329045123456' }, upper: { id: '', ts: '1767329045123457' } }],
  });
  assert.equal(request.hashPartitions?.length, 2);
  assert.equal(request.rangePartitions?.[0]?.lower?.ts, '1767329045123456');
  const ddl = createTableDdl(request);
  assert.match(ddl, /HASH \(id\) PARTITIONS 4 SEED 7/);
  assert.match(ddl, /ENCODING PLAIN_ENCODING COMPRESSION LZ4 BLOCKSIZE 4096/);
  assert.match(ddl, /RANGE \(id, ts\)/);
});

test('job progress units distinguish truncate rows from dropped tables', () => {
  const base = { id: 'j', worker_id: 1, cluster_id: 1, payload: {}, created_at: '', updated_at: '' };
  const truncate = { ...base, operation: 'kudu.table.truncate', status: 'running' } as Job;
  const drop = { ...base, operation: 'kudu.tables.drop', status: 'running' } as Job;
  assert.equal(jobProgressUnit(truncate), '行');
  assert.equal(jobProgressUnit(drop), '表');
  assert.equal(jobProgress({ ...truncate, progress: { processed: 5, deleted: 4, failed: 1, total_estimate: 20 } }).totalEstimate, 20);
});

test('schedule actions convert between UI camelCase and API snake_case', () => {
  const actions = testActionsToSchedule({
    deleteRows: true, deleteCount: 3, addRows: true, addCount: 7,
    addColumn: true, columnType: 'INT64', columnMode: 'ONCE', createTables: false,
  });
  assert.deepEqual(actions, {
    delete_rows: true, delete_count: 3, add_rows: true, add_count: 7,
    add_column: true, column_type: 'INT64', column_mode: 'ONCE',
  });
  assert.equal(testActionsFromSchedule(actions).deleteCount, 3);
});

test('compare worker snake_case responses normalize for the result view', () => {
  const result = normalizeCompareResult({
    consistent: false,
    schema_equal: false,
    primary_key_equal: true,
    column_diffs: [{ kind: 'CHANGED', name: 'value', left: 'INT32', right: 'INT64' }],
    left: { cluster_id: '1', cluster_name: 'source', table: 'db.t', exists: true, columns: 2, rows: 3 },
    right: { cluster_id: '2', cluster_name: 'target', table: 'db.t', exists: true, columns: 2, rows: 2 },
    data: {
      matched: 1, missing: 1, extra: 0, mismatch: 1,
      missing_samples: [{ key: '2', left_row: 'id=2', right_row: null }],
    },
    elapsed_ms: 42,
  });
  assert.equal('items' in result, false);
  if (!('items' in result)) {
    assert.equal(result.schemaEqual, false);
    assert.equal(result.columnDiffs?.[0]?.right, 'INT64');
    assert.equal(result.data?.missingSamples?.[0]?.key, '2');
    assert.equal(result.elapsedMs, 42);
  }
});
