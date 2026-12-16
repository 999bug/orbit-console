import {
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  ReloadOutlined,
  TableOutlined,
  DatabaseOutlined,
  PlayCircleOutlined,
} from '@ant-design/icons';
import { Alert, App, Button, Card, Input, InputNumber, Modal, Select, Space, Switch, Table, Tabs, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { PageState } from '@/components/PageState';
import { DataSourceSectionNav } from '@/components/workbench/DataSourceSectionNav';
import { DataSourceTargetBar } from '@/components/workbench/DataSourceTargetBar';
import { useDataSourceTargets } from '@/components/workbench/useDataSourceTargets';
import type { HiveColumn, HiveDatabaseList, HivePartitionList, HiveQueryResult, HiveTableDescribe, HiveTableList } from '@/types';

interface ConfirmState {
  title: string;
  description: string;
  expected: string;
  action: () => Promise<void>;
}

function errorText(reason: unknown, fallback: string): string {
  return reason instanceof Error ? reason.message : fallback;
}

function parseColumnLines(value: string): { name: string; type: string; comment?: string }[] {
  return value.split(/\r?\n/).map((line) => line.trim()).filter(Boolean).map((line) => {
    const match = line.match(/^(\S+)\s+(\S+)(?:\s+(.*))?$/);
    if (!match) throw new Error(`无法解析列定义：${line}，格式应为 name type [comment]`);
    return { name: match[1], type: match[2], comment: match[3]?.trim() || undefined };
  });
}

function parseJsonObject(value: string, field: string): Record<string, unknown> | undefined {
  const text = value.trim();
  if (!text) return undefined;
  try {
    const parsed = JSON.parse(text) as unknown;
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new Error('必须是 JSON 对象');
    return parsed as Record<string, unknown>;
  } catch (reason) {
    throw new Error(`${field} 不是有效 JSON 对象：${errorText(reason, '解析失败')}`);
  }
}

function parsePartitionString(text: string): Record<string, string> {
  const result: Record<string, string> = {};
  text.split(/[/,]/).map((item) => item.trim()).filter(Boolean).forEach((item) => {
    const index = item.indexOf('=');
    if (index > 0) result[item.slice(0, index)] = item.slice(index + 1);
  });
  return result;
}

function renderCell(value: unknown): string {
  if (value === null || value === undefined) return '—';
  if (typeof value === 'object') return JSON.stringify(value);
  return String(value);
}

export function HivePage() {
  const targets = useDataSourceTargets('hive');
  const { message } = App.useApp();
  const [databases, setDatabases] = useState<string[]>([]);
  const [selectedDb, setSelectedDb] = useState<string>();
  const [tables, setTables] = useState<string[]>([]);
  const [selectedTable, setSelectedTable] = useState<string>();
  const [describe, setDescribe] = useState<HiveTableDescribe>();
  const [partitions, setPartitions] = useState<HivePartitionList>();
  const [preview, setPreview] = useState<HiveQueryResult>();
  const [sqlResult, setSqlResult] = useState<HiveQueryResult>();
  const [sqlText, setSqlText] = useState('');
  const [queryLimit, setQueryLimit] = useState(100);
  const [sqlMaxRows, setSqlMaxRows] = useState(200);
  const [loading, setLoading] = useState(false);
  const [detailLoading, setDetailLoading] = useState(false);
  const [error, setError] = useState<string>();
  const [activeTab, setActiveTab] = useState('data');
  const [createDb, setCreateDb] = useState<{ name: string; comment: string; location: string }>();
  const [createTable, setCreateTable] = useState<{ name: string; columns: string; partitions: string; format: string; location: string; external: boolean }>();
  const [addColumn, setAddColumn] = useState<{ name: string; type: string; comment: string; cascade: boolean }>();
  const [renameTable, setRenameTable] = useState<{ newName: string; newDatabase: string }>();
  const [insertRows, setInsertRows] = useState<{ rows: string; partition: string }>();
  const [addPartition, setAddPartition] = useState<{ partition: string; location: string }>();
  const [confirmState, setConfirmState] = useState<ConfirmState>();
  const [confirmText, setConfirmText] = useState('');

  const run = useCallback(async <T,>(label: string, operation: string, payload: unknown): Promise<T> => {
    if (!targets.canOperate || targets.clusterId === undefined) throw new Error('请先选择 Hive 集群和在线 Worker');
    return targets.run<T>(targets.clusterId, label, operation, payload);
  }, [targets]);

  const loadTables = useCallback(async (database: string) => {
    if (!targets.canOperate) return;
    try {
      const result = await run<HiveTableList>('加载 Hive 表清单', 'hive.tables.list', { database });
      setTables(result.tables.map((table) => table.name));
    } catch (reason) {
      setTables([]);
      message.error(errorText(reason, '表清单加载失败'));
    }
  }, [message, run, targets.canOperate]);

  const loadDatabases = useCallback(async (preferredDb?: string) => {
    if (!targets.canOperate) return;
    setLoading(true);
    setError(undefined);
    try {
      const result = await run<HiveDatabaseList>('加载 Hive 数据库', 'hive.databases.list', {});
      setDatabases(result.databases);
      const nextDb = preferredDb && result.databases.includes(preferredDb) ? preferredDb : selectedDb && result.databases.includes(selectedDb) ? selectedDb : result.databases[0];
      setSelectedDb(nextDb);
      if (nextDb) await loadTables(nextDb);
    } catch (reason) {
      setError(errorText(reason, 'Hive 数据库加载失败'));
      setDatabases([]);
    } finally {
      setLoading(false);
    }
  }, [loadTables, run, selectedDb, targets.canOperate]);

  useEffect(() => {
    if (targets.canOperate) void loadDatabases();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [targets.canOperate, targets.clusterId, targets.workerId]);

  const openTable = async (table: string, db = selectedDb) => {
    if (!db || !targets.canOperate) return;
    setSelectedTable(table);
    setDetailLoading(true);
    setDescribe(undefined);
    setPreview(undefined);
    setPartitions(undefined);
    setSqlResult(undefined);
    setActiveTab('data');
    try {
      const detail = await run<HiveTableDescribe>('读取 Hive 表结构', 'hive.table.describe', { database: db, table });
      setDescribe(detail);
      const previewResult = await run<HiveQueryResult>('查询 Hive 表数据', 'hive.table.query', { database: db, table, limit: queryLimit, offset: 0 });
      setPreview(previewResult);
      if (detail.partition_columns.length > 0) {
        try {
          const partitionResult = await run<HivePartitionList>('加载 Hive 分区', 'hive.partitions.list', { database: db, table });
          setPartitions(partitionResult);
        } catch (reason) {
          message.error(errorText(reason, 'Hive 分区加载失败'));
        }
      } else {
        setPartitions({ database: db, table, partitions: [], truncated: false });
      }
    } catch (reason) {
      message.error(errorText(reason, '表详情加载失败'));
    } finally {
      setDetailLoading(false);
    }
  };

  const selectDatabase = (db: string) => {
    setSelectedDb(db);
    setSelectedTable(undefined);
    setDescribe(undefined);
    setPreview(undefined);
    setPartitions(undefined);
    setSqlResult(undefined);
    void loadTables(db);
  };

  const refreshTable = async () => {
    if (!selectedDb || !selectedTable) return;
    await openTable(selectedTable, selectedDb);
  };

  const runSql = async () => {
    if (!sqlText.trim()) {
      message.warning('请输入只读 SQL');
      return;
    }
    try {
      const result = await run<HiveQueryResult>('Hive 只读查询', 'hive.sql.readonly', {
        database: selectedDb,
        sql: sqlText,
        max_rows: sqlMaxRows,
      });
      setSqlResult(result);
    } catch (reason) {
      message.error(errorText(reason, '只读查询失败'));
    }
  };

  const executeAction = async (label: string, operation: string, payload: unknown, success: string) => {
    try {
      await run(label, operation, payload);
      message.success(success);
      await loadDatabases(selectedDb);
      if (selectedTable && selectedDb) await openTable(selectedTable, selectedDb);
      return true;
    } catch (reason) {
      message.error(errorText(reason, `${label}失败`));
      return false;
    }
  };

  const askConfirm = (title: string, description: string, expected: string, action: () => Promise<void>) => {
    setConfirmText('');
    setConfirmState({ title, description, expected, action });
  };

  const submitConfirm = async () => {
    if (!confirmState || confirmText !== confirmState.expected) return;
    const current = confirmState;
    setConfirmState(undefined);
    await current.action();
  };

  const tableColumns = useMemo<ColumnsType<Record<string, unknown>>>(() => {
    const cols = preview?.columns ?? sqlResult?.columns ?? [];
    return cols.map((column: HiveColumn, index: number) => ({
      title: <span title={column.type}>{column.name}<br /><Typography.Text type="secondary" className="tiny-text">{column.type}</Typography.Text></span>,
      key: `${column.name}-${index}`,
      render: (_: unknown, row: Record<string, unknown>) => <span className="mono">{renderCell(row[String(index)])}</span>,
    }));
  }, [preview, sqlResult]);

  const renderResultTable = (result?: HiveQueryResult) => {
    if (!result) return null;
    const rows = result.rows.map((row) => Object.fromEntries(row.map((value, cellIndex) => [String(cellIndex), value])) as Record<string, unknown>);
    return (
      <>
        <Typography.Text type="secondary" className="tiny-text">
          {result.row_count} 行 · {result.elapsed_ms} ms{result.truncated ? ' · 结果已截断' : ''}
        </Typography.Text>
        <Table<Record<string, unknown>>
          rowKey={(_, index) => String(index)}
          size="small"
          columns={tableColumns}
          dataSource={rows}
          loading={detailLoading}
          pagination={{ pageSize: 20, showSizeChanger: false }}
          scroll={{ x: 'max-content' }}
          locale={{ emptyText: '无结果' }}
        />
      </>
    );
  };

  const dropDatabase = () => {
    if (!selectedDb) return;
    const db = selectedDb;
    askConfirm(`删除数据库「${db}」`, '将执行 DROP DATABASE IF EXISTS（不级联）；请确认该库仅用于测试或已备份。', db, async () => {
      await executeAction('删除 Hive 数据库', 'hive.database.drop', { database: db, confirm: db }, 'Hive 数据库已删除');
      setSelectedDb(undefined);
      setSelectedTable(undefined);
    });
  };

  const dropTable = () => {
    if (!selectedDb || !selectedTable) return;
    const full = `${selectedDb}.${selectedTable}`;
    askConfirm(`删除表「${full}」`, '将执行 DROP TABLE IF EXISTS，表数据与元数据都会被删除。', full, async () => {
      await executeAction('删除 Hive 表', 'hive.table.drop', { database: selectedDb, table: selectedTable, confirm: full }, 'Hive 表已删除');
      setSelectedTable(undefined);
      setDescribe(undefined);
      setPreview(undefined);
    });
  };

  const truncateTable = () => {
    if (!selectedDb || !selectedTable) return;
    const full = `${selectedDb}.${selectedTable}`;
    askConfirm(`清空表「${full}」`, '将执行 TRUNCATE TABLE，保留表结构但删除全部数据。', full, async () => {
      await executeAction('清空 Hive 表', 'hive.table.truncate', { database: selectedDb, table: selectedTable, confirm: full }, 'Hive 表已清空');
    });
  };

  const dropPartition = (partitionText: string) => {
    if (!selectedDb || !selectedTable) return;
    const full = `${selectedDb}.${selectedTable}`;
    const partition = parsePartitionString(partitionText);
    askConfirm(`删除分区 ${partitionText}`, '将执行 ALTER TABLE DROP PARTITION。', full, async () => {
      await executeAction('删除 Hive 分区', 'hive.partition.drop', { database: selectedDb, table: selectedTable, partition, confirm: full }, 'Hive 分区已删除');
    });
  };

  const submitCreateDatabase = async () => {
    if (!createDb?.name.trim()) return;
    const name = createDb.name.trim();
    try {
      await run('创建 Hive 数据库', 'hive.database.create', {
        database: name,
        comment: createDb.comment.trim() || undefined,
        location: createDb.location.trim() || undefined,
        if_not_exists: false,
      });
      message.success('Hive 数据库已创建');
      setCreateDb(undefined);
      await loadDatabases(name);
    } catch (reason) {
      message.error(errorText(reason, '创建数据库失败'));
    }
  };

  const submitCreateTable = async () => {
    if (!selectedDb || !createTable?.name.trim()) return;
    try {
      const columns = parseColumnLines(createTable.columns);
      const partitionColumns = parseColumnLines(createTable.partitions);
      if (!columns.length) throw new Error('请至少填写一列');
      await run('创建 Hive 表', 'hive.table.create', {
        database: selectedDb,
        table: createTable.name.trim(),
        columns,
        partition_columns: partitionColumns,
        format: createTable.format || undefined,
        location: createTable.location.trim() || undefined,
        external: createTable.external,
        if_not_exists: false,
      });
      message.success('Hive 表已创建');
      const name = createTable.name.trim();
      setCreateTable(undefined);
      await loadTables(selectedDb);
      await openTable(name, selectedDb);
    } catch (reason) {
      message.error(errorText(reason, '创建表失败'));
    }
  };

  const submitAddColumn = async () => {
    if (!selectedDb || !selectedTable || !addColumn?.name.trim() || !addColumn.type.trim()) return;
    const ok = await executeAction('Hive 添加列', 'hive.table.columns.add', {
      database: selectedDb,
      table: selectedTable,
      column: { name: addColumn.name.trim(), type: addColumn.type.trim(), comment: addColumn.comment.trim() || undefined },
      cascade: addColumn.cascade,
      confirm: `${selectedDb}.${selectedTable}`,
    }, '列已添加');
    if (ok) setAddColumn(undefined);
  };

  const submitRenameTable = async () => {
    if (!selectedDb || !selectedTable || !renameTable?.newName.trim()) return;
    const newName = renameTable.newName.trim();
    try {
      await run('重命名 Hive 表', 'hive.table.rename', {
        database: selectedDb,
        table: selectedTable,
        new_name: newName,
        new_database: renameTable.newDatabase.trim() || undefined,
        confirm: `${selectedDb}.${selectedTable}`,
      });
      message.success('Hive 表已重命名');
      setRenameTable(undefined);
      const nextDb = renameTable.newDatabase.trim() || selectedDb;
      await loadDatabases(nextDb);
      await openTable(newName, nextDb);
    } catch (reason) {
      message.error(errorText(reason, '重命名表失败'));
    }
  };

  const submitInsertRows = async () => {
    if (!selectedDb || !selectedTable || !insertRows) return;
    try {
      const parsed = JSON.parse(insertRows.rows || '[]') as unknown;
      if (!Array.isArray(parsed) || parsed.length === 0) throw new Error('rows 必须是非空 JSON 数组');
      const partition = parseJsonObject(insertRows.partition, 'partition') as Record<string, string> | undefined;
      await run('写入 Hive 数据', 'hive.rows.insert', {
        database: selectedDb,
        table: selectedTable,
        rows: parsed,
        partition,
        confirm: `${selectedDb}.${selectedTable}`,
      });
      message.success('数据已写入');
      setInsertRows(undefined);
      await refreshTable();
    } catch (reason) {
      message.error(errorText(reason, '写入数据失败'));
    }
  };

  const submitAddPartition = async () => {
    if (!selectedDb || !selectedTable || !addPartition) return;
    try {
      const parsed = parseJsonObject(addPartition.partition, 'partition');
      if (!parsed || !Object.keys(parsed).length) throw new Error('请输入分区键值 JSON 对象');
      await run('添加 Hive 分区', 'hive.partition.add', {
        database: selectedDb,
        table: selectedTable,
        partition: parsed,
        location: addPartition.location.trim() || undefined,
      });
      message.success('分区已添加');
      setAddPartition(undefined);
      await refreshTable();
    } catch (reason) {
      message.error(errorText(reason, '添加分区失败'));
    }
  };

  const formatOptions = ['TEXTFILE', 'ORC', 'PARQUET', 'AVRO', 'SEQUENCEFILE', 'RCFILE', 'JSONFILE'];

  return (
    <div>
      <div className="page-header">
        <div>
          <Typography.Title level={2} className="page-header__title">Hive 库表</Typography.Title>
          <Typography.Text type="secondary">库表管理、分区、结构化数据写入与受限只读 SQL 查询，兼容 CDH6 / CDP7 / FI6.5.1 / Apache</Typography.Text>
        </div>
        <Button icon={<ReloadOutlined />} loading={loading} disabled={!targets.canOperate || Boolean(targets.busyOperation)}
          onClick={() => void loadDatabases(selectedDb)}>刷新</Button>
      </div>
      <DataSourceSectionNav type="hive" />
      <DataSourceTargetBar targets={targets} />

      <div className="split-workbench section-gap">
        <Card className="content-card split-workbench__side" variant="borderless" title={<Space><DatabaseOutlined />数据库</Space>}
          extra={<Button size="small" type="primary" ghost icon={<PlusOutlined />} disabled={!targets.canOperate} onClick={() => setCreateDb({ name: '', comment: '', location: '' })}>新建库</Button>}>
          <PageState loading={loading && !databases.length} error={error} empty={!loading && !error && databases.length === 0}
            emptyDescription="没有可访问的 Hive 数据库" onRetry={() => void loadDatabases()}>
            <div className="entity-list">
              {databases.map((db) => (
                <button key={db} type="button" className={`entity-list__item${selectedDb === db ? ' is-active' : ''}`}
                  onClick={() => selectDatabase(db)}>{db}</button>
              ))}
            </div>
          </PageState>
          {selectedDb && (
            <div className="side-section">
              <div className="side-section__header">
                <Typography.Text strong>表 · {selectedDb}</Typography.Text>
                <Space size={4}>
                  <Button size="small" type="primary" ghost icon={<PlusOutlined />} disabled={!targets.canOperate}
                    onClick={() => setCreateTable({ name: '', columns: 'id bigint\nname string', partitions: '', format: 'PARQUET', location: '', external: false })}>建表</Button>
                  <Button size="small" danger icon={<DeleteOutlined />} disabled={!targets.canOperate}
                    onClick={dropDatabase}>删库</Button>
                </Space>
              </div>
              <div className="entity-list entity-list--tables">
                {tables.length === 0 ? <Typography.Text type="secondary" className="tiny-text">该库下暂无表</Typography.Text> : tables.map((table) => (
                  <button key={table} type="button" className={`entity-list__item${selectedTable === table ? ' is-active' : ''}`}
                    onClick={() => void openTable(table)}>
                    <TableOutlined /> {table}
                  </button>
                ))}
              </div>
            </div>
          )}
        </Card>

        <Card className="content-card split-workbench__main" variant="borderless"
          title={selectedTable ? <Space><TableOutlined />{selectedDb}.{selectedTable}</Space> : <Space><TableOutlined />表工作区</Space>}
          extra={selectedTable && (
            <Space wrap>
              <Button size="small" icon={<PlusOutlined />} disabled={detailLoading} onClick={() => setAddColumn({ name: '', type: 'string', comment: '', cascade: false })}>添加列</Button>
              <Button size="small" icon={<PlusOutlined />} disabled={detailLoading} onClick={() => {
                const partitionColumns = describe?.partition_columns ?? [];
                const partition = partitionColumns.length ? Object.fromEntries(partitionColumns.map((col) => [col.name, ''])) : undefined;
                setInsertRows({ rows: '[{"id": 1}]', partition: partition ? JSON.stringify(partition, null, 2) : '' });
              }}>插入数据</Button>
              <Button size="small" icon={<EditOutlined />} disabled={detailLoading} onClick={() => setRenameTable({ newName: selectedTable, newDatabase: selectedDb ?? '' })}>重命名</Button>
              <Button size="small" danger icon={<DeleteOutlined />} disabled={detailLoading} onClick={truncateTable}>清空</Button>
              <Button size="small" danger icon={<DeleteOutlined />} disabled={detailLoading} onClick={dropTable}>删除表</Button>
              <Button size="small" icon={<ReloadOutlined />} loading={detailLoading} onClick={() => void refreshTable()}>刷新</Button>
            </Space>
          )}>
          <PageState loading={detailLoading && !describe} empty={!selectedTable} emptyDescription="从左侧选择数据库和表，或直接使用下方只读 SQL 查询"
            onRetry={() => void refreshTable()}>
            {selectedTable ? (
              <Tabs activeKey={activeTab} onChange={setActiveTab} className="kudu-detail-tabs" items={[
                {
                  key: 'data',
                  label: '数据',
                  children: (
                    <Space direction="vertical" className="full-width" size="middle">
                      <div className="workbench-toolbar">
                        <Space wrap>
                          <Typography.Text type="secondary">预览行数</Typography.Text>
                          <InputNumber min={1} max={500} value={queryLimit} onChange={(value) => setQueryLimit(Number(value ?? 100))} />
                          <Button icon={<PlayCircleOutlined />} loading={detailLoading} onClick={() => void run<HiveQueryResult>('查询 Hive 表数据', 'hive.table.query', { database: selectedDb, table: selectedTable, limit: queryLimit, offset: 0 }).then(setPreview).catch((reason) => message.error(errorText(reason, '查询失败')))}>查询预览</Button>
                        </Space>
                        <Typography.Text type="secondary" className="tiny-text">仅允许只读查询；不支持写 SQL 与多语句。</Typography.Text>
                      </div>
                      {renderResultTable(preview)}
                      <Card size="small" title="只读 SQL 查询" variant="outlined">
                        <Space direction="vertical" className="full-width">
                          <Input.TextArea rows={4} value={sqlText} onChange={(event) => setSqlText(event.target.value)}
                            className="code-editor" spellCheck={false} placeholder="SELECT * FROM db.table LIMIT 10" />
                          <Space wrap>
                            <Typography.Text type="secondary">最多返回行数</Typography.Text>
                            <InputNumber min={1} max={2000} value={sqlMaxRows} onChange={(value) => setSqlMaxRows(Number(value ?? 200))} />
                            <Button type="primary" icon={<PlayCircleOutlined />} loading={Boolean(targets.busyOperation)} onClick={() => void runSql()}>执行只读查询</Button>
                            {sqlResult && <Button onClick={() => setSqlResult(undefined)}>清除结果</Button>}
                            <Typography.Text type="secondary" className="tiny-text">当前数据库：{selectedDb || '默认'}</Typography.Text>
                          </Space>
                          {renderResultTable(sqlResult)}
                        </Space>
                      </Card>
                    </Space>
                  ),
                },
                {
                  key: 'structure',
                  label: '结构',
                  children: describe ? (
                    <Space direction="vertical" className="full-width">
                      <Table<HiveColumn>
                        rowKey="name"
                        size="small"
                        pagination={false}
                        columns={[
                          { title: '列名', dataIndex: 'name', render: (value: string) => <span className="mono">{value}</span> },
                          { title: '类型', dataIndex: 'type', render: (value: string) => <span className="mono">{value}</span> },
                          { title: '注释', dataIndex: 'comment' },
                        ]}
                        dataSource={describe.columns}
                      />
                      {describe.partition_columns.length > 0 && (
                        <>
                          <Typography.Text strong>分区列</Typography.Text>
                          <Table<HiveColumn>
                            rowKey="name"
                            size="small"
                            pagination={false}
                            columns={[
                              { title: '列名', dataIndex: 'name', render: (value: string) => <span className="mono">{value}</span> },
                              { title: '类型', dataIndex: 'type', render: (value: string) => <span className="mono">{value}</span> },
                              { title: '注释', dataIndex: 'comment' },
                            ]}
                            dataSource={describe.partition_columns}
                          />
                        </>
                      )}
                      <Typography.Text strong>SHOW CREATE TABLE</Typography.Text>
                      <pre className="kudu-code-preview">{describe.create_sql || '—'}</pre>
                    </Space>
                  ) : <Typography.Text type="secondary">暂无结构信息</Typography.Text>,
                },
                {
                  key: 'partitions',
                  label: '分区',
                  children: (
                    <Space direction="vertical" className="full-width">
                      <Space wrap>
                        <Button icon={<PlusOutlined />} onClick={() => setAddPartition({ partition: '{"dt":"2026-01-01"}', location: '' })}>添加分区</Button>
                        <Typography.Text type="secondary" className="tiny-text">
                          {partitions?.partitions.length ? `共 ${partitions.partitions.length} 个分区${partitions.truncated ? '（已截断）' : ''}` : '暂无分区'}
                        </Typography.Text>
                      </Space>
                      <div className="entity-list">
                        {(partitions?.partitions ?? []).map((partition) => (
                          <div key={partition} className="partition-row">
                            <span className="mono">{partition}</span>
                            <Button size="small" danger icon={<DeleteOutlined />} onClick={() => dropPartition(partition)}>删除</Button>
                          </div>
                        ))}
                      </div>
                    </Space>
                  ),
                },
              ]} />
            ) : (
              <Card size="small" title="只读 SQL 查询" variant="outlined">
                <Space direction="vertical" className="full-width">
                  <Typography.Text type="secondary">当前数据库：{selectedDb || '默认'}；仅允许 SELECT / SHOW / DESCRIBE / EXPLAIN / WITH。</Typography.Text>
                  <Input.TextArea rows={5} value={sqlText} onChange={(event) => setSqlText(event.target.value)}
                    className="code-editor" spellCheck={false} placeholder={`SELECT * FROM ${selectedDb ?? 'default'}.table_name LIMIT 10`} />
                  <Space wrap>
                    <Typography.Text type="secondary">最多返回行数</Typography.Text>
                    <InputNumber min={1} max={2000} value={sqlMaxRows} onChange={(value) => setSqlMaxRows(Number(value ?? 200))} />
                    <Button type="primary" icon={<PlayCircleOutlined />} loading={Boolean(targets.busyOperation)} onClick={() => void runSql()}>执行只读查询</Button>
                  </Space>
                  {renderResultTable(sqlResult)}
                </Space>
              </Card>
            )}
          </PageState>
        </Card>
      </div>

      <Modal title="新建 Hive 数据库" open={Boolean(createDb)} onCancel={() => setCreateDb(undefined)} footer={null} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Input value={createDb?.name ?? ''} onChange={(event) => setCreateDb((current) => (current ? { ...current, name: event.target.value } : current))} placeholder="数据库名（如 orbit_test）" />
          <Input value={createDb?.comment ?? ''} onChange={(event) => setCreateDb((current) => (current ? { ...current, comment: event.target.value } : current))} placeholder="注释（可选）" />
          <Input value={createDb?.location ?? ''} onChange={(event) => setCreateDb((current) => (current ? { ...current, location: event.target.value } : current))} placeholder="LOCATION（可选，如 /warehouse/orbit_test.db）" />
          <div className="modal-actions">
            <Button onClick={() => setCreateDb(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitCreateDatabase()}>创建</Button>
          </div>
        </Space>
      </Modal>

      <Modal title={`在 ${selectedDb ?? ''} 创建 Hive 表`} open={Boolean(createTable)} onCancel={() => setCreateTable(undefined)} footer={null} width={700} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Input value={createTable?.name ?? ''} onChange={(event) => setCreateTable((current) => (current ? { ...current, name: event.target.value } : current))} placeholder="表名" />
          <Typography.Text>列定义（每行一个：name type [comment]）</Typography.Text>
          <Input.TextArea rows={5} value={createTable?.columns ?? ''} onChange={(event) => setCreateTable((current) => (current ? { ...current, columns: event.target.value } : current))} className="code-editor" spellCheck={false} />
          <Typography.Text>分区列定义（可选，每行一个：name type）</Typography.Text>
          <Input.TextArea rows={2} value={createTable?.partitions ?? ''} onChange={(event) => setCreateTable((current) => (current ? { ...current, partitions: event.target.value } : current))} className="code-editor" placeholder="dt string" spellCheck={false} />
          <div className="form-grid two-columns">
            <Space direction="vertical">
              <Typography.Text>存储格式</Typography.Text>
              <Select value={createTable?.format} onChange={(value) => setCreateTable((current) => (current ? { ...current, format: value } : current))}
                options={formatOptions.map((value) => ({ value, label: value }))} style={{ width: 180 }} />
            </Space>
            <Space direction="vertical">
              <Typography.Text>外部表</Typography.Text>
              <Switch checked={createTable?.external} onChange={(checked) => setCreateTable((current) => (current ? { ...current, external: checked } : current))} />
            </Space>
          </div>
          <Input value={createTable?.location ?? ''} onChange={(event) => setCreateTable((current) => (current ? { ...current, location: event.target.value } : current))} placeholder="LOCATION（可选）" />
          <div className="modal-actions">
            <Button onClick={() => setCreateTable(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitCreateTable()}>创建表</Button>
          </div>
        </Space>
      </Modal>

      <Modal title="添加列" open={Boolean(addColumn)} onCancel={() => setAddColumn(undefined)} footer={null} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Input value={addColumn?.name ?? ''} onChange={(event) => setAddColumn((current) => (current ? { ...current, name: event.target.value } : current))} placeholder="列名" />
          <Input value={addColumn?.type ?? ''} onChange={(event) => setAddColumn((current) => (current ? { ...current, type: event.target.value } : current))} placeholder="类型（如 string、bigint、array<string>）" spellCheck={false} />
          <Input value={addColumn?.comment ?? ''} onChange={(event) => setAddColumn((current) => (current ? { ...current, comment: event.target.value } : current))} placeholder="注释（可选）" />
          <label><input type="checkbox" checked={addColumn?.cascade} onChange={(event) => setAddColumn((current) => (current ? { ...current, cascade: event.target.checked } : current))} /> CASCADE</label>
          <div className="modal-actions">
            <Button onClick={() => setAddColumn(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitAddColumn()}>添加</Button>
          </div>
        </Space>
      </Modal>

      <Modal title="重命名 Hive 表" open={Boolean(renameTable)} onCancel={() => setRenameTable(undefined)} footer={null} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Input value={renameTable?.newName ?? ''} onChange={(event) => setRenameTable((current) => (current ? { ...current, newName: event.target.value } : current))} placeholder="新表名" />
          <Input value={renameTable?.newDatabase ?? ''} onChange={(event) => setRenameTable((current) => (current ? { ...current, newDatabase: event.target.value } : current))} placeholder="新数据库（留空保持当前库）" />
          <div className="modal-actions">
            <Button onClick={() => setRenameTable(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitRenameTable()}>重命名</Button>
          </div>
        </Space>
      </Modal>

      <Modal title="插入 Hive 数据" open={Boolean(insertRows)} onCancel={() => setInsertRows(undefined)} footer={null} width={680} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Typography.Text>数据行（JSON 数组，每行是 列名→值 对象；目标表：{selectedDb}.{selectedTable}）</Typography.Text>
          <Input.TextArea rows={8} value={insertRows?.rows ?? ''} onChange={(event) => setInsertRows((current) => (current ? { ...current, rows: event.target.value } : current))} className="code-editor" spellCheck={false} />
          <Typography.Text>分区键值（JSON 对象；分区表如 {`{"dt":"2026-01-01"}`}）</Typography.Text>
          <Input.TextArea rows={3} value={insertRows?.partition ?? ''} onChange={(event) => setInsertRows((current) => (current ? { ...current, partition: event.target.value } : current))} className="code-editor" spellCheck={false} />
          <Alert type="warning" showIcon message={`将向 ${selectedDb}.${selectedTable} 写入数据，提交前请确认目标表`} />
          <div className="modal-actions">
            <Button onClick={() => setInsertRows(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitInsertRows()}>确认写入</Button>
          </div>
        </Space>
      </Modal>

      <Modal title="添加 Hive 分区" open={Boolean(addPartition)} onCancel={() => setAddPartition(undefined)} footer={null} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Typography.Text>分区键值（JSON 对象，值会作为字符串字面量）</Typography.Text>
          <Input.TextArea rows={4} value={addPartition?.partition ?? ''} onChange={(event) => setAddPartition((current) => (current ? { ...current, partition: event.target.value } : current))} className="code-editor" spellCheck={false} />
          <Input value={addPartition?.location ?? ''} onChange={(event) => setAddPartition((current) => (current ? { ...current, location: event.target.value } : current))} placeholder="LOCATION（可选）" />
          <div className="modal-actions">
            <Button onClick={() => setAddPartition(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitAddPartition()}>添加分区</Button>
          </div>
        </Space>
      </Modal>

      <Modal title={confirmState?.title} open={Boolean(confirmState)} onCancel={() => setConfirmState(undefined)} footer={null} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Alert type="warning" showIcon message={confirmState?.description} />
          <Typography.Text>请输入 <Typography.Text code>{confirmState?.expected}</Typography.Text> 以确认</Typography.Text>
          <Input value={confirmText} onChange={(event) => setConfirmText(event.target.value)} onPressEnter={() => void submitConfirm()} placeholder={confirmState?.expected} />
          <div className="modal-actions">
            <Button onClick={() => setConfirmState(undefined)}>取消</Button>
            <Button type="primary" danger disabled={confirmText !== confirmState?.expected} onClick={() => void submitConfirm()}>确认执行</Button>
          </div>
        </Space>
      </Modal>
    </div>
  );
}
