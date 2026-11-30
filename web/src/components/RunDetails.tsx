import { Alert, Button, Descriptions, Drawer, Space, Table, Tag, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useEffect, useState } from 'react';
import { api } from '@/lib/api';
import { formatBytes, formatDateTime, formatDuration, runErrorHint, triggerLabel } from '@/lib/format';
import type { StepLog, TaskRun } from '@/types';
import { PageState } from './PageState';
import { StatusTag } from './StatusTag';

interface RunDetailsProps {
  runId?: string;
  initialRun?: TaskRun;
  onClose: () => void;
}

export function RunDetails({ runId, initialRun, onClose }: RunDetailsProps) {
  const [run, setRun] = useState<TaskRun | undefined>(initialRun);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string>();
  const [reloadKey, setReloadKey] = useState(0);

  useEffect(() => {
    if (!runId) {
      setRun(undefined);
      return;
    }
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    setRun(initialRun);
    api
      .run(runId, controller.signal)
      .then(setRun)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) {
          setError(reason instanceof Error ? reason.message : '执行详情加载失败');
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [runId, initialRun, reloadKey]);

  const logColumns: ColumnsType<StepLog> = [
    { title: '步骤', dataIndex: 'step', width: 65 },
    { title: '类型', dataIndex: 'type', width: 120 },
    { title: '动作', dataIndex: 'action', width: 110 },
    {
      title: '路径',
      dataIndex: 'path',
      render: (path: string) => path ? <span className="mono path-text">{path}</span> : '—',
    },
    {
      title: '大小',
      dataIndex: 'size',
      width: 90,
      render: (size: number) => formatBytes(size ?? 0),
    },
    {
      title: '结果',
      key: 'result',
      width: 100,
      render: (_, log) => log.error ? <Tag color="error">失败</Tag> : log.dry_run ? <Tag>预演</Tag> : <Tag color="success">完成</Tag>,
    },
  ];

  return (
    <Drawer
      title="执行记录详情"
      open={Boolean(runId)}
      onClose={onClose}
      width="min(920px, 94vw)"
      extra={<Button onClick={onClose}>关闭</Button>}
    >
      <PageState loading={loading} error={error} onRetry={() => setReloadKey((value) => value + 1)}>
        {run ? (
          <Space direction="vertical" size="large" className="full-width">
            <Descriptions column={2} size="small" bordered items={[
              { key: 'id', label: '记录 ID', children: <span className="mono">{run.id}</span> },
              { key: 'status', label: '状态', children: <StatusTag status={run.status} /> },
              { key: 'task', label: '任务', children: `${run.task_name} (#${run.task_id})` },
              { key: 'host', label: '主机', children: `#${run.host_id}` },
              { key: 'trigger', label: '触发方式', children: triggerLabel(run.trigger) },
              { key: 'duration', label: '耗时', children: formatDuration(run.started_at, run.finished_at) },
              { key: 'started', label: '开始时间', children: formatDateTime(run.started_at) },
              { key: 'finished', label: '结束时间', children: formatDateTime(run.finished_at) },
            ]} />
            <div>
              <Typography.Title level={5}>运行统计</Typography.Title>
              <Descriptions column={{ xs: 1, sm: 2, md: 4 }} size="small">
                <Descriptions.Item label="新建文件">{run.stats?.files_created ?? 0}</Descriptions.Item>
                <Descriptions.Item label="修改文件">{run.stats?.files_modified ?? 0}</Descriptions.Item>
                <Descriptions.Item label="删除文件">{run.stats?.files_deleted ?? 0}</Descriptions.Item>
                <Descriptions.Item label="写入大小">{formatBytes(run.stats?.bytes_written ?? 0)}</Descriptions.Item>
              </Descriptions>
            </div>
            {run.error && (
              <Alert
                type="error"
                showIcon
                message="执行错误"
                description={(
                  <Space direction="vertical" size={4}>
                    {runErrorHint(run.error) && <span>{runErrorHint(run.error)}</span>}
                    <span className="mono error-wrap">{run.error}</span>
                  </Space>
                )}
              />
            )}
            <div>
              <Typography.Title level={5}>步骤日志</Typography.Title>
              <Table<StepLog>
                rowKey={(log) => `${log.step}-${log.path}-${log.action}`}
                columns={logColumns}
                dataSource={run.step_logs ?? []}
                size="small"
                scroll={{ x: 720 }}
                pagination={false}
                locale={{ emptyText: '该记录暂无步骤日志' }}
                expandable={{
                  expandedRowRender: (log) => log.error ? <Alert type="error" message={log.error} /> : undefined,
                  rowExpandable: (log) => Boolean(log.error),
                }}
              />
            </div>
          </Space>
        ) : null}
      </PageState>
    </Drawer>
  );
}
