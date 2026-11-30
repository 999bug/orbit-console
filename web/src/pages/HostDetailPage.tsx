import { ApartmentOutlined, CloudServerOutlined, EditOutlined, FileTextOutlined, HistoryOutlined, InfoCircleOutlined, PlusOutlined, ReloadOutlined, SafetyCertificateOutlined } from '@ant-design/icons';
import { Alert, Button, Card, Descriptions, Space, Tabs, Tag, Tooltip, Typography } from 'antd';
import { useCallback, useEffect, useState } from 'react';
import { useNavigate, useParams, useSearchParams } from 'react-router-dom';
import { FileManager } from '@/components/FileManager';
import { HostFormModal } from '@/components/HostFormModal';
import { AgentUpgradeButton } from '@/components/AgentUpgradeButton';
import { AgentVersionTag, agentVersionState } from '@/components/AgentVersionTag';
import { PageState } from '@/components/PageState';
import { SshInstallDrawer } from '@/components/SshInstallDrawer';
import { StatusTag } from '@/components/StatusTag';
import { TasksPanel } from '@/pages/TasksPage';
import { RunsPanel } from '@/pages/RunsPage';
import { useAuth } from '@/context/AuthContext';
import { api } from '@/lib/api';
import { formatDateTime } from '@/lib/format';
import type { Host, HostInput } from '@/types';

export function HostDetailPage() {
  const { id } = useParams();
  const hostId = Number(id);
  const navigate = useNavigate();
  const { user } = useAuth();
  const canManage = user?.role === 'admin';
  const [searchParams, setSearchParams] = useSearchParams();
  const requestedTab = searchParams.get('tab') ?? 'info';
  const activeTab = ['files', 'tasks', 'runs', 'info'].includes(requestedTab) ? requestedTab : 'info';
  const [host, setHost] = useState<Host>();
  const [serverVersion, setServerVersion] = useState<string>();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string>();
  const [installOpen, setInstallOpen] = useState(false);
  const [editOpen, setEditOpen] = useState(false);

  const load = useCallback(() => {
    if (!Number.isInteger(hostId) || hostId <= 0) {
      setError('主机 ID 无效。');
      setLoading(false);
      return () => undefined;
    }
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.host(hostId, controller.signal)
      .then(setHost)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) setError(reason instanceof Error ? reason.message : '主机详情加载失败');
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [hostId]);

  useEffect(() => load(), [load]);

  useEffect(() => {
    const controller = new AbortController();
    api.health(controller.signal)
      .then((health) => setServerVersion(health.version))
      .catch(() => undefined);
    return () => controller.abort();
  }, []);

  const upgrading = host?.upgrade_state === 'upgrading';
  useEffect(() => {
    if (!upgrading) return;
    const timer = window.setInterval(() => {
      api.host(hostId).then(setHost).catch(() => undefined);
    }, 3000);
    return () => window.clearInterval(timer);
  }, [upgrading, hostId]);

  return (
    <div>
      <div className="page-header">
        <div className="page-header__main">
          <Button type="text" onClick={() => navigate('/hosts')}>返回主机列表</Button>
          <div><Typography.Title level={2} className="page-header__title">{host?.name ?? `主机 #${hostId}`}</Typography.Title><Typography.Text type="secondary">{host?.description || '查看主机文件、任务、执行记录与注册信息'}</Typography.Text></div>
        </div>
        <Space wrap>
          {host && <StatusTag status={host.status} />}
          <Button icon={<ReloadOutlined />} loading={loading} onClick={load}>刷新</Button>
          {canManage && host && <Button icon={<EditOutlined />} onClick={() => setEditOpen(true)}>编辑保护目录</Button>}
          {canManage && <Button icon={<SafetyCertificateOutlined />} onClick={() => setInstallOpen(true)}>注册 / 安装</Button>}
          {canManage && <Button type="primary" icon={<PlusOutlined />} onClick={() => navigate(`/tasks?host_id=${hostId}`)}>新建任务</Button>}
        </Space>
      </div>
      <PageState loading={loading} error={error} onRetry={load}>
        {host && (
          <Card className="content-card" variant="borderless" styles={{ body: { padding: 0 } }}>
            <Tabs
              activeKey={activeTab}
              onChange={(tab) => {
                const next = new URLSearchParams(searchParams);
                next.set('tab', tab);
                setSearchParams(next, { replace: true });
              }}
              className="detail-tabs"
              items={[
                {
                  key: 'files',
                  label: <span><FileTextOutlined />文件</span>,
                  children: <div className="tab-content"><FileManager hostId={host.id} online={host.status === 'online'} allowedRoots={host.allowed_roots} /></div>,
                },
                {
                  key: 'tasks',
                  label: <span><ApartmentOutlined />变更任务</span>,
                  children: <div className="tab-content"><TasksPanel lockHostId={host.id} /></div>,
                },
                {
                  key: 'runs',
                  label: <span><HistoryOutlined />执行记录</span>,
                  children: <div className="tab-content"><RunsPanel lockHostId={host.id} /></div>,
                },
                {
                  key: 'info',
                  label: <span><InfoCircleOutlined />主机信息</span>,
                  children: (
                    <div className="tab-content host-info">
                      {host.agent_enrolled && agentVersionState(host.agent_version, serverVersion) === 'outdated' && (
                        <Alert
                          type="warning"
                          showIcon
                          style={{ marginBottom: 16 }}
                          message="Agent 版本待升级"
                          description={host.upgrade_ready
                            ? `当前 Agent 版本为 ${host.agent_version || 'dev'}，与控制端版本 ${serverVersion} 不一致。${upgrading ? '升级正在后台执行，完成后版本会自动刷新。' : '可点击「一键升级」在后台通过保存的 SSH 凭据重装 Agent，升级期间主机会短暂离线。'}`
                            : `当前 Agent 版本为 ${host.agent_version || 'dev'}，与控制端版本 ${serverVersion} 不一致。该主机还没有保存的 SSH 安装信息，请先在「注册 / 安装」中完成一次 SSH 安装。`}
                          action={host.upgrade_ready
                            ? <AgentUpgradeButton host={host} size="middle" onUpgraded={load} />
                            : <Button size="small" onClick={() => setInstallOpen(true)}>重新安装</Button>}
                        />
                      )}
                      <Descriptions title="主机与 Agent" column={{ xs: 1, sm: 2, xl: 3 }} bordered size="small" items={[
                        { key: 'id', label: '主机 ID', children: <span className="mono">#{host.id}</span> },
                        { key: 'status', label: '连接状态', children: <StatusTag status={host.status} /> },
                        { key: 'enrolled', label: 'Agent 注册', children: host.agent_enrolled ? <Tag color="success">已注册</Tag> : <Tag color="warning">未注册</Tag> },
                        { key: 'hostname', label: '主机名', children: host.hostname || '—' },
                        { key: 'os', label: '操作系统', children: host.os || '—' },
                        { key: 'arch', label: '架构', children: host.arch || '—' },
                        { key: 'version', label: 'Agent 版本', children: <Space size={6} wrap><span className="mono">{host.agent_version || '—'}</span>{host.agent_enrolled && <AgentVersionTag agentVersion={host.agent_version} serverVersion={serverVersion} />}{host.upgrade_state === 'upgrading' && <Tag color="processing">后台升级中</Tag>}{host.upgrade_state === 'failed' && <Tooltip title={host.upgrade_error || '升级失败，请重试'}><Tag color="error">升级失败</Tag></Tooltip>}{host.upgrade_state === 'upgraded' && agentVersionState(host.agent_version, serverVersion) !== 'outdated' && <Tag color="success">已升级</Tag>}</Space> },
                        { key: 'serverVersion', label: '控制端版本', children: <span className="mono">{serverVersion || '—'}</span> },
                        { key: 'seen', label: '最后在线', children: formatDateTime(host.last_seen_at) },
                        { key: 'created', label: '创建时间', children: formatDateTime(host.created_at) },
                        { key: 'updated', label: '更新时间', children: formatDateTime(host.updated_at) },
                        { key: 'roots', label: '允许根目录', children: <Space wrap>{host.allowed_roots.map((root) => <Tag className="mono" key={root}>{root}</Tag>)}</Space>, span: 2 },
                        { key: 'description', label: '描述', children: host.description || '—', span: 3 },
                      ]} />
                      <div className="host-info__footer"><CloudServerOutlined /><Typography.Text type="secondary">文件与任务操作由控制服务下发，Agent 仅能访问已配置的根目录。</Typography.Text></div>
                    </div>
                  ),
                },
              ]}
            />
          </Card>
        )}
      </PageState>
      <HostFormModal
        open={editOpen}
        host={host}
        onClose={() => setEditOpen(false)}
        onSubmit={async (input: HostInput) => {
          if (!host) return;
          await api.updateHost(host.id, input);
          setEditOpen(false);
          load();
        }}
      />
      <SshInstallDrawer host={installOpen ? host : undefined} onClose={() => setInstallOpen(false)} onProvisioned={load} />
    </div>
  );
}
