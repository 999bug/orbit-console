import { AuditOutlined, ReloadOutlined } from '@ant-design/icons';
import { App, Button, Card, Select, Space, Table, Tag, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useState } from 'react';
import { PageState } from '@/components/PageState';
import { api } from '@/lib/api';
import { actionLabel, formatDateTime } from '@/lib/format';
import type { AuditLog } from '@/types';

function formatDetail(detail: unknown): string {
  if (detail === null || detail === undefined || detail === '') return '—';
  let value = detail;
  if (typeof value === 'string') {
    const text = value;
    try {
      value = JSON.parse(text);
    } catch {
      return text;
    }
  }
  return JSON.stringify(value, null, 2) ?? '—';
}

export function AuditPage() {
  const { modal } = App.useApp();
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [limit, setLimit] = useState(100);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string>();

  const load = useCallback(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.audit(limit, controller.signal)
      .then(setLogs)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) setError(reason instanceof Error ? reason.message : '审计日志加载失败');
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [limit]);

  useEffect(() => load(), [load]);

  const columns: ColumnsType<AuditLog> = [
    { title: '用户', dataIndex: 'username', width: 130, render: (value: string) => value || '系统' },
    {
      title: '动作',
      dataIndex: 'action',
      width: 140,
      render: (action: string) => <Tag color={action.includes('delete') || action.includes('failed') ? 'error' : 'blue'}>{actionLabel(action)}</Tag>,
    },
    {
      title: '目标',
      key: 'target',
      width: 220,
      render: (_, log) => <div className="table-primary"><span>{log.target_type || '—'}</span><span className="table-secondary mono">{log.target_id || '—'}</span></div>,
    },
    { title: '来源 IP', dataIndex: 'ip', width: 150, render: (ip: string) => <span className="mono">{ip || '—'}</span> },
    { title: '时间', dataIndex: 'created_at', width: 190, render: (value: string) => <span className="mono">{formatDateTime(value)}</span> },
    {
      title: '详情',
      key: 'detail',
      width: 100,
      render: (_, log) => log.detail ? <Typography.Link onClick={() => {
        modal.info({ title: '审计详情', content: <pre className="audit-detail-pre">{formatDetail(log.detail)}</pre>, width: 720 });
      }}>查看</Typography.Link> : '—',
    },
  ];

  return (
    <div>
      <div className="page-header"><div><Typography.Title level={2} className="page-header__title">审计日志</Typography.Title><Typography.Text type="secondary">追踪登录、主机、任务与文件操作，便于安全复核</Typography.Text></div><AuditOutlined className="header-watermark" /></div>
      <Card variant="borderless" className="content-card">
        <div className="list-toolbar"><Space><Select value={limit} onChange={setLimit} options={[50, 100, 200, 500].map((value) => ({ value, label: `最近 ${value} 条` }))} style={{ width: 150 }} /><Button icon={<ReloadOutlined />} loading={loading} onClick={load}>刷新</Button></Space><Typography.Text type="secondary">日志由控制服务记录，按时间倒序返回</Typography.Text></div>
        <PageState loading={loading} error={error} empty={!loading && !error && logs.length === 0} emptyDescription="暂无审计日志" onRetry={load}>
          <Table<AuditLog>
            rowKey="id"
            columns={columns}
            dataSource={logs}
            scroll={{ x: 1100 }}
            pagination={{ pageSize: 20, showSizeChanger: true, showTotal: (total) => `共 ${total} 条` }}
            locale={{ emptyText: '暂无审计日志' }}
          />
        </PageState>
      </Card>
    </div>
  );
}
