import assert from 'node:assert/strict';
import test from 'node:test';
import { buildGenerateTreeStep, estimateGenerateTree, parseSizeBytes } from './taskSteps.ts';
import type { GeneratorInput } from './taskSteps.ts';

const base: GeneratorInput = {
  path: 'test-data',
  levels: 2,
  dirsPerLevel: 10,
  filesPerDir: 5,
  dirName: 'dir-L{level}-{index}',
  fileName: 'file-{index}.bin',
  minSize: '1KB',
  maxSize: '10KB',
};

test('estimate counts recursive directories and files', () => {
  const estimate = estimateGenerateTree(base);
  assert.equal(estimate.dirs, 110);
  assert.equal(estimate.files, 550);
  assert.equal(estimate.minBytes, 550 * 1024);
  assert.equal(estimate.maxBytes, 550 * 10 * 1024);
});

test('estimate treats levels as one when only files are generated', () => {
  const estimate = estimateGenerateTree({ ...base, levels: 5, dirsPerLevel: 0, filesPerDir: 3, minSize: '', maxSize: '' });
  assert.equal(estimate.dirs, 0);
  assert.equal(estimate.files, 3);
  assert.equal(estimate.minBytes, 3 * 1024);
  assert.equal(estimate.maxBytes, 3 * 1024);
});

test('estimate falls back to the minimum size when only max_size is set', () => {
  const estimate = estimateGenerateTree({ ...base, dirsPerLevel: 0, filesPerDir: 2, minSize: '', maxSize: '2KB' });
  assert.equal(estimate.minBytes, 0);
  assert.equal(estimate.maxBytes, 2 * 2048);
});

test('size parsing accepts units and decimals', () => {
  assert.equal(parseSizeBytes('1.5KB'), 1536);
  assert.equal(parseSizeBytes('10mb'), 10 * 1024 * 1024);
  assert.equal(parseSizeBytes(''), 0);
  assert.equal(parseSizeBytes('abc'), null);
});

test('buildGenerateTreeStep normalizes the path and keeps templates', () => {
  const step = buildGenerateTreeStep({ ...base, path: '/test-data/' });
  assert.equal(step.type, 'generate_tree');
  assert.equal(step.path, 'test-data');
  assert.equal(step.levels, 2);
  assert.equal(step.dirs_per_level, 10);
  assert.equal(step.files_per_dir, 5);
  assert.equal(step.dir_name, 'dir-L{level}-{index}');
  assert.equal(step.min_size, '1KB');
});

test('buildGenerateTreeStep rejects invalid configurations', () => {
  assert.throws(() => buildGenerateTreeStep({ ...base, dirsPerLevel: 0, filesPerDir: 0 }), /不能同时为 0/);
  assert.throws(() => buildGenerateTreeStep({ ...base, levels: 11 }), /递归层级/);
  assert.throws(() => buildGenerateTreeStep({ ...base, dirName: 'bad/name' }), /路径分隔符/);
  assert.throws(() => buildGenerateTreeStep({ ...base, minSize: '10KB', maxSize: '1KB' }), /最大文件/);
});
