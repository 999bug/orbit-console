import {
  ApiOutlined,
  ClusterOutlined,
  DeleteOutlined,
  EditOutlined,
  PlusOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import { Alert, App, Button, Card, Input, Select, Space, Table, Tag, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { ClusterFormModal } from '@/components/ClusterFormModal';
import { PageState } from '@/components/PageState';
import { api, waitForJob } from '@/lib/api';
import { CLUSTER_TYPES, CLUSTER_TYPE_LABELS, clusterSummary, platformLabel } from '@/lib/datasource';
import { formatDateTime } from '@/lib/format';
import type { Cluster, ClusterInput, ClusterType } from '@/types';

interface ProbeState {
  clusterId: number;
  clusterName: string;
  type: ClusterType;
  detail?: string;
  error?: string;
}

function probeDetail(type: ClusterType, result: Record<string, unknown>): string {
  if (type === 'kudu') {
    const count = result.tableCount ?? result.table_count;
    const elapsed = result.elapsedMs ?? result.elapsed_ms;
    return `${count ?? '—'} 张表 · ${elapsed ?? '—'} ms`;
  }
  if (type === 'hdfs') {
    return `${result.fs_default_fs ?? 'HDFS'} 可访问 · ${result.elapsed_ms ?? '—'} ms`;
  }
  if (type === 'hive') {
    return `版本 ${result.version || '未知'} · ${result.database_count ?? '—'} 个库 · ${result.elapsed_ms ?? '—'} ms`;
  }
  return `版本 ${result.version || '未知'} · ${result.namespace_count ?? '—'} 个 Namespace · ${result.elapsed_ms ?? '—'} ms`;
}

export function ClustersPage() {
  const { message, modal } = App.useApp();
  const [clusters, setClusters] = useState<Cluster[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string>();
  const [search, setSearch] = useState('');
  const [typeFilter, setTypeFilter] = useState<'all' | ClusterType>('all');
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<Cluster>();
  const [testingId, setTestingId] = useState<number>();
  const [probe, setProbe] = useState<ProbeState>();

  const load = useCallback(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.clusters(undefined, controller.signal)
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
    return clusters.filter((cluster) => {
      if (typeFilter !== 'all' && cluster.type !== typeFilter) return false;
      if (!keyword) return true;
      return [cluster.name, cluster.type, CLUSTER_TYPE_LABELS[cluster.type], cluster.config.platform, clusterSummary(cluster),
        cluster.config.kerberos_principal].some((value) => String(value ?? '').toLowerCase().includes(keyword));
    });
  }, [clusters, search, typeFilter]);

  const save = async (input: ClusterInput) => {
    if (editing) await api.updateCluster(editing.id, input);
    else await api.createCluster(input);
    message.success(editing ? '集群配置已更新' : `${CLUSTER_TYPE_LABELS[input.type]} 集群已添加`);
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
      const result = await waitForJob<Record<string, unknown>>(job);
      const detail = probeDetail(cluster.type, result ?? {});
      setProbe({ clusterId: cluster.id, clusterName: cluster.name, type: cluster.type, detail });
      message.success(`连接成功：${detail}`);
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '连接测试失败';
      setProbe({ clusterId: cluster.id, clusterName: cluster.name, type: cluster.type, error: text });
      message.error(text);
    } finally {
      setTestingId(undefined);
    }
  };

  const remove = (cluster: Cluster) => {
    modal.confirm({
      title: `删除集群「${cluster.name}」？`,
      content: `只删除控制平面中的 ${CLUSTER_TYPE_LABELS[cluster.type]} 连接配置，不会删除集群上的数据。此操作无法撤销。`,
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
      width: 230,
      render: (_, cluster) => (
        <div className="table-primary">
          <span><ClusterOutlined /> {cluster.name}</span>
          <span className="table-secondary mono">ID #{cluster.id} · {CLUSTER_TYPE_LABELS[cluster.type]}</span>
        </div>
      ),
    },
    {
      title: '连接信息',
      key: 'summary',
      render: (_, cluster) => (
        <Typography.Text className="mono path-text">{clusterSummary(cluster)}</Typography.Text>
      ),
    },
    {
      title: '平台',
      key: 'platform',
      width: 130,
      render: (_, cluster) => cluster.type === 'kudu'
        ? <Tag color="purple">Kudu</Tag>
        : <Tag color="geekblue">{platformLabel(String(cluster.config.platform ?? ''))}</Tag>,
    },
    {
      title: '认证方式',
      key: 'auth',
      width: 110,
      render: (_, cluster) => cluster.config.kerberos_enabled
        ? <Tag color="gold">Kerberos</Tag>
        : <Tag color="default">无认证</Tag>,
    },
    {
      title: '状态',
      key: 'enabled',
      width: 90,
      render: (_, cluster) => <Tag color={cluster.enabled ? 'success' : 'default'}>{cluster.enabled ? '已启用' : '已停用'}</Tag>,
    },
    {
      title: '更新时间',
      dataIndex: 'updated_at',
      width: 175,
      render: (value: string) => <span className="mono">{formatDateTime(value)}</span>,
    },
    {
      title: '操作',
      key: 'actions',
      width: 250,
      fixed: 'right',
      render: (_, cluster) => (
        <Space size={0} wrap>
          <Button type="link" size="small" icon={<ApiOutlined />} loading={testingId === cluster.id}
            disabled={testingId !== undefined || !cluster.enabled} onClick={() => void test(cluster)}>测试连接</Button>
          <Button type="link" size="small" icon={<EditOutlined />} onClick={() => { setEditing(cluster); setFormOpen(true); }}>编辑</Button>
          <Button type="link" size="small" danger icon={<DeleteOutlined />} onClick={() => remove(cluster)}>删除</Button>
        </Space>
      ),
    },
  ];

  return (
    <div>
      <div className="page-header">
        <div>
          <Typography.Title level={2} className="page-header__title">集群管理</Typography.Title>
          <Typography.Text type="secondary">统一管理 Kudu、HDFS、Hive、HBase 连接配置，所有数据操作通过平台匹配的 Worker 执行</Typography.Text>
        </div>
        <Space wrap>
          <Button icon={<ReloadOutlined />} loading={loading} onClick={load}>刷新</Button>
          <Button type="primary" icon={<PlusOutlined />} onClick={() => { setEditing(undefined); setFormOpen(true); }}>添加集群</Button>
        </Space>
      </div>
      {probe && (
        <Alert
          className="section-gap-small"
          type={probe.error ? 'error' : 'success'}
          showIcon
          message={`${probe.clusterName}（${CLUSTER_TYPE_LABELS[probe.type]}）：${probe.error ? '连接失败' : '连接成功'}`}
          description={probe.error || probe.detail}
          closable
          onClose={() => setProbe(undefined)}
        />
      )}
      <Card className="content-card" variant="borderless">
        <div className="list-toolbar">
          <Space wrap>
            <Input.Search allowClear placeholder="搜索集群名称、连接信息或平台" value={search}
              onChange={(event) => setSearch(event.target.value)} style={{ width: 320 }} />
            <Select
              value={typeFilter}
              onChange={setTypeFilter}
              style={{ width: 150 }}
              options={[{ value: 'all', label: '全部类型' }, ...CLUSTER_TYPES.map((type) => ({ value: type, label: CLUSTER_TYPE_LABELS[type] }))]}
            />
          </Space>
          <Typography.Text type="secondary">共 {filtered.length} 个集群</Typography.Text>
        </div>
        <PageState
          loading={loading}
          error={error}
          empty={!loading && !error && filtered.length === 0}
          emptyDescription={search || typeFilter !== 'all' ? '没有匹配的集群' : '还没有数据源集群，请先添加连接配置'}
          onRetry={load}
        >
          <Table<Cluster>
            rowKey="id"
            columns={columns}
            dataSource={filtered}
            scroll={{ x: 1180 }}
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
