import { ReloadOutlined, StopOutlined } from '@ant-design/icons';
import { Alert, App, Button, Card, Col, Modal, Progress, Row, Select, Space, Table, Tag, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { PageState } from '@/components/PageState';
import { StatusTag } from '@/components/StatusTag';
import { api } from '@/lib/api';
import { CLUSTER_TYPE_LABELS, CLUSTER_TYPES, datasourceOperationLabel, jobTargetText } from '@/lib/datasource';
import { formatCount, formatDateTime, formatDuration, formatElapsedMs } from '@/lib/format';
import { isActiveJob, jobProgress, jobProgressUnit, jobState } from '@/lib/kudu';
import type { Cluster, ClusterType, Job } from '@/types';

function isAbort(reason: unknown): boolean {
  return reason instanceof DOMException && reason.name === 'AbortError';
}

export function JobsPage() {
  const { message } = App.useApp();
  const [jobs, setJobs] = useState<Job[]>([]);
  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string>();
  const [statusFilter, setStatusFilter] = useState<'all' | 'active' | 'finished'>('all');
  const [typeFilter, setTypeFilter] = useState<'all' | ClusterType>('all');
  const [cancelTarget, setCancelTarget] = useState<Job>();
  const [canceling, setCanceling] = useState(false);
  const requestController = useRef<AbortController>();
  const requestSequence = useRef(0);

  const load = useCallback(async () => {
    requestController.current?.abort();
    const controller = new AbortController();
    const sequence = ++requestSequence.current;
    requestController.current = controller;
    setLoading(true);
    try {
      const [jobData, clusterData] = await Promise.all([
        api.jobs({ limit: 200 }, controller.signal),
        api.clusters(undefined, controller.signal),
      ]);
      if (sequence !== requestSequence.current) return;
      setJobs(jobData);
      setClusters(clusterData);
      setError(undefined);
    } catch (reason) {
      if (!isAbort(reason) && sequence === requestSequence.current) {
        setError(reason instanceof Error ? reason.message : '任务清单加载失败');
      }
    } finally {
      if (!controller.signal.aborted && sequence === requestSequence.current) setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    const timer = window.setInterval(() => {
      if (!document.hidden) void load();
    }, 3000);
    return () => {
      window.clearInterval(timer);
      requestController.current?.abort();
    };
  }, [load]);

  const clusterType = useCallback((job: Job): ClusterType | undefined => (
    clusters.find((cluster) => cluster.id === job.cluster_id)?.type
    ?? CLUSTER_TYPES.find((type) => job.operation?.startsWith(`${type}.`))
  ), [clusters]);

  const filteredJobs = useMemo(() => jobs.filter((job) => {
    if (typeFilter !== 'all' && clusterType(job) !== typeFilter) return false;
    if (statusFilter === 'active') return isActiveJob(job);
    if (statusFilter === 'finished') return !isActiveJob(job);
    return true;
  }), [clusterType, jobs, statusFilter, typeFilter]);
  const activeCount = jobs.filter(isActiveJob).length;
  const failedCount = jobs.filter((job) => ['failed', 'error', 'timeout'].includes(jobState(job))).length;

  const cancelJob = async () => {
    if (!cancelTarget) return;
    setCanceling(true);
    try {
      const result = await api.cancelJob(cancelTarget.id);
      message.warning(`已向服务端发送取消请求：${cancelTarget.id}（当前 ${result.status}）`);
      setCancelTarget(undefined);
      await load();
    } catch (reason) {
      message.error(reason instanceof Error ? reason.message : '取消任务失败');
    } finally {
      setCanceling(false);
    }
  };

  const columns: ColumnsType<Job> = [
    { title: '状态', key: 'state', width: 110, fixed: 'left', render: (_, job) => <StatusTag status={jobState(job)} /> },
    {
      title: '类型',
      key: 'operation',
      width: 200,
      render: (_, job) => (
        <div className="table-primary">
          <span>{datasourceOperationLabel(job.operation)}</span>
          <span className="table-secondary mono">{job.type || job.operation}</span>
        </div>
      ),
    },
    {
      title: '集群',
      key: 'cluster',
      width: 160,
      render: (_, job) => {
        const cluster = clusters.find((item) => item.id === job.cluster_id);
        return (
          <div className="table-primary">
            <span>{cluster?.name ?? String(job.cluster ?? job.cluster_id)}</span>
            {cluster && <span className="table-secondary">{CLUSTER_TYPE_LABELS[cluster.type]}</span>}
          </div>
        );
      },
    },
    { title: '对象', key: 'target', width: 220, render: (_, job) => <span className="mono path-text">{jobTargetText(job)}</span> },
    {
      title: '已处理',
      key: 'processed',
      width: 120,
      align: 'right',
      render: (_, job) => `${formatCount(jobProgress(job).processed)} ${jobProgressUnit(job)}`,
    },
    {
      title: '已删除',
      key: 'deleted',
      width: 100,
      align: 'right',
      render: (_, job) => formatCount(jobProgress(job).deleted),
    },
    {
      title: '失败',
      key: 'failed',
      width: 85,
      align: 'right',
      render: (_, job) => <Typography.Text type={(jobProgress(job).failed ?? 0) > 0 ? 'danger' : undefined}>{formatCount(jobProgress(job).failed)}</Typography.Text>,
    },
    {
      title: '进度',
      key: 'progress',
      width: 190,
      render: (_, job) => {
        const progress = jobProgress(job);
        const total = progress.totalEstimate ?? 0;
        const processed = progress.processed ?? 0;
        const percent = total > 0 ? Math.min(100, Math.round(processed / total * 100)) : 0;
        return (
          <div>
            <Progress percent={percent} size="small" status={jobState(job) === 'failed' ? 'exception' : isActiveJob(job) ? 'active' : 'normal'} />
            <Typography.Text type="secondary" className="tiny-text">
              {formatCount(processed)} / {formatCount(progress.totalEstimate)} {jobProgressUnit(job)}
              {progress.ratePerSec !== null && progress.ratePerSec !== undefined ? ` · ${progress.ratePerSec.toFixed(1)}/s` : ''}
            </Typography.Text>
          </div>
        );
      },
    },
    { title: '开始时间', key: 'started', width: 165, render: (_, job) => <span className="tiny-text">{formatDateTime(job.startedAt ?? job.created_at)}</span> },
    {
      title: '耗时',
      key: 'elapsed',
      width: 105,
      render: (_, job) => formatElapsedMs(jobProgress(job).elapsedMs) !== '—'
        ? formatElapsedMs(jobProgress(job).elapsedMs)
        : formatDuration(job.created_at, isActiveJob(job) ? undefined : job.updated_at),
    },
    {
      title: '说明',
      key: 'message',
      width: 250,
      render: (_, job) => {
        const text = job.error || jobProgress(job).message || job.message || '—';
        return <Typography.Text type="secondary" ellipsis={{ tooltip: text }} title={text}>{text}</Typography.Text>;
      },
    },
    {
      title: '操作',
      key: 'actions',
      width: 95,
      fixed: 'right',
      render: (_, job) => isActiveJob(job) && job.cancelable !== false ? (
        <Button size="small" danger icon={<StopOutlined />} onClick={() => setCancelTarget(job)}>取消</Button>
      ) : <Typography.Text type="secondary">—</Typography.Text>,
    },
  ];

  return (
    <div>
      <div className="page-header">
        <div>
          <Typography.Title level={2} className="page-header__title">任务中心</Typography.Title>
          <Typography.Text type="secondary">查看 Kudu / HDFS / Hive / HBase 异步作业进度、结果与取消请求；每 3 秒自动刷新。</Typography.Text>
        </div>
        <Space wrap>
          <Select value={typeFilter} onChange={setTypeFilter} style={{ width: 130 }}
            options={[{ value: 'all', label: '全部类型' }, ...CLUSTER_TYPES.map((type) => ({ value: type, label: CLUSTER_TYPE_LABELS[type] }))]} />
          <Select value={statusFilter} onChange={setStatusFilter} style={{ width: 140 }}
            options={[{ value: 'all', label: '全部状态' }, { value: 'active', label: '运行中' }, { value: 'finished', label: '已结束' }]} />
          <Button icon={<ReloadOutlined />} loading={loading} onClick={() => void load()}>刷新</Button>
        </Space>
      </div>

      <Alert
        className="section-gap-small"
        type="info"
        showIcon
        message="浏览器停止等待或关闭页面不会取消服务端任务"
        description="运行中任务通过 POST /api/jobs/{id}/cancel 请求服务端取消；离开工作台后仍可在此跟踪。"
      />

      <Row gutter={[16, 16]} className="section-gap">
        <Col xs={8}><Card size="small"><div className="kudu-stat"><span>全部任务</span><strong className="mono">{jobs.length}</strong></div></Card></Col>
        <Col xs={8}><Card size="small"><div className="kudu-stat"><span>运行中</span><strong className="mono">{activeCount}</strong></div></Card></Col>
        <Col xs={8}><Card size="small"><div className="kudu-stat"><span>失败</span><strong className="mono">{failedCount}</strong></div></Card></Col>
      </Row>

      <Card className="content-card section-gap" variant="borderless" title="异步作业">
        {error && <Alert className="section-gap-small" type="error" showIcon message={error} action={<Button onClick={() => void load()}>重试</Button>} />}
        <PageState
          loading={loading && jobs.length === 0}
          error={loading ? undefined : error}
          empty={!loading && !error && filteredJobs.length === 0}
          emptyDescription="暂无任务"
          onRetry={() => void load()}
        >
          <Table<Job>
            rowKey="id"
            columns={columns}
            dataSource={filteredJobs}
            size="small"
            loading={loading && jobs.length > 0}
            scroll={{ x: 1680 }}
            pagination={{ pageSize: 20, showSizeChanger: true, showTotal: (total) => `共 ${total} 个任务` }}
            locale={{ emptyText: '暂无任务' }}
          />
        </PageState>
      </Card>

      <Modal
        title="请求服务端取消任务"
        open={Boolean(cancelTarget)}
        onCancel={() => { if (!canceling) setCancelTarget(undefined); }}
        onOk={() => void cancelJob()}
        okText="发送取消请求"
        okButtonProps={{ danger: true }}
        confirmLoading={canceling}
      >
        <Space direction="vertical">
          <Tag color="processing">{cancelTarget?.id}</Tag>
          <Typography.Text>将向服务端发送取消请求。已提交的删除可能无法撤回，任务最终状态以服务端为准。</Typography.Text>
          {cancelTarget && <Typography.Text type="secondary">此操作不会仅中止浏览器轮询。</Typography.Text>}
        </Space>
      </Modal>
    </div>
  );
}
