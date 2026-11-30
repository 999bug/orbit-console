import { ApartmentOutlined, CloudServerOutlined, DeleteOutlined, EditOutlined, FolderOpenOutlined, KeyOutlined, PlusOutlined, ReloadOutlined, SafetyCertificateOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { App, Button, Card, Input, Space, Table, Tag, Tooltip, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { HostFormModal } from '@/components/HostFormModal';
import { AgentUpgradeButton } from '@/components/AgentUpgradeButton';
import { AgentVersionTag, agentVersionState } from '@/components/AgentVersionTag';
import { PageState } from '@/components/PageState';
import { QuickAddHostModal } from '@/components/QuickAddHostModal';
import type { QuickAddInstallDraft } from '@/components/QuickAddHostModal';
import { SshInstallDrawer } from '@/components/SshInstallDrawer';
import { SSHCredentialModal } from '@/components/SSHCredentialModal';
import { StatusTag } from '@/components/StatusTag';
import { useAuth } from '@/context/AuthContext';
import { api } from '@/lib/api';
import { formatDateTime } from '@/lib/format';
import type { Host, HostInput, QuickAddHostResult } from '@/types';

export function HostsPage() {
  const { message, modal } = App.useApp();
  const { user } = useAuth();
  const canManage = user?.role === 'admin';
  const navigate = useNavigate();
  const [hosts, setHosts] = useState<Host[]>([]);
  const [serverVersion, setServerVersion] = useState<string>();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string>();
  const [search, setSearch] = useState('');
  const [formOpen, setFormOpen] = useState(false);
  const [editingHost, setEditingHost] = useState<Host>();
  const [enrollHost, setEnrollHost] = useState<Host>();
  const [installDraft, setInstallDraft] = useState<QuickAddInstallDraft>();
  const [quickAddOpen, setQuickAddOpen] = useState(false);
  const [credentialsOpen, setCredentialsOpen] = useState(false);

  const load = useCallback(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.hosts(controller.signal)
      .then(setHosts)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) setError(reason instanceof Error ? reason.message : '主机加载失败');
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, []);

  useEffect(() => load(), [load]);

  useEffect(() => {
    const controller = new AbortController();
    api.health(controller.signal)
      .then((health) => setServerVersion(health.version))
      .catch(() => undefined);
    return () => controller.abort();
  }, []);

  const upgrading = hosts.some((host) => host.upgrade_state === 'upgrading');
  useEffect(() => {
    if (!upgrading) return;
    const timer = window.setInterval(() => {
      api.hosts().then(setHosts).catch(() => undefined);
    }, 3000);
    return () => window.clearInterval(timer);
  }, [upgrading]);

  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase();
    if (!keyword) return hosts;
    return hosts.filter((host) => [host.name, host.description, host.hostname, host.os].some((value) => value?.toLowerCase().includes(keyword)));
  }, [hosts, search]);

  const create = async (input: HostInput) => {
    const host = await api.createHost(input);
    message.success('主机已创建，请继续完成 Agent 注册');
    setFormOpen(false);
    setEditingHost(undefined);
    setInstallDraft(undefined);
    setEnrollHost(host);
    load();
  };

  const update = async (input: HostInput) => {
    if (!editingHost) return;
    await api.updateHost(editingHost.id, input);
    message.success('主机信息与保护目录已更新');
    setFormOpen(false);
    setEditingHost(undefined);
    load();
  };

  const quickAdded = (result: QuickAddHostResult, draft: QuickAddInstallDraft) => {
    setInstallDraft(draft);
    setEnrollHost(result.host);
    setQuickAddOpen(false);
    load();
  };

  const remove = (host: Host) => {
    modal.confirm({
      title: `删除主机「${host.name}」？`,
      content: '该主机的任务、待执行命令和运行记录可能一并删除，此操作无法撤销。',
      okText: '永久删除',
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          await api.deleteHost(host.id);
          message.success('主机已删除');
          load();
        } catch (reason) {
          message.error(reason instanceof Error ? reason.message : '删除失败');
          throw reason;
        }
      },
    });
  };

  const columns: ColumnsType<Host> = [
    {
      title: '主机',
      key: 'name',
      width: 230,
      render: (_, host) => (
        <div className="table-primary"><Link to={`/hosts/${host.id}`} className="host-name"><CloudServerOutlined />{host.name}</Link><span className="table-secondary">{host.hostname || host.description || `ID #${host.id}`}</span></div>
      ),
    },
    { title: '状态', dataIndex: 'status', width: 115, render: (status: string, host) => <Space direction="vertical" size={2}><StatusTag status={status} />{!host.agent_enrolled && <Typography.Text type="secondary" className="tiny-text">未注册 Agent</Typography.Text>}</Space> },
    { title: '系统', key: 'os', width: 120, render: (_, host) => host.os ? `${host.os} / ${host.arch ?? '—'}` : '—' },
    { title: '允许根目录', dataIndex: 'allowed_roots', width: 220, render: (roots: string[]) => <Space size={[4, 4]} wrap>{roots.slice(0, 3).map((root) => <Tag key={root} className="mono">{root}</Tag>)}{roots.length > 3 && <Tag>+{roots.length - 3}</Tag>}</Space> },
    { title: '最后在线', dataIndex: 'last_seen_at', width: 180, render: (value: string) => <span className="mono">{formatDateTime(value)}</span> },
    { title: 'Agent 版本', key: 'agent', width: 200, render: (_, host) => {
      const outdated = host.agent_enrolled && agentVersionState(host.agent_version, serverVersion) === 'outdated';
      return (
        <div className="table-primary">
          <span className="mono">{host.agent_version || '—'}</span>
          <Space size={4} wrap>
            {host.agent_enrolled ? <AgentVersionTag agentVersion={host.agent_version} serverVersion={serverVersion} /> : <Tag>未注册</Tag>}
            {host.upgrade_state === 'upgrading' && <Tag color="processing">后台升级中</Tag>}
            {host.upgrade_state === 'failed' && <Tooltip title={host.upgrade_error || '升级失败，请重试'}><Tag color="error">升级失败</Tag></Tooltip>}
            {host.upgrade_state === 'upgraded' && !outdated && <Tag color="success">已升级</Tag>}
            {outdated && canManage && (host.upgrade_ready
              ? <AgentUpgradeButton host={host} label="升级" onUpgraded={load} />
              : <Button type="link" size="small" icon={<ThunderboltOutlined />} onClick={() => { setInstallDraft(undefined); setEnrollHost(host); }}>升级</Button>)}
          </Space>
        </div>
      );
    } },
    {
      title: '操作',
      key: 'actions',
      width: 350,
      fixed: 'right',
      render: (_, host) => (
        <Space size={0} wrap>
          <Button type="link" size="small" icon={<FolderOpenOutlined />} onClick={() => navigate(`/hosts/${host.id}?tab=files`)}>文件</Button>
          <Button type="link" size="small" icon={<ApartmentOutlined />} onClick={() => navigate(`/hosts/${host.id}?tab=tasks`)}>任务</Button>
          {canManage && <Button type="link" size="small" icon={<EditOutlined />} onClick={() => { setEditingHost(host); setFormOpen(true); }}>编辑</Button>}
          {canManage && <Button type="link" size="small" icon={<SafetyCertificateOutlined />} onClick={() => { setInstallDraft(undefined); setEnrollHost(host); }}>注册 / 安装</Button>}
          {canManage && <Button type="link" size="small" danger icon={<DeleteOutlined />} onClick={() => remove(host)}>删除</Button>}
        </Space>
      ),
    },
  ];

  return (
    <div>
      <div className="page-header">
        <div><Typography.Title level={2} className="page-header__title">主机管理</Typography.Title><Typography.Text type="secondary">管理受控 Linux 主机、访问边界与 Agent 安装{serverVersion ? ` · 控制端版本 ${serverVersion}` : ''}</Typography.Text></div>
        <Space wrap>
          <Button icon={<ReloadOutlined />} loading={loading} onClick={load}>刷新</Button>
          {canManage && <Button icon={<KeyOutlined />} onClick={() => setCredentialsOpen(true)}>SSH 凭据</Button>}
          {canManage && <Button type="primary" icon={<ThunderboltOutlined />} onClick={() => setQuickAddOpen(true)}>一键添加主机</Button>}
          {canManage && <Button icon={<PlusOutlined />} onClick={() => { setEditingHost(undefined); setFormOpen(true); }}>手动添加</Button>}
        </Space>
      </div>
      <Card className="content-card host-list-card" variant="borderless">
        <div className="list-toolbar">
          <Input.Search allowClear placeholder="搜索名称、描述或主机名" value={search} onChange={(event) => setSearch(event.target.value)} style={{ maxWidth: 360 }} />
          <Typography.Text type="secondary">共 {filtered.length} 台主机</Typography.Text>
        </div>
        <PageState loading={loading} error={error} empty={!loading && !error && filtered.length === 0} emptyDescription={search ? '没有匹配的主机' : '还没有主机，先添加一台并安装 Agent'} onRetry={load}>
          <Table<Host>
            rowKey="id"
            columns={columns}
            dataSource={filtered}
            scroll={{ x: 1400 }}
            pagination={{ pageSize: 20, showSizeChanger: true, showTotal: (total) => `共 ${total} 台` }}
            locale={{ emptyText: '暂无主机' }}
          />
        </PageState>
      </Card>
      <HostFormModal
        open={formOpen}
        host={editingHost}
        onClose={() => { setFormOpen(false); setEditingHost(undefined); }}
        onSubmit={editingHost ? update : create}
      />
      <QuickAddHostModal
        open={quickAddOpen}
        onClose={() => setQuickAddOpen(false)}
        onManageCredentials={() => setCredentialsOpen(true)}
        onQuickAdded={quickAdded}
      />
      <SSHCredentialModal open={credentialsOpen} onClose={() => setCredentialsOpen(false)} />
      <SshInstallDrawer
        host={enrollHost}
        draft={installDraft}
        onClose={() => { setEnrollHost(undefined); setInstallDraft(undefined); }}
        onProvisioned={load}
      />
    </div>
  );
}
