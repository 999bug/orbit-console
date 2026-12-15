import {
  ClusterOutlined,
  DatabaseOutlined,
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  ReloadOutlined,
  ApiOutlined,
} from '@ant-design/icons';
import { Alert, App, Button, Card, Input, Space, Table, Tag, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { ClusterFormModal } from '@/components/ClusterFormModal';
import { PageState } from '@/components/PageState';
import { api, waitForJob } from '@/lib/api';
import { formatDateTime } from '@/lib/format';
import type { Cluster, ClusterInput, KuduProbeResult } from '@/types';

interface ProbeState {
  clusterId: number;
  clusterName: string;
  result?: KuduProbeResult;
  error?: string;
}

export function ClustersPage() {
  const { message, modal } = App.useApp();
  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string>();
  const [search, setSearch] = useState('');
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Cluster>();
  const [testingId, setTestingId] = useState<number>();
  const [probe, setProbe] = useState<ProbeState>();

  const load = useCallback(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.clusters('kudu', controller.signal)
      .then(setClusters)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) {
          setError(reason instanceof Error ? reason.message : '集群加载失败');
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
    const kuduClusters = clusters.filter((cluster) => cluster.type === 'kudu');
    if (!keyword) return kuduClusters;
    return kuduClusters.filter((cluster) =>
      [cluster.name, cluster.type, cluster.config.masters, cluster.config.kerberos_principal].some((value) => value?.toLowerCase().includes(keyword)),
    );
  }, [clusters, search]);

  const save = async (input: ClusterInput) => {
    if (editing) await api.updateCluster(editing.id, input);
    else await api.createCluster(input);
    message.success(editing ? '集群配置已更新' : 'Kudu 集群已添加');
    setFormOpen(false);
    setEditing(undefined);
    setProbe(undefined);
    load();
  };

  const test = async (cluster: Cluster) => {
    setTestingId(cluster.id);
    setProbe(undefined);
    try {
      const job = await api.testCluster(cluster.id);
      const result = await waitForJob<KuduProbeResult>(job);
      setProbe({ clusterId: cluster.id, clusterName: cluster.name, result });
      if (result.ok) message.success(`连接成功，发现 ${result.tableCount} 张表`);
      else message.error(result.error || '连接失败');
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '连接测试失败';
      setProbe({ clusterId: cluster.id, clusterName: cluster.name, error: text });
      message.error(text);
    } finally {
      setTestingId(undefined);
    }
  };

  const remove = (cluster: Cluster) => {
    modal.confirm({
      title: `删除集群「${cluster.name}」？`,
      content: '只删除控制平面中的连接配置，不会删除 Kudu 上的表或数据。此操作无法撤销。',
      okText: '删除配置',
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          await api.deleteCluster(cluster.id);
          message.success('集群配置已删除');
          setProbe(undefined);
          load();
        } catch (reason) {
          message.error(reason instanceof Error ? reason.message : '删除集群失败');
          throw reason;
        }
      },
    });
  };

  const columns: ColumnsType<Cluster> = [
    {
      title: '集群',
      key: 'name',
      width: 220,
      render: (_, cluster) => (
        <div className="table-primary">
          <span><ClusterOutlined /> {cluster.name}</span>
          <span className="table-secondary mono">ID #{cluster.id} · {cluster.type}</span>
        </div>
      ),
    },
    {
      title: 'Master RPC 地址',
      key: 'masters',
      render: (_, cluster) => <Typography.Text className="mono path-text">{cluster.config.masters}</Typography.Text>,
    },
    {
      title: '认证方式',
      key: 'auth',
      width: 120,
      render: (_, cluster) => cluster.config.kerberos_enabled
        ? <Tag color="gold">Kerberos</Tag>
        : <Tag color="default">无认证</Tag>,
    },
    {
      title: '状态',
      key: 'enabled',
      width: 100,
      render: (_, cluster) => <Tag color={cluster.enabled ? 'success' : 'default'}>{cluster.enabled ? '已启用' : '已停用'}</Tag>,
    },
    {
      title: '更新时间',
      dataIndex: 'updated_at',
      width: 180,
      render: (value: string) => <span className="mono">{formatDateTime(value)}</span>,
    },
    {
      title: '操作',
      key: 'actions',
      width: 260,
      fixed: 'right',
      render: (_, cluster) => (
        <Space size={0} wrap>
          <Button type="link" size="small" icon={<ApiOutlined />} loading={testingId === cluster.id} disabled={testingId !== undefined || !cluster.enabled} onClick={() => void test(cluster)}>测试连接</Button>
          <Button type="link" size="small" icon={<EditOutlined />} disabled={cluster.type !== 'kudu'} onClick={() => { setEditing(cluster); setFormOpen(true); }}>编辑</Button>
          <Button type="link" size="small" danger icon={<DeleteOutlined />} onClick={() => remove(cluster)}>删除</Button>
        </Space>
      ),
    },
  ];

  return (
    <div>
      <div className="page-header">
        <div>
          <Typography.Title level={2} className="page-header__title">Kudu 集群</Typography.Title>
          <Typography.Text type="secondary">管理 Kudu 连接配置，所有数据操作通过受控 Worker 执行</Typography.Text>
        </div>
        <Space wrap>
          <Link to="/kudu" className="ant-btn ant-btn-default"><DatabaseOutlined />Kudu 工作台</Link>
          <Button icon={<ReloadOutlined />} loading={loading} onClick={load}>刷新</Button>
          <Button type="primary" icon={<PlusOutlined />} onClick={() => { setEditing(undefined); setFormOpen(true); }}>添加集群</Button>
        </Space>
      </div>
      {probe && (
        <Alert
          className="section-gap-small"
          type={probe.error || probe.result?.ok === false ? 'error' : 'success'}
          showIcon
          message={`${probe.clusterName}：${probe.error || (probe.result?.ok ? '连接成功' : '连接失败')}`}
          description={probe.error || (probe.result?.ok ? `${probe.result.tableCount} 张表 · ${probe.result.elapsedMs} ms` : probe.result?.error || '无法连接 Kudu Master')}
          closable
          onClose={() => setProbe(undefined)}
        />
      )}
      <Card className="content-card" variant="borderless">
        <div className="list-toolbar">
          <Input.Search allowClear placeholder="搜索集群名称、类型或 master 地址" value={search} onChange={(event) => setSearch(event.target.value)} style={{ maxWidth: 420 }} />
          <Typography.Text type="secondary">共 {filtered.length} 个集群</Typography.Text>
        </div>
        <PageState
          loading={loading}
          error={error}
          empty={!loading && !error && filtered.length === 0}
          emptyDescription={search ? '没有匹配的 Kudu 集群' : '还没有 Kudu 集群，请先添加 master 地址'}
          onRetry={load}
        >
          <Table<Cluster>
            rowKey="id"
            columns={columns}
            dataSource={filtered}
            scroll={{ x: 1170 }}
            pagination={{ pageSize: 20, showSizeChanger: true, showTotal: (total) => `共 ${total} 个集群` }}
            locale={{ emptyText: '暂无集群' }}
          />
        </PageState>
      </Card>
      <ClusterFormModal
        open={formOpen}
        cluster={editing}
        onClose={() => { setFormOpen(false); setEditing(undefined); }}
        onSubmit={save}
      />
    </div>
  );
}
