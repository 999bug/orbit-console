import { DeleteOutlined, EditOutlined, HistoryOutlined, PlayCircleOutlined, PlusOutlined, ReloadOutlined } from '@ant-design/icons';
import {
  Alert, App, Button, Card, Checkbox, Input, InputNumber, Modal, Segmented, Select, Space, Switch, Table, Tag, Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { PageState } from '@/components/PageState';
import { StatusTag } from '@/components/StatusTag';
import { DataSourceSectionNav } from '@/components/workbench/DataSourceSectionNav';
import { DataSourceTargetBar } from '@/components/workbench/DataSourceTargetBar';
import { useDataSourceTargets } from '@/components/workbench/useDataSourceTargets';
import { KuduTestOpsPage } from '@/pages/KuduTestOpsPage';
import { api } from '@/lib/api';
import { CLUSTER_TYPE_LABELS, CLUSTER_TYPES, isClusterType } from '@/lib/datasource';
import { formatDateTime, formatEpochMs } from '@/lib/format';
import type { ClusterType, TestSchedule, TestScheduleInput, TestScheduleRun } from '@/types';

const DEFAULT_HDFS_ACTIONS = {
  create_files: true,
  create_count: 5,
  append_files: false,
  append_count: 5,
  delete_files: false,
  delete_count: 5,
  rename_files: false,
  rename_count: 5,
  min_bytes: 16,
  max_bytes: 256,
};

const DEFAULT_HIVE_ACTIONS = {
  insert_rows: true,
  insert_count: 5,
  add_column: false,
  column_type: 'string',
  add_partition: false,
  drop_partition: false,
  truncate: false,
};

const DEFAULT_HBASE_ACTIONS = {
  put_rows: true,
  put_count: 5,
  delete_rows: false,
  delete_count: 5,
  add_column_family: false,
  column_family: 'bk_test',
};

function splitTargets(value: string): string[] {
  return value.split(/\r?\n/).map((item) => item.trim()).filter(Boolean);
}

function intervalText(seconds: number): string {
  if (seconds % 3600 === 0) return `每 ${seconds / 3600} 小时`;
  if (seconds % 60 === 0) return `每 ${seconds / 60} 分钟`;
  return `每 ${seconds} 秒`;
}

function actionSummary(type: ClusterType, actions: Record<string, unknown>): string {
  const parts: string[] = [];
  if (type === 'hdfs') {
    if (actions.create_files) parts.push(`新建 ${actions.create_count} 个文件`);
    if (actions.append_files) parts.push(`追加 ${actions.append_count} 个文件`);
    if (actions.delete_files) parts.push(`删除 ${actions.delete_count} 个文件`);
    if (actions.rename_files) parts.push(`重命名 ${actions.rename_count} 个文件`);
  } else if (type === 'hive') {
    if (actions.insert_rows) parts.push(`写入 ${actions.insert_count} 行`);
    if (actions.add_column) parts.push(`添加列 ${actions.column_type}`);
    if (actions.add_partition) parts.push('添加分区');
    if (actions.drop_partition) parts.push('删除分区');
    if (actions.truncate) parts.push('清空表');
  } else if (type === 'hbase') {
    if (actions.put_rows) parts.push(`写入 ${actions.put_count} 行`);
    if (actions.delete_rows) parts.push(`删除 ${actions.delete_count} 行`);
    if (actions.add_column_family) parts.push(`添加列族 ${actions.column_family}`);
  }
  return parts.join('；') || '—';
}

function DatasourceTestOps({ type }: { type: Exclude<ClusterType, 'kudu'> }) {
  const targets = useDataSourceTargets(type);
  const { message, modal } = App.useApp();
  const [schedules, setSchedules] = useState<TestSchedule[]>([]);
  const [schedulesLoading, setSchedulesLoading] = useState(false);
  const [schedulesError, setSchedulesError] = useState<string>();
  const [editing, setEditing] = useState<TestSchedule>();
  const [name, setName] = useState('');
  const [interval, setIntervalSeconds] = useState(300);
  const [maxRuns, setMaxRuns] = useState<number>();
  const [enabled, setEnabled] = useState(true);
  const [targetText, setTargetText] = useState('');
  const [hdfsActions, setHdfsActions] = useState(DEFAULT_HDFS_ACTIONS);
  const [hiveActions, setHiveActions] = useState(DEFAULT_HIVE_ACTIONS);
  const [hbaseActions, setHbaseActions] = useState(DEFAULT_HBASE_ACTIONS);
  const [historySchedule, setHistorySchedule] = useState<TestSchedule>();
  const [history, setHistory] = useState<TestScheduleRun[]>([]);
  const [historyLoading, setHistoryLoading] = useState(false);

  const loadSchedules = useCallback(async (quiet = false) => {
    if (!quiet) setSchedulesLoading(true);
    try {
      const result = await api.testSchedules(type);
      setSchedules(result);
      setSchedulesError(undefined);
    } catch (reason) {
      if (!quiet) setSchedulesError(reason instanceof Error ? reason.message : '调度清单加载失败');
    } finally {
      if (!quiet) setSchedulesLoading(false);
    }
  }, [type]);

  useEffect(() => {
    void loadSchedules();
    const timer = window.setInterval(() => { if (!document.hidden) void loadSchedules(true); }, 5000);
    return () => window.clearInterval(timer);
  }, [loadSchedules]);

  useEffect(() => {
    setEditing(undefined);
    setName('');
    setIntervalSeconds(300);
    setMaxRuns(undefined);
    setEnabled(true);
    setTargetText('');
    setHdfsActions(DEFAULT_HDFS_ACTIONS);
    setHiveActions(DEFAULT_HIVE_ACTIONS);
    setHbaseActions(DEFAULT_HBASE_ACTIONS);
  }, [type]);

  const currentActions = (): Record<string, unknown> => (
    type === 'hdfs' ? { ...hdfsActions } : type === 'hive' ? { ...hiveActions } : { ...hbaseActions }
  );

  const loadForEdit = (schedule: TestSchedule) => {
    setEditing(schedule);
    setName(schedule.name);
    setIntervalSeconds(schedule.interval_seconds);
    setMaxRuns(schedule.max_runs ?? undefined);
    setEnabled(schedule.enabled);
    setTargetText(schedule.targets.join('\n'));
    if (type === 'hdfs') setHdfsActions({ ...DEFAULT_HDFS_ACTIONS, ...schedule.actions } as typeof DEFAULT_HDFS_ACTIONS);
    if (type === 'hive') setHiveActions({ ...DEFAULT_HIVE_ACTIONS, ...schedule.actions } as typeof DEFAULT_HIVE_ACTIONS);
    if (type === 'hbase') setHbaseActions({ ...DEFAULT_HBASE_ACTIONS, ...schedule.actions } as typeof DEFAULT_HBASE_ACTIONS);
  };

  const validateForm = (): string | undefined => {
    if (!targets.canOperate || targets.clusterId === undefined) return '请先选择集群和在线 Worker';
    if (!splitTargets(targetText).length) return '请至少填写一个测试目标';
    if (type === 'hdfs' && !hdfsActions.create_files && !hdfsActions.append_files && !hdfsActions.delete_files && !hdfsActions.rename_files) return '请至少启用一个 HDFS 测试动作';
    if (type === 'hive' && !hiveActions.insert_rows && !hiveActions.add_column && !hiveActions.add_partition && !hiveActions.drop_partition && !hiveActions.truncate) return '请至少启用一个 Hive 测试动作';
    if (type === 'hbase' && !hbaseActions.put_rows && !hbaseActions.delete_rows && !hbaseActions.add_column_family) return '请至少启用一个 HBase 测试动作';
    if (!Number.isInteger(interval) || interval < 60 || interval > 86400) return '间隔需为 60..86400 秒';
    if (maxRuns !== undefined && (!Number.isInteger(maxRuns) || maxRuns < 1 || maxRuns > 10000)) return '最大次数需为 1..10000';
    return undefined;
  };

  const submit = async () => {
    const error = validateForm();
    if (error) {
      message.warning(error);
      return;
    }
    if (targets.clusterId === undefined) return;
    const input: TestScheduleInput = {
      cluster_id: targets.clusterId,
      name: name.trim() || undefined,
      enabled,
      interval_seconds: interval,
      max_runs: maxRuns ?? null,
      clear_max_runs: maxRuns === undefined,
      targets: splitTargets(targetText),
      actions: currentActions(),
    };
    modal.confirm({
      title: editing ? '更新测试调度？' : '创建测试调度？',
      content: `目标：${input.targets.join('、')}；动作：${actionSummary(type, input.actions)}；间隔：${intervalText(interval)}${enabled ? '（立即启用）' : '（先暂停）'}`,
      okText: editing ? '保存调度' : '创建调度',
      okButtonProps: { danger: enabled },
      onOk: async () => {
        if (editing) await api.updateTestSchedule(editing.id, input);
        else await api.createTestSchedule(input);
        message.success(editing ? '测试调度已更新' : '测试调度已创建');
        setEditing(undefined);
        await loadSchedules();
      },
    });
  };

  const toggleSchedule = (schedule: TestSchedule) => {
    modal.confirm({
      title: schedule.enabled ? '暂停测试调度？' : '启用测试调度？',
      content: schedule.enabled ? '暂停后不会自动执行，已有运行中的任务不会被取消。' : `启用后按调度真实修改数据：${actionSummary(type, schedule.actions)}。`,
      okText: schedule.enabled ? '暂停' : '确认启用',
      okButtonProps: schedule.enabled ? {} : { danger: true },
      onOk: async () => {
        await api.toggleTestSchedule(schedule.id, !schedule.enabled);
        message.success(schedule.enabled ? '调度已暂停' : '调度已启用');
        await loadSchedules();
      },
    });
  };

  const runNow = (schedule: TestSchedule) => {
    modal.confirm({
      title: `立即执行「${schedule.name}」？`,
      content: `将真实执行：${actionSummary(type, schedule.actions)}；目标：${schedule.targets.join('、')}。`,
      okText: '立即执行',
      okButtonProps: { danger: true },
      onOk: async () => {
        const job = await api.runTestSchedule(schedule.id);
        message.success(`已提交调度任务：${job.id}`);
        await loadSchedules();
      },
    });
  };

  const removeSchedule = (schedule: TestSchedule) => {
    modal.confirm({
      title: '删除测试调度？',
      content: `将删除「${schedule.name}」及其运行历史；正在运行的任务不会自动取消。`,
      okText: '删除调度',
      okButtonProps: { danger: true },
      onOk: async () => {
        await api.deleteTestSchedule(schedule.id);
        message.success('调度已删除');
        if (editing?.id === schedule.id) setEditing(undefined);
        await loadSchedules();
      },
    });
  };

  const openHistory = async (schedule: TestSchedule) => {
    setHistorySchedule(schedule);
    setHistoryLoading(true);
    try {
      setHistory(await api.testScheduleRuns(schedule.id));
    } catch (reason) {
      message.error(reason instanceof Error ? reason.message : '运行历史加载失败');
      setHistory([]);
    } finally {
      setHistoryLoading(false);
    }
  };

  const columns = useMemo<ColumnsType<TestSchedule>>(() => [
    {
      title: '调度',
      key: 'name',
      width: 220,
      render: (_, schedule) => (
        <div className="table-primary">
          <span>{schedule.name}</span>
          <span className="table-secondary mono">{schedule.id}</span>
        </div>
      ),
    },
    {
      title: '集群',
      key: 'cluster',
      width: 160,
      render: (_, schedule) => targets.clusters.find((cluster) => cluster.id === schedule.cluster_id)?.name ?? `集群 #${schedule.cluster_id}`,
    },
    {
      title: '目标',
      key: 'targets',
      width: 230,
      render: (_, schedule) => <span className="mono path-text">{schedule.targets.join('、')}</span>,
    },
    {
      title: '动作',
      key: 'actions',
      width: 230,
      render: (_, schedule) => actionSummary(type, schedule.actions),
    },
    { title: '间隔', key: 'interval', width: 110, render: (_, schedule) => intervalText(schedule.interval_seconds) },
    {
      title: '状态',
      key: 'state',
      width: 150,
      render: (_, schedule) => (
        <Space direction="vertical" size={2}>
          <Tag color={schedule.enabled ? 'success' : 'default'}>{schedule.enabled ? '已启用' : '已暂停'}</Tag>
          <Typography.Text type="secondary" className="tiny-text">
            已运行 {schedule.run_count} 次{schedule.last_state ? ` · ${schedule.last_state}` : ''}
          </Typography.Text>
        </Space>
      ),
    },
    {
      title: '下次运行',
      key: 'next',
      width: 165,
      render: (_, schedule) => <span className="mono tiny-text">{schedule.next_run_at_ms ? formatEpochMs(schedule.next_run_at_ms) : '—'}</span>,
    },
    {
      title: '操作',
      key: 'actions-cell',
      width: 260,
      fixed: 'right',
      render: (_, schedule) => (
        <Space size={0} wrap>
          <Button type="link" size="small" icon={<PlayCircleOutlined />} onClick={() => runNow(schedule)}>执行</Button>
          <Button type="link" size="small" icon={<HistoryOutlined />} onClick={() => void openHistory(schedule)}>历史</Button>
          <Button type="link" size="small" icon={<EditOutlined />} onClick={() => loadForEdit(schedule)}>编辑</Button>
          <Button type="link" size="small" onClick={() => toggleSchedule(schedule)}>{schedule.enabled ? '暂停' : '启用'}</Button>
          <Button type="link" size="small" danger icon={<DeleteOutlined />} onClick={() => removeSchedule(schedule)}>删除</Button>
        </Space>
      ),
    },
  ], [targets.clusters, type]);

  const targetPlaceholder = type === 'hdfs'
    ? '/backup-test/data'
    : type === 'hive' ? 'orbit_test.tbl_a\norbit_test.tbl_b' : 'orbit_test:table_a\ndefault:table_b';

  return (
    <>
      <DataSourceSectionNav type={type} />
      <DataSourceTargetBar targets={targets} />
      <Card className="content-card section-gap" variant="borderless" title={`${CLUSTER_TYPE_LABELS[type]} 测试调度配置`}>
        <Alert
          className="section-gap-small"
          type="info"
          showIcon
          message="定时变更用于测试备份：按固定间隔真实新增 / 修改 / 删除数据；上一轮完成后等待间隔再执行下一轮。"
        />
        {editing && (
          <Alert className="section-gap-small" type="warning" showIcon message={`正在编辑调度：${editing.name}`}
            action={<Button size="small" onClick={() => setEditing(undefined)}>取消编辑</Button>} />
        )}
        <div className="schedule-form-grid section-gap-small">
          <div>
            <Typography.Text>调度名称</Typography.Text>
            <Input value={name} onChange={(event) => setName(event.target.value)} placeholder={`${CLUSTER_TYPE_LABELS[type]} 备份测试`} maxLength={64} />
          </div>
          <div>
            <Typography.Text>执行间隔（秒）</Typography.Text>
            <InputNumber min={60} max={86400} value={interval} onChange={(value) => setIntervalSeconds(Number(value ?? 300))} style={{ width: '100%' }} />
          </div>
          <div>
            <Typography.Text>最大执行次数（可选）</Typography.Text>
            <InputNumber min={1} max={10000} value={maxRuns} onChange={(value) => setMaxRuns(value === null ? undefined : Number(value))} style={{ width: '100%' }} placeholder="不限" />
          </div>
          <div>
            <Typography.Text>保存后启用</Typography.Text>
            <div><Switch checked={enabled} onChange={setEnabled} /></div>
          </div>
        </div>
        <div className="section-gap-small">
          <Typography.Text>测试目标（每行一个）</Typography.Text>
          <Input.TextArea rows={3} value={targetText} onChange={(event) => setTargetText(event.target.value)}
            placeholder={targetPlaceholder} className="code-editor" spellCheck={false} />
          {type === 'hive' && <Typography.Text type="secondary" className="tiny-text">格式：数据库.表；default 等系统库不允许作为定时测试目标。</Typography.Text>}
          {type === 'hbase' && <Typography.Text type="secondary" className="tiny-text">格式：namespace:table；未写命名空间时按 default 处理。</Typography.Text>}
          {type === 'hdfs' && <Typography.Text type="secondary" className="tiny-text">格式：Worker 上的 HDFS 目录绝对路径，必须位于集群允许范围内。</Typography.Text>}
        </div>
        <div className="section-gap-small">
          <Typography.Text strong>测试动作</Typography.Text>
          {type === 'hdfs' && (
            <div className="action-grid">
              <div className="action-row">
                <Checkbox checked={hdfsActions.create_files} onChange={(event) => setHdfsActions({ ...hdfsActions, create_files: event.target.checked })}>创建文件</Checkbox>
                <InputNumber min={1} max={100} value={hdfsActions.create_count} disabled={!hdfsActions.create_files} onChange={(value) => setHdfsActions({ ...hdfsActions, create_count: Number(value ?? 5) })} addonAfter="个" />
              </div>
              <div className="action-row">
                <Checkbox checked={hdfsActions.append_files} onChange={(event) => setHdfsActions({ ...hdfsActions, append_files: event.target.checked })}>追加文件</Checkbox>
                <InputNumber min={1} max={100} value={hdfsActions.append_count} disabled={!hdfsActions.append_files} onChange={(value) => setHdfsActions({ ...hdfsActions, append_count: Number(value ?? 5) })} addonAfter="个" />
              </div>
              <div className="action-row">
                <Checkbox checked={hdfsActions.rename_files} onChange={(event) => setHdfsActions({ ...hdfsActions, rename_files: event.target.checked })}>重命名文件</Checkbox>
                <InputNumber min={1} max={100} value={hdfsActions.rename_count} disabled={!hdfsActions.rename_files} onChange={(value) => setHdfsActions({ ...hdfsActions, rename_count: Number(value ?? 5) })} addonAfter="个" />
              </div>
              <div className="action-row">
                <Checkbox checked={hdfsActions.delete_files} onChange={(event) => setHdfsActions({ ...hdfsActions, delete_files: event.target.checked })}>删除文件</Checkbox>
                <InputNumber min={1} max={100} value={hdfsActions.delete_count} disabled={!hdfsActions.delete_files} onChange={(value) => setHdfsActions({ ...hdfsActions, delete_count: Number(value ?? 5) })} addonAfter="个" />
              </div>
              <div className="action-row">
                <Typography.Text>文件大小范围</Typography.Text>
                <Space>
                  <InputNumber min={1} max={16 * 1024 * 1024} value={hdfsActions.min_bytes} onChange={(value) => setHdfsActions({ ...hdfsActions, min_bytes: Number(value ?? 16) })} addonBefore="最小" addonAfter="字节" />
                  <InputNumber min={1} max={16 * 1024 * 1024} value={hdfsActions.max_bytes} onChange={(value) => setHdfsActions({ ...hdfsActions, max_bytes: Number(value ?? 256) })} addonBefore="最大" addonAfter="字节" />
                </Space>
              </div>
            </div>
          )}
          {type === 'hive' && (
            <div className="action-grid">
              <div className="action-row">
                <Checkbox checked={hiveActions.insert_rows} onChange={(event) => setHiveActions({ ...hiveActions, insert_rows: event.target.checked })}>插入数据行</Checkbox>
                <InputNumber min={1} max={100} value={hiveActions.insert_count} disabled={!hiveActions.insert_rows} onChange={(value) => setHiveActions({ ...hiveActions, insert_count: Number(value ?? 5) })} addonAfter="行 / 表" />
              </div>
              <div className="action-row">
                <Checkbox checked={hiveActions.add_column} onChange={(event) => setHiveActions({ ...hiveActions, add_column: event.target.checked })}>添加测试列</Checkbox>
                <Select value={hiveActions.column_type} disabled={!hiveActions.add_column} style={{ width: 150 }}
                  onChange={(value) => setHiveActions({ ...hiveActions, column_type: value })}
                  options={['string', 'int', 'bigint', 'double', 'boolean'].map((value) => ({ value, label: value }))} />
              </div>
              <div className="action-row"><Checkbox checked={hiveActions.add_partition} onChange={(event) => setHiveActions({ ...hiveActions, add_partition: event.target.checked })}>添加分区</Checkbox></div>
              <div className="action-row"><Checkbox checked={hiveActions.drop_partition} onChange={(event) => setHiveActions({ ...hiveActions, drop_partition: event.target.checked })}>删除一个分区</Checkbox></div>
              <div className="action-row"><Checkbox checked={hiveActions.truncate} onChange={(event) => setHiveActions({ ...hiveActions, truncate: event.target.checked })}>清空表（TRUNCATE）</Checkbox></div>
            </div>
          )}
          {type === 'hbase' && (
            <div className="action-grid">
              <div className="action-row">
                <Checkbox checked={hbaseActions.put_rows} onChange={(event) => setHbaseActions({ ...hbaseActions, put_rows: event.target.checked })}>写入测试行</Checkbox>
                <InputNumber min={1} max={100} value={hbaseActions.put_count} disabled={!hbaseActions.put_rows} onChange={(value) => setHbaseActions({ ...hbaseActions, put_count: Number(value ?? 5) })} addonAfter="行 / 表" />
              </div>
              <div className="action-row">
                <Checkbox checked={hbaseActions.delete_rows} onChange={(event) => setHbaseActions({ ...hbaseActions, delete_rows: event.target.checked })}>删除测试行</Checkbox>
                <InputNumber min={1} max={100} value={hbaseActions.delete_count} disabled={!hbaseActions.delete_rows} onChange={(value) => setHbaseActions({ ...hbaseActions, delete_count: Number(value ?? 5) })} addonAfter="行 / 表" />
              </div>
              <div className="action-row">
                <Checkbox checked={hbaseActions.add_column_family} onChange={(event) => setHbaseActions({ ...hbaseActions, add_column_family: event.target.checked })}>添加列族</Checkbox>
                <Input value={hbaseActions.column_family} disabled={!hbaseActions.add_column_family} onChange={(event) => setHbaseActions({ ...hbaseActions, column_family: event.target.value })} placeholder="bk_test" style={{ width: 150 }} />
              </div>
            </div>
          )}
        </div>
        <div className="modal-actions section-gap-small">
          <Button onClick={() => { setEditing(undefined); setName(''); setTargetText(''); }}>重置</Button>
          <Button type="primary" icon={<PlusOutlined />} loading={Boolean(targets.busyOperation)} disabled={!targets.canOperate} onClick={() => void submit()}>
            {editing ? '保存调度修改' : '创建测试调度'}
          </Button>
        </div>
      </Card>

      <Card className="content-card section-gap" variant="borderless"
        title={`${CLUSTER_TYPE_LABELS[type]} 测试调度`}
        extra={<Button icon={<ReloadOutlined />} size="small" loading={schedulesLoading} onClick={() => void loadSchedules()}>刷新</Button>}>
        {schedulesError && <Alert className="section-gap-small" type="error" showIcon message={schedulesError} />}
        <PageState loading={schedulesLoading && schedules.length === 0} empty={!schedulesLoading && !schedulesError && schedules.length === 0}
          emptyDescription="还没有测试调度，先在上方创建" onRetry={() => void loadSchedules()}>
          <Table<TestSchedule>
            rowKey="id"
            size="small"
            columns={columns}
            dataSource={schedules}
            scroll={{ x: 1450 }}
            pagination={{ pageSize: 20, showSizeChanger: true, showTotal: (total) => `共 ${total} 个调度` }}
            locale={{ emptyText: '暂无调度' }}
          />
        </PageState>
      </Card>

      <Modal title={`运行历史 · ${historySchedule?.name ?? ''}`} open={Boolean(historySchedule)} onCancel={() => setHistorySchedule(undefined)} footer={null} width={860} destroyOnClose>
        <Table<TestScheduleRun>
          rowKey="id"
          size="small"
          loading={historyLoading}
          dataSource={history}
          pagination={false}
          scroll={{ y: 420 }}
          columns={[
            { title: '时间', key: 'time', width: 170, render: (_, run) => <span className="mono tiny-text">{formatDateTime(new Date(run.started_at_ms).toISOString())}</span> },
            { title: '触发', dataIndex: 'trigger', width: 100 },
            { title: '状态', key: 'state', width: 110, render: (_, run) => <StatusTag status={run.state} /> },
            { title: '目标', key: 'targets', render: (_, run) => run.results.length ? run.results.map((result) => (
              <div key={result.target} className="mono tiny-text">
                {result.target}：新增 {result.added ?? 0} · 修改 {result.modified ?? 0} · 删除 {result.deleted ?? 0} · 失败 {result.failed ?? 0}{result.column ? ` · 列 ${result.column}` : ''}{result.message ? ` · ${result.message}` : ''}
              </div>
            )) : (run.message || '—') },
          ]}
        />
      </Modal>
    </>
  );
}

export function TestOpsPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const rawType = searchParams.get('type') ?? 'hdfs';
  const type: ClusterType = isClusterType(rawType) ? rawType : 'hdfs';

  if (type === 'kudu') {
    return (
      <div>
        <div className="page-header">
          <div>
            <Typography.Title level={2} className="page-header__title">测试调度</Typography.Title>
            <Typography.Text type="secondary">按固定间隔执行数据变更动作，用于验证全量、增量与定时备份</Typography.Text>
          </div>
          <Segmented
            value={type}
            onChange={(value) => setSearchParams({ type: String(value) })}
            options={CLUSTER_TYPES.map((item) => ({ value: item, label: `${CLUSTER_TYPE_LABELS[item]}` }))}
          />
        </div>
        <KuduTestOpsPage />
      </div>
    );
  }

  return (
    <div>
      <div className="page-header">
        <div>
          <Typography.Title level={2} className="page-header__title">测试调度</Typography.Title>
          <Typography.Text type="secondary">按固定间隔执行 HDFS / Hive / HBase 数据变更动作，用于验证全量、增量与定时备份</Typography.Text>
        </div>
        <Segmented
          value={type}
          onChange={(value) => setSearchParams({ type: String(value) })}
          options={CLUSTER_TYPES.map((item) => ({ value: item, label: CLUSTER_TYPE_LABELS[item] }))}
        />
      </div>
      <DatasourceTestOps type={type} />
    </div>
  );
}
