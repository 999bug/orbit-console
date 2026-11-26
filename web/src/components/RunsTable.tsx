import { Button, Table } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { formatBytes, formatDateTime, formatDuration, runStats, triggerLabel } from '@/lib/format';
import type { Host, TaskRun } from '@/types';
import { StatusTag } from './StatusTag';

interface RunsTableProps {
  runs: TaskRun[];
  hosts?: Host[];
  onView: (run: TaskRun) => void;
  compact?: boolean;
}

export function RunsTable({ runs, hosts = [], onView, compact = false }: RunsTableProps) {
  const columns: ColumnsType<TaskRun> = [
    {
      title: '任务 / 主机',
      key: 'task',
      width: 220,
      render: (_, run) => (
        <div className="table-primary">
          <span>{run.task_name || `任务 #${run.task_id}`}</span>
          <span className="table-secondary">{hosts.find((host) => host.id === run.host_id)?.name ?? `主机 #${run.host_id}`}</span>
        </div>
      ),
    },
    {
      title: '状态',
      dataIndex: 'status',
      width: 100,
      render: (status: string) => <StatusTag status={status} />,
    },
    {
      title: '触发方式',
      dataIndex: 'trigger',
      width: 100,
      render: (trigger: string) => triggerLabel(trigger),
    },
    {
      title: '开始时间',
      dataIndex: 'started_at',
      width: 185,
      render: (value: string) => <span className="mono">{formatDateTime(value)}</span>,
    },
    {
      title: '耗时',
      key: 'duration',
      width: 110,
      render: (_, run) => formatDuration(run.started_at, run.finished_at),
    },
    {
      title: '变更统计',
      key: 'stats',
      width: 200,
      render: (_, run) => (
        <div className="table-primary">
          <span className="mono">{runStats(run)}</span>
          <span className="table-secondary">写入 {formatBytes(run.stats?.bytes_written ?? 0)}</span>
        </div>
      ),
    },
    {
      title: '操作',
      key: 'action',
      width: 80,
      fixed: 'right',
      render: (_, run) => (
        <Button type="link" size="small" onClick={() => onView(run)}>详情</Button>
      ),
    },
  ];

  return (
    <Table<TaskRun>
      rowKey="id"
      columns={columns}
      dataSource={runs}
      loading={false}
      size={compact ? 'small' : 'middle'}
      scroll={{ x: 1050 }}
      pagination={compact ? false : { pageSize: 20, showSizeChanger: true, showTotal: (total) => `共 ${total} 条` }}
      locale={{ emptyText: '暂无执行记录' }}
    />
  );
}
