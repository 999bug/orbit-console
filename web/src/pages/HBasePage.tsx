import {
  DatabaseOutlined,
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  ReloadOutlined,
  SearchOutlined,
  TableOutlined,
} from '@ant-design/icons';
import { Alert, App, Button, Card, Input, InputNumber, Modal, Space, Table, Tabs, Tag, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useState } from 'react';
import { PageState } from '@/components/PageState';
import { DataSourceSectionNav } from '@/components/workbench/DataSourceSectionNav';
import { DataSourceTargetBar } from '@/components/workbench/DataSourceTargetBar';
import { useDataSourceTargets } from '@/components/workbench/useDataSourceTargets';
import type { HBaseNamespaceList, HBaseRow, HBaseScanResult, HBaseTableDescribe, HBaseTableInfo, HBaseTableList } from '@/types';

interface ConfirmState {
  title: string;
  description: string;
  expected: string;
  action: () => Promise<void>;
}

interface PutRowState {
  rowKey: string;
  cells: string;
  encoding?: 'utf8' | 'base64';
}

function errorText(reason: unknown, fallback: string): string {
  return reason instanceof Error ? reason.message : fallback;
}

function parseCells(text: string): { family: string; qualifier: string; value: string }[] {
  return text.split(/\r?\n/).map((line) => line.trim()).filter(Boolean).map((line) => {
    const equals = line.indexOf('=');
    if (equals <= 0) throw new Error(`无法解析单元格：${line}，格式应为 family:qualifier=value`);
    const left = line.slice(0, equals);
    const value = line.slice(equals + 1);
    const colon = left.indexOf(':');
    if (colon <= 0 || colon === left.length - 1) throw new Error(`缺少列族或列限定符：${line}`);
    return { family: left.slice(0, colon).trim(), qualifier: left.slice(colon + 1).trim(), value };
  });
}

export function HBasePage() {
  const targets = useDataSourceTargets('hbase');
  const { message } = App.useApp();
  const [namespaces, setNamespaces] = useState<string[]>([]);
  const [selectedNs, setSelectedNs] = useState<string>('default');
  const [tables, setTables] = useState<HBaseTableInfo[]>([]);
  const [selectedTable, setSelectedTable] = useState<HBaseTableInfo>();
  const [describe, setDescribe] = useState<HBaseTableDescribe>();
  const [scanResult, setScanResult] = useState<HBaseScanResult>();
  const [prefix, setPrefix] = useState('');
  const [startRow, setStartRow] = useState('');
  const [stopRow, setStopRow] = useState('');
  const [limit, setLimit] = useState(100);
  const [loading, setLoading] = useState(false);
  const [detailLoading, setDetailLoading] = useState(false);
  const [error, setError] = useState<string>();
  const [activeTab, setActiveTab] = useState('data');
  const [createNamespace, setCreateNamespace] = useState<string>();
  const [createTable, setCreateTable] = useState<{ table: string; families: string; splitKeys: string }>();
  const [putRow, setPutRow] = useState<PutRowState>();
  const [deleteRowTarget, setDeleteRowTarget] = useState<HBaseRow>();
  const [confirmState, setConfirmState] = useState<ConfirmState>();
  const [confirmText, setConfirmText] = useState('');

  const run = useCallback(async <T,>(label: string, operation: string, payload: unknown): Promise<T> => {
    if (!targets.canOperate || targets.clusterId === undefined) throw new Error('请先选择 HBase 集群和在线 Worker');
    return targets.run<T>(targets.clusterId, label, operation, payload);
  }, [targets]);

  const loadTables = useCallback(async (namespace: string) => {
    if (!targets.canOperate) return;
    try {
      const result = await run<HBaseTableList>('加载 HBase 表清单', 'hbase.tables.list', { namespace });
      setTables(result.tables);
    } catch (reason) {
      setTables([]);
      message.error(errorText(reason, 'HBase 表清单加载失败'));
    }
  }, [message, run, targets.canOperate]);

  const loadNamespaces = useCallback(async (preferredNs?: string) => {
    if (!targets.canOperate) return;
    setLoading(true);
    setError(undefined);
    try {
      const result = await run<HBaseNamespaceList>('加载 HBase 命名空间', 'hbase.namespaces.list', {});
      setNamespaces(result.namespaces);
      const nextNs = preferredNs && result.namespaces.includes(preferredNs)
        ? preferredNs
        : result.namespaces.includes(selectedNs) ? selectedNs : (result.namespaces.find((item) => item === 'default') ?? result.namespaces[0]);
      if (nextNs) {
        setSelectedNs(nextNs);
        await loadTables(nextNs);
      }
    } catch (reason) {
      setError(errorText(reason, 'HBase 命名空间加载失败'));
      setNamespaces([]);
    } finally {
      setLoading(false);
    }
  }, [loadTables, run, selectedNs, targets.canOperate]);

  useEffect(() => {
    if (targets.canOperate) void loadNamespaces();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [targets.canOperate, targets.clusterId, targets.workerId]);

  const scanTable = async (target = selectedTable) => {
    if (!target || !targets.canOperate) return;
    setDetailLoading(true);
    try {
      const payload: Record<string, unknown> = {
        namespace: target.namespace,
        table: target.name,
        limit,
      };
      if (prefix.trim()) payload.prefix = prefix.trim();
      if (startRow.trim()) payload.start_row = startRow.trim();
      if (stopRow.trim()) payload.stop_row = stopRow.trim();
      const result = await run<HBaseScanResult>('扫描 HBase 数据', 'hbase.rows.scan', payload);
      setScanResult(result);
    } catch (reason) {
      message.error(errorText(reason, 'HBase 扫描失败'));
    } finally {
      setDetailLoading(false);
    }
  };

  const openTable = async (table: HBaseTableInfo) => {
    setSelectedTable(table);
    setDescribe(undefined);
    setScanResult(undefined);
    setActiveTab('data');
    setDetailLoading(true);
    try {
      const detail = await run<HBaseTableDescribe>('读取 HBase 表结构', 'hbase.table.describe', {
        namespace: table.namespace,
        table: table.name,
      });
      setDescribe(detail);
      await scanTable(table);
    } catch (reason) {
      message.error(errorText(reason, '读取表结构失败'));
    } finally {
      setDetailLoading(false);
    }
  };

  const selectNamespace = (namespace: string) => {
    setSelectedNs(namespace);
    setSelectedTable(undefined);
    setDescribe(undefined);
    setScanResult(undefined);
    void loadTables(namespace);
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

  const executeAction = async (label: string, operation: string, payload: unknown, success: string) => {
    try {
      await run(label, operation, payload);
      message.success(success);
      return true;
    } catch (reason) {
      message.error(errorText(reason, `${label}失败`));
      return false;
    }
  };

  const submitCreateNamespace = async () => {
    if (!createNamespace?.trim()) return;
    const namespace = createNamespace.trim();
    if (await executeAction('创建 HBase 命名空间', 'hbase.namespace.create', { namespace }, '命名空间已创建')) {
      setCreateNamespace(undefined);
      await loadNamespaces(namespace);
    }
  };

  const submitCreateTable = async () => {
    if (!selectedNs || !createTable?.table.trim()) return;
    try {
      const families = createTable.families.split(/\r?\n/).map((line) => line.trim()).filter(Boolean).map((line) => {
        const [name, maxVersions] = line.split(/\s+/);
        if (!name) throw new Error(`无效列族定义：${line}`);
        const family: Record<string, unknown> = { name };
        if (maxVersions) {
          const parsed = Number(maxVersions);
          if (!Number.isInteger(parsed) || parsed < 1) throw new Error(`max_versions 无效：${line}`);
          family.max_versions = parsed;
        }
        return family;
      });
      if (!families.length) throw new Error('请至少填写一个列族');
      const splitKeys = createTable.splitKeys.split(/[\n,，]/).map((item) => item.trim()).filter(Boolean);
      await run('创建 HBase 表', 'hbase.table.create', {
        namespace: selectedNs,
        table: createTable.table.trim(),
        column_families: families,
        split_keys: splitKeys,
      });
      message.success('HBase 表已创建');
      const tableName = createTable.table.trim();
      setCreateTable(undefined);
      await loadTables(selectedNs);
      await openTable({ namespace: selectedNs, name: tableName, full_name: `${selectedNs}:${tableName}` });
    } catch (reason) {
      message.error(errorText(reason, '创建 HBase 表失败'));
    }
  };

  const dropNamespace = () => {
    if (!selectedNs) return;
    const namespace = selectedNs;
    askConfirm(`删除命名空间「${namespace}」`, '只能删除空命名空间；系统命名空间不可删除。', namespace, async () => {
      if (await executeAction('删除 HBase 命名空间', 'hbase.namespace.delete', { namespace, confirm: namespace }, '命名空间已删除')) {
        setSelectedTable(undefined);
        setSelectedNs('default');
        await loadNamespaces('default');
      }
    });
  };

  const dropTable = () => {
    if (!selectedTable) return;
    const fullName = selectedTable.full_name;
    askConfirm(`删除表「${fullName}」`, '将先禁用表再删除（disable + delete），数据与元数据都会删除。', fullName, async () => {
      if (await executeAction('删除 HBase 表', 'hbase.table.drop', {
        namespace: selectedTable.namespace, table: selectedTable.name, confirm: fullName,
      }, 'HBase 表已删除')) {
        setSelectedTable(undefined);
        setDescribe(undefined);
        setScanResult(undefined);
        await loadTables(selectedNs);
      }
    });
  };

  const truncateTable = () => {
    if (!selectedTable) return;
    const fullName = selectedTable.full_name;
    askConfirm(`清空表「${fullName}」`, '将删除并重建表结构，表数据会被清空，预分区设置可能丢失。', fullName, async () => {
      if (await executeAction('清空 HBase 表', 'hbase.table.truncate', {
        namespace: selectedTable.namespace, table: selectedTable.name, confirm: fullName,
      }, 'HBase 表已清空')) {
        await scanTable();
      }
    });
  };

  const submitPutRow = async () => {
    if (!selectedTable || !putRow) return;
    try {
      if (!putRow.rowKey.trim()) throw new Error('请输入 row_key');
      const cells = parseCells(putRow.cells).map((cell) => ({
        ...cell,
        encoding: putRow.encoding ?? 'utf8',
      }));
      if (!cells.length) throw new Error('请至少填写一个单元格');
      await run('写入 HBase 行', 'hbase.rows.put', {
        namespace: selectedTable.namespace,
        table: selectedTable.name,
        rows: [{ row_key: putRow.rowKey.trim(), encoding: putRow.encoding ?? 'utf8', cells }],
        confirm: selectedTable.full_name,
      });
      message.success('HBase 行已写入');
      setPutRow(undefined);
      await scanTable();
    } catch (reason) {
      message.error(errorText(reason, '写入 HBase 行失败'));
    }
  };

  const submitDeleteRow = async () => {
    if (!selectedTable || !deleteRowTarget) return;
    try {
      await run('删除 HBase 行', 'hbase.rows.delete', {
        namespace: selectedTable.namespace,
        table: selectedTable.name,
        row_key: deleteRowTarget.row_key,
        confirm: selectedTable.full_name,
      });
      message.success('HBase 行已删除');
      setDeleteRowTarget(undefined);
      await scanTable();
    } catch (reason) {
      message.error(errorText(reason, '删除 HBase 行失败'));
    }
  };

  const rowColumns: ColumnsType<HBaseRow> = [
    { title: 'Row Key', dataIndex: 'row_key', width: 240, render: (value: string) => <span className="mono path-text">{value}</span> },
    {
      title: 'Cells',
      key: 'cells',
      render: (_, row) => (
        <Space size={[4, 4]} wrap>
          {row.cells.map((cell, index) => (
            <Tag key={`${cell.family}:${cell.qualifier}:${cell.timestamp}:${index}`} color="geekblue">
              {cell.family}:{cell.qualifier} = {cell.value || '（空）'}
            </Tag>
          ))}
        </Space>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 170,
      render: (_, row) => (
        <Space size={0}>
          <Button type="link" size="small" icon={<EditOutlined />} onClick={() => setPutRow({
            rowKey: row.row_key,
            cells: row.cells.map((cell) => `${cell.family}:${cell.qualifier}=${cell.value}`).join('\n'),
            encoding: 'utf8',
          })}>编辑</Button>
          <Button type="link" size="small" danger icon={<DeleteOutlined />} onClick={() => setDeleteRowTarget(row)}>删除</Button>
        </Space>
      ),
    },
  ];

  const selectedFullName = selectedTable?.full_name ?? '';
  const canModifyNamespace = selectedNs && selectedNs !== 'default' && selectedNs !== 'hbase';

  return (
    <div>
      <div className="page-header">
        <div>
          <Typography.Title level={2} className="page-header__title">HBase 表</Typography.Title>
          <Typography.Text type="secondary">命名空间、表结构、行级读写扫描与定时测试动作，兼容 CDH6 / CDP7 / FI6.5.1 / Apache</Typography.Text>
        </div>
        <Button icon={<ReloadOutlined />} loading={loading} disabled={!targets.canOperate || Boolean(targets.busyOperation)}
          onClick={() => void loadNamespaces(selectedNs)}>刷新</Button>
      </div>
      <DataSourceSectionNav type="hbase" />
      <DataSourceTargetBar targets={targets} />

      <div className="split-workbench section-gap">
        <Card className="content-card split-workbench__side" variant="borderless" title={<Space><DatabaseOutlined />命名空间</Space>}
          extra={<Button size="small" type="primary" ghost icon={<PlusOutlined />} disabled={!targets.canOperate} onClick={() => setCreateNamespace('')}>新建</Button>}>
          <PageState loading={loading && !namespaces.length} error={error} empty={!loading && !error && namespaces.length === 0}
            emptyDescription="没有可访问的 HBase 命名空间" onRetry={() => void loadNamespaces()}>
            <div className="entity-list">
              {namespaces.map((namespace) => (
                <button key={namespace} type="button" className={`entity-list__item${selectedNs === namespace ? ' is-active' : ''}`}
                  onClick={() => selectNamespace(namespace)}>{namespace}</button>
              ))}
            </div>
          </PageState>
          {selectedNs && (
            <div className="side-section">
              <div className="side-section__header">
                <Typography.Text strong>表 · {selectedNs}</Typography.Text>
                <Space size={4}>
                  <Button size="small" type="primary" ghost icon={<PlusOutlined />} disabled={!targets.canOperate}
                    onClick={() => setCreateTable({ table: '', families: 'cf 1', splitKeys: '' })}>建表</Button>
                  {canModifyNamespace && <Button size="small" danger icon={<DeleteOutlined />} disabled={!targets.canOperate} onClick={dropNamespace}>删命名空间</Button>}
                </Space>
              </div>
              <div className="entity-list entity-list--tables">
                {tables.length === 0 ? <Typography.Text type="secondary" className="tiny-text">该命名空间下暂无表</Typography.Text> : tables.map((table) => (
                  <button key={table.full_name} type="button"
                    className={`entity-list__item${selectedTable?.full_name === table.full_name ? ' is-active' : ''}`}
                    onClick={() => void openTable(table)}>
                    <TableOutlined /> {table.name}
                  </button>
                ))}
              </div>
            </div>
          )}
        </Card>

        <Card className="content-card split-workbench__main" variant="borderless"
          title={selectedTable ? <Space><TableOutlined />{selectedFullName}</Space> : <Space><TableOutlined />表工作区</Space>}
          extra={selectedTable && (
            <Space wrap>
              <Button size="small" icon={<PlusOutlined />} onClick={() => setPutRow({ rowKey: '', cells: `${describe?.column_families[0]?.name ?? 'cf'}:v=`, encoding: 'utf8' })}>写行</Button>
              <Button size="small" danger icon={<DeleteOutlined />} onClick={truncateTable}>清空表</Button>
              <Button size="small" danger icon={<DeleteOutlined />} onClick={dropTable}>删除表</Button>
              <Button size="small" icon={<ReloadOutlined />} loading={detailLoading} onClick={() => void scanTable()}>刷新</Button>
            </Space>
          )}>
          <PageState loading={detailLoading && !describe} empty={!selectedTable} emptyDescription="从左侧选择命名空间和表，或先创建命名空间/表"
            onRetry={() => selectedTable && void openTable(selectedTable)}>
            {selectedTable && (
              <Tabs activeKey={activeTab} onChange={setActiveTab} className="kudu-detail-tabs" items={[
                {
                  key: 'data',
                  label: '数据',
                  children: (
                    <Space direction="vertical" className="full-width" size="middle">
                      <div className="workbench-toolbar">
                        <Space wrap>
                          <Input value={prefix} onChange={(event) => setPrefix(event.target.value)} placeholder="Row Key 前缀" style={{ width: 170 }} allowClear />
                          <Input value={startRow} onChange={(event) => setStartRow(event.target.value)} placeholder="起始 Row（可选）" style={{ width: 170 }} allowClear />
                          <Input value={stopRow} onChange={(event) => setStopRow(event.target.value)} placeholder="结束 Row（不含）" style={{ width: 170 }} allowClear />
                          <InputNumber min={1} max={500} value={limit} onChange={(value) => setLimit(Number(value ?? 100))} addonBefore="条数" />
                          <Button type="primary" icon={<SearchOutlined />} loading={detailLoading} onClick={() => void scanTable()}>扫描</Button>
                        </Space>
                        {scanResult?.truncated && <Tag color="orange">结果已截断</Tag>}
                      </div>
                      <Table<HBaseRow>
                        rowKey="row_key"
                        size="small"
                        columns={rowColumns}
                        dataSource={scanResult?.rows ?? []}
                        loading={detailLoading}
                        pagination={{ pageSize: 20, showSizeChanger: false }}
                        scroll={{ x: 900 }}
                        locale={{ emptyText: '没有匹配的行' }}
                      />
                    </Space>
                  ),
                },
                {
                  key: 'structure',
                  label: '结构',
                  children: describe ? (
                    <Table
                      rowKey="name"
                      size="small"
                      pagination={false}
                      dataSource={describe.column_families}
                      columns={[
                        { title: '列族', dataIndex: 'name', render: (value: string) => <span className="mono">{value}</span> },
                        { title: '最大版本', dataIndex: 'max_versions', width: 100 },
                        { title: '最小版本', dataIndex: 'min_versions', width: 100 },
                        { title: 'TTL', dataIndex: 'time_to_live', width: 120 },
                        { title: '压缩', dataIndex: 'compression', width: 110 },
                        { title: 'Bloom', dataIndex: 'bloom_filter', width: 110 },
                        { title: 'Block Size', dataIndex: 'block_size', width: 120 },
                      ]}
                    />
                  ) : <Typography.Text type="secondary">暂无结构信息</Typography.Text>,
                },
              ]} />
            )}
          </PageState>
        </Card>
      </div>

      <Modal title="新建 HBase 命名空间" open={createNamespace !== undefined} onCancel={() => setCreateNamespace(undefined)} footer={null} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Input value={createNamespace ?? ''} onChange={(event) => setCreateNamespace(event.target.value)} placeholder="命名空间名称，如 orbit_test" />
          <div className="modal-actions">
            <Button onClick={() => setCreateNamespace(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitCreateNamespace()}>创建</Button>
          </div>
        </Space>
      </Modal>

      <Modal title={`在 ${selectedNs} 创建 HBase 表`} open={Boolean(createTable)} onCancel={() => setCreateTable(undefined)} footer={null} width={620} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Input value={createTable?.table ?? ''} onChange={(event) => setCreateTable((current) => (current ? { ...current, table: event.target.value } : current))} placeholder="表名" />
          <Typography.Text>列族（每行一个：family [max_versions]）</Typography.Text>
          <Input.TextArea rows={4} value={createTable?.families ?? ''} onChange={(event) => setCreateTable((current) => (current ? { ...current, families: event.target.value } : current))} className="code-editor" spellCheck={false} />
          <Typography.Text>预分区 Split Keys（可选，每行一个字符串）</Typography.Text>
          <Input.TextArea rows={2} value={createTable?.splitKeys ?? ''} onChange={(event) => setCreateTable((current) => (current ? { ...current, splitKeys: event.target.value } : current))} className="code-editor" placeholder="m" spellCheck={false} />
          <div className="modal-actions">
            <Button onClick={() => setCreateTable(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitCreateTable()}>创建表</Button>
          </div>
        </Space>
      </Modal>

      <Modal title={`写入 HBase 行 · ${selectedFullName}`} open={Boolean(putRow)} onCancel={() => setPutRow(undefined)} footer={null} width={640} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Input value={putRow?.rowKey ?? ''} onChange={(event) => setPutRow((current) => (current ? { ...current, rowKey: event.target.value } : current))} placeholder="row_key" spellCheck={false} />
          <Typography.Text>单元格（每行一个：family:qualifier=value）</Typography.Text>
          <Input.TextArea rows={8} value={putRow?.cells ?? ''} onChange={(event) => setPutRow((current) => (current ? { ...current, cells: event.target.value } : current))} className="code-editor" spellCheck={false} />
          <Alert type="warning" showIcon message={`将写入表 ${selectedFullName}；同一列的新值会追加版本或覆盖最新值`} />
          <div className="modal-actions">
            <Button onClick={() => setPutRow(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitPutRow()}>写入</Button>
          </div>
        </Space>
      </Modal>

      <Modal title="删除 HBase 行" open={Boolean(deleteRowTarget)} onCancel={() => setDeleteRowTarget(undefined)} footer={null} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Alert type="warning" showIcon message={`将删除表 ${selectedFullName} 中的整行数据`} description={<span className="mono">{deleteRowTarget?.row_key}</span>} />
          <div className="modal-actions">
            <Button onClick={() => setDeleteRowTarget(undefined)}>取消</Button>
            <Button type="primary" danger onClick={() => void submitDeleteRow()}>确认删除</Button>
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
