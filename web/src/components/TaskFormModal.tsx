import { CheckOutlined, CodeOutlined, DownOutlined, UpOutlined } from '@ant-design/icons';
import { Alert, App, Button, Collapse, Form, Input, InputNumber, Modal, Radio, Segmented, Select, Space, Switch, Table, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useEffect, useMemo, useState } from 'react';
import { api } from '@/lib/api';
import { formatBytes } from '@/lib/format';
import {
  buildGenerateTreeStep,
  buildSimpleTaskStep,
  DEFAULT_STEPS_JSON,
  estimateGenerateTree,
  GENERATOR_DEFAULTS,
  generatorTaskName,
  parseSteps,
  SIMPLE_TASK_ACTIONS,
  simpleTaskName,
  STEP_FIELDS,
} from '@/lib/taskSteps';
import type { GeneratorInput, SimpleTaskAction } from '@/lib/taskSteps';
import type { ChangeTask, Host, TaskInput, TaskStep } from '@/types';

interface TaskFormModalProps {
  open: boolean;
  task?: ChangeTask;
  initialHostId?: number;
  onClose: () => void;
  onSave: (input: TaskInput, id?: number) => Promise<void>;
}

type TaskFormMode = 'batch' | 'simple' | 'advanced';
type ScheduleMode = 'once' | 'cron';

interface TaskFormValues {
  name: string;
  host_id: number;
  schedule: ScheduleMode;
  cron: string;
  timezone: string;
  root: string;
  stepsText: string;
  action: SimpleTaskAction;
  path: string;
  content: string;
  gen_path: string;
  gen_levels: number;
  gen_dirs: number;
  gen_files: number;
  gen_dir_name: string;
  gen_file_name: string;
  gen_size_mode: 'fixed' | 'range';
  gen_min_size: string;
  gen_max_size: string;
  enabled: boolean;
  dry_run: boolean;
  stop_on_error: boolean;
  timeout_seconds: number;
  max_files: number;
  max_bytes: number;
}

function inferMode(task?: ChangeTask): TaskFormMode {  if (!task) return 'batch';
  if (task.steps.length === 1 && task.steps[0].type === 'generate_tree') return 'batch';
  return 'advanced';
}

function friendlyError(reason: string): string {
  if (reason.includes('one-time task must run immediately')) {
    return '目标主机当前离线，一次性任务需要立即执行。请先上线主机，或切换为周期性任务。';
  }
  return reason;
}

function expandName(pattern: string, level: number, index: number): string {
  return pattern.replaceAll('{level}', String(level)).replaceAll('{index}', String(index));
}

function generatorInputFromStep(step?: TaskStep): GeneratorInput {
  if (!step || step.type !== 'generate_tree') return { ...GENERATOR_DEFAULTS };
  return {
    path: step.path ?? GENERATOR_DEFAULTS.path,
    levels: step.levels || GENERATOR_DEFAULTS.levels,
    dirsPerLevel: step.dirs_per_level ?? GENERATOR_DEFAULTS.dirsPerLevel,
    filesPerDir: step.files_per_dir ?? GENERATOR_DEFAULTS.filesPerDir,
    dirName: step.dir_name || GENERATOR_DEFAULTS.dirName,
    fileName: step.file_name || GENERATOR_DEFAULTS.fileName,
    minSize: step.min_size ?? '',
    maxSize: step.max_size ?? '',
  };
}

function TaskFormContent({ task, initialHostId, onClose, onSave }: Omit<TaskFormModalProps, 'open'>) {
  const { message } = App.useApp();
  const [form] = Form.useForm<TaskFormValues>();
  const [hosts, setHosts] = useState<Host[]>([]);
  const [hostsError, setHostsError] = useState<string>();
  const [saving, setSaving] = useState(false);
  const [mode, setMode] = useState<TaskFormMode>(() => inferMode(task));
  const [submitError, setSubmitError] = useState<string>();
  const generatorStep = task?.steps.length === 1 && task.steps[0].type === 'generate_tree' ? task.steps[0] : undefined;
  const initialGenerator = useMemo(() => generatorInputFromStep(generatorStep), [generatorStep]);
  const initialSizeMode = generatorStep ? (generatorStep.min_size && generatorStep.max_size && generatorStep.min_size !== generatorStep.max_size ? 'range' : 'fixed') : 'range';
  const [stepsText, setStepsText] = useState(task ? JSON.stringify(task.steps, null, 2) : DEFAULT_STEPS_JSON);
  const maxBytes = Form.useWatch('max_bytes', form);
  const hostId = Form.useWatch('host_id', form);
  const root = Form.useWatch('root', form) ?? '';
  const schedule = Form.useWatch('schedule', form) ?? (task?.schedule === 'cron' ? 'cron' : 'once');
  const action = Form.useWatch('action', form) ?? 'create_dir';
  const relativePath = Form.useWatch('path', form) ?? '';
  const dryRun = Form.useWatch('dry_run', form) ?? true;
  const genPath = Form.useWatch('gen_path', form) ?? initialGenerator.path;
  const genLevels = Form.useWatch('gen_levels', form) ?? initialGenerator.levels;
  const genDirs = Form.useWatch('gen_dirs', form) ?? initialGenerator.dirsPerLevel;
  const genFiles = Form.useWatch('gen_files', form) ?? initialGenerator.filesPerDir;
  const genDirName = Form.useWatch('gen_dir_name', form) ?? initialGenerator.dirName;
  const genFileName = Form.useWatch('gen_file_name', form) ?? initialGenerator.fileName;
  const genSizeMode = Form.useWatch('gen_size_mode', form) ?? initialSizeMode;
  const genMinSize = Form.useWatch('gen_min_size', form) ?? initialGenerator.minSize;
  const genMaxSize = Form.useWatch('gen_max_size', form) ?? initialGenerator.maxSize;
  const selectedHost = hosts.find((host) => host.id === hostId);

  const generatorInput: GeneratorInput = {
    path: genPath,
    levels: genLevels,
    dirsPerLevel: genDirs,
    filesPerDir: genFiles,
    dirName: genDirName,
    fileName: genFileName,
    minSize: genSizeMode === 'fixed' ? genMaxSize : genMinSize,
    maxSize: genSizeMode === 'fixed' ? genMaxSize : genMaxSize,
  };
  const estimate = useMemo(() => estimateGenerateTree(generatorInput), [generatorInput]);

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

  const generatorError = useMemo(() => {
    try {
      buildGenerateTreeStep(generatorInput);
      return undefined;
    } catch (error) {
      return error instanceof Error ? error.message : '批量造数配置无效';
    }
  }, [generatorInput]);

  const submit = async (values: TaskFormValues) => {
    setSubmitError(undefined);
    const settings = form.getFieldsValue(true);
    const scheduleMode: ScheduleMode = settings.schedule === 'cron' ? 'cron' : 'once';
    let steps: TaskStep[];
    let name = values.name.trim();
    try {
      if (mode === 'simple') {
        steps = [buildSimpleTaskStep(values.action, values.path, values.content)];
        name ||= simpleTaskName(values.action, values.path);
      } else if (mode === 'batch') {
        steps = [buildGenerateTreeStep(generatorInput)];
        name ||= generatorTaskName(generatorInput);
      } else {
        steps = parseSteps(values.stepsText);
      }
    } catch (error) {
      const reason = friendlyError(error instanceof Error ? error.message : '任务配置无效');
      setSubmitError(reason);
      message.error(reason);
      return;
    }
    let maxFiles = settings.max_files || 100;
    let maxBytesValue = settings.max_bytes || 1024 ** 3;
    if (mode === 'batch' && estimate.files > 0) {
      maxFiles = Math.max(maxFiles, estimate.files);
      maxBytesValue = Math.max(maxBytesValue, estimate.maxBytes);
    }
    setSaving(true);
    try {
      await onSave({
        name,
        host_id: values.host_id,
        schedule: scheduleMode,
        cron: scheduleMode === 'cron' ? settings.cron || '0 2 * * *' : '',
        timezone: settings.timezone || 'Asia/Shanghai',
        root: values.root,
        steps,
        enabled: settings.enabled ?? true,
        dry_run: values.dry_run,
        stop_on_error: settings.stop_on_error ?? true,
        timeout_seconds: settings.timeout_seconds || 300,
        max_files: maxFiles,
        max_bytes: maxBytesValue,
        version: task?.version,
      }, task?.id);
    } catch (error) {
      const reason = friendlyError(error instanceof Error ? error.message : '任务保存失败');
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
  const generatorBase = root && genPath.trim() ? `${root.replace(/[\\/]+$/, '')}/${genPath.trim().replace(/^[\\/]+/, '')}` : '';
  const sampleDir = expandName(genDirName || GENERATOR_DEFAULTS.dirName, 1, 1);
  const sampleFile = expandName(genFileName || GENERATOR_DEFAULTS.fileName, 1, 1);

  return (
    <Form
      form={form}
      layout="vertical"
      initialValues={{
        name: task?.name ?? '',
        host_id: task?.host_id ?? initialHostId,
        schedule: task?.schedule === 'cron' ? 'cron' : 'once',
        cron: task?.cron || '0 2 * * *',
        timezone: task?.timezone ?? 'Asia/Shanghai',
        root: task?.root ?? '',
        stepsText,
        action: 'create_dir',
        path: '',
        content: '',
        gen_path: initialGenerator.path,
        gen_levels: initialGenerator.levels,
        gen_dirs: initialGenerator.dirsPerLevel,
        gen_files: initialGenerator.filesPerDir,
        gen_dir_name: initialGenerator.dirName,
        gen_file_name: initialGenerator.fileName,
        gen_size_mode: initialSizeMode,
        gen_min_size: initialGenerator.minSize || '1KB',
        gen_max_size: initialGenerator.maxSize || '10KB',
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
          <Typography.Text strong>{task ? '编辑现有任务' : '创建任务'}</Typography.Text>
          <Typography.Text type="secondary" className="tiny-text">
            {mode === 'batch' ? '按层级批量生成测试目录和随机文件。' : mode === 'simple' ? '常用文件操作只需填写路径和内容。' : '可配置完整步骤、调度计划和执行限额。'}
          </Typography.Text>
        </div>
        <Segmented
          value={mode}
          onChange={(value) => setMode(value as TaskFormMode)}
          options={[
            { label: '批量造数', value: 'batch', disabled: Boolean(task) && !generatorStep },
            { label: '常用操作', value: 'simple', disabled: Boolean(task) },
            { label: '高级设置', value: 'advanced' },
          ]}
        />
      </div>

      <div className="form-section-title">基本信息</div>
      <div className="form-grid two-columns">
        <Form.Item
          name="name"
          label={mode === 'advanced' ? '任务名称' : '任务名称（可选）'}
          rules={mode === 'advanced' ? [{ required: true, message: '请输入任务名称' }] : undefined}
          extra={mode === 'advanced' ? undefined : '留空会根据配置自动生成。'}
        >
          <Input placeholder={mode === 'advanced' ? '例如：每日生成报表' : '留空自动生成'} maxLength={100} />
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
      <Form.Item name="schedule" label="执行方式">
        <Radio.Group
          optionType="button"
          buttonStyle="solid"
          options={[
            { label: '一次性（仅执行一次）', value: 'once' },
            { label: '周期性（按计划执行）', value: 'cron' },
          ]}
        />
      </Form.Item>
      {schedule === 'once' ? (
        <Alert className="section-gap-small" type="info" showIcon message="创建后立即下发执行一次" description="目标主机需要在线；执行记录会保留，可随时手动重跑。编辑保存不会自动重跑一次性任务。"
          action={<Button type="link" size="small" onClick={() => form.setFieldsValue({ schedule: 'cron' })}>改为周期任务</Button>} />
      ) : (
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
      )}

      {mode === 'batch' ? (
        <>
          <div className="form-section-title">造数配置</div>
          <div className="form-grid two-columns">
            <Form.Item name="root" label="文件根目录" htmlFor="batch-task-root" rules={[{ required: true, message: '请选择文件根目录' }]}>
              <Select
                id="batch-task-root"
                placeholder="选择主机允许的根目录"
                options={(selectedHost?.allowed_roots ?? []).map((value) => ({ value }))}
                notFoundContent={selectedHost ? '该主机没有配置允许根目录' : '请先选择目标主机'}
              />
            </Form.Item>
            <Form.Item name="gen_path" label="测试数据目录" rules={[{ required: true, message: '请输入测试数据目录' }]} extra="相对于上方根目录，例如 test-data。">
              <Input className="mono" placeholder="test-data" maxLength={1000} />
            </Form.Item>
          </div>
          {generatorBase && <Typography.Text type="secondary" className="task-path-preview">生成位置：<span className="mono">{generatorBase}</span></Typography.Text>}
          <div className="form-grid three-columns">
            <Form.Item name="gen_levels" label="递归层级" rules={[{ required: true }]} extra="第 1 层在测试数据目录下创建">
              <InputNumber min={1} max={10} precision={0} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="gen_dirs" label="每层目录数" rules={[{ required: true }]} extra="每个目录下再建的子目录数">
              <InputNumber min={0} max={1000} precision={0} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name="gen_files" label="每个目录文件数" rules={[{ required: true }]} extra="在每个生成的目录内放文件">
              <InputNumber min={0} max={1000} precision={0} style={{ width: '100%' }} />
            </Form.Item>
          </div>
          <div className="form-grid two-columns">
            <Form.Item name="gen_dir_name" label="目录名模板" extra="可用 {level} 与 {index} 占位符">
              <Input className="mono" placeholder={GENERATOR_DEFAULTS.dirName} />
            </Form.Item>
            <Form.Item name="gen_file_name" label="文件名模板" extra="可用 {level} 与 {index} 占位符">
              <Input className="mono" placeholder={GENERATOR_DEFAULTS.fileName} />
            </Form.Item>
          </div>
          <Form.Item name="gen_size_mode" label="大小模式">
            <Radio.Group
              optionType="button"
              buttonStyle="solid"
              options={[
                { label: '固定大小', value: 'fixed' },
                { label: '随机范围', value: 'range' },
              ]}
            />
          </Form.Item>
          {genSizeMode === 'fixed' ? (
            <Form.Item name="gen_max_size" label="文件大小" rules={[{ required: true, message: '请输入文件大小' }]} extra="支持 B/KB/MB/GB，例如 10KB">
              <Input className="mono" placeholder="10KB" />
            </Form.Item>
          ) : (
            <div className="form-grid two-columns">
              <Form.Item name="gen_min_size" label="最小大小" rules={[{ required: true, message: '请输入最小大小' }]}>
                <Input className="mono" placeholder="1KB" />
              </Form.Item>
              <Form.Item name="gen_max_size" label="最大大小" rules={[{ required: true, message: '请输入最大大小' }]}>
                <Input className="mono" placeholder="10KB" />
              </Form.Item>
            </div>
          )}
          <div className="task-estimate">
            <Typography.Text strong>本次将生成</Typography.Text>
            <Typography.Text>
              {estimate.dirs} 个目录 · {estimate.files} 个文件 · 约 {formatBytes(estimate.minBytes)} – {formatBytes(estimate.maxBytes)}
            </Typography.Text>
            <Typography.Text type="secondary" className="mono tiny-text">
              示例：{sampleDir}/{sampleFile}
            </Typography.Text>
            {generatorError && <Typography.Text type="danger" className="tiny-text">{generatorError}</Typography.Text>}
          </div>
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
          {!dryRun && <Alert className="section-gap-small" type="warning" showIcon message="将实际创建目录并写入随机文件" description={<span>目标路径：<span className="mono">{generatorBase || '未选择根目录'}</span>。预演模式只统计数量，可先预演确认。</span>} />}
          <Typography.Text type="secondary" className="tiny-text">
            预演默认开启，确认数量和路径后切换为实际写入再执行。
          </Typography.Text>
        </>
      ) : mode === 'simple' ? (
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
        </>
      ) : (
        <>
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
            {task ? '保存修改' : schedule === 'once' ? '创建并立即执行' : '创建任务'}
          </Button>
        </Space>
        <Typography.Text type="secondary">{task ? `版本 ${task.version}` : schedule === 'once' ? '一次性任务保存后立即执行一次' : '所有路径均受根目录限制'}</Typography.Text>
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
      width={860}
      destroyOnHidden
    >
      {open && <TaskFormContent task={task} initialHostId={initialHostId} onClose={onClose} onSave={onSave} />}
    </Modal>
  );
}
