import {
  DeleteOutlined, EditOutlined, HistoryOutlined, PlayCircleOutlined, PlusOutlined, ReloadOutlined,
} from '@ant-design/icons';
import {
  Alert, App, Button, Card, Checkbox, Col, Descriptions, Drawer, Form, Input, Modal, Row,
  Space, Table, Tag, Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import { KuduSectionNav } from '@/components/kudu/KuduSectionNav';
import { KuduTargetBar } from '@/components/kudu/KuduTargetBar';
import { TestActionFields } from '@/components/kudu/TestActionFields';
import { TestScheduleModal } from '@/components/kudu/TestScheduleModal';
import { useKuduTargets } from '@/components/kudu/useKuduTargets';
import { StatusTag } from '@/components/StatusTag';
import { api } from '@/lib/api';
import { formatCount, formatEpochMs, formatElapsedMs } from '@/lib/format';
import {
  createIdempotencyKey, enabledTestActions, isSystemTableSummary, tableShortName, testActionSummary,
  testActionsFromSchedule,
} from '@/lib/kudu';
import type {
  Job, KuduTableList, KuduTableSummary, KuduTestActions, KuduTestRunRecord, KuduTestSchedule, KuduTestScheduleInput,
  KuduTestTableResult,
} from '@/types';

const DEFAULT_ACTIONS: KuduTestActions = {
  deleteRows: false,
  deleteCount: 5,
  addRows: false,
  addCount: 5,
  addColumn: false,
  columnType: 'STRING',
  columnMode: 'REPLACE',
  createTables: false,
};

interface TestOpsFormValue {
  tables: string[];
  actions: KuduTestActions;
}

interface PendingRun {
  tables: string[];
  actions: KuduTestActions;
  idempotencyKey: string;
}

function isAbort(reason: unknown): boolean {
  return reason instanceof DOMException && reason.name === 'AbortError';
}

function intervalText(seconds: number): string {
  if (seconds % 3600 === 0) return `每 ${seconds / 3600} 小时`;
  if (seconds % 60 === 0) return `每 ${seconds / 60} 分钟`;
  return `每 ${seconds} 秒`;
}

function scheduleTableText(tables: string[]): string {
  if (tables.length <= 2) return tables.join('、');
  return `${tables.slice(0, 2).join('、')} 等 ${tables.length} 张`;
}

function testTables(value: unknown): KuduTestTableResult[] {
  if (!value || typeof value !== 'object') return [];
  const tables = (value as { tables?: unknown }).tables;
  return Array.isArray(tables) ? tables as KuduTestTableResult[] : [];
}

export function KuduTestOpsPage() {
  const targets = useKuduTargets();
  const { message, modal } = App.useApp();
  const [form] = Form.useForm<TestOpsFormValue>();
  const [tableList, setTableList] = useState<KuduTableList>();
  const [tablesLoading, setTablesLoading] = useState(false);
  const [tablesError, setTablesError] = useState<string>();
  const [search, setSearch] = useState('');
  const [schedules, setSchedules] = useState<KuduTestSchedule[]>([]);
  const [schedulesLoading, setSchedulesLoading] = useState(false);
  const [schedulesError, setSchedulesError] = useState<string>();
  const [editor, setEditor] = useState<KuduTestSchedule | 'new' | null>(null);
  const [pendingRun, setPendingRun] = useState<PendingRun>();
  const [runAcknowledged, setRunAcknowledged] = useState(false);
  const [runError, setRunError] = useState<string>();
  const [testRunTables, setTestRunTables] = useState<KuduTestTableResult[]>([]);
  const [pendingScheduleRun, setPendingScheduleRun] = useState<KuduTestSchedule>();
  const [scheduleRunAcknowledged, setScheduleRunAcknowledged] = useState(false);
  const [scheduleRunBusy, setScheduleRunBusy] = useState(false);
  const [submittedJob, setSubmittedJob] = useState<Job>();
  const [historySchedule, setHistorySchedule] = useState<KuduTestSchedule>();
  const [history, setHistory] = useState<KuduTestRunRecord[]>([]);
  const [historyLoading, setHistoryLoading] = useState(false);
  const [historyError, setHistoryError] = useState<string>();
  const scheduleController = useRef<AbortController>();
  const scheduleSequence = useRef(0);

  const selectedTables = Form.useWatch('tables', form) ?? [];
  const actions = Form.useWatch('actions', form) ?? DEFAULT_ACTIONS;
  const tableRows = useMemo(() => tableList?.dbs.flatMap((group) => group.tables) ?? [], [tableList]);
  const filteredTables = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    return tableRows.filter((table) => !keyword || table.name.toLowerCase().includes(keyword));
  }, [search, tableRows]);
  const clusterSchedules = useMemo(() => schedules.filter((schedule) => schedule.cluster_id === targets.clusterId), [schedules, targets.clusterId]);

  const loadTables = useCallback(async () => {
    if (!targets.canOperate || targets.clusterId === undefined) {
      setTableList(undefined);
      setTablesError(undefined);
      return;
    }
    setTablesLoading(true);
    setTablesError(undefined);
    try {
      const result = await targets.run<KuduTableList>(targets.clusterId, '加载测试表清单', 'kudu.tables.list', {});
      setTableList(result);
      const names = new Set(result.dbs.flatMap((group) => group.tables.map((table) => table.name)));
      const current = form.getFieldValue('tables') ?? [];
      form.setFieldsValue({ tables: current.filter((name: string) => names.has(name) && !isSystemTableSummary({ name })) });
    } catch (reason) {
      if (!isAbort(reason)) setTablesError(reason instanceof Error ? reason.message : '表清单加载失败');
    } finally {
      setTablesLoading(false);
    }
  }, [form, targets.canOperate, targets.clusterId, targets.run]);

  const loadSchedules = useCallback(async (quiet = false) => {
    scheduleController.current?.abort();
    const controller = new AbortController();
    const sequence = ++scheduleSequence.current;
    scheduleController.current = controller;
    if (!quiet) setSchedulesLoading(true);
    try {
      const result = await api.kuduTestSchedules(controller.signal);
      if (sequence === scheduleSequence.current) {
        setSchedules(result);
        setSchedulesError(undefined);
      }
    } catch (reason) {
      if (!isAbort(reason) && sequence === scheduleSequence.current) setSchedulesError(reason instanceof Error ? reason.message : '调度清单加载失败');
    } finally {
      if (!controller.signal.aborted && sequence === scheduleSequence.current) setSchedulesLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadTables();
  }, [loadTables]);
  useEffect(() => {
    void loadSchedules();
    const timer = window.setInterval(() => {
      if (!document.hidden) void loadSchedules(true);
    }, 5000);
    return () => {
      window.clearInterval(timer);
      scheduleController.current?.abort();
    };
  }, [loadSchedules]);

  const validate = (): string | undefined => {
    if (!targets.canOperate || targets.clusterId === undefined) return '请先选择集群和在线 Kudu Worker';
    const tableAction = actions.deleteRows || actions.addColumn || actions.addRows;
    if (tableAction && !selectedTables.length) return '请至少选择一张表';
    if (!enabledTestActions(actions)) return '请至少启用一个测试动作';
    if (selectedTables.length > 50) return '单次最多选择 50 张表';
    if (actions.deleteRows && (!Number.isInteger(actions.deleteCount) || actions.deleteCount < 1 || actions.deleteCount > 100)) return '删除条数需为 1..100 的整数';
    if (actions.addRows && (!Number.isInteger(actions.addCount) || actions.addCount < 1 || actions.addCount > 100)) return '新增条数需为 1..100 的整数';
    if (actions.createTables && actions.createTableCount != null && (!Number.isInteger(actions.createTableCount) || actions.createTableCount < 1 || actions.createTableCount > 20)) return '每轮创建表数需为 1..20 的整数';
    if (actions.createTables && actions.createTableRows != null && (!Number.isInteger(actions.createTableRows) || actions.createTableRows < 1 || actions.createTableRows > 100)) return '每表测试行数需为 1..100 的整数';
    return undefined;
  };

  const askRun = () => {
    const error = validate();
    if (error) {
      message.warning(error);
      return;
    }
    setRunError(undefined);
    setRunAcknowledged(false);
    setTestRunTables([]);
    setPendingRun({ tables: [...selectedTables], actions: { ...actions }, idempotencyKey: createIdempotencyKey('test-run') });
  };

  const runNow = async () => {
    if (!pendingRun || !runAcknowledged || targets.clusterId === undefined) return;
    setRunError(undefined);
    try {
      const result = await targets.run<{ tables?: KuduTestTableResult[] }>(targets.clusterId, '执行 Kudu 测试动作', 'kudu.test.run', {
        tables: pendingRun.tables,
        actions: pendingRun.actions,
      }, { idempotencyKey: pendingRun.idempotencyKey });
      setTestRunTables(testTables(result));
      message.success('测试动作任务已完成');
      setPendingRun(undefined);
      await loadTables();
    } catch (reason) {
      const job = targets.timeoutJob(reason);
      setTestRunTables(testTables(job?.result));
      const text = reason instanceof Error ? reason.message : '测试任务执行失败';
      setRunError(text);
      if (job) setSubmittedJob(job);
    }
  };

  const saveSchedule = async (input: KuduTestScheduleInput) => {
    if (editor === 'new') await api.createKuduTestSchedule(input);
    else if (editor) await api.updateKuduTestSchedule(editor.id, input);
    message.success(editor === 'new' ? '测试调度已保存' : '测试调度已更新');
    setEditor(null);
    await loadSchedules();
  };

  const toggleSchedule = (schedule: KuduTestSchedule) => {
    modal.confirm({
      title: schedule.enabled ? '暂停测试调度？' : '启用测试调度？',
      content: schedule.enabled
        ? '暂停后不会自动执行，已有运行中的任务不会被取消。'
        : `启用后将按调度真实执行：${testActionSummary(testActionsFromSchedule(schedule.actions)).join('；')}。`,
      okText: schedule.enabled ? '暂停' : '确认启用',
      okButtonProps: schedule.enabled ? {} : { danger: true },
      onOk: async () => {
        await api.toggleKuduTestSchedule(schedule.id, !schedule.enabled);
        message.success(schedule.enabled ? '调度已暂停' : '调度已启用');
        await loadSchedules();
      },
    });
  };

  const askScheduleRun = (schedule: KuduTestSchedule) => {
    setScheduleRunAcknowledged(false);
    setPendingScheduleRun(schedule);
  };

  const runSchedule = async () => {
    if (!pendingScheduleRun || !scheduleRunAcknowledged || scheduleRunBusy) return;
    setScheduleRunBusy(true);
    try {
      const job = await api.runKuduTestSchedule(pendingScheduleRun.id, createIdempotencyKey('schedule-run'));
      setSubmittedJob(job);
      message.success(`已提交调度任务：${job.id}`);
      setPendingScheduleRun(undefined);
      await loadSchedules();
    } catch (reason) {
      message.error(reason instanceof Error ? reason.message : '调度执行失败');
    } finally {
      setScheduleRunBusy(false);
    }
  };

  const deleteSchedule = (schedule: KuduTestSchedule) => {
    modal.confirm({
      title: '删除测试调度？',
      content: `将删除「${schedule.name}」，其执行历史也会一并清除。正在运行的任务不会自动取消。`,
      okText: '删除调度',
      okButtonProps: { danger: true },
      onOk: async () => {
        await api.deleteKuduTestSchedule(schedule.id);
        message.success('调度已删除');
        await loadSchedules();
      },
    });
  };

  const openHistory = async (schedule: KuduTestSchedule) => {
    setHistorySchedule(schedule);
    setHistory([]);
    setHistoryError(undefined);
    setHistoryLoading(true);
    try {
      setHistory(await api.kuduTestScheduleRuns(schedule.id));
    } catch (reason) {
      setHistoryError(reason instanceof Error ? reason.message : '执行历史加载失败');
    } finally {
      setHistoryLoading(false);
    }
  };

  const tableColumns: ColumnsType<KuduTableSummary> = [
    { title: '库', dataIndex: 'db', width: 130, render: (value?: string) => <span className="mono">{value || 'default'}</span> },
    { title: '表名', dataIndex: 'name', render: (_, table) => <span className="mono">{tableShortName(table.name)}</span> },
    { title: '估算行数', dataIndex: 'liveRowCount', width: 110, align: 'right', render: (value?: number) => formatCount(value) },
  ];

  const scheduleColumns: ColumnsType<KuduTestSchedule> = [
    {
      title: '名称',
      key: 'name',
      width: 190,
      render: (_, schedule) => (
        <div className="table-primary">
          <span>{schedule.name}</span>
          <span className="table-secondary">{schedule.enabled ? <Tag color="success">启用中</Tag> : <Tag>已暂停</Tag>}</span>
        </div>
      ),
    },
    { title: '表', key: 'tables', width: 220, render: (_, schedule) => <span className="mono tiny-text" title={schedule.tables.join('\n')}>{scheduleTableText(schedule.tables)}</span> },
    { title: '动作', key: 'actions', width: 230, render: (_, schedule) => testActionSummary(testActionsFromSchedule(schedule.actions)).join('；') || '—' },
    {
      title: '调度',
      key: 'schedule',
      width: 210,
      render: (_, schedule) => (
        <div className="table-primary">
          <span>{intervalText(schedule.interval_seconds)}</span>
          <span className="table-secondary">已执行 {schedule.run_count} 次{schedule.max_runs ? ` / 最多 ${schedule.max_runs}` : ''} · 下次 {formatEpochMs(schedule.next_run_at_ms)}</span>
          <span className="table-secondary">结束 {formatEpochMs(schedule.end_at_ms)}</span>
        </div>
      ),
    },
    {
      title: '上次结果',
      key: 'last',
      width: 220,
      render: (_, schedule) => (
        <div className="table-primary">
          <span>{schedule.last_state ? <StatusTag status={schedule.last_state} /> : '—'}</span>
          <span className="table-secondary" title={schedule.last_message}>{schedule.last_message || formatEpochMs(schedule.last_run_at_ms)}</span>
        </div>
      ),
    },
    {
      title: '操作',
      key: 'actions',
      width: 280,
      fixed: 'right',
      render: (_, schedule) => (
        <Space size={0} wrap>
          <Button type="link" size="small" icon={<PlayCircleOutlined />} onClick={() => askScheduleRun(schedule)}>执行</Button>
          <Button type="link" size="small" icon={<HistoryOutlined />} onClick={() => void openHistory(schedule)}>记录</Button>
          <Button type="link" size="small" icon={<EditOutlined />} onClick={() => setEditor(schedule)}>编辑</Button>
          <Button type="link" size="small" onClick={() => toggleSchedule(schedule)}>{schedule.enabled ? '暂停' : '启用'}</Button>
          <Button type="link" size="small" danger icon={<DeleteOutlined />} onClick={() => deleteSchedule(schedule)}>删除</Button>
        </Space>
      ),
    },
  ];

  const testResultColumns: ColumnsType<KuduTestTableResult> = [
    { title: '表', dataIndex: 'table', render: (value: string) => <span className="mono">{value}</span> },
    { title: '删除', dataIndex: 'deleted', width: 80, align: 'right', render: (value?: number) => value ?? 0 },
    { title: '新增', dataIndex: 'added', width: 80, align: 'right', render: (value?: number) => value ?? 0 },
    { title: '测试列', dataIndex: 'column', width: 140, render: (value?: string) => value || '—' },
    { title: '失败', dataIndex: 'failed', width: 90, align: 'right', render: (value?: number) => value ? <Tag color="error">{value}</Tag> : 0 },
    { title: '说明', dataIndex: 'message', render: (value?: string) => value || '—' },
  ];
  const testResultTable = testRunTables.length ? (
    <Table<KuduTestTableResult>
      className="section-gap-small"
      rowKey="table"
      columns={testResultColumns}
      dataSource={testRunTables}
      size="small"
      pagination={false}
      scroll={{ x: 720 }}
    />
  ) : null;

  const historyColumns: ColumnsType<KuduTestRunRecord> = [
    { title: '状态', key: 'state', width: 110, render: (_, run) => <StatusTag status={run.state} /> },
    { title: '触发', key: 'trigger', width: 90, render: (value: string) => value === 'MANUAL' ? '手动' : '定时' },
    { title: '开始', key: 'started', width: 170, render: (_, run) => formatEpochMs(run.started_at_ms) },
    { title: '耗时', key: 'elapsed', width: 100, render: (_, run) => run.finished_at_ms ? formatElapsedMs(run.finished_at_ms - run.started_at_ms) : '—' },
    { title: '说明', key: 'message', render: (_, run) => run.message || '—' },
  ];

  return (
    <div>
      <div className="page-header">
        <div>
          <Typography.Title level={2} className="page-header__title">Kudu 测试调度</Typography.Title>
          <Typography.Text type="secondary">多表真实删改与结构变更，用于验证备份链路；固定顺序：删除 → 改结构 → 新增。</Typography.Text>
        </div>
        <Space wrap>
          <Button icon={<ReloadOutlined />} loading={schedulesLoading} onClick={() => void loadSchedules()}>刷新调度</Button>
          <Button type="primary" icon={<PlusOutlined />} disabled={targets.clusterId === undefined} onClick={() => setEditor('new')}>新建调度</Button>
        </Space>
      </div>

      <KuduSectionNav />
      <KuduTargetBar targets={targets} />
      {submittedJob && (
        <Alert
          className="section-gap-small"
          type="info"
          showIcon
          message={`已提交任务 ${submittedJob.id}`}
          description={<Link to="/kudu/jobs">前往任务中心跟踪状态与进度</Link>}
          action={<Button size="small" onClick={() => setSubmittedJob(undefined)}>关闭</Button>}
        />
      )}

      <Form form={form} layout="vertical" initialValues={{ tables: [], actions: DEFAULT_ACTIONS }} className="section-gap">
        <Form.Item name="tables" hidden><Input /></Form.Item>
        <Row gutter={[20, 20]} align="top">
          <Col xs={24} lg={10}>
            <Card className="content-card" variant="borderless" title="选择表" extra={<Typography.Text type="secondary">已选 {selectedTables.length} / 50</Typography.Text>}>
              <Input.Search allowClear placeholder="搜索完整表名" value={search} onChange={(event) => setSearch(event.target.value)} className="kudu-table-search" />
              {tablesError && <Alert className="section-gap-small" type="error" showIcon message={tablesError} action={<Button onClick={() => void loadTables()}>重试</Button>} />}
              <Table<KuduTableSummary>
                rowKey="name"
                columns={tableColumns}
                dataSource={filteredTables}
                size="small"
                loading={tablesLoading}
                scroll={{ x: 560, y: 520 }}
                pagination={{ pageSize: 50, showSizeChanger: true }}
                rowSelection={{
                  selectedRowKeys: selectedTables,
                  onChange: (keys) => form.setFieldsValue({ tables: keys as string[] }),
                  getCheckboxProps: (table) => ({ disabled: isSystemTableSummary(table) || Boolean(targets.busyOperation) }),
                }}
                locale={{ emptyText: targets.canOperate ? '没有匹配的表' : '请先选择集群和 Worker' }}
              />
              <Typography.Text type="secondary" className="tiny-text">系统表不可选择；最多 50 张表。</Typography.Text>
            </Card>
          </Col>
          <Col xs={24} lg={14}>
            <Card className="content-card" variant="borderless" title="测试动作">
              <TestActionFields form={form} />
              <div className="kudu-test-action-summary section-gap-small">
                <Typography.Text strong>{selectedTables.length} 张表 × {enabledTestActions(actions)} 个动作</Typography.Text>
                <Typography.Text type="secondary">{testActionSummary(actions).join('；') || '请至少勾选一个动作'}</Typography.Text>
              </div>
              <Space wrap className="section-gap-small">
                <Button type="primary" icon={<PlayCircleOutlined />} disabled={!targets.canOperate || Boolean(targets.busyOperation)} onClick={askRun}>立即执行一次</Button>
                <Button icon={<PlusOutlined />} disabled={!targets.canOperate || Boolean(targets.busyOperation)} onClick={() => {
                  const error = validate();
                  if (error) message.warning(error);
                  else setEditor('new');
                }}>保存为定时任务</Button>
                <Button onClick={() => form.setFieldsValue({ tables: [], actions: DEFAULT_ACTIONS })}>清空配置</Button>
              </Space>
            </Card>
            <Alert className="section-gap-small" type="warning" showIcon message="测试动作不可撤销" description="与 truncate、删表、删库任务冲突时服务端会跳过本轮并记录； REPLACE 模式可能删除上一轮测试列。" />
          </Col>
        </Row>
      </Form>

      {testResultTable && (
        <Card className="content-card section-gap" variant="borderless" title="最近一次测试结果">
          {testResultTable}
        </Card>
      )}

      <Card className="content-card section-gap" variant="borderless" title="测试调度" extra={<Typography.Text type="secondary">当前集群 · 每 5 秒检查到期任务</Typography.Text>}>
        {schedulesError && <Alert className="section-gap-small" type="error" showIcon message={schedulesError} action={<Button onClick={() => void loadSchedules()}>重试</Button>} />}
        <Table<KuduTestSchedule>
          rowKey="id"
          columns={scheduleColumns}
          dataSource={clusterSchedules}
          size="small"
          loading={schedulesLoading}
          scroll={{ x: 1380 }}
          pagination={{ pageSize: 10, showSizeChanger: true }}
          locale={{ emptyText: targets.clusterId ? '当前集群还没有测试调度' : '请先选择集群' }}
        />
      </Card>

      <Modal
        title="立即执行测试动作"
        open={Boolean(pendingRun)}
        onCancel={() => { if (!targets.busyOperation) setPendingRun(undefined); }}
        footer={(
          <Space>
            <Button disabled={Boolean(targets.busyOperation)} onClick={() => setPendingRun(undefined)}>取消</Button>
            <Button type="primary" danger disabled={!runAcknowledged} loading={Boolean(targets.busyOperation)} onClick={() => void runNow()}>确认真实执行</Button>
          </Space>
        )}
        width={680}
        destroyOnHidden
      >
        <Alert type="error" showIcon message="将真实修改所选表，操作不可撤销" description={`固定顺序：${(pendingRun ? testActionSummary(pendingRun.actions) : []).join('；')}。`} />
        <div className="kudu-drop-preview section-gap-small">
          <Typography.Text strong>{pendingRun?.tables.length ?? 0} 张表</Typography.Text>
          <div className="kudu-drop-preview__list mono">{(pendingRun?.tables ?? []).map((table) => <div key={table}>{table}</div>)}</div>
        </div>
        {runError && <Alert className="section-gap-small" type="error" showIcon message={runError} description={<Link to="/kudu/jobs">任务可能仍在运行，请前往任务中心跟踪</Link>} />}
        {testResultTable}
        <Checkbox checked={runAcknowledged} onChange={(event) => setRunAcknowledged(event.target.checked)}>我确认对上述表执行真实删改，并已知晓不可撤销。</Checkbox>
      </Modal>

      <Modal
        title="立即执行调度"
        open={Boolean(pendingScheduleRun)}
        onCancel={() => setPendingScheduleRun(undefined)}
        onOk={() => void runSchedule()}
        okText="确认执行"
        okButtonProps={{ danger: true, disabled: !scheduleRunAcknowledged }}
      >
        <Space direction="vertical">
          <Typography.Text>将立即执行「{pendingScheduleRun?.name}」，覆盖 {pendingScheduleRun?.tables.length ?? 0} 张表。</Typography.Text>
          <Typography.Text type="secondary">{pendingScheduleRun ? testActionSummary(testActionsFromSchedule(pendingScheduleRun.actions)).join('；') : ''}</Typography.Text>
          <Checkbox checked={scheduleRunAcknowledged} onChange={(event) => setScheduleRunAcknowledged(event.target.checked)}>我确认立即执行真实删改任务。</Checkbox>
        </Space>
      </Modal>

      {editor && targets.clusterId !== undefined && (
        <TestScheduleModal
          key={editor === 'new' ? 'new' : editor.id}
          clusterId={targets.clusterId}
          schedule={editor === 'new' ? undefined : editor}
          tables={tableRows}
          defaultTables={selectedTables}
          defaultActions={{ ...actions }}
          onClose={() => setEditor(null)}
          onSubmit={saveSchedule}
        />
      )}

      <Drawer
        title={`执行记录 · ${historySchedule?.name ?? ''}`}
        open={Boolean(historySchedule)}
        onClose={() => setHistorySchedule(undefined)}
        width={860}
        destroyOnHidden
      >
        {historyError && <Alert type="error" showIcon message={historyError} />}
        <Table<KuduTestRunRecord>
          rowKey="id"
          columns={historyColumns}
          dataSource={history}
          size="small"
          loading={historyLoading}
          scroll={{ x: 700 }}
          expandable={{
            expandedRowRender: (run) => (
              <Descriptions size="small" column={1} items={(run.tables ?? []).map((item) => ({
                key: item.table,
                label: <span className="mono">{item.table}</span>,
                children: `删 ${item.deleted ?? 0} / 增 ${item.added ?? 0}${item.column ? ` / 加列 ${item.column}` : ''}${item.failed ? ` / 失败 ${item.failed}` : ''}${item.message ? ` · ${item.message}` : ''}`,
              }))} />
            ),
            rowExpandable: (run) => Boolean(run.tables?.length),
          }}
          locale={{ emptyText: '还没有执行记录' }}
        />
      </Drawer>
    </div>
  );
}
