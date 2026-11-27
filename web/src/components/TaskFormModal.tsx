import { CheckOutlined, CodeOutlined, DownOutlined, UpOutlined } from '@ant-design/icons';
import { Alert, App, Button, Collapse, Form, Input, InputNumber, Modal, Radio, Segmented, Select, Space, Switch, Table, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useEffect, useMemo, useState } from 'react';
import { api } from '@/lib/api';
import { formatBytes } from '@/lib/format';
import { buildSimpleTaskStep, DEFAULT_STEPS_JSON, parseSteps, SIMPLE_TASK_ACTIONS, simpleTaskName, STEP_FIELDS } from '@/lib/taskSteps';
import type { SimpleTaskAction } from '@/lib/taskSteps';
import type { ChangeTask, Host, TaskInput, TaskStep } from '@/types';

interface TaskFormModalProps {
  open: boolean;
  task?: ChangeTask;
  initialHostId?: number;
  onClose: () => void;
  onSave: (input: TaskInput, id?: number) => Promise<void>;
}

interface TaskFormValues extends Omit<TaskInput, 'steps' | 'version'> {
  stepsText: string;
  action: SimpleTaskAction;
  path: string;
  content: string;
}

type TaskFormMode = 'simple' | 'advanced';

function TaskFormContent({ task, initialHostId, onClose, onSave }: Omit<TaskFormModalProps, 'open'>) {
  const { message } = App.useApp();
  const [form] = Form.useForm<TaskFormValues>();
  const [hosts, setHosts] = useState<Host[]>([]);
  const [hostsError, setHostsError] = useState<string>();
  const [saving, setSaving] = useState(false);
  const [mode, setMode] = useState<TaskFormMode>(task ? 'advanced' : 'simple');
  const [stepsText, setStepsText] = useState(task ? JSON.stringify(task.steps, null, 2) : DEFAULT_STEPS_JSON);
  const [submitError, setSubmitError] = useState<string>();
  const maxBytes = Form.useWatch('max_bytes', form);
  const hostId = Form.useWatch('host_id', form);
  const root = Form.useWatch('root', form) ?? '';
  const action = Form.useWatch('action', form) ?? 'create_dir';
  const relativePath = Form.useWatch('path', form) ?? '';
  const dryRun = Form.useWatch('dry_run', form) ?? true;
  const cron = Form.useWatch('cron', form) ?? '0 2 * * *';
  const timezone = Form.useWatch('timezone', form) ?? 'Asia/Shanghai';
  const selectedHost = hosts.find((host) => host.id === hostId);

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
    if (task || form.getFieldValue('root')) return;
    const selected = hosts.find((host) => host.id === form.getFieldValue('host_id'));
    if (selected?.allowed_roots[0]) form.setFieldsValue({ root: selected.allowed_roots[0] });
  }, [form, hosts, task]);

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
    const { stepsText: _stepsText, action: simpleAction, path, content, ...fields } = values;
    let steps: TaskStep[];
    let name = fields.name.trim();
    try {
      if (mode === 'simple') {
        steps = [buildSimpleTaskStep(simpleAction, path, content)];
        name ||= simpleTaskName(simpleAction, path);
      } else {
        steps = parseSteps(values.stepsText);
      }
    } catch (error) {
      const reason = error instanceof Error ? error.message : '任务配置无效';
      setSubmitError(reason);
      message.error(reason);
      return;
    }
    const settings = form.getFieldsValue(true);
    setSaving(true);
    try {
      await onSave({
        name,
        host_id: values.host_id,
        cron: settings.cron || '0 2 * * *',
        timezone: settings.timezone || 'Asia/Shanghai',
        root: values.root,
        steps,
        enabled: settings.enabled ?? true,
        dry_run: values.dry_run,
        stop_on_error: settings.stop_on_error ?? true,
        timeout_seconds: settings.timeout_seconds || 300,
        max_files: settings.max_files || 100,
        max_bytes: settings.max_bytes || 1024 ** 3,
        version: task?.version,
      }, task?.id);
    } catch (error) {
      const reason = error instanceof Error ? error.message : '任务保存失败';
      setSubmitError(reason);
      message.error(reason);
    } finally {
      setSaving(false);
    }
  };

  const guideColumns: ColumnsType<{ field: keyof TaskStep; description: string }> = [
    { title: '字段', dataIndex: 'field', width: 120, render: (field: keyof TaskStep) => <code>{field}</code> },
    { title: '说明', dataIndex: 'description' },
  ];

  const previewPath = root && relativePath.trim()
    ? `${root.replace(/[\\/]+$/, '')}/${relativePath.trim().replace(/^[\\/]+/, '')}`
    : '';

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
        action: 'create_dir',
        path: '',
        content: '',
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
      requiredMark={mode === 'advanced'}
    >
      <div className="task-form-mode">
        <div>
          <Typography.Text strong>{task ? '编辑现有任务' : '选择创建方式'}</Typography.Text>
          <Typography.Text type="secondary" className="tiny-text">
            {mode === 'simple' ? '常用文件操作只需填写路径和内容。' : '可配置完整步骤、调度计划和执行限额。'}
          </Typography.Text>
        </div>
        <Segmented
          value={mode}
          onChange={(value) => setMode(value as TaskFormMode)}
          options={[
            { label: '简单创建', value: 'simple', disabled: Boolean(task) },
            { label: '高级设置', value: 'advanced' },
          ]}
        />
      </div>

      <div className="form-section-title">基本信息</div>
      <div className="form-grid two-columns">
        <Form.Item
          name="name"
          label={mode === 'simple' ? '任务名称（可选）' : '任务名称'}
          rules={mode === 'advanced' ? [{ required: true, message: '请输入任务名称' }] : undefined}
          extra={mode === 'simple' ? '留空会根据操作和路径自动生成。' : undefined}
        >
          <Input placeholder={mode === 'simple' ? '留空自动生成' : '例如：每日生成报表'} maxLength={100} autoFocus={mode === 'simple'} />
        </Form.Item>
        <Form.Item name="host_id" label="目标主机" rules={[{ required: true, message: '请选择目标主机' }]} extra={hostsError}>
          <Select
            placeholder="选择主机"
            disabled={Boolean(task)}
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
      </div>

      {mode === 'simple' ? (
        <>
          <Form.Item name="action" label="要执行的操作" rules={[{ required: true }]}>
            <Radio.Group
              className="task-action-options"
              optionType="button"
              buttonStyle="solid"
              options={SIMPLE_TASK_ACTIONS}
            />
          </Form.Item>
          <div className="form-grid two-columns">
            <Form.Item name="root" label="文件根目录" htmlFor="simple-task-root" rules={[{ required: true, message: '请选择文件根目录' }]}>
              <Select
                id="simple-task-root"
                placeholder="选择主机允许的根目录"
                options={(selectedHost?.allowed_roots ?? []).map((value) => ({ value }))}
                notFoundContent={selectedHost ? '该主机没有配置允许根目录' : '请先选择目标主机'}
              />
            </Form.Item>
            <Form.Item
              name="path"
              label={action === 'create_dir' ? '目录路径' : '文件路径'}
              rules={[{ required: true, message: '请输入文件或目录路径' }]}
              extra="相对于上方根目录，例如 reports/daily。"
            >
              <Input className="mono" placeholder={action === 'create_dir' ? 'reports/daily' : 'reports/result.txt'} maxLength={1000} />
            </Form.Item>
          </div>
          {previewPath && <Typography.Text type="secondary" className="task-path-preview">执行路径：<span className="mono">{previewPath}</span></Typography.Text>}
          {action !== 'create_dir' && (
            <Form.Item name="content" label="文件内容" extra="支持 {{timestamp}}、{{random}}、{{hostname}} 模板；新建文件会覆盖同名文件。">
              <Input.TextArea rows={5} placeholder="输入要写入或追加的内容" />
            </Form.Item>
          )}
          <Form.Item name="dry_run" label="执行方式">
            <Radio.Group
              optionType="button"
              buttonStyle="solid"
              options={[
                { label: '仅预演', value: true },
                { label: '实际写入', value: false },
              ]}
            />
          </Form.Item>
          {!dryRun && <Alert className="section-gap-small" type="warning" showIcon message="任务会实际修改目标主机文件" description="执行前会再次确认；如需调整策略，可切换到高级设置。" />}
          <Typography.Text type="secondary" className="tiny-text">
            当前计划：<span className="mono">{cron}</span>（{timezone}）。默认启用任务，其他参数使用推荐值。
          </Typography.Text>
        </>
      ) : (
        <>
          <div className="form-grid two-columns">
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
            extra="步骤会按数组顺序执行；路径均受任务根目录限制。"
          >
            <Input.TextArea className="code-editor" rows={12} spellCheck={false} onChange={(event) => setStepsText(event.target.value)} />
          </Form.Item>
          <Collapse
            className="section-gap"
            ghost
            items={[{
              key: 'fields',
              label: <Space><CodeOutlined />查看步骤字段说明</Space>,
              children: (
                <Table<{ field: keyof TaskStep; description: string }>
                  size="small"
                  rowKey="field"
                  columns={guideColumns}
                  dataSource={STEP_FIELDS}
                  pagination={false}
                  scroll={{ y: 240 }}
                />
              ),
            }]}
          />
        </>
      )}

      {submitError && <Alert className="section-gap-small" type="error" showIcon message={submitError} />}
      <div className="modal-actions">
        <Space>
          <Button onClick={onClose}>取消</Button>
          <Button type="primary" htmlType="submit" loading={saving} icon={<CheckOutlined />}>
            {task ? '保存修改' : '创建任务'}
          </Button>
        </Space>
        <Typography.Text type="secondary">{task ? `版本 ${task.version}` : '所有路径均受根目录限制'}</Typography.Text>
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
      width={820}
      destroyOnHidden
    >
      {open && <TaskFormContent task={task} initialHostId={initialHostId} onClose={onClose} onSave={onSave} />}
    </Modal>
  );
}
