import { DatabaseOutlined, DeleteOutlined, KeyOutlined, PlusOutlined, ReloadOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { Alert, App, Button, Card, Input, Space, Table, Tag, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { PageState } from '@/components/PageState';
import { SSHCredentialModal } from '@/components/SSHCredentialModal';
import { StatusTag } from '@/components/StatusTag';
import { WorkerDeployModal } from '@/components/WorkerDeployModal';
import { useAuth } from '@/context/AuthContext';
import { api } from '@/lib/api';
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
  const [credentialsOpen, setCredentialsOpen] = useState(false);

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

  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    if (!keyword) return workers;
    return workers.filter((worker) => [worker.name, worker.hostname, worker.os, worker.arch].some((value) => value?.toLowerCase().includes(keyword)));
  }, [workers, search]);

  const openCreate = () => {
    setDeployWorker(undefined);
    setDeployOpen(true);
  };

  const openDeploy = (worker: Worker) => {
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
      title: '状态',
      dataIndex: 'status',
      width: 125,
      render: (status: string, worker) => (
        <Space direction="vertical" size={2}>
          <StatusTag status={status} />
          {!worker.enrolled && <Typography.Text type="secondary" className="tiny-text">未注册</Typography.Text>}
        </Space>
      ),
    },
    {
      title: '能力',
      dataIndex: 'capabilities',
      width: 130,
      render: (capabilities: string[]) => <Space size={[4, 4]} wrap>{capabilities.map((capability) => <Tag key={capability} color="blue">{capability}</Tag>)}</Space>,
    },
    {
      title: '主机',
      key: 'host',
      width: 210,
      render: (_, worker) => worker.hostname ? (
        <div className="table-primary"><span>{worker.hostname}</span><span className="table-secondary">{[worker.os, worker.arch].filter(Boolean).join(' / ') || '—'}</span></div>
      ) : '—',
    },
    { title: '版本', dataIndex: 'version', width: 100, render: (version: string) => version ? <span className="mono">{version}</span> : '—' },
    { title: '最后在线', dataIndex: 'last_seen_at', width: 180, render: (value: string) => <span className="mono">{formatDateTime(value)}</span> },
    {
      title: '操作',
      key: 'actions',
      width: 220,
      fixed: 'right',
      render: (_, worker) => (
        <Space size={0} wrap>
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
          <Typography.Title level={2} className="page-header__title">Kudu Worker</Typography.Title>
          <Typography.Text type="secondary">通过 SSH 自动部署、注册和管理 Kudu Worker 系统服务</Typography.Text>
        </div>
        <Space wrap>
          <Link to="/kudu" className="ant-btn ant-btn-default"><DatabaseOutlined />Kudu 工作台</Link>
          <Button icon={<ReloadOutlined />} loading={loading} onClick={load}>刷新</Button>
          {canManage && <Button icon={<KeyOutlined />} onClick={() => setCredentialsOpen(true)}>SSH 凭据</Button>}
          {canManage && <Button type="primary" icon={<PlusOutlined />} onClick={openCreate}>添加并部署 Worker</Button>}
        </Space>
      </div>
      <Alert
        className="section-gap-small"
        type="info"
        showIcon
        message="自动部署前提"
        description="目标 Linux 主机需要预装 Java 17+、curl 和 systemd，并能访问控制服务的 public-url。安装过程会再次确认 SSH 主机指纹，不会自动安装系统软件包。"
      />
      <Card className="content-card" variant="borderless">
        <div className="list-toolbar">
          <Input.Search allowClear placeholder="搜索 Worker 名称或主机名" value={search} onChange={(event) => setSearch(event.target.value)} style={{ maxWidth: 360 }} />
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
      {deployOpen && (
        <WorkerDeployModal
          worker={deployWorker}
          onClose={() => { setDeployOpen(false); setDeployWorker(undefined); }}
          onDeployed={() => { setDeployOpen(false); setDeployWorker(undefined); load(); }}
        />
      )}
      <SSHCredentialModal open={credentialsOpen} onClose={() => setCredentialsOpen(false)} />
    </div>
  );
}
