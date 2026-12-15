import { Alert, App, Button, Checkbox, Col, Form, Input, InputNumber, Modal, Row, Select, Switch, Typography } from 'antd';
import { useMemo, useState } from 'react';
import { TestActionFields } from '@/components/kudu/TestActionFields';
import {
  enabledTestActions, isSystemTableSummary, tableShortName, testActionSummary,
  testActionsFromSchedule, testActionsToSchedule,
} from '@/lib/kudu';
import type { KuduTestActions, KuduTestSchedule, KuduTestScheduleInput, KuduTableSummary } from '@/types';

interface ScheduleFormValue {
  name?: string;
  enabled: boolean;
  interval_seconds: number;
  max_runs?: number | null;
  endAt?: string;
  tables: string[];
  actions: KuduTestActions;
}

interface TestScheduleModalProps {
  clusterId: number;
  schedule?: KuduTestSchedule;
  tables: KuduTableSummary[];
  defaultTables: string[];
  defaultActions: KuduTestActions;
  onClose: () => void;
  onSubmit: (input: KuduTestScheduleInput) => Promise<void>;
}

function localDateTime(value?: number | null): string | undefined {
  if (value === null || value === undefined) return undefined;
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return undefined;
  const pad = (part: number) => String(part).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

export function TestScheduleModal({ clusterId, schedule, tables, defaultTables, defaultActions, onClose, onSubmit }: TestScheduleModalProps) {
  const [form] = Form.useForm<ScheduleFormValue>();
  const [saving, setSaving] = useState(false);
  const [acknowledged, setAcknowledged] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();
  const values = Form.useWatch([], form) as ScheduleFormValue | undefined;
  const options = useMemo(() => tables.filter((table) => !isSystemTableSummary(table)).map((table) => ({
    value: table.name,
    label: `${table.db || 'default'} · ${tableShortName(table.name)}`,
  })), [tables]);
  const summary = values?.actions ? testActionSummary(values.actions) : [];

  const submit = async (current: ScheduleFormValue) => {
    setError(undefined);
    let endAtMs: number | null = null;
    try {
      const tableAction = current.actions.deleteRows || current.actions.addColumn || current.actions.addRows;
      if (tableAction && !current.tables.length) throw new Error('请至少选择一张表');
      if (current.tables.length > 50) throw new Error('单次最多选择 50 张表');
      if (!enabledTestActions(current.actions)) throw new Error('请至少启用一个测试动作');
      if (current.actions.deleteRows && (!Number.isInteger(current.actions.deleteCount) || current.actions.deleteCount < 1 || current.actions.deleteCount > 100)) throw new Error('删除条数需为 1..100 的整数');
      if (current.actions.addRows && (!Number.isInteger(current.actions.addCount) || current.actions.addCount < 1 || current.actions.addCount > 100)) throw new Error('新增条数需为 1..100 的整数');
      if (current.actions.createTables && current.actions.createTableCount != null && (!Number.isInteger(current.actions.createTableCount) || current.actions.createTableCount < 1 || current.actions.createTableCount > 20)) throw new Error('每轮创建表数需为 1..20 的整数');
      if (current.actions.createTables && current.actions.createTableRows != null && (!Number.isInteger(current.actions.createTableRows) || current.actions.createTableRows < 1 || current.actions.createTableRows > 100)) throw new Error('每表测试行数需为 1..100 的整数');
      if (!Number.isInteger(current.interval_seconds) || current.interval_seconds < 60 || current.interval_seconds > 86400) throw new Error('执行间隔需为 60..86400 秒的整数');
      if (current.max_runs !== null && current.max_runs !== undefined && (!Number.isInteger(current.max_runs) || current.max_runs < 1 || current.max_runs > 10000)) throw new Error('最多执行次数需为 1..10000 的整数');
      if (current.endAt) {
        endAtMs = new Date(current.endAt).getTime();
        if (!Number.isFinite(endAtMs) || endAtMs <= Date.now()) throw new Error('结束时间必须晚于当前时间');
      }
      if (current.enabled && !acknowledged) throw new Error('请确认调度会真实删除、修改或创建表');
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '调度配置无效';
      setError(text);
      message.warning(text);
      return;
    }
    setSaving(true);
    try {
      await onSubmit({
        cluster_id: clusterId,
        name: current.name?.trim() || null,
        enabled: current.enabled,
        interval_seconds: current.interval_seconds,
        max_runs: current.max_runs ?? undefined,
        clear_max_runs: Boolean(schedule) && current.max_runs == null && schedule?.max_runs != null,
        end_at_ms: endAtMs ?? undefined,
        clear_end_at_ms: Boolean(schedule) && endAtMs == null && schedule?.end_at_ms != null,
        tables: current.tables,
        actions: testActionsToSchedule(current.actions),
      });
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '调度保存失败';
      setError(text);
      message.error(text);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Modal
      title={schedule ? `编辑调度 · ${schedule.name}` : '新建测试调度'}
      open
      onCancel={() => { if (!saving) onClose(); }}
      footer={null}
      width={920}
      destroyOnHidden
      maskClosable={!saving}
    >
      {error && <Alert className="section-gap-small" type="error" showIcon message={error} />}
      <Form
        form={form}
        layout="vertical"
        initialValues={{
          name: schedule?.name ?? '',
          enabled: schedule?.enabled ?? true,
          interval_seconds: schedule?.interval_seconds ?? 300,
          max_runs: schedule?.max_runs ?? null,
          endAt: localDateTime(schedule?.end_at_ms),
          tables: schedule?.tables ?? defaultTables,
          actions: schedule ? testActionsFromSchedule(schedule.actions) : defaultActions,
        }}
        onFinish={(current) => void submit(current)}
      >
        <Row gutter={16}>
          <Col xs={24} md={12}>
            <Form.Item name="name" label="任务名称" extra="留空由服务端自动生成"><Input maxLength={64} placeholder="例如 backup-smoke" /></Form.Item>
          </Col>
          <Col xs={12} md={4}>
            <Form.Item name="interval_seconds" label="间隔（秒）" rules={[{ required: true, message: '请输入间隔' }]}><InputNumber min={60} max={86400} precision={0} style={{ width: '100%' }} /></Form.Item>
          </Col>
          <Col xs={12} md={4}>
            <Form.Item name="max_runs" label="最多执行次数"><InputNumber min={1} max={10000} precision={0} placeholder="不限" style={{ width: '100%' }} /></Form.Item>
          </Col>
          <Col xs={24} md={4}>
            <Form.Item name="enabled" label="启用" valuePropName="checked"><Switch /></Form.Item>
          </Col>
        </Row>
        <Form.Item name="endAt" label="结束时间（可选）"><Input type="datetime-local" style={{ width: 260 }} /></Form.Item>
        <Form.Item name="tables" label="选择表（最多 50 张，仅删除/加列/新增行动作需要）" extra="只启用「自动创建表」时可留空，新表由自动建表动作创建。">
          <Select mode="multiple" allowClear showSearch optionFilterProp="label" placeholder="搜索并选择多张表（仅自动建表可留空）" options={options} maxTagCount="responsive" />
        </Form.Item>
        <div className="form-section-title">测试动作</div>
        <TestActionFields form={form} />
        <div className="kudu-schedule-preview section-gap-small">
          <Typography.Text strong>{values?.tables?.length ?? 0} 张表 · {summary.length || 0} 个动作</Typography.Text>
          <Typography.Text type="secondary">{summary.join('；') || '尚未选择动作'}</Typography.Text>
          <Typography.Text type="secondary" className="mono tiny-text">{(values?.tables ?? []).slice(0, 8).join('、')}</Typography.Text>
        </div>
        <Checkbox checked={acknowledged} onChange={(event) => setAcknowledged(event.target.checked)} className="section-gap-small">
          我确认此调度启用后会按固定顺序真实删除、修改所选表的数据 / 结构，并创建自动建表动作生成的新表与测试数据。
        </Checkbox>
        <div className="modal-actions">
          <Button onClick={onClose} disabled={saving}>取消</Button>
          <Button type="primary" htmlType="submit" loading={saving}>{schedule ? '保存修改' : '保存并启用'}</Button>
        </div>
      </Form>
    </Modal>
  );
}
