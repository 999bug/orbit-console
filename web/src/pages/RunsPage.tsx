import { HistoryOutlined, ReloadOutlined } from '@ant-design/icons';
import { Button, Card, Select, Space, Typography } from 'antd';
import { useCallback, useEffect, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { HostSelect } from '@/components/HostSelect';
import { PageState } from '@/components/PageState';
import { RunDetails } from '@/components/RunDetails';
import { RunsTable } from '@/components/RunsTable';
import { api } from '@/lib/api';
import type { ChangeTask, TaskRun } from '@/types';

interface RunsPanelProps {
  lockHostId?: number;
  initialHostId?: number;
  initialTaskId?: number;
}

export function RunsPanel({ lockHostId, initialHostId, initialTaskId }: RunsPanelProps) {
  const [searchParams, setSearchParams] = useSearchParams();
  const queryHostId = Number(searchParams.get('host_id')) || undefined;
  const queryTaskId = Number(searchParams.get('task_id')) || undefined;
  const [hostId, setHostId] = useState<number | undefined>(lockHostId ?? initialHostId ?? queryHostId);
  const [taskId, setTaskId] = useState<number | undefined>(initialTaskId ?? queryTaskId);
  const [limit, setLimit] = useState(100);
  const [tasks, setTasks] = useState<ChangeTask[]>([]);
  const [runs, setRuns] = useState<TaskRun[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string>();
  const [selectedRun, setSelectedRun] = useState<TaskRun>();

  const updateFilters = (nextHost?: number, nextTask?: number) => {
    const next = new URLSearchParams(searchParams);
    if (nextHost) next.set('host_id', String(nextHost)); else next.delete('host_id');
    if (nextTask) next.set('task_id', String(nextTask)); else next.delete('task_id');
    setSearchParams(next, { replace: true });
  };

  const load = useCallback(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.runs(hostId, taskId, limit, controller.signal)
      .then(setRuns)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) setError(reason instanceof Error ? reason.message : '执行记录加载失败');
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [hostId, taskId, limit]);

  useEffect(() => load(), [load]);

  useEffect(() => {
    const controller = new AbortController();
    api.tasks(hostId, controller.signal).then(setTasks).catch(() => setTasks([]));
    return () => controller.abort();
  }, [hostId]);

  useEffect(() => {
    if (!lockHostId && queryHostId !== hostId) {
      setHostId(queryHostId);
      setTaskId(queryTaskId);
    }
  }, [queryHostId, queryTaskId, lockHostId]);

  return (
    <div>
      <div className="list-toolbar">
        <Space wrap>
          {!lockHostId && <HostSelect value={hostId} onChange={(value) => {
            setHostId(value);
            setTaskId(undefined);
            updateFilters(value, undefined);
          }} />}
          <Select
            allowClear
            showSearch
            placeholder="全部任务"
            optionFilterProp="label"
            value={taskId}
            onChange={(value?: number) => { setTaskId(value); updateFilters(hostId, value); }}
            options={tasks.map((task) => ({ value: task.id, label: task.name }))}
            style={{ minWidth: 210 }}
          />
          <Select
            value={limit}
            onChange={setLimit}
            options={[50, 100, 200, 500].map((value) => ({ value, label: `最近 ${value} 条` }))}
            style={{ width: 140 }}
          />
          <Button icon={<ReloadOutlined />} loading={loading} onClick={load}>刷新</Button>
        </Space>
        <Typography.Text type="secondary">点击详情查看步骤日志与错误</Typography.Text>
      </div>
      <PageState loading={loading} error={error} empty={!loading && !error && runs.length === 0} emptyDescription="当前筛选条件下暂无执行记录" onRetry={load}>
        <RunsTable runs={runs} onView={setSelectedRun} />
      </PageState>
      <RunDetails runId={selectedRun?.id} initialRun={selectedRun} onClose={() => setSelectedRun(undefined)} />
    </div>
  );
}

export function RunsPage() {
  const [searchParams] = useSearchParams();
  return (
    <div>
      <div className="page-header"><div><Typography.Title level={2} className="page-header__title">执行记录</Typography.Title><Typography.Text type="secondary">查看每次任务运行的状态、统计、步骤日志和错误</Typography.Text></div><HistoryOutlined className="header-watermark" /></div>
      <Card variant="borderless" className="content-card"><RunsPanel initialHostId={Number(searchParams.get('host_id')) || undefined} initialTaskId={Number(searchParams.get('task_id')) || undefined} /></Card>
    </div>
  );
}
