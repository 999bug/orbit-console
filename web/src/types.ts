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
  credential_id: number;
  address: string;
  port: number;
}

export interface QuickAddHostResult {
  host: Host;
  ssh_test: SSHTestResult;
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
}

export interface ChangeTask {
  id: number;
  host_id: number;
  name: string;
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
}

export interface ProvisionInput extends SSHConnection {
  fingerprint: string;
  sudo_password: string;
  install_root: string;
  changes_confirmed?: boolean;
}

export interface PermissionRepairInput extends SSHConnection {
  fingerprint: string;
  sudo_password: string;
  changes_confirmed: boolean;
}

export interface KuduClusterConfig {
  masters: string;
}

export interface Cluster {
  id: number;
  name: string;
  type: string;
  config: KuduClusterConfig;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface ClusterInput {
  name: string;
  type: 'kudu';
  config: KuduClusterConfig;
  enabled?: boolean;
}

export interface Worker {
  id: number;
  name: string;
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
  capabilities: string[];
}

export interface WorkerProvisionResult {
  ok: boolean;
  output?: string;
  worker: Worker;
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
}

export interface JobInput {
  cluster_id: number;
  operation: string;
  payload: unknown;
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
