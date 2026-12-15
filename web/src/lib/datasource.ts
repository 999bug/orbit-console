import { operationLabel as kuduOperationLabel } from '@/lib/kudu';
import type { Cluster, ClusterPlatform, ClusterType, Job, Worker } from '@/types';

export const CLUSTER_TYPES: ClusterType[] = ['kudu', 'hdfs', 'hive', 'hbase'];

export const CLUSTER_TYPE_LABELS: Record<ClusterType, string> = {
  kudu: 'Kudu',
  hdfs: 'HDFS',
  hive: 'Hive',
  hbase: 'HBase',
};

export const PLATFORM_OPTIONS: { value: ClusterPlatform; label: string }[] = [
  { value: 'apache', label: 'Apache' },
  { value: 'cdh6', label: 'CDH 6' },
  { value: 'cdp7', label: 'CDP 7' },
  { value: 'fi6.5.1', label: 'FusionInsight 6.5.1' },
];

export function isClusterType(value: string | undefined): value is ClusterType {
  return value === 'kudu' || value === 'hdfs' || value === 'hive' || value === 'hbase';
}

export function platformLabel(platform?: string): string {
  const match = PLATFORM_OPTIONS.find((item) => item.value === platform);
  return match?.label ?? platform ?? '—';
}

export function clusterSummary(cluster: Cluster): string {
  const config = cluster.config;
  switch (cluster.type) {
    case 'kudu':
      return config.masters ?? '—';
    case 'hdfs':
      return config.default_fs || config.config_path || '—';
    case 'hive':
      if (config.ha) {
        return `ZooKeeper ${config.zk_quorum || config.config_path || '—'}`;
      }
      return `${config.address ?? '—'}:${config.port ?? 10000}`;
    case 'hbase':
      return config.zookeeper_quorum || config.config_dir || '—';
    default:
      return '—';
  }
}

export function workerSupports(worker: Worker, type: ClusterType, platform?: string): boolean {
  if (worker.status?.toLowerCase() !== 'online') return false;
  if (!worker.capabilities?.some((capability) => capability.toLowerCase() === type)) return false;
  if (type !== 'kudu' && platform) {
    return (worker.platform ?? '').toLowerCase() === platform.toLowerCase();
  }
  return true;
}

const DATASOURCE_OPERATION_LABELS: Record<string, string> = {
  'hdfs.cluster.test': 'HDFS 连接测试',
  'hdfs.fs.list': '浏览 HDFS 目录',
  'hdfs.fs.stat': '读取 HDFS 状态',
  'hdfs.fs.mkdir': '新建 HDFS 目录',
  'hdfs.fs.write': '写入 HDFS 文件',
  'hdfs.fs.read': '读取 HDFS 文件',
  'hdfs.fs.rename': '重命名 HDFS 路径',
  'hdfs.fs.delete': '删除 HDFS 路径',
  'hdfs.test.run': 'HDFS 测试动作',
  'hive.cluster.test': 'Hive 连接测试',
  'hive.databases.list': '加载 Hive 数据库',
  'hive.database.create': '创建 Hive 数据库',
  'hive.database.drop': '删除 Hive 数据库',
  'hive.tables.list': '加载 Hive 表清单',
  'hive.table.describe': '读取 Hive 表结构',
  'hive.table.query': '查询 Hive 表数据',
  'hive.sql.readonly': 'Hive 只读查询',
  'hive.table.create': '创建 Hive 表',
  'hive.table.drop': '删除 Hive 表',
  'hive.table.rename': '重命名 Hive 表',
  'hive.table.columns.add': 'Hive 添加列',
  'hive.partitions.list': '加载 Hive 分区',
  'hive.partition.add': '添加 Hive 分区',
  'hive.partition.drop': '删除 Hive 分区',
  'hive.rows.insert': '写入 Hive 数据',
  'hive.table.truncate': '清空 Hive 表',
  'hive.test.run': 'Hive 测试动作',
  'hbase.cluster.test': 'HBase 连接测试',
  'hbase.namespaces.list': '加载 HBase 命名空间',
  'hbase.namespace.create': '创建 HBase 命名空间',
  'hbase.namespace.delete': '删除 HBase 命名空间',
  'hbase.tables.list': '加载 HBase 表清单',
  'hbase.table.describe': '读取 HBase 表结构',
  'hbase.table.create': '创建 HBase 表',
  'hbase.table.drop': '删除 HBase 表',
  'hbase.table.truncate': '清空 HBase 表',
  'hbase.rows.get': '读取 HBase 行',
  'hbase.rows.scan': '扫描 HBase 数据',
  'hbase.rows.put': '写入 HBase 数据',
  'hbase.rows.delete': '删除 HBase 行',
  'hbase.test.run': 'HBase 测试动作',
};

export function datasourceOperationLabel(operation: string): string {
  if (DATASOURCE_OPERATION_LABELS[operation]) return DATASOURCE_OPERATION_LABELS[operation];
  if (operation.startsWith('kudu.')) return kuduOperationLabel(operation);
  return operation;
}

export function jobTargetText(job: Job): string {
  if (job.table) return job.table;
  if (job.payload && typeof job.payload === 'object') {
    const envelope = job.payload as Record<string, unknown>;
    const request = envelope.request && typeof envelope.request === 'object'
      ? envelope.request as Record<string, unknown>
      : envelope;
    for (const key of ['path', 'destination', 'table', 'database', 'namespace', 'db', 'prefix', 'suffix', 'value']) {
      if (typeof request[key] === 'string' && request[key]) {
        if (key === 'table' && typeof request.database === 'string' && request.database) {
          return `${request.database}.${request.table}`;
        }
        return request[key] as string;
      }
    }
    if (Array.isArray(request.targets)) return `${request.targets.length} 个目标`;
    if (Array.isArray(request.tables)) return `${request.tables.length} 张表`;
  }
  return '—';
}

export function jobFilterOptions(types: ClusterType[]): { value: string; label: string }[] {
  return types.map((type) => ({ value: type, label: CLUSTER_TYPE_LABELS[type] }));
}
