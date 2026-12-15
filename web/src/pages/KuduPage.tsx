import {
  ApiOutlined,
  DatabaseOutlined,
  DeleteOutlined,
  DownOutlined,
  EditOutlined,
  PlusOutlined,
  ReloadOutlined,
  SearchOutlined,
  TableOutlined,
  ThunderboltOutlined,
} from '@ant-design/icons';
import {
  Alert,
  App,
  Button,
  Card,
  Checkbox,
  Col,
  Descriptions,
  Dropdown,
  Empty,
  Form,
  Input,
  Modal,
  Pagination,
  Row,
  Select,
  Space,
  Table,
  Tabs,
  Tag,
  Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { AddColumnModal } from '@/components/kudu/AddColumnModal';
import { AdvancedTab } from '@/components/kudu/AdvancedTab';
import { AutoCreateTablesModal } from '@/components/kudu/AutoCreateTablesModal';
import { CreateTableModal } from '@/components/kudu/CreateTableModal';
import { DropPatternModal } from '@/components/kudu/DropPatternModal';
import { KuduSectionNav } from '@/components/kudu/KuduSectionNav';
import { PartitionTab } from '@/components/kudu/PartitionTab';
import { RowEditorDrawer } from '@/components/kudu/RowEditorDrawer';
import type { RowMutationPayload } from '@/components/kudu/RowEditorDrawer';
import { PageState } from '@/components/PageState';
import { StatusTag } from '@/components/StatusTag';
import { api, partialMutationResult, runJob } from '@/lib/api';
import { formatBytes, formatCount, kuduCellDisplay } from '@/lib/format';
import { createIdempotencyKey, isKuduWorker, isSystemTableSummary, KUDU_OPERATIONS } from '@/lib/kudu';
import type {
  Cluster,
  Job,
  KuduAutoCreateRequest,
  KuduAutoCreateResult,
  KuduClusterStatus,
  KuduColumnDef,
  KuduCreateTableRequest,
  KuduFilterSpec,
  KuduMutationResult,
  KuduProbeResult,
  KuduQueryResponse,
  KuduRow,
  KuduTableDetail,
  KuduTableList,
  KuduTableSummary,
  Worker,
} from '@/types';

interface QueryFilter {
  column: string;
  op: string;
  value: string;
}

interface RowEditorState {
  mode: 'create' | 'edit';
  row?: KuduRow;
}

function errorText(reason: unknown, fallback: string): string {
  return reason instanceof Error ? reason.message : fallback;
}

function isAbort(reason: unknown): boolean {
  return reason instanceof DOMException && reason.name === 'AbortError';
}

function savedNumber(key: string): number | undefined {
  try {
    const value = Number(localStorage.getItem(key));
    return Number.isInteger(value) && value > 0 ? value : undefined;
  } catch {
    return undefined;
  }
}

function saveNumber(key: string, value?: number) {
  try {
    if (value === undefined) localStorage.removeItem(key);
    else localStorage.setItem(key, String(value));
  } catch {
    // Storage is optional; the current session still works without it.
  }
}

function filterOperations(column?: KuduColumnDef): string[] {
  if (!column) return ['EQ'];
  if (column.type === 'BOOL') return ['EQ', 'NE'];
  if (column.type === 'BINARY') return ['EQ', 'NE', 'IS_NULL', 'IS_NOT_NULL'];
  if (column.type === 'STRING' || column.type === 'VARCHAR') {
    return ['EQ', 'NE', 'LT', 'LTE', 'GT', 'GTE', 'IN', 'PREFIX', 'IS_NULL', 'IS_NOT_NULL'];
  }
  return ['EQ', 'NE', 'LT', 'LTE', 'GT', 'GTE', 'IN', 'IS_NULL', 'IS_NOT_NULL'];
}

function needsFilterValue(op: string): boolean {
  return op !== 'IS_NULL' && op !== 'IS_NOT_NULL';
}

function columnAttributes(column: KuduColumnDef): string {
  if (column.type === 'DECIMAL') return `precision ${column.precision ?? '?'} / scale ${column.scale ?? 0}`;
  if (column.type === 'VARCHAR') return `length ${column.length ?? '?'}`;
  if (column.blockSizeBytes) return `block ${column.blockSizeBytes} B`;
  return '—';
}

function KuduCell({ value, type }: { value: unknown; type?: string }) {
  const display = kuduCellDisplay(value, type);
  if (display.text === 'NULL') return <Typography.Text type="secondary" className="mono">NULL</Typography.Text>;
  return (
    <Typography.Text
      className={display.numeric ? 'mono' : undefined}
      ellipsis={{ tooltip: display.title }}
      title={display.title}
      style={{ maxWidth: 360 }}
    >
      {display.text}
    </Typography.Text>
  );
}

export function KuduPage() {
  const { message, modal } = App.useApp();
  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [workers, setWorkers] = useState<Worker[]>([]);
  const [metadataLoading, setMetadataLoading] = useState(true);
  const [metadataReady, setMetadataReady] = useState(false);
  const [metadataError, setMetadataError] = useState<string>();
  const [clusterId, setClusterId] = useState<number | undefined>(() => savedNumber('orbit.kudu.cluster'));
  const [workerId, setWorkerId] = useState<number | undefined>(() => savedNumber('orbit.kudu.worker'));
  const [statusResult, setStatusResult] = useState<KuduClusterStatus>();
  const [statusError, setStatusError] = useState<string>();
  const [probeResult, setProbeResult] = useState<KuduProbeResult>();
  const [probeError, setProbeError] = useState<string>();
  const [busyOperation, setBusyOperation] = useState<string>();
  const [activeJob, setActiveJob] = useState<Job>();
  const activeController = useRef<AbortController | undefined>(undefined);
  const operationSequence = useRef(0);
  const tablesRequest = useRef(0);
  const detailRequest = useRef(0);
  const queryRequest = useRef(0);

  const [tableList, setTableList] = useState<KuduTableList>();
  const [tablesLoading, setTablesLoading] = useState(false);
  const [tablesError, setTablesError] = useState<string>();
  const [tableSearch, setTableSearch] = useState('');
  const [dbFilter, setDbFilter] = useState<string>();
  const [selectedTable, setSelectedTable] = useState<string>();
  const [detail, setDetail] = useState<KuduTableDetail>();
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<string>();
  const [activeTab, setActiveTab] = useState('data');

  const [filters, setFilters] = useState<QueryFilter[]>([]);
  const [limit, setLimit] = useState(100);
  const [offset, setOffset] = useState(0);
  const [queryResult, setQueryResult] = useState<KuduQueryResponse>();
  const [queryLoading, setQueryLoading] = useState(false);
  const [queryError, setQueryError] = useState<string>();
  const [queried, setQueried] = useState(false);
  const [editor, setEditor] = useState<RowEditorState>();

  const [createOpen, setCreateOpen] = useState(false);
  const [autoCreateOpen, setAutoCreateOpen] = useState(false);
  const [addColumnOpen, setAddColumnOpen] = useState(false);
  const [renameOpen, setRenameOpen] = useState(false);
  const [renameTarget, setRenameTarget] = useState<string>();
  const [renameError, setRenameError] = useState<string>();
  const [renameForm] = Form.useForm<{ newName: string }>();
  const [dropTarget, setDropTarget] = useState<string>();
  const [dropConfirmation, setDropConfirmation] = useState('');
  const [dropAcknowledged, setDropAcknowledged] = useState(false);
  const [dropIdempotencyKey, setDropIdempotencyKey] = useState('');
  const [dropError, setDropError] = useState<string>();
  const [patternMode, setPatternMode] = useState<'prefix' | 'suffix' | null>(null);
  const [patternIdempotencyKey, setPatternIdempotencyKey] = useState('');

  const kuduClusters = useMemo(() => clusters.filter((cluster) => cluster.type === 'kudu' && cluster.enabled), [clusters]);
  const kuduWorkers = useMemo(() => workers.filter(isKuduWorker), [workers]);
  const selectedCluster = useMemo(() => kuduClusters.find((cluster) => cluster.id === clusterId), [kuduClusters, clusterId]);
  const selectedWorker = useMemo(() => kuduWorkers.find((worker) => worker.id === workerId), [kuduWorkers, workerId]);
  const canOperate = metadataReady && !metadataLoading && clusterId !== undefined && workerId !== undefined && !metadataError;
  const readOnly = detail?.systemTable === true;

  const loadMetadata = useCallback(() => {
    const controller = new AbortController();
    setMetadataLoading(true);
    setMetadataError(undefined);
    Promise.all([api.clusters('kudu', controller.signal), api.workers(controller.signal)])
      .then(([clusterData, workerData]) => {
        setClusters(clusterData);
        setWorkers(workerData);
        setMetadataReady(true);
        const enabledClusters = clusterData.filter((cluster) => cluster.type === 'kudu' && cluster.enabled);
        const onlineWorkers = workerData.filter(isKuduWorker);
        setClusterId((current) => enabledClusters.some((cluster) => cluster.id === current) ? current : enabledClusters[0]?.id);
        setWorkerId((current) => onlineWorkers.some((worker) => worker.id === current) ? current : onlineWorkers[0]?.id);
      })
      .catch((reason: unknown) => {
        if (!isAbort(reason)) setMetadataError(errorText(reason, '集群或 Worker 加载失败'));
      })
      .finally(() => {
        if (!controller.signal.aborted) setMetadataLoading(false);
      });
    return () => controller.abort();
  }, []);

  useEffect(() => loadMetadata(), [loadMetadata]);
  useEffect(() => saveNumber('orbit.kudu.cluster', clusterId), [clusterId]);
  useEffect(() => saveNumber('orbit.kudu.worker', workerId), [workerId]);
  useEffect(() => () => activeController.current?.abort(), []);

  const cancelOperation = useCallback(() => {
    activeController.current?.abort();
    activeController.current = undefined;
  }, []);

  const runOperation = useCallback(async <T,>(
    label: string,
    operation: string,
    payload: unknown,
    idempotencyKey?: string,
  ): Promise<T> => {
    if (!metadataReady) throw new Error('集群和 Worker 信息尚未加载完成');
    if (clusterId === undefined || workerId === undefined) throw new Error('请先选择集群和在线 Kudu Worker');
    if (activeController.current) throw new Error('已有任务正在执行，请等待完成');
    const controller = new AbortController();
    const sequence = ++operationSequence.current;
    activeController.current = controller;
    setBusyOperation(label);
    setActiveJob(undefined);
    try {
      return await runJob<T>(workerId, { cluster_id: clusterId, operation, payload }, {
        signal: controller.signal,
        onUpdate: setActiveJob,
        idempotencyKey,
      });
    } finally {
      if (operationSequence.current === sequence) {
        if (activeController.current === controller) activeController.current = undefined;
        setBusyOperation(undefined);
      }
    }
  }, [clusterId, metadataReady, workerId]);

  const openDropTable = (table: string) => {
    setDropTarget(table);
    setDropConfirmation('');
    setDropAcknowledged(false);
    setDropIdempotencyKey(createIdempotencyKey('drop-table'));
    setDropError(undefined);
  };

  const tableRows = useMemo(() => tableList?.dbs.flatMap((group) => group.tables) ?? [], [tableList]);
  const openPattern = (mode: 'prefix' | 'suffix') => {
    setPatternMode(mode);
    setPatternIdempotencyKey(createIdempotencyKey(mode));
  };
  const submitPattern = async (mode: 'prefix' | 'suffix', pattern: string) => {
    await runOperation(mode === 'prefix' ? '按前缀删表' : '按后缀删表', KUDU_OPERATIONS.tablesDrop, {
      mode: mode.toUpperCase(),
      value: pattern,
      confirm: pattern,
      acknowledge: true,
    }, patternIdempotencyKey);
    message.success(`已提交${mode === 'prefix' ? '前缀' : '后缀'}删除任务`);
    setPatternMode(null);
    setSelectedTable(undefined);
    setDetail(undefined);
    setQueryResult(undefined);
    await loadTables();
  };
  const filteredTables = useMemo(() => {
    const keyword = tableSearch.trim().toLowerCase();
    return tableRows.filter((table) => {
      if (dbFilter && table.db !== dbFilter) return false;
      return !keyword || [table.name, table.shortName, table.db].some((value) => value?.toLowerCase().includes(keyword));
    });
  }, [dbFilter, tableRows, tableSearch]);

  const loadTables = useCallback(async () => {
    const requestId = ++tablesRequest.current;
    cancelOperation();
    if (!metadataReady || clusterId === undefined || workerId === undefined) {
      setTableList(undefined);
      setTablesError(undefined);
      setTablesLoading(false);
      return;
    }
    setTablesLoading(true);
    setTablesError(undefined);
    try {
      const result = await runOperation<KuduTableList>('加载表清单', 'kudu.tables.list', {});
      setTableList(result);
    } catch (reason) {
      if (!isAbort(reason)) {
        setTablesError(errorText(reason, '表清单加载失败'));
        setTableList(undefined);
      }
    } finally {
      if (tablesRequest.current === requestId) setTablesLoading(false);
    }
  }, [cancelOperation, clusterId, metadataReady, runOperation, workerId]);

  useEffect(() => {
    setSelectedTable(undefined);
    setDetail(undefined);
    setDetailError(undefined);
    setTableList(undefined);
    setDbFilter(undefined);
    setQueryResult(undefined);
    setQueryError(undefined);
    setQueried(false);
    setFilters([]);
    setOffset(0);
    setActiveTab('data');
    setEditor(undefined);
    void loadTables();
    return cancelOperation;
  }, [cancelOperation, loadTables]);

  const queryTable = useCallback(async (
    table: string,
    schema: KuduTableDetail,
    nextFilters: QueryFilter[],
    nextLimit: number,
    nextOffset: number,
  ) => {
    const requestId = ++queryRequest.current;
    cancelOperation();
    setQueryLoading(true);
    setQueryError(undefined);
    setQueried(true);
    try {
      const builtFilters: KuduFilterSpec[] = [];
      for (const filter of nextFilters) {
        if (!filter.column || !filter.op) continue;
        if (!needsFilterValue(filter.op)) {
          builtFilters.push({ column: filter.column, op: filter.op });
          continue;
        }
        if (!filter.value.trim()) throw new Error(`条件 ${filter.column} 的值不能为空`);
        if (filter.op === 'IN') {
          const values = filter.value.split(',').map((value) => value.trim()).filter(Boolean);
          if (!values.length) throw new Error(`条件 ${filter.column} 的 IN 值不能为空`);
          builtFilters.push({ column: filter.column, op: filter.op, values });
        } else {
          builtFilters.push({ column: filter.column, op: filter.op, value: filter.value });
        }
      }
      const result = await runOperation<KuduQueryResponse>('查询表数据', 'kudu.table.query', {
        table,
        filters: builtFilters,
        limit: nextLimit,
        offset: nextOffset,
      });
      setQueryResult({ ...result, columns: result.columns ?? schema.columns, rows: result.rows ?? [] });
    } catch (reason) {
      if (!isAbort(reason)) {
        setQueryError(errorText(reason, '表数据查询失败'));
        setQueryResult(undefined);
      }
    } finally {
      if (queryRequest.current === requestId) setQueryLoading(false);
    }
  }, [cancelOperation, runOperation]);

  const loadDetail = useCallback(async (table: string, autoQuery = true) => {
    const requestId = ++detailRequest.current;
    cancelOperation();
    setSelectedTable(table);
    setDetail(undefined);
    setDetailLoading(true);
    setDetailError(undefined);
    try {
      const result = await runOperation<KuduTableDetail>('读取表结构', 'kudu.table.describe', { table });
      setDetail(result);
      if (detailRequest.current === requestId) setDetailLoading(false);
      if (autoQuery) await queryTable(table, result, filters, limit, offset);
    } catch (reason) {
      if (!isAbort(reason) && detailRequest.current === requestId) setDetailError(errorText(reason, '表结构加载失败'));
    } finally {
      if (detailRequest.current === requestId) setDetailLoading(false);
    }
  }, [cancelOperation, filters, limit, offset, queryTable, runOperation]);

  const openTable = useCallback((table: KuduTableSummary | string) => {
    const name = typeof table === 'string' ? table : table.name;
    setFilters([]);
    setLimit(100);
    setOffset(0);
    setQueryResult(undefined);
    setQueryError(undefined);
    setQueried(false);
    setActiveTab('data');
    void loadDetail(name, true);
  }, [loadDetail]);

  const changeCluster = (value?: number) => {
    cancelOperation();
    setClusterId(value);
    setStatusResult(undefined);
    setStatusError(undefined);
    setProbeResult(undefined);
    setProbeError(undefined);
  };

  const changeWorker = (value?: number) => {
    cancelOperation();
    setWorkerId(value);
  };

  const checkStatus = async () => {
    setStatusError(undefined);
    setStatusResult(undefined);
    try {
      const result = await runOperation<KuduClusterStatus>('检查集群状态', 'kudu.cluster.status', {});
      setStatusResult(result);
      if (!result.connected) message.warning('集群当前不可用');
    } catch (reason) {
      if (!isAbort(reason)) {
        const text = errorText(reason, '集群状态检查失败');
        setStatusError(text);
        message.error(text);
      }
    }
  };

  const testConnection = async () => {
    setProbeError(undefined);
    setProbeResult(undefined);
    try {
      const result = await runOperation<KuduProbeResult>('测试集群连接', 'kudu.cluster.test', {});
      setProbeResult(result);
      if (result.ok) message.success(`连接成功，发现 ${result.tableCount} 张表`);
      else message.error(result.error || '连接失败');
    } catch (reason) {
      if (!isAbort(reason)) {
        const text = errorText(reason, '连接测试失败');
        setProbeError(text);
        message.error(text);
      }
    }
  };

  const createTable = async (request: KuduCreateTableRequest) => {
    await runOperation('创建表', 'kudu.table.create', request);
    setCreateOpen(false);
    message.success(`建表任务已完成：${request.name}`);
    await loadTables();
  };

  const autoCreateTables = async (request: KuduAutoCreateRequest) => {
    const result = await runOperation<KuduAutoCreateResult>('自动建表', KUDU_OPERATIONS.autoCreateTables, request);
    setAutoCreateOpen(false);
    message.success(result.message || `已创建 ${result.created ?? 0} 张表并写入 ${result.inserted ?? 0} 行测试数据`);
    await loadTables();
  };

  const submitRename = async (values: { newName: string }) => {
    if (!renameTarget) return;
    const target = renameTarget;
    const newName = values.newName.trim();
    setRenameError(undefined);
    if (!newName || newName === target) {
      setRenameError('请输入不同的新表名（可包含 db 前缀）');
      return;
    }
    try {
      await runOperation('重命名表', 'kudu.table.rename', { table: target, newName });
      setRenameOpen(false);
      message.success(`表已重命名：${newName}`);
      await loadTables();
      if (selectedTable === target) {
        setQueryResult(undefined);
        setFilters([]);
        setOffset(0);
        await loadDetail(newName, false);
      }
    } catch (reason) {
      if (!isAbort(reason)) {
        const text = errorText(reason, '重命名失败');
        setRenameError(text);
        message.error(text);
      }
    }
  };

  const performDropTable = async () => {
    if (!dropTarget) return;
    if (dropConfirmation !== dropTarget || !dropAcknowledged) {
      setDropError('请原样输入完整表名并勾选不可恢复确认');
      return;
    }
    setDropError(undefined);
    try {
      await runOperation('删除表', 'kudu.table.drop', { table: dropTarget, confirm: dropConfirmation, acknowledge: true }, dropIdempotencyKey);
      message.success(`表已删除：${dropTarget}`);
      if (selectedTable === dropTarget) {
        setSelectedTable(undefined);
        setDetail(undefined);
        setQueryResult(undefined);
      }
      setDropTarget(undefined);
      setDropConfirmation('');
      setDropAcknowledged(false);
      await loadTables();
    } catch (reason) {
      if (!isAbort(reason)) {
        const text = errorText(reason, '删除表失败');
        setDropError(text);
        message.error(text);
      }
    }
  };

  const addColumn = async (column: KuduColumnDef) => {
    if (!selectedTable) return;
    await runOperation('添加列', 'kudu.table.columns.add', { table: selectedTable, column });
    setAddColumnOpen(false);
    message.success(`列已添加：${column.name}`);
    await loadDetail(selectedTable, true);
  };

  const dropColumn = (column: KuduColumnDef) => {
    if (!selectedTable) return;
    modal.confirm({
      title: `删除列「${column.name}」？`,
      content: '该列的数据将不可恢复，并会触发表结构重写。此操作无法撤销。',
      okText: '删除列',
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          await runOperation('删除列', 'kudu.table.columns.drop', { table: selectedTable, column: column.name });
          message.success(`列已删除：${column.name}`);
          await loadDetail(selectedTable, true);
        } catch (reason) {
          message.error(errorText(reason, '删除列失败'));
          throw reason;
        }
      },
    });
  };

  const saveRow = async (payload: RowMutationPayload) => {
    if (!selectedTable || !detail) return;
    let result: KuduMutationResult;
    try {
      result = await runOperation<KuduMutationResult>('提交行变更', 'kudu.rows.mutate', {
        table: selectedTable,
        ...payload,
        stopOnError: false,
      });
    } catch (reason) {
      const mutation = partialMutationResult(reason);
      if (!mutation) throw reason;
      result = mutation;
    }
    setEditor(undefined);
    if (result.failed > 0) {
      message.error(`${result.failed} 行失败：${result.errors?.[0]?.message || '请检查行数据'}`, 8);
    } else {
      const action = payload.op === 'DELETE' ? '删除' : payload.op === 'UPDATE' ? '更新' : '写入';
      message.success(`已${action} ${result.applied} 行`);
    }
    await queryTable(selectedTable, detail, filters, limit, offset);
  };

  const deleteRow = (row: KuduRow) => {
    if (!selectedTable || !detail) return;
    const keys = Object.fromEntries(detail.primaryKey.map((name) => [name, row[name]]));
    const keyText = detail.primaryKey.map((name) => `${name}=${String(row[name])}`).join(', ');
    modal.confirm({
      title: '删除 Kudu 行？',
      content: `将删除主键为 ${keyText} 的行，删除后不可恢复。`,
      okText: '删除行',
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          const result = await runOperation<KuduMutationResult>('删除行', 'kudu.rows.mutate', {
            table: selectedTable,
            op: 'DELETE',
            rows: [keys],
            stopOnError: false,
          });
          if (result.failed > 0) message.error(result.errors?.[0]?.message || '行删除失败');
          else message.success('已删除 1 行');
          await queryTable(selectedTable, detail, filters, limit, offset);
        } catch (reason) {
          const mutation = partialMutationResult(reason);
          if (mutation) {
            message.error(mutation.errors?.[0]?.message || '行删除失败');
            await queryTable(selectedTable, detail, filters, limit, offset);
            return;
          }
          message.error(errorText(reason, '行删除失败'));
          throw reason;
        }
      },
    });
  };

  const listColumns: ColumnsType<KuduTableSummary> = [
    {
      title: '表名',
      key: 'name',
      width: 250,
      render: (_, table) => (
        <div className="table-primary">
          <Button type="link" className="kudu-table-link" disabled={Boolean(busyOperation)} onClick={() => openTable(table)}><TableOutlined />{table.shortName || table.name}</Button>
          <span className="table-secondary mono">{table.name}</span>
        </div>
      ),
    },
    { title: '库 / 前缀', dataIndex: 'db', width: 130, render: (value?: string) => <span className="mono">{value || 'default'}</span> },
    { title: '列数', dataIndex: 'columnCount', width: 80, align: 'right', render: (value?: number) => formatCount(value) },
    { title: '行数（估算）', dataIndex: 'liveRowCount', width: 120, align: 'right', render: (value?: number) => formatCount(value) },
    {
      title: '磁盘占用',
      dataIndex: 'onDiskSize',
      width: 110,
      align: 'right',
      render: (value?: number) => value === undefined ? '—' : formatBytes(value),
    },
    {
      title: '操作',
      key: 'actions',
      width: 210,
      fixed: 'right',
      render: (_, table) => (
        <Space size={0} wrap>
          <Button type="link" size="small" disabled={Boolean(busyOperation)} onClick={() => openTable(table)}>打开</Button>
          <Button type="link" size="small" icon={<EditOutlined />} disabled={isSystemTableSummary(table) || !canOperate || Boolean(busyOperation)} onClick={() => { setRenameTarget(table.name); setRenameError(undefined); renameForm.setFieldsValue({ newName: '' }); setRenameOpen(true); }}>重命名</Button>
          <Button type="link" size="small" danger icon={<DeleteOutlined />} disabled={isSystemTableSummary(table) || !canOperate || Boolean(busyOperation)} onClick={() => openDropTable(table.name)}>删除</Button>
        </Space>
      ),
    },
  ];

  const queryColumns: ColumnsType<KuduRow> = (queryResult?.columns ?? detail?.columns ?? []).map((column) => ({
    title: (
      <div className="table-primary">
        <span className="mono">{column.name}{column.key && <Tag color="blue" className="kudu-pk-tag">PK</Tag>}</span>
        <span className="table-secondary mono">{column.type}</span>
      </div>
    ),
    key: column.name,
    width: 190,
    render: (_, row) => <KuduCell value={row[column.name]} type={column.type} />,
  }));
  if (detail) {
    queryColumns.push({
      title: '操作',
      key: 'row-actions',
      width: 150,
      fixed: 'right',
      render: (_, row) => (
        <Space size={0}>
          <Button type="link" size="small" disabled={readOnly || Boolean(busyOperation)} onClick={() => setEditor({ mode: 'edit', row })}>编辑</Button>
          <Button type="link" size="small" danger disabled={readOnly || Boolean(busyOperation)} onClick={() => deleteRow(row)}>删除</Button>
        </Space>
      ),
    });
  }

  const structureColumns: ColumnsType<KuduColumnDef> = [
    { title: '#', key: 'index', width: 55, render: (_, __, index) => index + 1 },
    {
      title: '列名',
      dataIndex: 'name',
      width: 190,
      render: (name: string, column) => <span className="mono">{name}{column.key && <Tag color="blue" className="kudu-pk-tag">PK</Tag>}</span>,
    },
    { title: '类型', dataIndex: 'type', width: 150, render: (type: string) => <Tag>{type}</Tag> },
    { title: '属性', key: 'attributes', width: 210, render: (_, column) => columnAttributes(column) },
    { title: '可空', dataIndex: 'nullable', width: 80, render: (value?: boolean) => value ? '是' : '否' },
    { title: '编码', dataIndex: 'encoding', width: 120, render: (value?: string) => <span className="mono">{value || '—'}</span> },
    { title: '压缩', dataIndex: 'compression', width: 120, render: (value?: string) => <span className="mono">{value || '—'}</span> },
    { title: '默认值', dataIndex: 'defaultValue', width: 150, render: (value?: string | null) => value === null || value === undefined ? <Typography.Text type="secondary" className="mono">NULL</Typography.Text> : <span className="mono">{value}</span> },
    { title: '注释', dataIndex: 'comment', width: 180, render: (value?: string) => value || '—' },
    {
      title: '操作',
      key: 'actions',
      width: 90,
      fixed: 'right',
      render: (_, column) => column.key ? <Typography.Text type="secondary" className="tiny-text">主键</Typography.Text> : <Button type="link" size="small" danger disabled={readOnly || !canOperate || Boolean(busyOperation)} onClick={() => dropColumn(column)}>删除</Button>,
    },
  ];

  const runCurrentQuery = () => {
    if (!busyOperation && selectedTable && detail) void queryTable(selectedTable, detail, filters, limit, offset);
  };

  return (
    <div>
      <div className="page-header">
        <div>
          <Typography.Title level={2} className="page-header__title">Kudu 工作台</Typography.Title>
          <Typography.Text type="secondary">检查表结构与分区，查询和变更数据，并跟踪每一次异步操作。</Typography.Text>
        </div>
        <Space wrap>
          <Link to="/clusters" className="ant-btn ant-btn-default"><DatabaseOutlined />集群与 Worker 管理</Link>
          <Button icon={<ReloadOutlined />} loading={metadataLoading} disabled={Boolean(busyOperation)} onClick={loadMetadata}>刷新集群 / Worker</Button>
        </Space>
      </div>

      <KuduSectionNav />
      <Card className="content-card kudu-connection-card" variant="borderless" title="连接与执行节点">
        {metadataError && <Alert className="section-gap-small" type="error" showIcon message={metadataError} action={<Button onClick={loadMetadata}>重试</Button>} />}
        <div className="kudu-connection-bar">
          <div className="kudu-select-field">
            <Typography.Text type="secondary">Kudu 集群</Typography.Text>
            <Select
              value={clusterId}
              loading={metadataLoading}
              placeholder="选择已启用集群"
              style={{ width: '100%' }}
              disabled={metadataLoading || !kuduClusters.length || Boolean(busyOperation)}
              onChange={changeCluster}
              options={kuduClusters.map((cluster) => ({ value: cluster.id, label: cluster.name }))}
            />
            {selectedCluster && <Typography.Text type="secondary" className="mono tiny-text path-text">{selectedCluster.config.masters}</Typography.Text>}
          </div>
          <div className="kudu-select-field">
            <Typography.Text type="secondary">Java Worker</Typography.Text>
            <Select
              value={workerId}
              loading={metadataLoading}
              placeholder="选择在线 Kudu Worker"
              style={{ width: '100%' }}
              disabled={metadataLoading || !kuduWorkers.length || Boolean(busyOperation)}
              onChange={changeWorker}
              options={kuduWorkers.map((worker) => ({ value: worker.id, label: `${worker.name}${worker.hostname ? ` · ${worker.hostname}` : ''}` }))}
            />
            {selectedWorker && <Typography.Text type="secondary" className="tiny-text">{selectedWorker.version || '版本未知'} · {selectedWorker.capabilities.join(', ')}</Typography.Text>}
          </div>
          <Space wrap>
            <Button icon={<ApiOutlined />} loading={busyOperation === '检查集群状态'} disabled={!canOperate || Boolean(busyOperation)} onClick={() => void checkStatus()}>检查状态</Button>
            <Button loading={busyOperation === '测试集群连接'} disabled={!canOperate || Boolean(busyOperation)} onClick={() => void testConnection()}>测试连接</Button>
          </Space>
        </div>
        {!metadataLoading && !metadataError && !kuduClusters.length && <Alert className="section-gap-small" type="warning" showIcon message="没有已启用的 Kudu 集群" description={<Link to="/clusters">前往添加集群配置</Link>} />}
        {!metadataLoading && !metadataError && !kuduWorkers.length && <Alert className="section-gap-small" type="warning" showIcon message="没有在线且具备 Kudu 能力的 Worker" description="请先启动 Java Worker 并完成注册，然后刷新此页面。" />}
        {busyOperation && activeJob && (
          <Alert
            className="section-gap-small"
            type="info"
            showIcon
            message={`${busyOperation} · 任务 ${activeJob.id}`}
            description={<Space><StatusTag status={activeJob.status} /><Typography.Text type="secondary">控制平面正在轮询任务状态</Typography.Text></Space>}
          />
        )}
        {statusError && <Alert className="section-gap-small" type="error" showIcon message="集群状态检查失败" description={statusError} />}
        {probeError && <Alert className="section-gap-small" type="error" showIcon message="连接测试失败" description={probeError} />}
        {probeResult && (
          <Alert
            className="section-gap-small"
            type={probeResult.ok ? 'success' : 'error'}
            showIcon
            message={probeResult.ok ? '连接测试成功' : '连接测试失败'}
            description={probeResult.ok ? `${probeResult.tableCount} 张表 · ${probeResult.elapsedMs} ms` : probeResult.error || '无法连接 Kudu Master'}
          />
        )}
        {statusResult && (
          <Descriptions
            className="section-gap-small"
            size="small"
            bordered
            column={{ xs: 1, sm: 2, xl: 4 }}
            items={[
              { key: 'connected', label: '连接', children: <Tag color={statusResult.connected ? 'success' : 'error'}>{statusResult.connected ? '已连接' : '不可用'}</Tag> },
              { key: 'tables', label: '表数量', children: formatCount(statusResult.counts?.tables) },
              { key: 'tablet-servers', label: 'Tablet Server', children: `${statusResult.counts?.liveTabletServers ?? '—'} 在线 / ${statusResult.counts?.tabletServers ?? '—'}` },
              { key: 'version', label: 'Kudu 版本', children: <span className="mono">{statusResult.kuduVersion || '—'}</span> },
              { key: 'cluster-id', label: 'Cluster ID', children: <span className="mono path-text">{statusResult.clusterId || '—'}</span> },
              { key: 'web-ui', label: 'Master Web UI', children: statusResult.webUi?.available ? (statusResult.webUi.degraded ? '可用（降级）' : '可用') : '不可用' },
              { key: 'elapsed', label: '检查耗时', children: `${statusResult.elapsedMs ?? '—'} ms` },
            ]}
          />
        )}
      </Card>

      <Row gutter={[20, 20]} className="section-gap">
        <Col xs={24} lg={9}>
          <Card
            className="content-card kudu-table-list-card"
            variant="borderless"
            title="表清单"
            extra={(
              <Space>
                <Button icon={<ReloadOutlined />} size="small" loading={tablesLoading} disabled={Boolean(busyOperation)} onClick={() => void loadTables()}>刷新</Button>
                <Dropdown
                  trigger={['click']}
                  disabled={!canOperate || Boolean(busyOperation)}
                  menu={{
                    items: [
                      { key: 'prefix', icon: <DeleteOutlined />, label: '按前缀删除', danger: true },
                      { key: 'suffix', icon: <DeleteOutlined />, label: '按后缀删除', danger: true },
                    ],
                    onClick: ({ key }) => openPattern(key as 'prefix' | 'suffix'),
                  }}
                >
                  <Button danger size="small" disabled={!canOperate || Boolean(busyOperation)}>批量删除<DownOutlined /></Button>
                </Dropdown>
                <Button icon={<ThunderboltOutlined />} size="small" disabled={!canOperate || Boolean(busyOperation)} onClick={() => setAutoCreateOpen(true)}>自动建表</Button>
                <Button type="primary" icon={<PlusOutlined />} size="small" disabled={!canOperate || Boolean(busyOperation)} onClick={() => setCreateOpen(true)}>新建表</Button>
              </Space>
            )}
          >
            <div className="kudu-table-toolbar">
              <Input.Search
                allowClear
                placeholder="搜索表名或库"
                value={tableSearch}
                onChange={(event) => setTableSearch(event.target.value)}
                prefix={<SearchOutlined />}
                className="kudu-table-search"
              />
              <Select
                aria-label="按逻辑库筛选"
                allowClear
                placeholder="全部逻辑库"
                value={dbFilter}
                onChange={setDbFilter}
                style={{ width: 220 }}
                options={(tableList?.dbs ?? []).map((group) => ({ value: group.db, label: `${group.db} · ${group.tableCount}` }))}
              />
            </div>
            <Typography.Text type="secondary" className="kudu-list-caption">
              {dbFilter ? `${dbFilter} · ` : ''}共 {filteredTables.length} 张表{tableList?.statsSource === 'MASTER_METRICS' ? ' · 行数/大小来自 Master 估算' : ''}
            </Typography.Text>
            <PageState
              loading={tablesLoading}
              error={tablesError}
              empty={!tablesLoading && !tablesError && filteredTables.length === 0}
              emptyDescription={!canOperate ? '请先选择集群和 Worker' : tableSearch ? '没有匹配的表' : '集群中还没有表，可点击“新建表”'}
              onRetry={() => void loadTables()}
            >
              <Table<KuduTableSummary>
                rowKey="name"
                columns={listColumns}
                dataSource={filteredTables}
                size="small"
                scroll={{ x: 980 }}
                pagination={{ pageSize: 10, showSizeChanger: true, showTotal: (total) => `共 ${total} 张表` }}
                locale={{ emptyText: '暂无表' }}
              />
            </PageState>
          </Card>
        </Col>

        <Col xs={24} lg={15}>
          {!selectedTable ? (
            <Card className="content-card" variant="borderless">
              <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="从左侧表清单选择一张表以查看结构和数据" />
            </Card>
          ) : (
            <Card
              className="content-card"
              variant="borderless"
              title={<Typography.Text className="mono path-text" ellipsis={{ tooltip: selectedTable }}>{selectedTable}</Typography.Text>}
              extra={(
                <Space wrap>
                  <Button icon={<ReloadOutlined />} size="small" loading={detailLoading} disabled={Boolean(busyOperation)} onClick={() => void loadDetail(selectedTable, true)}>刷新</Button>
                  <Button icon={<EditOutlined />} size="small" disabled={readOnly || !canOperate || Boolean(busyOperation)} onClick={() => { setRenameTarget(selectedTable); setRenameError(undefined); renameForm.setFieldsValue({ newName: '' }); setRenameOpen(true); }}>重命名</Button>
                  <Button danger icon={<DeleteOutlined />} size="small" disabled={readOnly || !canOperate || Boolean(busyOperation)} onClick={() => openDropTable(selectedTable)}>删除表</Button>
                </Space>
              )}
            >
              {readOnly && <Alert className="section-gap-small" type="warning" showIcon message="这是 Kudu 系统表，已禁用写入和结构变更操作。" />}
              {detail?.impalaManaged && <Alert className="section-gap-small" type="info" showIcon message="该表由 Impala 管理；结构变更后请在 Impala 执行 INVALIDATE METADATA。" />}
              <PageState loading={detailLoading} error={detailError} onRetry={() => void loadDetail(selectedTable, true)}>
                {detail && (
                  <>
                    <Row gutter={[16, 16]} className="kudu-stat-strip">
                      <Col xs={12} md={6}><div className="kudu-stat"><span>行数（估算）</span><strong className="mono">{formatCount(detail.stats?.liveRowCount)}</strong></div></Col>
                      <Col xs={12} md={6}><div className="kudu-stat"><span>磁盘占用</span><strong className="mono">{detail.stats?.onDiskSize === undefined ? '—' : formatBytes(detail.stats.onDiskSize)}</strong></div></Col>
                      <Col xs={12} md={6}><div className="kudu-stat"><span>副本数</span><strong className="mono">{detail.numReplicas ?? '—'}</strong></div></Col>
                      <Col xs={12} md={6}><div className="kudu-stat"><span>列 / 主键</span><strong className="mono">{detail.columns.length} / {detail.primaryKey.length}</strong></div></Col>
                    </Row>
                    <Tabs
                      className="kudu-detail-tabs"
                      activeKey={activeTab}
                      onChange={setActiveTab}
                      items={[
                        {
                          key: 'data',
                          label: '数据',
                          children: (
                            <div className="tab-content">
                              <div className="kudu-query-toolbar">
                                <Space wrap>
                                  <Button icon={<PlusOutlined />} disabled={!detail.columns.length || Boolean(busyOperation)} onClick={() => setFilters((current) => [...current, { column: detail.columns[0]?.name ?? '', op: 'EQ', value: '' }])}>添加条件</Button>
                                  <Button type="primary" icon={<ThunderboltOutlined />} loading={queryLoading} disabled={!canOperate || Boolean(busyOperation)} onClick={runCurrentQuery}>查询</Button>
                                  <Button disabled={Boolean(busyOperation)} onClick={() => { setFilters([]); setOffset(0); if (selectedTable) void queryTable(selectedTable, detail, [], limit, 0); }}>重置</Button>
                                </Space>
                                <Typography.Text type="secondary">条件之间按 AND 组合</Typography.Text>
                              </div>
                              {filters.map((filter, index) => {
                                const column = detail.columns.find((item) => item.name === filter.column);
                                return (
                                  <div className="kudu-filter-row" key={index}>
                                    {index > 0 && <Tag>AND</Tag>}
                                    <Select
                                      className="kudu-filter-column"
                                      value={filter.column}
                                      options={detail.columns.map((item) => ({ value: item.name, label: `${item.name} · ${item.type}` }))}
                                      onChange={(value) => setFilters((current) => current.map((item, itemIndex) => itemIndex === index ? { column: value, op: 'EQ', value: '' } : item))}
                                    />
                                    <Select
                                      className="kudu-filter-op"
                                      value={filter.op}
                                      options={filterOperations(column).map((value) => ({ value }))}
                                      onChange={(value) => setFilters((current) => current.map((item, itemIndex) => itemIndex === index ? { ...item, op: value } : item))}
                                    />
                                    {needsFilterValue(filter.op) ? (
                                      <Input
                                        className="kudu-filter-value"
                                        value={filter.value}
                                        placeholder={filter.op === 'IN' ? '多个值用英文逗号分隔' : '过滤值'}
                                        onChange={(event) => setFilters((current) => current.map((item, itemIndex) => itemIndex === index ? { ...item, value: event.target.value } : item))}
                                        onPressEnter={runCurrentQuery}
                                      />
                                    ) : <Typography.Text type="secondary">无需值</Typography.Text>}
                                    <Button type="text" danger disabled={Boolean(busyOperation)} onClick={() => setFilters((current) => current.filter((_, itemIndex) => itemIndex !== index))}>移除</Button>
                                  </div>
                                );
                              })}
                              {!filters.length && <Typography.Text type="secondary" className="kudu-filter-hint">未设置条件，按 Kudu 扫描顺序返回数据。</Typography.Text>}
                              {queryError && <Alert className="section-gap-small" type="error" showIcon message="查询失败" description={queryError} action={<Button onClick={runCurrentQuery}>重试</Button>} />}
                              {!queried && !queryLoading && !queryError ? (
                                <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description="点击查询加载表数据" />
                              ) : (
                                <>
                                  <Table<KuduRow>
                                    rowKey={(row) => JSON.stringify(detail.primaryKey.map((name) => row[name]))}
                                    columns={queryColumns}
                                    dataSource={queryResult?.rows ?? []}
                                    size="small"
                                    loading={queryLoading}
                                    scroll={{ x: Math.max(860, queryColumns.length * 190) }}
                                    pagination={false}
                                    locale={{ emptyText: queryLoading ? '正在查询…' : '没有匹配的数据' }}
                                  />
                                  {queryResult && (
                                    <>
                                      <div className="kudu-query-meta">
                                        <Typography.Text type="secondary">本页 {queryResult.returned} 行 · 扫描 {queryResult.scannedRows} 行 · {queryResult.elapsedMs} ms{queryResult.clientFiltered ? ' · 含客户端过滤' : ''}</Typography.Text>
                                        <Space wrap>
                                          {queryResult.truncated && <Tag color="warning">已达扫描上限</Tag>}
                                          <Button icon={<PlusOutlined />} disabled={readOnly || !canOperate || Boolean(busyOperation)} onClick={() => setEditor({ mode: 'create' })}>新增行</Button>
                                        </Space>
                                      </div>
                                      <div className="kudu-pagination">
                                        <Pagination
                                          simple
                                          current={Math.floor(offset / limit) + 1}
                                          pageSize={limit}
                                          total={offset + queryResult.returned + (queryResult.hasNext ? 1 : 0)}
                                          showSizeChanger
                                          pageSizeOptions={[50, 100, 200, 500]}
                                          disabled={Boolean(busyOperation)}
                                          onChange={(page, pageSize) => {
                                            const pageSizeChanged = pageSize !== limit;
                                            const nextOffset = pageSizeChanged ? 0 : (page - 1) * pageSize;
                                            setLimit(pageSize);
                                            setOffset(nextOffset);
                                            void queryTable(selectedTable, detail, filters, pageSize, nextOffset);
                                          }}
                                        />
                                      </div>
                                    </>
                                  )}
                                </>
                              )}
                            </div>
                          ),
                        },
                        {
                          key: 'structure',
                          label: '结构',
                          children: (
                            <div className="tab-content">
                              <div className="kudu-query-toolbar">
                                <Typography.Text type="secondary">主键：<span className="mono">{detail.primaryKey.join(', ')}</span></Typography.Text>
                                <Button icon={<PlusOutlined />} disabled={readOnly || !canOperate || Boolean(busyOperation)} onClick={() => setAddColumnOpen(true)}>添加列</Button>
                              </div>
                              <Table<KuduColumnDef>
                                rowKey="name"
                                columns={structureColumns}
                                dataSource={detail.columns}
                                size="small"
                                scroll={{ x: 1420 }}
                                pagination={false}
                                locale={{ emptyText: '没有列定义' }}
                              />
                              <Descriptions
                                className="section-gap"
                                title="表描述"
                                size="small"
                                bordered
                                column={{ xs: 1, sm: 2, xl: 3 }}
                                items={[
                                  { key: 'name', label: '完整表名', children: <span className="mono">{detail.name}</span> },
                                  { key: 'db', label: '库 / 前缀', children: <span className="mono">{detail.db || 'default'}</span> },
                                  { key: 'id', label: 'Table ID', children: <span className="mono">{detail.tableId || '—'}</span> },
                                  { key: 'owner', label: 'Owner', children: detail.owner || '—' },
                                  { key: 'replicas', label: '副本数', children: detail.numReplicas ?? '—' },
                                  { key: 'system', label: '系统表', children: detail.systemTable ? '是' : '否' },
                                  { key: 'impala', label: 'Impala 托管', children: detail.impalaManaged ? '是' : '否' },
                                  { key: 'stats-source', label: '统计来源', children: detail.stats?.source || '—' },
                                  { key: 'comment', label: '表注释', children: detail.comment || '—' },
                                ]}
                              />
                            </div>
                          ),
                        },
                        {
                          key: 'partition',
                          label: '分区',
                          children: <PartitionTab detail={detail} />,
                        },
                        {
                          key: 'advanced',
                          label: '高级',
                          children: (
                            <AdvancedTab
                              detail={detail}
                              tables={tableRows}
                              disabled={readOnly || !canOperate}
                              busyOperation={busyOperation}
                              onRun={(operation, payload, label, idempotencyKey) => runOperation(label, operation, payload, idempotencyKey)}
                              onChanged={async (refreshDetail = true) => {
                                await loadTables();
                                if (refreshDetail && selectedTable) await loadDetail(selectedTable, false);
                              }}
                              onDropped={() => {
                                setSelectedTable(undefined);
                                setDetail(undefined);
                                setQueryResult(undefined);
                              }}
                            />
                          ),
                        },
                      ]}
                    />
                  </>
                )}
              </PageState>
            </Card>
          )}
        </Col>
      </Row>

      <DropPatternModal
        mode={patternMode}
        tables={tableRows}
        busy={Boolean(busyOperation)}
        onClose={() => setPatternMode(null)}
        onSubmit={submitPattern}
      />
      <CreateTableModal open={createOpen} onClose={() => setCreateOpen(false)} onSubmit={createTable} />
      <AutoCreateTablesModal open={autoCreateOpen} onClose={() => setAutoCreateOpen(false)} onSubmit={autoCreateTables} />
      <AddColumnModal open={addColumnOpen} onClose={() => setAddColumnOpen(false)} onSubmit={addColumn} />
      <RowEditorDrawer
        open={Boolean(editor && detail)}
        table={selectedTable ?? ''}
        columns={detail?.columns ?? []}
        primaryKey={detail?.primaryKey ?? []}
        mode={editor?.mode ?? 'create'}
        row={editor?.row}
        onClose={() => setEditor(undefined)}
        onSave={saveRow}
      />
      <Modal
        title="重命名 Kudu 表"
        open={renameOpen}
        onCancel={() => setRenameOpen(false)}
        footer={null}
        width={560}
        destroyOnHidden
      >
        <Form id="kudu-rename-form" form={renameForm} layout="vertical" onFinish={submitRename} initialValues={{ newName: '' }}>
          {renameError && <Alert className="section-gap-small" type="error" showIcon message={renameError} />}
          <Alert className="section-gap-small" type="warning" showIcon message="重命名不会移动数据，但依赖旧表名的任务和 Impala 元数据需要同步调整。" />
          <Form.Item name="newName" label="新表名（含 db 前缀）" rules={[{ required: true, whitespace: true, message: '请输入新表名' }]}>
            <Input className="mono" placeholder={renameTarget} autoFocus />
          </Form.Item>
          <div className="modal-actions">
            <Button onClick={() => setRenameOpen(false)} disabled={Boolean(busyOperation)}>取消</Button>
            <Button type="primary" htmlType="submit" loading={busyOperation === '重命名表'}>重命名</Button>
          </div>
        </Form>
      </Modal>
      <Modal
        title="删除 Kudu 表"
        open={Boolean(dropTarget)}
        onCancel={() => { if (!busyOperation) { setDropTarget(undefined); setDropConfirmation(''); } }}
        footer={(
          <Space>
            <Button disabled={Boolean(busyOperation)} onClick={() => { setDropTarget(undefined); setDropConfirmation(''); }}>取消</Button>
            <Button danger type="primary" loading={busyOperation === '删除表'} disabled={dropConfirmation !== dropTarget || !dropAcknowledged} onClick={() => void performDropTable()}>永久删除</Button>
          </Space>
        )}
        width={560}
        destroyOnHidden
      >
        <Alert type="error" showIcon message={`将永久删除表 ${dropTarget ?? ''} 及其全部数据，此操作不可恢复。`} />
        {dropError && <Alert className="section-gap-small" type="error" showIcon message={dropError} description={<Link to="/kudu/jobs">前往任务中心确认任务状态</Link>} />}
        <Form layout="vertical" className="section-gap-small">
          <Form.Item label="输入完整表名确认">
            <Input className="mono" value={dropConfirmation} onChange={(event) => setDropConfirmation(event.target.value)} placeholder={dropTarget} autoFocus />
          </Form.Item>
          <Form.Item>
            <Checkbox checked={dropAcknowledged} onChange={(event) => setDropAcknowledged(event.target.checked)}>我确认表及全部数据将永久删除，此操作不可恢复。</Checkbox>
          </Form.Item>
        </Form>
      </Modal>
    </div>
  );
}
