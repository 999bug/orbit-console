import { CheckOutlined, CodeOutlined, DownOutlined, UpOutlined } from '@ant-design/icons';
import { Alert, Button, Collapse, Form, Input, InputNumber, Modal, Select, Space, Switch, Table, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useEffect, useMemo, useState } from 'react';
import { api } from '@/lib/api';
import { formatBytes } from '@/lib/format';
import { DEFAULT_STEPS_JSON, parseSteps, STEP_FIELDS } from '@/lib/taskSteps';
import type { ChangeTask, Host, TaskInput, TaskStep } from '@/types';
import { App } from 'antd';

interface TaskFormModalProps {
  open: boolean;
  task?: ChangeTask;
  initialHostId?: number;
  onClose: () => void;
  onSave: (input: TaskInput, id?: number) => Promise<void>;
}

interface TaskFormValues extends Omit<TaskInput, 'steps' | 'version'> {
  stepsText: string;
}

function TaskFormContent({ task, initialHostId, onClose, onSave }: Omit<TaskFormModalProps, 'open'>) {
  const { message } = App.useApp();
  const [form] = Form.useForm<TaskFormValues>();
  const [hosts, setHosts] = useState<Host[]>([]);
  const [hostsError, setHostsError] = useState<string>();
  const [saving, setSaving] = useState(false);
  const [stepsText, setStepsText] = useState(task ? JSON.stringify(task.steps, null, 2) : DEFAULT_STEPS_JSON);
  const [submitError, setSubmitError] = useState<string>();
  const maxBytes = Form.useWatch('max_bytes', form);

  useEffect(() => {
    const controller = new AbortController();
    api.hosts(controller.signal)
      .then(setHosts)
      .catch((error: unknown) => {
        if (!(error instanceof DOMException && error.name === 'AbortError')) {
          setHostsError(error instanceof Error ? error.message : '主机加载失败');
        }
      });
    return () => controller.abort();
  }, []);

  useEffect(() => {
    if (task || !initialHostId || form.getFieldValue('root')) return;
    const host = hosts.find((item) => item.id === initialHostId);
    if (host?.allowed_roots[0]) form.setFieldsValue({ root: host.allowed_roots[0] });
  }, [form, hosts, initialHostId, task]);

  const stepsError = useMemo(() => {
    try {
      parseSteps(stepsText);
      return undefined;
    } catch (error) {
      return error instanceof Error ? error.message : '步骤 JSON 无效';
    }
  }, [stepsText]);

  const submit = async (values: TaskFormValues) => {
    setSubmitError(undefined);
    let steps: TaskStep[];
    try {
      steps = parseSteps(values.stepsText);
    } catch (error) {
      setSubmitError(error instanceof Error ? error.message : '步骤 JSON 无效');
      return;
    }
    setSaving(true);
    try {
      const { stepsText: _stepsText, ...fields } = values;
      await onSave({
        ...fields,
        steps,
        version: task?.version,
      }, task?.id);
    } catch (error) {
      setSubmitError(error instanceof Error ? error.message : '任务保存失败');
      message.error(error instanceof Error ? error.message : '任务保存失败');
    } finally {
      setSaving(false);
    }
  };

  const guideColumns: ColumnsType<{ field: keyof TaskStep; description: string }> = [
    { title: '字段', dataIndex: 'field', width: 120, render: (field: keyof TaskStep) => <code>{field}</code> },
    { title: '说明', dataIndex: 'description' },
  ];

  return (
    <Form
      form={form}
      layout="vertical"
      initialValues={{
        name: task?.name ?? '',
        host_id: task?.host_id ?? initialHostId,
        cron: task?.cron ?? '0 2 * * *',
        timezone: task?.timezone ?? 'Asia/Shanghai',
        root: task?.root ?? '',
        stepsText,
        enabled: task?.enabled ?? true,
        dry_run: task?.dry_run ?? true,
        stop_on_error: task?.stop_on_error ?? true,
        timeout_seconds: task?.timeout_seconds ?? 300,
        max_files: task?.max_files ?? 100,
        max_bytes: task?.max_bytes ?? 1024 ** 3,
      }}
      onFinish={submit}
      onValuesChange={(changed) => {
        if (Object.prototype.hasOwnProperty.call(changed, 'stepsText')) setStepsText(changed.stepsText as string);
      }}
      requiredMark="optional"
    >
      <div className="form-section-title">基本信息</div>
      <div className="form-grid two-columns">
        <Form.Item name="name" label="任务名称" rules={[{ required: true, message: '请输入任务名称' }]}>
          <Input placeholder="例如：每日生成报表" maxLength={100} autoFocus />
        </Form.Item>
        <Form.Item name="host_id" label="目标主机" rules={[{ required: true, message: '请选择目标主机' }]} extra={hostsError}>
          <Select
            placeholder="选择主机"
            onChange={(value: number) => {
              if (task) return;
              const host = hosts.find((item) => item.id === value);
              form.setFieldsValue({ root: host?.allowed_roots[0] ?? '' });
            }}
            options={hosts.map((host) => ({
              value: host.id,
              label: `${host.name} · ${host.status === 'online' ? '在线' : '离线'}`,
            }))}
            notFoundContent={hostsError ?? '暂无主机，请先添加主机'}
          />
        </Form.Item>
        <Form.Item name="cron" label="Cron 表达式" rules={[{ required: true, message: '请输入 Cron 表达式' }]} extra="标准五段式，例如每天 02:00：0 2 * * *">
          <Input className="mono" placeholder="0 2 * * *" />
        </Form.Item>
        <Form.Item name="timezone" label="时区" rules={[{ required: true }]}>
          <Select
            showSearch
            options={Array.from(new Set(['Asia/Shanghai', 'UTC', 'Asia/Tokyo', 'Europe/London', 'America/New_York', task?.timezone ?? '']))
              .filter(Boolean)
              .map((value) => ({ value }))}
          />
        </Form.Item>
      </div>
      <Form.Item name="root" label="文件根目录" rules={[{ required: true, message: '请输入文件根目录' }]} extra="所有步骤路径均相对于此目录，且必须位于主机 allowed_roots 内。">
        <Input className="mono" placeholder="/srv/data" />
      </Form.Item>

      <div className="form-section-title">执行策略</div>
      <div className="switch-panel">
        <Form.Item name="enabled" label="启用任务" valuePropName="checked">
          <Switch checkedChildren="启用" unCheckedChildren="停用" />
        </Form.Item>
        <Form.Item name="dry_run" label="预演模式" valuePropName="checked" extra="仅记录计划变更，不写入文件">
          <Switch checkedChildren="预演" unCheckedChildren="写入" />
        </Form.Item>
        <Form.Item name="stop_on_error" label="失败即停止" valuePropName="checked">
          <Switch checkedChildren="停止" unCheckedChildren="继续" />
        </Form.Item>
      </div>
      <div className="form-grid three-columns">
        <Form.Item name="timeout_seconds" label="超时（秒）" rules={[{ required: true }]}>
          <InputNumber min={1} max={86400} precision={0} style={{ width: '100%' }} />
        </Form.Item>
        <Form.Item name="max_files" label="最大文件数" rules={[{ required: true }]}>
          <InputNumber min={1} precision={0} style={{ width: '100%' }} />
        </Form.Item>
        <Form.Item name="max_bytes" label="最大写入字节数" rules={[{ required: true }]} extra={maxBytes ? `约 ${formatBytes(Number(maxBytes))}` : undefined}>
          <InputNumber min={1} max={Number.MAX_SAFE_INTEGER} precision={0} style={{ width: '100%' }} />
        </Form.Item>
      </div>

      <div className="form-section-title form-section-title--with-action">
        <span>变更步骤</span>
        <Space>
          <Button size="small" icon={<UpOutlined />} onClick={() => {
            try {
              const value = JSON.stringify(parseSteps(stepsText), null, 2);
              form.setFieldsValue({ stepsText: value });
              setStepsText(value);
            } catch (error) {
              message.error(error instanceof Error ? error.message : 'JSON 格式错误');
            }
          }}>格式化</Button>
          <Button size="small" icon={<DownOutlined />} onClick={() => {
            form.setFieldsValue({ stepsText: DEFAULT_STEPS_JSON });
            setStepsText(DEFAULT_STEPS_JSON);
          }}>恢复示例</Button>
        </Space>
      </div>
      <Form.Item
        name="stepsText"
        label="步骤 JSON"
        validateStatus={stepsError ? 'error' : undefined}
        help={stepsError}
        extra="提交前会执行 JSON.parse，并校验数组及每个步骤的 type 字段。"
      >
        <Input.TextArea className="code-editor" rows={15} spellCheck={false} onChange={(event) => setStepsText(event.target.value)} />
      </Form.Item>
      {submitError && <Alert className="section-gap-small" type="error" showIcon message={submitError} />}
      <Collapse
        className="section-gap"
        ghost
        items={[{
          key: 'fields',
          label: <Space><CodeOutlined />查看步骤字段说明</Space>,
          children: (
            <>
              <Alert type="info" showIcon message="步骤在数组中按顺序执行" description="建议先创建目录，再创建或修改文件；rename 使用 destination，delete 会永久删除目标路径。" />
              <Table<{ field: keyof TaskStep; description: string }>
                className="section-gap"
                size="small"
                rowKey="field"
                columns={guideColumns}
                dataSource={STEP_FIELDS}
                pagination={false}
                scroll={{ y: 280 }}
              />
            </>
          ),
        }]}
      />
      <div className="modal-actions">
        <Space>
          <Button onClick={onClose}>取消</Button>
          <Button type="primary" htmlType="submit" loading={saving} icon={<CheckOutlined />}>
            {task ? '保存修改' : '创建任务'}
          </Button>
        </Space>
        <Typography.Text type="secondary">版本 {task?.version ?? 1} · 所有路径均受根目录限制</Typography.Text>
      </div>
    </Form>
  );
}

export function TaskFormModal({ open, task, initialHostId, onClose, onSave }: TaskFormModalProps) {
  return (
    <Modal
      title={task ? `编辑任务 · ${task.name}` : '创建变更任务'}
      open={open}
      onCancel={onClose}
      footer={null}
      width={900}
      destroyOnHidden
    >
      {open && <TaskFormContent task={task} initialHostId={initialHostId} onClose={onClose} onSave={onSave} />}
    </Modal>
  );
}
