export interface User {
  id?: number;
  username: string;
  role?: string;
}

export interface Host {
  id: number;
  name: string;
  description?: string;
  allowed_roots: string[];
  status: string;
  last_seen_at: string;
  agent_version?: string;
  os?: string;
  arch?: string;
  hostname?: string;
  agent_enrolled: boolean;
  upgrade_ready?: boolean;
  upgrade_state?: string;
  upgrade_error?: string;
  enrollment_token?: string;
  created_at: string;
  updated_at: string;
}

export interface HostInput {
  name: string;
  description: string;
  allowed_roots: string[];
}

export interface SSHCredential {
  id: number;
  name: string;
  username: string;
  port: number;
  created_at: string;
  updated_at: string;
}

export interface SSHCredentialInput {
  name: string;
  username: string;
  password: string;
  sudo_password: string;
  port: number;
}

export interface QuickAddHostInput {
  name: string;
  description: string;
  allowed_roots: string[];
  credential_id?: number;
  address: string;
  port: number;
  username?: string;
  password?: string;
  sudo_password?: string;
  install_agent?: boolean;
  install_root?: string;
  deploy_worker?: boolean;
  platform?: string;
  changes_confirmed?: boolean;
}

export interface QuickAddHostResult {
  host: Host;
  ssh_test: SSHTestResult;
  agent_installed?: boolean;
  worker?: Worker;
}

export interface TaskStep {
  type: string;
  path?: string;
  destination?: string;
  prefix?: string;
  suffix?: string;
  pattern?: string;
  count?: number;
  min_size?: string;
  max_size?: string;
  content?: string;
  encoding?: string;
  repeat?: number;
  older_than?: string;
  levels?: number;
  dirs_per_level?: number;
  files_per_dir?: number;
  dir_name?: string;
  file_name?: string;
}

export interface ChangeTask {
  id: number;
  host_id: number;
  name: string;
  schedule: string;
  cron: string;
  timezone: string;
  root: string;
  steps: TaskStep[];
  enabled: boolean;
  dry_run: boolean;
  stop_on_error: boolean;
  timeout_seconds: number;
  max_files: number;
  max_bytes: number;
  version: number;
  next_run_at?: string;
  created_at: string;
  updated_at: string;
}

export interface TaskInput {
  name: string;
  host_id: number;
  schedule: string;
  cron: string;
  timezone: string;
  root: string;
  steps: TaskStep[];
  enabled: boolean;
  dry_run: boolean;
  stop_on_error: boolean;
  timeout_seconds: number;
  max_files: number;
  max_bytes: number;
  version?: number;
}

export interface RunStats {
  files_created: number;
  files_modified: number;
  files_deleted: number;
  bytes_written: number;
}

export interface StepLog {
  step: number;
  type: string;
  action: string;
  path?: string;
  size?: number;
  dry_run: boolean;
  error?: string;
}

export interface TaskRun {
  id: string;
  host_id: number;
  task_id: number;
  task_name: string;
  trigger: string;
  status: string;
  started_at: string;
  finished_at?: string;
  stats: RunStats;
  step_logs?: StepLog[];
  error?: string;
  created_at: string;
}

export interface DashboardStats {
  hosts_total: number;
  hosts_online: number;
  hosts_pending: number;
  hosts_offline: number;
  tasks_total: number;
  tasks_enabled: number;
  runs_today: number;
  runs_failed: number;
  recent_runs: TaskRun[];
}

export interface AuditLog {
  id: number;
  username: string;
  action: string;
  target_type: string;
  target_id: string;
  detail: unknown;
  ip: string;
  created_at: string;
}

export interface FileEntry {
  name: string;
  path: string;
  is_dir: boolean;
  size: number;
  mode: string;
  modified: string;
}

export interface FileListResult {
  path: string;
  entries: FileEntry[];
}

export interface FileContentResult {
  path: string;
  content_base64: string;
  size: number;
  hash: string;
}

export interface SSHConnection {
  credential_id?: number;
  address: string;
  port: number;
  username: string;
  password: string;
  private_key: string;
  private_key_passphrase: string;
}

export interface SSHTestResult {
  fingerprint: string;
  [key: string]: unknown;
}

export interface InstallCommand {
  server: string;
  token: string;
  command: string;
  windows_command?: string;
}

export interface ProvisionInput extends SSHConnection {
  fingerprint: string;
  sudo_password: string;
  install_root: string;
  platform?: string;
  changes_confirmed?: boolean;
}

export interface PermissionRepairInput extends SSHConnection {
  fingerprint: string;
  sudo_password: string;
  changes_confirmed: boolean;
}

export type ClusterType = 'kudu' | 'hdfs' | 'hive' | 'hbase';
export type ClusterPlatform = 'apache' | 'cdh6' | 'cdp7' | 'fi6.5.1';

export interface ClusterConfig {
  platform?: ClusterPlatform;
  masters?: string;
  default_fs?: string;
  config_path?: string;
  ha?: boolean;
  username?: string;
  allowed_paths?: string[];
  address?: string;
  port?: number;
  zk_quorum?: string;
  zk_port?: number;
  zk_namespace?: string;
  hive_server_principal?: string;
  sasl_qop?: string;
  password?: string;
  password_configured?: boolean;
  clear_password?: boolean;
  allowed_database_prefixes?: string[];
  config_dir?: string;
  zookeeper_quorum?: string;
  zookeeper_port?: number;
  znode_parent?: string;
  zookeeper_server_principal?: string;
  allowed_namespaces?: string[];
  kerberos_enabled?: boolean;
  kerberos_principal?: string;
  kerberos_keytab_path?: string;
  kerberos_krb5_conf_path?: string;
  [key: string]: unknown;
}

export interface KuduClusterConfig extends ClusterConfig {
  masters: string;
}

export interface HdfsClusterConfig extends ClusterConfig {
  platform: ClusterPlatform;
}

export interface HiveClusterConfig extends ClusterConfig {
  platform: ClusterPlatform;
}

export interface HBaseClusterConfig extends ClusterConfig {
  platform: ClusterPlatform;
}

export interface Cluster {
  id: number;
  name: string;
  type: ClusterType;
  config: ClusterConfig;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface ClusterInput {
  name: string;
  type: ClusterType;
  config: ClusterConfig;
  enabled?: boolean;
}

export interface Worker {
  id: number;
  name: string;
  host_id?: number;
  platform?: string;
  install_state?: string;
  install_error?: string;
  install_progress?: number;
  install_message?: string;
  capabilities: string[];
  status: string;
  last_seen_at: string;
  version?: string;
  os?: string;
  arch?: string;
  hostname?: string;
  enrolled?: boolean;
  enrollment_token?: string;
  created_at: string;
  updated_at: string;
}

export interface WorkerInput {
  name: string;
  platform?: string;
  capabilities: string[];
}

export interface WorkerProvisionResult {
  ok: boolean;
  output?: string;
  worker: Worker;
}

export interface WorkerLogs {
  worker_id: number;
  unit: string;
  lines: number;
  content: string;
}

export interface KuduJobProgress {
  processed?: number;
  deleted?: number;
  failed?: number;
  totalEstimate?: number | null;
  total_estimate?: number | null;
  elapsedMs?: number;
  ratePerSec?: number | null;
  message?: string;
}

export interface Job {
  id: string;
  worker_id: number;
  cluster_id: number;
  operation: string;
  payload: unknown;
  status: string;
  result?: unknown;
  error?: string;
  created_at: string;
  updated_at: string;
  state?: string;
  type?: string;
  table?: string;
  cluster?: string | number;
  cancelable?: boolean;
  startedAt?: string;
  finishedAt?: string;
  progress?: KuduJobProgress;
  processed?: number;
  deleted?: number;
  failed?: number;
  totalEstimate?: number | null;
  elapsedMs?: number;
  ratePerSec?: number | null;
  message?: string;
}

export interface JobInput {
  cluster_id: number;
  operation: string;
  payload: unknown;
  idempotency_key?: string;
}

export interface KuduProbeResult {
  ok: boolean;
  tableCount: number;
  elapsedMs: number;
  error?: string;
}

export interface KuduColumnDef {
  name: string;
  type: string;
  key?: boolean;
  nullable?: boolean;
  precision?: number | null;
  scale?: number | null;
  length?: number | null;
  encoding?: string | null;
  compression?: string | null;
  blockSizeBytes?: number | null;
  defaultValue?: string | null;
  comment?: string | null;
}

export interface KuduHashPartition {
  columns: string[];
  buckets: number;
  seed?: number;
}

export interface KuduRangeBound {
  lower: Record<string, unknown> | null;
  upper: Record<string, unknown> | null;
}

export interface KuduPartitionDef {
  hashPartitions?: KuduHashPartition[];
  rangeColumns?: string[];
  rangeBounds?: KuduRangeBound[] | null;
  estimatedTablets?: number;
}

export interface KuduTableStats {
  liveRowCount?: number;
  onDiskSize?: number;
  source?: string;
}

export interface KuduTableDetail {
  name: string;
  shortName?: string;
  db?: string;
  impalaManaged?: boolean;
  systemTable?: boolean;
  tableId?: string;
  numReplicas?: number;
  owner?: string;
  comment?: string;
  primaryKey: string[];
  columns: KuduColumnDef[];
  partition?: KuduPartitionDef;
  stats?: KuduTableStats;
}

export interface KuduTableSummary {
  name: string;
  shortName?: string;
  db?: string;
  impalaManaged?: boolean;
  systemTable?: boolean;
  columnCount?: number;
  liveRowCount?: number;
  onDiskSize?: number;
}

export interface KuduTableGroup {
  db: string;
  tableCount: number;
  tables: KuduTableSummary[];
}

export interface KuduTableList {
  dbs: KuduTableGroup[];
  totalTables: number;
  statsSource?: string;
}

export interface KuduFilterSpec {
  column: string;
  op: string;
  value?: unknown;
  values?: unknown[];
}

export interface KuduQueryRequest {
  table: string;
  columns?: string[];
  filters?: KuduFilterSpec[];
  limit: number;
  offset: number;
}

export interface KuduQueryResponse {
  columns: KuduColumnDef[];
  rows: KuduRow[];
  limit: number;
  offset: number;
  returned: number;
  hasNext: boolean;
  scannedRows: number;
  clientFiltered?: boolean;
  elapsedMs: number;
  truncated?: boolean;
}

export type KuduMutationOp = 'INSERT' | 'UPSERT' | 'UPDATE' | 'DELETE';

export interface KuduMutationRequest {
  table: string;
  op: KuduMutationOp;
  rows: KuduRow[];
  stopOnError?: boolean;
}

export interface KuduMutationError {
  rowIndex: number;
  rowKey?: string;
  message: string;
}

export interface KuduMutationResult {
  op: KuduMutationOp;
  requested: number;
  applied: number;
  failed: number;
  errors?: KuduMutationError[];
}

export interface KuduCreateTableRequest {
  name: string;
  numReplicas: number;
  owner?: string;
  comment?: string;
  columns: KuduColumnDef[];
  hashPartitions?: KuduHashPartition[];
  rangePartitionColumns?: string[];
  rangePartitions?: KuduRangeBound[];
  extraConfigs?: Record<string, string>;
}

export interface KuduClusterStatus {
  platformName?: string;
  connected: boolean;
  clusterId?: string;
  kuduVersion?: string;
  masterAddresses?: string;
  elapsedMs?: number;
  counts?: {
    tables?: number;
    tabletServers?: number;
    liveTabletServers?: number;
    deadTabletServers?: number;
  };
  webUi?: {
    available?: boolean;
    degraded?: boolean;
    error?: string;
  };
}

export type KuduRow = Record<string, unknown>;

export interface KuduDropPreview {
  count: number;
  tables: string[];
  systemSkipped?: number;
  prefix?: string;
  suffix?: string;
}

export type KuduCompareMode = 'table' | 'database' | 'prefix';

export interface KuduCompareRequest {
  mode: KuduCompareMode;
  left_table?: string;
  right_table?: string;
  left_db?: string;
  right_db?: string;
  prefix?: string;
  compare_data: boolean;
  max_rows: number;
  sample_limit: number;
  target_cluster_id: number;
}

export interface KuduCompareSide {
  clusterId?: string | number;
  clusterName?: string;
  table: string;
  exists: boolean;
  columns: number;
  rows?: number | null;
}

export interface KuduCompareColumnDiff {
  kind: string;
  name: string;
  left?: string | null;
  right?: string | null;
}

export interface KuduCompareSample {
  key: string;
  leftRow?: string | null;
  rightRow?: string | null;
}

export interface KuduCompareDataResult {
  matched: number;
  missing: number;
  extra: number;
  mismatch: number;
  missingSamples?: KuduCompareSample[];
  extraSamples?: KuduCompareSample[];
  mismatchSamples?: KuduCompareSample[];
}

export interface KuduCompareTableResult {
  consistent: boolean;
  message?: string;
  left: KuduCompareSide;
  right: KuduCompareSide;
  schemaEqual: boolean;
  columnDiffs?: KuduCompareColumnDiff[];
  primaryKeyEqual: boolean;
  leftPrimaryKey?: string[];
  rightPrimaryKey?: string[];
  data?: KuduCompareDataResult | null;
  elapsedMs?: number;
}

export interface KuduCompareBatchItem {
  leftTable?: string;
  rightTable?: string;
  state: string;
  message?: string;
  schemaEqual?: boolean;
  leftRows?: number | null;
  rightRows?: number | null;
  missing?: number | null;
  extra?: number | null;
  mismatch?: number | null;
  elapsedMs?: number;
}

export interface KuduCompareBatchResult {
  mode: KuduCompareMode;
  leftCluster?: string | number;
  leftClusterName?: string;
  rightCluster?: string | number;
  rightClusterName?: string;
  leftDb?: string;
  rightDb?: string;
  prefix?: string;
  allConsistent: boolean;
  message?: string;
  totalTables: number;
  consistentTables: number;
  inconsistentTables: number;
  failedTables: number;
  items: KuduCompareBatchItem[];
  elapsedMs?: number;
}

export type KuduCompareResult = KuduCompareTableResult | KuduCompareBatchResult;

export interface KuduTestActions {
  deleteRows: boolean;
  deleteCount: number;
  addRows: boolean;
  addCount: number;
  addColumn: boolean;
  columnType: string;
  columnMode: 'REPLACE' | 'ONCE';
  createTables: boolean;
  createTableDatabase?: string;
  createTablePrefix?: string;
  createTableCount?: number;
  createTableRows?: number;
}

export interface KuduTestRunRequest {
  tables: string[];
  actions: KuduTestActions;
}

export interface KuduTestScheduleActions {
  delete_rows: boolean;
  delete_count: number;
  add_rows: boolean;
  add_count: number;
  add_column: boolean;
  column_type: string;
  column_mode: 'REPLACE' | 'ONCE';
  create_tables?: boolean;
  create_table_database?: string;
  create_table_prefix?: string;
  create_table_count?: number;
  create_table_rows?: number;
}

export interface KuduAutoCreateRequest {
  database?: string;
  prefix?: string;
  count?: number;
  rows?: number;
  num_replicas?: number;
}

export interface KuduAutoCreateTableResult {
  table: string;
  rows: number;
  failed?: number;
  message?: string;
}

export interface KuduAutoCreateResult {
  tables: KuduAutoCreateTableResult[];
  requested: number;
  created: number;
  inserted: number;
  failed: number;
  message?: string;
}

export interface KuduTestScheduleInput {
  cluster_id: number;
  name?: string | null;
  enabled?: boolean;
  interval_seconds: number;
  max_runs?: number | null;
  clear_max_runs?: boolean;
  end_at_ms?: number | null;
  clear_end_at_ms?: boolean;
  tables: string[];
  actions: KuduTestScheduleActions;
}

export interface KuduTestSchedule {
  id: string;
  name: string;
  cluster_id: number;
  enabled: boolean;
  interval_seconds: number;
  max_runs?: number | null;
  end_at_ms?: number | null;
  tables: string[];
  actions: KuduTestScheduleActions;
  run_count: number;
  next_run_at_ms?: number | null;
  last_run_at_ms?: number | null;
  last_state?: string;
  last_message?: string;
  created_at_ms: number;
  updated_at_ms: number;
}

export interface KuduTestTableResult {
  table: string;
  deleted?: number;
  added?: number;
  column?: string;
  failed?: number;
  message?: string;
}

export interface KuduTestRunRecord {
  id: string;
  schedule_id: string;
  trigger: string;
  started_at_ms: number;
  finished_at_ms?: number | null;
  state: string;
  message?: string;
  tables?: KuduTestTableResult[];
}


export interface HdfsStat {
  path: string;
  name: string;
  is_dir: boolean;
  size: number;
  mode: string;
  owner?: string;
  group?: string;
  modified?: string;
}

export interface HdfsList {
  path: string;
  entries: HdfsStat[];
  truncated?: boolean;
}

export interface HdfsRead {
  path: string;
  size: number;
  offset: number;
  length: number;
  truncated: boolean;
  content_base64: string;
}

export interface HdfsProbeResult {
  ok: boolean;
  fs_default_fs?: string;
  elapsed_ms?: number;
  error?: string;
}

export interface HiveProbeResult {
  ok: boolean;
  version?: string;
  database_count?: number;
  elapsed_ms?: number;
  error?: string;
}

export interface HBaseProbeResult {
  ok: boolean;
  version?: string;
  namespace_count?: number;
  elapsed_ms?: number;
  error?: string;
}

export interface HiveColumn {
  name: string;
  type: string;
  comment?: string;
}

export interface HiveDatabaseList {
  databases: string[];
}

export interface HiveTableList {
  database: string;
  tables: { name: string }[];
}

export interface HiveTableDescribe {
  database: string;
  table: string;
  columns: HiveColumn[];
  partition_columns: HiveColumn[];
  create_sql: string;
}

export interface HiveQueryResult {
  columns: HiveColumn[];
  rows: unknown[][];
  row_count: number;
  truncated: boolean;
  elapsed_ms: number;
}

export interface HivePartitionList {
  database: string;
  table: string;
  partitions: string[];
  truncated: boolean;
}

export interface HBaseNamespaceList {
  namespaces: string[];
}

export interface HBaseTableInfo {
  namespace: string;
  name: string;
  full_name: string;
}

export interface HBaseTableList {
  namespace?: string | null;
  tables: HBaseTableInfo[];
}

export interface HBaseFamilyInfo {
  name: string;
  max_versions: number;
  min_versions: number;
  time_to_live: number;
  compression?: string;
  bloom_filter?: string;
  block_size: number;
  block_cache_enabled: boolean;
  in_memory: boolean;
}

export interface HBaseTableDescribe {
  namespace: string;
  table: string;
  full_name: string;
  column_families: HBaseFamilyInfo[];
}

export interface HBaseCell {
  family: string;
  qualifier: string;
  value: string;
  value_base64: string;
  timestamp: number;
}

export interface HBaseRow {
  row_key: string;
  cells: HBaseCell[];
}

export interface HBaseScanResult {
  rows: HBaseRow[];
  count: number;
  truncated: boolean;
}

export interface TestSchedule {
  id: string;
  name: string;
  cluster_id: number;
  cluster_type: ClusterType;
  enabled: boolean;
  interval_seconds: number;
  max_runs?: number | null;
  end_at_ms?: number | null;
  targets: string[];
  actions: Record<string, unknown>;
  run_count: number;
  next_run_at_ms?: number | null;
  last_run_at_ms?: number | null;
  last_state?: string;
  last_message?: string;
  created_at_ms: number;
  updated_at_ms: number;
}

export interface TestScheduleInput {
  cluster_id: number;
  name?: string | null;
  enabled?: boolean;
  interval_seconds: number;
  max_runs?: number | null;
  clear_max_runs?: boolean;
  end_at_ms?: number | null;
  clear_end_at_ms?: boolean;
  targets: string[];
  actions: Record<string, unknown>;
}

export interface TestTargetResult {
  target: string;
  deleted?: number;
  added?: number;
  modified?: number;
  column?: string;
  failed?: number;
  message?: string;
}

export interface TestScheduleRun {
  id: string;
  schedule_id: string;
  job_id?: string;
  trigger: string;
  started_at_ms: number;
  finished_at_ms?: number | null;
  state: string;
  message?: string;
  results: TestTargetResult[];
}
