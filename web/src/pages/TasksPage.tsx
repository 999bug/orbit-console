import { EditOutlined, PlayCircleOutlined, PlusOutlined, ReloadOutlined, ScheduleOutlined, DeleteOutlined } from '@ant-design/icons';
import { Alert, App, Button, Card, Space, Switch, Table, Tag, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { HostSelect } from '@/components/HostSelect';
import { PageState } from '@/components/PageState';
import { TaskFormModal } from '@/components/TaskFormModal';
import { api } from '@/lib/api';
import { displayHost, formatBytes, formatDateTime, taskPayload } from '@/lib/format';
import type { ChangeTask, Host, TaskInput } from '@/types';

interface TasksPanelProps {
  lockHostId?: number;
  initialHostId?: number;
}

export function TasksPanel({ lockHostId, initialHostId }: TasksPanelProps) {
  const { message, modal } = App.useApp();
  const [searchParams, setSearchParams] = useSearchParams();
  const queryHostId = Number(searchParams.get('host_id')) || undefined;
  const [hostFilter, setHostFilter] = useState<number | undefined>(lockHostId ?? initialHostId ?? queryHostId);
  const [hosts, setHosts] = useState<Host[]>([]);
  const [tasks, setTasks] = useState<ChangeTask[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string>();
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<ChangeTask>();
  const [updatingId, setUpdatingId] = useState<number>();

  const load = useCallback(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.tasks(hostFilter, controller.signal)
      .then(setTasks)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) setError(reason instanceof Error ? reason.message : '任务加载失败');
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [hostFilter]);

  useEffect(() => load(), [load]);

  useEffect(() => {
    const controller = new AbortController();
    api.hosts(controller.signal).then(setHosts).catch(() => undefined);
    return () => controller.abort();
  }, []);

  useEffect(() => {
    if (!lockHostId && queryHostId !== hostFilter) setHostFilter(queryHostId);
  }, [queryHostId, lockHostId]);

  const filteredTasks = useMemo(() => tasks, [tasks]);

  const save = async (input: TaskInput, id?: number) => {
    if (id) await api.updateTask(id, input);
    else await api.createTask(input);
    message.success(id ? '任务已保存' : '任务已创建');
    setFormOpen(false);
    setEditing(undefined);
    load();
  };

  const toggle = async (task: ChangeTask, enabled: boolean) => {
    setUpdatingId(task.id);
    try {
      await api.updateTask(task.id, taskPayload(task, { enabled }));
      message.success(enabled ? '任务已启用' : '任务已停用');
      load();
    } catch (reason) {
      message.error(reason instanceof Error ? reason.message : '任务状态更新失败');
    } finally {
      setUpdatingId(undefined);
    }
  };

  const remove = (task: ChangeTask) => {
    modal.confirm({
      title: `删除任务「${task.name}」？`,
      content: '删除后该任务将不再调度，历史执行记录仍会保留。此操作无法撤销。',
      okText: '永久删除',
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          await api.deleteTask(task.id);
          message.success('任务已删除');
          load();
        } catch (reason) {
          message.error(reason instanceof Error ? reason.message : '删除失败');
          throw reason;
        }
      },
    });
  };

  const run = (task: ChangeTask) => {
    modal.confirm({
      title: `立即执行「${task.name}」？`,
      content: `目标主机：${displayHost(hosts, task.host_id)}。当前为${task.dry_run ? '预演模式，不会写入文件' : '实际执行模式，将修改目标文件'}。`,
      okText: '立即执行',
      onOk: async () => {
        try {
          await api.runTask(task.id);
          message.success('执行请求已提交，请前往执行记录查看结果');
        } catch (reason) {
          message.error(reason instanceof Error ? reason.message : '执行请求提交失败');
          throw reason;
        }
      },
    });
  };

  const columns: ColumnsType<ChangeTask> = [
    {
      title: '任务名称',
      dataIndex: 'name',
      width: 210,
      render: (name: string, task) => <div className="table-primary"><span>{name}{task.schedule === 'once' && <Tag color="purple" className="task-type-tag">一次性</Tag>}</span><span className="table-secondary">{displayHost(hosts, task.host_id)}</span></div>,
    },
    {
      title: '启用',
      dataIndex: 'enabled',
      width: 90,
      render: (enabled: boolean, task) => <Switch size="small" checked={enabled} disabled={updatingId === task.id} loading={updatingId === task.id} onChange={(checked) => void toggle(task, checked)} />,
    },
    {
      title: '调度计划',
      key: 'cron',
      width: 200,
      render: (_, task) => task.schedule === 'once'
        ? <div className="table-primary"><span>一次性</span><span className="table-secondary">创建后立即执行</span></div>
        : <div className="table-primary"><span className="mono">{task.cron}</span><span className="table-secondary">{task.timezone}</span></div>,
    },
    { title: '根目录', dataIndex: 'root', width: 170, render: (root: string) => <span className="mono path-text">{root}</span> },
    {
      title: '执行策略',
      key: 'strategy',
      width: 200,
      render: (_, task) => <Space size={[4, 4]} wrap><Tag color={task.dry_run ? 'gold' : 'blue'}>{task.dry_run ? '预演' : '实际写入'}</Tag><Tag>{task.stop_on_error ? '失败即停止' : '继续执行'}</Tag><Typography.Text type="secondary" className="tiny-text">{task.timeout_seconds}s 超时</Typography.Text></Space>,
    },
    {
      title: '限额',
      key: 'limits',
      width: 150,
      render: (_, task) => <div className="table-primary"><span>{task.max_files} 文件</span><span className="table-secondary">{formatBytes(task.max_bytes)}</span></div>,
    },
    { title: '下次运行', dataIndex: 'next_run_at', width: 180, render: (value: string | undefined, task) => <span className="mono">{task.schedule === 'once' ? '—' : formatDateTime(value)}</span> },
    {
      title: '操作',
      key: 'actions',
      width: 200,
      fixed: 'right',
      render: (_, task) => (
        <Space size={0} wrap>
          <Button type="link" size="small" icon={<EditOutlined />} onClick={() => { setEditing(task); setFormOpen(true); }}>编辑</Button>
          <Button type="link" size="small" icon={<PlayCircleOutlined />} onClick={() => run(task)}>立即执行</Button>
          <Link to={`/runs?host_id=${task.host_id}&task_id=${task.id}`} className="ant-btn ant-btn-link ant-btn-sm">记录</Link>
          <Button type="link" size="small" danger icon={<DeleteOutlined />} onClick={() => remove(task)}>删除</Button>
        </Space>
      ),
    },
  ];

  return (
    <div>
      <div className="list-toolbar">
        <Space wrap>
          {!lockHostId && <HostSelect value={hostFilter} allowClear placeholder="全部主机" onChange={(value) => {
            setHostFilter(value);
            const next = new URLSearchParams(searchParams);
            if (value) next.set('host_id', String(value)); else next.delete('host_id');
            setSearchParams(next, { replace: true });
          }} />}
          <Button type="primary" icon={<PlusOutlined />} onClick={() => { setEditing(undefined); setFormOpen(true); }}>创建任务</Button>
          <Button icon={<ReloadOutlined />} loading={loading} onClick={load}>刷新</Button>
        </Space>
        <Typography.Text type="secondary">{tasks.length} 个任务 · 步骤按顺序执行</Typography.Text>
      </div>
      {!lockHostId && hostFilter && !hosts.some((host) => host.id === hostFilter) && !loading && <Alert className="section-gap-small" type="info" showIcon message="当前按指定主机筛选" description={`host_id=${hostFilter}`} />}
      <PageState loading={loading} error={error} empty={!loading && !error && filteredTasks.length === 0} emptyDescription="暂无变更任务，创建一个任务开始调度文件变更" onRetry={load}>
        <Table<ChangeTask>
          rowKey="id"
          columns={columns}
          dataSource={filteredTasks}
          scroll={{ x: 1500 }}
          pagination={{ pageSize: 20, showSizeChanger: true, showTotal: (total) => `共 ${total} 个任务` }}
          locale={{ emptyText: '暂无任务' }}
        />
      </PageState>
      <TaskFormModal open={formOpen} task={editing} initialHostId={hostFilter} onClose={() => { setFormOpen(false); setEditing(undefined); }} onSave={save} />
    </div>
  );
}

export function TasksPage() {
  const [searchParams] = useSearchParams();
  const initialHostId = Number(searchParams.get('host_id')) || undefined;
  return (
    <div>
      <div className="page-header"><div><Typography.Title level={2} className="page-header__title">变更任务</Typography.Title><Typography.Text type="secondary">编排一次性或定时文件变更，支持批量造数、dry-run 与执行限额</Typography.Text></div><ScheduleOutlined className="header-watermark" /></div>
      <Card variant="borderless" className="content-card"><TasksPanel initialHostId={initialHostId} /></Card>
    </div>
  );
}
