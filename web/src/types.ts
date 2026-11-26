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
}
