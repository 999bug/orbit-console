import assert from 'node:assert/strict';
import test from 'node:test';
import { ApiError, api, partialMutationResult, waitForJob } from './api.ts';
import type { Job } from '@/types';

const comparison = {
  consistent: false,
  schema_equal: false,
  primary_key_equal: true,
  left: { table: 'db.demo', exists: true },
  right: { table: 'db.demo', exists: true },
  data: { matched: 3, missing: 1, extra: 0, mismatch: 0 },
};

test('job responses preserve a domain data field', async (t) => {
  const originalFetch = globalThis.fetch;
  t.after(() => { globalThis.fetch = originalFetch; });
  globalThis.fetch = async () => new Response(JSON.stringify(comparison), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });

  const result = await api.job('job_compare');
  assert.deepEqual(result, comparison);
});

test('waitForJob returns the complete comparison result', async () => {
  const job = {
    id: 'job_compare',
    status: 'success',
    result: comparison,
  } as Job;

  assert.deepEqual(await waitForJob(job), comparison);
});

test('partial mutation failures are read from the worker result envelope', () => {
  const mutation = {
    op: 'UPDATE',
    requested: 2,
    applied: 1,
    failed: 1,
    errors: [{ rowIndex: 1, rowKey: '2', message: 'invalid row' }],
  };
  const error = new ApiError('partial failure', 500, {
    result: { error: { code: 'MUTATION_PARTIAL_FAILURE' }, mutation },
  });

  assert.deepEqual(partialMutationResult(error), mutation);
});
