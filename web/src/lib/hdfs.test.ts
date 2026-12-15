import assert from 'node:assert/strict';
import test from 'node:test';
import { hdfsPath } from './hdfs.ts';

test('hdfsPath strips HDFS scheme and authority', () => {
  assert.equal(hdfsPath('hdfs://10.1.135.135:8020/hbase'), '/hbase');
  assert.equal(hdfsPath('hdfs://namenode:8020/user/a/'), '/user/a');
  assert.equal(hdfsPath('webhdfs://host:50070/hbase/table'), '/hbase/table');
});

test('hdfsPath normalizes plain paths without changing root', () => {
  assert.equal(hdfsPath('/hbase/'), '/hbase');
  assert.equal(hdfsPath('/hbase//table/'), '/hbase/table');
  assert.equal(hdfsPath('/'), '/');
  assert.equal(hdfsPath(''), '/');
});
