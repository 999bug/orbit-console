import { CloudDownloadOutlined, DatabaseOutlined, DeleteOutlined, FileTextOutlined, KeyOutlined, ReloadOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { Alert, App, Button, Card, Input, Progress, Space, Table, Tag, Tooltip, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { HostWorkerInstallModal } from '@/components/HostWorkerInstallModal';
import { PageState } from '@/components/PageState';
import { SSHCredentialModal } from '@/components/SSHCredentialModal';
import { StatusTag } from '@/components/StatusTag';
import { WorkerDeployModal } from '@/components/WorkerDeployModal';
import { WorkerLogsModal } from '@/components/WorkerLogsModal';
import { useAuth } from '@/context/AuthContext';
import { api } from '@/lib/api';
import { platformLabel } from '@/lib/datasource';
import { formatDateTime } from '@/lib/format';
import type { Worker } from '@/types';

export function WorkersPage() {
  const { message, modal } = App.useApp();
  const { user } = useAuth();
  const canManage = user?.role === 'admin';
  const [workers, setWorkers] = useState<Worker[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string>();
  const [search, setSearch] = useState('');
  const [deployOpen, setDeployOpen] = useState(false);
  const [deployWorker, setDeployWorker] = useState<Worker>();
  const [installOpen, setInstallOpen] = useState(false);
  const [credentialsOpen, setCredentialsOpen] = useState(false);
  const [logsWorker, setLogsWorker] = useState<Worker>();

  const load = useCallback(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.workers(controller.signal)
      .then(setWorkers)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) {
          setError(reason instanceof Error ? reason.message : 'Worker 加载失败');
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, []);

  useEffect(() => load(), [load]);

  const installing = workers.some((worker) => worker.install_state === 'installing');
  useEffect(() => {
    if (!installing) return;
    const timer = window.setInterval(() => {
      api.workers().then(setWorkers).catch(() => undefined);
    }, 1000);
    return () => window.clearInterval(timer);
  }, [installing]);

  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    if (!keyword) return workers;
    return workers.filter((worker) => [worker.name, worker.hostname, worker.os, worker.arch, worker.platform, ...worker.capabilities].some((value) => value?.toLowerCase().includes(keyword)));
  }, [workers, search]);

  const openDeploy = (worker: Worker) => {
    if (worker.host_id) {
      modal.confirm({
        title: `重新部署 Worker「${worker.name}」？`,
        content: `将复用主机 #${worker.host_id} 已保存的 SSH 凭据和指纹，按 ${platformLabel(worker.platform || 'apache')} 平台后台重新安装并同步全部能力，会轮换注册令牌并重启服务。`,
        okText: '重新部署',
        onOk: async () => {
          try {
            const result = await api.provisionHostWorker(worker.host_id!, worker.platform || undefined);
            message.success(`已提交后台重新部署：${result.worker.name}`);
            load();
          } catch (reason) {
            message.error(reason instanceof Error ? reason.message : '重新部署提交失败');
            throw reason;
          }
        },
      });
      return;
    }
    setDeployWorker(worker);
    setDeployOpen(true);
  };

  const remove = (worker: Worker) => {
    modal.confirm({
      title: `删除 Worker「${worker.name}」？`,
      content: '只会删除控制平面中的 Worker 记录，不会自动停止目标主机上已安装的 systemd 服务。此操作无法撤销。',
      okText: '永久删除',
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          await api.deleteWorker(worker.id);
          message.success('Worker 已删除');
          load();
        } catch (reason) {
          message.error(reason instanceof Error ? reason.message : '删除失败');
          throw reason;
        }
      },
    });
  };

  const columns: ColumnsType<Worker> = [
    {
      title: 'Worker',
      key: 'name',
      width: 220,
      render: (_, worker) => (
        <div className="table-primary">
          <span><DatabaseOutlined />{worker.name}</span>
          <span className="table-secondary mono">ID #{worker.id}</span>
        </div>
      ),
    },
    {
      title: '状态与部署进度',
      dataIndex: 'status',
      width: 250,
      render: (status: string, worker) => {
        const progress = Math.max(0, Math.min(100, worker.install_progress ?? 0));
        const deploying = worker.install_state === 'installing';
        const failed = worker.install_state === 'failed';
        return (
          <Space direction="vertical" size={4} className="full-width">
            <StatusTag status={status} />
            {deploying && (
              <>
                <div className="worker-install-progress">
                  <Progress percent={progress} size="small" status="active" />
                  <Typography.Text type="secondary" className="tiny-text worker-install-message">
                    {worker.install_message || '正在部署 Worker…'}
                  </Typography.Text>
                </div>
              </>
            )}
            {failed && (
              <Tooltip title={worker.install_error || '安装失败，可在操作中重新部署'}>
                <Tag color="red" className="tiny-text">安装失败</Tag>
              </Tooltip>
            )}
            {failed && worker.install_message && (
              <Typography.Text type="danger" className="tiny-text worker-install-message">{worker.install_message}</Typography.Text>
            )}
            {failed && !worker.install_message && worker.install_error && (
              <Typography.Text type="danger" className="tiny-text worker-install-message">{worker.install_error}</Typography.Text>
            )}
            {!worker.enrolled && worker.install_state !== 'installing' && worker.install_state !== 'failed' && <Typography.Text type="secondary" className="tiny-text">未注册</Typography.Text>}
          </Space>
        );
      },
    },
    {
      title: '平台',
      dataIndex: 'platform',
      width: 130,
      render: (platform?: string) => platform ? <Tag color="geekblue">{platformLabel(platform)}</Tag> : <Tag>未上报</Tag>,
    },
    {
      title: '能力',
      dataIndex: 'capabilities',
      width: 190,
      render: (capabilities: string[]) => <Space size={[4, 4]} wrap>{capabilities.map((capability) => <Tag key={capability} color="blue">{capability}</Tag>)}</Space>,
    },
    {
      title: '主机',
      key: 'host',
      width: 210,
      render: (_, worker) => worker.hostname || worker.host_id ? (
        <div className="table-primary">
          <span>{worker.hostname || `主机 #${worker.host_id}`}</span>
          <span className="table-secondary">{[worker.host_id ? `主机记录 #${worker.host_id}` : '手动添加', worker.os, worker.arch].filter(Boolean).join(' / ')}</span>
        </div>
      ) : '—',
    },
    { title: '版本', dataIndex: 'version', width: 170, render: (version: string) => version ? <span className="mono">{version}</span> : '—' },
    { title: '最后在线', dataIndex: 'last_seen_at', width: 180, render: (value: string) => <span className="mono">{formatDateTime(value)}</span> },
    {
      title: '操作',
      key: 'actions',
      width: 220,
      fixed: 'right',
      render: (_, worker) => (
        <Space size={0} wrap>
          {canManage && <Button type="link" size="small" icon={<FileTextOutlined />} onClick={() => setLogsWorker(worker)}>日志</Button>}
          {canManage && <Button type="link" size="small" icon={<ThunderboltOutlined />} onClick={() => openDeploy(worker)}>{worker.enrolled ? '重新部署' : '一键部署'}</Button>}
          {canManage && <Button type="link" size="small" danger icon={<DeleteOutlined />} onClick={() => remove(worker)}>删除</Button>}
        </Space>
      ),
    },
  ];

  return (
    <div>
      <div className="page-header">
        <div>
          <Typography.Title level={2} className="page-header__title">Worker 管理</Typography.Title>
          <Typography.Text type="secondary">通过 SSH 自动部署、注册和管理支持 Kudu / HDFS / Hive / HBase 的 Worker 系统服务</Typography.Text>
        </div>
        <Space wrap>
          <Link to="/clusters" className="ant-btn ant-btn-default"><DatabaseOutlined />集群管理</Link>
          <Button icon={<ReloadOutlined />} loading={loading} onClick={load}>刷新</Button>
          {canManage && <Button icon={<KeyOutlined />} onClick={() => setCredentialsOpen(true)}>SSH 凭据</Button>}
          {canManage && <Button type="primary" icon={<CloudDownloadOutlined />} onClick={() => setInstallOpen(true)}>部署 Worker</Button>}
        </Space>
      </div>
      <Alert
        className="section-gap-small"
        type="info"
        showIcon
        message="统一部署入口"
        description="选择一台已通过 SSH 安装 Agent 的 Linux 主机和平台即可部署或重新部署 Worker：自动复用已保存的 SSH 凭据与指纹、自动同步全部能力并后台安装。目标主机需预装 Java 17 或 21、curl 和 systemd，并能访问控制服务的 public-url。"
      />
      <Card className="content-card" variant="borderless">
        <div className="list-toolbar">
          <Input.Search allowClear placeholder="搜索 Worker 名称、平台、能力或主机名" value={search} onChange={(event) => setSearch(event.target.value)} style={{ maxWidth: 360 }} />
          <Typography.Text type="secondary">共 {filtered.length} 个 Worker</Typography.Text>
        </div>
        <PageState loading={loading} error={error} empty={!loading && !error && filtered.length === 0} emptyDescription={search ? '没有匹配的 Worker' : '还没有 Worker，先添加并完成自动部署'} onRetry={load}>
          <Table<Worker>
            rowKey="id"
            columns={columns}
            dataSource={filtered}
            scroll={{ x: 1100 }}
            pagination={{ pageSize: 20, showSizeChanger: true, showTotal: (total) => `共 ${total} 个` }}
            locale={{ emptyText: '暂无 Worker' }}
          />
        </PageState>
      </Card>
      <HostWorkerInstallModal
        open={installOpen}
        onClose={() => setInstallOpen(false)}
        onInstalled={() => { setInstallOpen(false); load(); }}
      />
      {deployOpen && (
        <WorkerDeployModal
          worker={deployWorker}
          onClose={() => { setDeployOpen(false); setDeployWorker(undefined); }}
          onDeployed={() => { setDeployOpen(false); setDeployWorker(undefined); load(); }}
        />
      )}
      <SSHCredentialModal open={credentialsOpen} onClose={() => setCredentialsOpen(false)} />
      {logsWorker && <WorkerLogsModal worker={logsWorker} onClose={() => setLogsWorker(undefined)} />}
    </div>
  );
}
