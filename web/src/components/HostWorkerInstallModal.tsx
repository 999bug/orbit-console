import { CloudDownloadOutlined, DeploymentUnitOutlined } from '@ant-design/icons';
import { Alert, App, Button, Modal, Progress, Select, Space, Table, Tag, Tooltip, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from '@/lib/api';
import { PLATFORM_OPTIONS, platformLabel } from '@/lib/datasource';
import type { Host, Worker } from '@/types';

interface HostWorkerInstallModalProps {
  open: boolean;
  onClose: () => void;
  onInstalled: (worker: Worker) => void;
}

type HostInstallState =
  | { kind: 'installed'; worker: Worker }
  | { kind: 'installing'; worker: Worker }
  | { kind: 'failed'; worker: Worker }
  | { kind: 'windows' }
  | { kind: 'ready' }
  | { kind: 'needs-install' };

function hostInstallState(host: Host, workers: Worker[]): HostInstallState {
  const worker = workers.find((item) => item.host_id === host.id);
  if (worker) {
    if (worker.install_state === 'installing') return { kind: 'installing', worker };
    if (worker.install_state === 'failed') return { kind: 'failed', worker };
    return { kind: 'installed', worker };
  }
  if (host.os === 'windows') return { kind: 'windows' };
  if (host.upgrade_ready) return { kind: 'ready' };
  return { kind: 'needs-install' };
}

const selectableKinds = ['ready', 'installed', 'failed'];

export function HostWorkerInstallModal({ open, onClose, onInstalled }: HostWorkerInstallModalProps) {
  const { message, modal } = App.useApp();
  const [hosts, setHosts] = useState<Host[]>([]);
  const [workers, setWorkers] = useState<Worker[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string>();
  const [selectedId, setSelectedId] = useState<number>();
  const [platform, setPlatform] = useState('apache');
  const [installing, setInstalling] = useState(false);

  const load = useCallback(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    Promise.all([api.hosts(controller.signal), api.workers(controller.signal)])
      .then(([hostList, workerList]) => {
        setHosts(hostList);
        setWorkers(workerList);
      })
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) {
          setError(reason instanceof Error ? reason.message : '主机列表加载失败');
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, []);

  useEffect(() => {
    if (!open) return;
    setSelectedId(undefined);
    return load();
  }, [open, load]);

  const states = useMemo(() => {
    const map = new Map<number, HostInstallState>();
    hosts.forEach((host) => map.set(host.id, hostInstallState(host, workers)));
    return map;
  }, [hosts, workers]);

  const selectedHost = hosts.find((host) => host.id === selectedId);
  const selectedState = selectedHost ? states.get(selectedHost.id) : undefined;

  const install = () => {
    if (!selectedHost) return;
    modal.confirm({
      title: `在主机「${selectedHost.name}」安装 ${platformLabel(platform)} Worker？`,
      content: (
        <div>
          <p>将使用主机已保存的 SSH 凭据和指纹，通过 install-worker.sh 安装并启动系统服务。</p>
          <p>安装会在后台执行，提交后可以关闭窗口，进度和结果会显示在 Worker 列表。</p>
          <p>目标机需预装 Java 17+、curl 和 systemd；安装目录为 /opt/orbit-console，不会自动安装系统软件包。</p>
        </div>
      ),
      okText: '开始后台安装',
      onOk: async () => {
        setInstalling(true);
        try {
          const result = await api.provisionHostWorker(selectedHost.id, platform);
          message.success(`已提交后台安装，完成状态会自动刷新`);
          onInstalled(result.worker);
        } catch (reason) {
          message.error(reason instanceof Error ? reason.message : 'Worker 安装提交失败');
          throw reason;
        } finally {
          setInstalling(false);
        }
      },
    });
  };

  const columns: ColumnsType<Host> = [
    {
      title: '主机',
      key: 'name',
      render: (_, host) => (
        <div className="table-primary">
          <span><DeploymentUnitOutlined /> {host.name}</span>
          <span className="table-secondary">{[host.hostname, host.os, host.arch].filter(Boolean).join(' / ') || `主机 #${host.id}`}</span>
        </div>
      ),
    },
    {
      title: '一键安装条件',
      key: 'state',
      width: 320,
      render: (_, host) => {
        const state = states.get(host.id);
        switch (state?.kind) {
          case 'installed':
            return <Tag color="green">已安装「{state.worker.name}」</Tag>;
          case 'installing': {
            const progress = Math.max(0, Math.min(100, state.worker.install_progress ?? 0));
            return (
              <Space direction="vertical" size={2} className="full-width">
                <Tag color="processing">后台安装中 {progress}%</Tag>
                <Progress percent={progress} size="small" showInfo={false} status="active" />
                <Typography.Text type="secondary" className="tiny-text worker-install-message">
                  {state.worker.install_message || '正在部署 Worker…'}
                </Typography.Text>
              </Space>
            );
          }
          case 'failed':
            return (
              <Tooltip title={state.worker.install_error || '安装失败，可重试'}>
                <Tag color="red">安装失败（可重试）</Tag>
              </Tooltip>
            );
          case 'ready':
            return <Tag color="blue">可一键安装</Tag>;
          case 'windows':
            return <Tag>不支持 Windows</Tag>;
          default:
            return <Tag color="orange">需先在主机管理中完成 SSH 安装</Tag>;
        }
      },
    },
  ];

  return (
    <Modal
      open={open}
      title={<span><CloudDownloadOutlined /> 部署 Worker</span>}
      width={760}
      onCancel={onClose}
      maskClosable={!installing}
      footer={[
        <Button key="cancel" onClick={onClose} disabled={installing}>取消</Button>,
        <Button
          key="install"
          type="primary"
          icon={<CloudDownloadOutlined />}
          loading={installing}
          disabled={!selectedState || !selectableKinds.includes(selectedState.kind)}
          onClick={install}
        >
          {selectedState?.kind === 'installed' ? '重新部署' : selectedState?.kind === 'failed' ? '重试安装' : '安装 Worker'}
        </Button>,
      ]}
    >
      <Alert
        className="section-gap-small"
        type="info"
        showIcon
        message="复用主机已保存的 SSH 安装信息"
        description="选择已安装 Agent 的 Linux 主机和平台，自动复用 SSH 凭据与指纹并后台部署 Worker，同时同步四项能力。没有保存 SSH 信息的主机请先在主机管理中通过 SSH 安装 Agent。"
      />
      <Space className="section-gap-small" wrap>
        <Typography.Text>Worker 平台</Typography.Text>
        <Select value={platform} onChange={setPlatform} style={{ width: 210 }}
          options={PLATFORM_OPTIONS.map((item) => ({ value: item.value, label: item.label }))} />
        <Typography.Text type="secondary">集群平台需与 Worker 平台一致，请确认目标主机可访问对应平台集群</Typography.Text>
      </Space>
      {error && <Alert className="section-gap-small" type="error" showIcon message={error} />}
      <Table<Host>
        rowKey="id"
        size="small"
        loading={loading}
        columns={columns}
        dataSource={hosts}
        pagination={false}
        scroll={{ y: 360 }}
        rowSelection={{
          type: 'radio',
          selectedRowKeys: selectedId ? [selectedId] : [],
          onChange: (keys) => setSelectedId(Number(keys[0])),
          getCheckboxProps: (host) => {
            const state = states.get(host.id);
            return { disabled: !state || !selectableKinds.includes(state.kind) };
          },
        }}
        locale={{ emptyText: '主机管理中没有主机' }}
      />
      <Typography.Paragraph type="secondary" className="tiny-text" style={{ marginTop: 12, marginBottom: 0 }}>
        已安装的主机可以在此重新部署，会轮换注册令牌并重启 Worker 服务。
      </Typography.Paragraph>
    </Modal>
  );
}
