import type {
  AuditLog,
  ChangeTask,
  DashboardStats,
  FileContentResult,
  FileListResult,
  Host,
  HostInput,
  InstallCommand,
  Cluster,
  ClusterInput,
  Job,
  JobInput,
  KuduTestSchedule,
  KuduTestScheduleInput,
  KuduTestRunRecord,
  KuduMutationResult,
  ProvisionInput,
  PermissionRepairInput,
  QuickAddHostInput,
  QuickAddHostResult,
  SSHCredential,
  SSHCredentialInput,
  SSHConnection,
  SSHTestResult,
  TaskInput,
  TaskRun,
  TestSchedule,
  TestScheduleInput,
  TestScheduleRun,
  User,
  Worker,
  WorkerInput,
  WorkerLogs,
  WorkerProvisionResult,
} from '@/types';

const API_BASE = (import.meta.env?.VITE_API_BASE_URL ?? '').replace(/\/$/, '');
const UNAUTHORIZED_EVENT = 'orbit-console:unauthorized';

export class ApiError extends Error {
  status: number;
  payload: unknown;

  constructor(message: string, status: number, payload?: unknown) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.payload = payload;
  }
}

export function partialMutationResult(reason: unknown): KuduMutationResult | undefined {
  if (!(reason instanceof ApiError) || !reason.payload || typeof reason.payload !== 'object') return undefined;
  const result = (reason.payload as { result?: unknown }).result;
  if (!result || typeof result !== 'object') return undefined;
  const mutation = (result as { mutation?: unknown }).mutation;
  if (!mutation || typeof mutation !== 'object') return undefined;
  const value = mutation as Partial<KuduMutationResult>;
  return typeof value.applied === 'number' && typeof value.failed === 'number' ? value as KuduMutationResult : undefined;
}

function errorMessage(payload: unknown, fallback: string): string {
  if (typeof payload === 'string' && payload.trim()) return payload;
  if (payload && typeof payload === 'object') {
    const record = payload as Record<string, unknown>;
    for (const key of ['error', 'message', 'detail']) {
      if (typeof record[key] === 'string' && record[key]) return record[key] as string;
    }
  }
  return fallback;
}

async function request<T>(
  path: string,
  init: RequestInit = {},
  skipUnauthorized = false,
): Promise<T> {
  const headers = new Headers(init.headers);
  if (init.body && !(init.body instanceof FormData) && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }

  let response: Response;
  try {
    response = await fetch(`${API_BASE}${path}`, {
      ...init,
      headers,
      credentials: 'include',
    });
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') throw error;
    throw new ApiError('无法连接控制服务，请检查网络或服务状态。', 0, error);
  }

  if (response.status === 401 && !skipUnauthorized) {
    window.dispatchEvent(new Event(UNAUTHORIZED_EVENT));
  }

  const text = await response.text();
  let payload: unknown = undefined;
  if (text) {
    try {
      payload = JSON.parse(text);
    } catch {
      payload = text;
    }
  }

  if (!response.ok) {
    throw new ApiError(
      errorMessage(payload, `请求失败（HTTP ${response.status}）`),
      response.status,
      payload,
    );
  }

  return payload as T;
}

function queryString(values: Record<string, string | number | boolean | undefined>): string {
  const params = new URLSearchParams();
  Object.entries(values).forEach(([key, value]) => {
    if (value !== undefined && value !== '') params.set(key, String(value));
  });
  const query = params.toString();
  return query ? `?${query}` : '';
}

function contentDispositionFilename(value: string | null): string | undefined {
  if (!value) return undefined;
  const encoded = /filename\*=UTF-8''([^;]+)/i.exec(value)?.[1];
  if (encoded) {
    try {
      return decodeURIComponent(encoded);
    } catch {
      return undefined;
    }
  }
  return /filename="?([^";]+)"?/i.exec(value)?.[1];
}

export const api = {
  login(username: string, password: string) {
    return request<User | { user: User } | null>(
      '/api/auth/login',
      { method: 'POST', body: JSON.stringify({ username, password }) },
      true,
    );
  },
  me(signal?: AbortSignal) {
    return request<User>('/api/auth/me', { signal }, true);
  },
  logout() {
    return request<void>('/api/auth/logout', { method: 'POST' }, true);
  },
  health(signal?: AbortSignal) {
    return request<{ status: string; version: string }>('/api/health', { signal }, true);
  },
  dashboard(signal?: AbortSignal) {
    return request<DashboardStats>('/api/dashboard', { signal });
  },
  hosts(signal?: AbortSignal) {
    return request<Host[]>('/api/hosts', { signal });
  },
  host(id: number, signal?: AbortSignal) {
    return request<Host>(`/api/hosts/${id}`, { signal });
  },
  createHost(input: HostInput) {
    return request<Host>('/api/hosts', { method: 'POST', body: JSON.stringify(input) });
  },
  updateHost(id: number, input: HostInput) {
    return request<Host>(`/api/hosts/${id}`, { method: 'PUT', body: JSON.stringify(input) });
  },
  quickAddHost(input: QuickAddHostInput) {
    return request<QuickAddHostResult>('/api/hosts/quick-add', { method: 'POST', body: JSON.stringify(input) });
  },
  sshCredentials(signal?: AbortSignal) {
    return request<SSHCredential[]>('/api/ssh-credentials', { signal });
  },
  createSSHCredential(input: SSHCredentialInput) {
    return request<SSHCredential>('/api/ssh-credentials', { method: 'POST', body: JSON.stringify(input) });
  },
  deleteSSHCredential(id: number) {
    return request<void>(`/api/ssh-credentials/${id}`, { method: 'DELETE' });
  },
  deleteHost(id: number) {
    return request<void>(`/api/hosts/${id}`, { method: 'DELETE' });
  },
  sshTest(id: number, input: SSHConnection) {
    return request<SSHTestResult>(`/api/hosts/${id}/ssh-test`, {
      method: 'POST',
      body: JSON.stringify(input),
    });
  },
  testSSHConnection(input: SSHConnection) {
    return request<SSHTestResult>('/api/ssh-test', {
      method: 'POST',
      body: JSON.stringify(input),
    });
  },
  provision(id: number, input: ProvisionInput) {
    return request<unknown>(`/api/hosts/${id}/provision`, {
      method: 'POST',
      body: JSON.stringify(input),
    });
  },
  upgradeHost(id: number) {
    return request<{ ok: boolean; host?: Host }>(`/api/hosts/${id}/upgrade`, { method: 'POST' });
  },
  repairPermissions(id: number, input: PermissionRepairInput) {
    return request<unknown>(`/api/hosts/${id}/repair-permissions`, {
      method: 'POST',
      body: JSON.stringify(input),
    });
  },
  installCommand(id: number, changesConfirmed: boolean) {
    return request<InstallCommand>(`/api/hosts/${id}/install-command${queryString({ changes_confirmed: changesConfirmed })}`);
  },
  tasks(hostId?: number, signal?: AbortSignal) {
    return request<ChangeTask[]>(`/api/tasks${queryString({ host_id: hostId })}`, { signal });
  },
  createTask(input: TaskInput) {
    return request<ChangeTask>('/api/tasks', { method: 'POST', body: JSON.stringify(input) });
  },
  updateTask(id: number, input: TaskInput) {
    return request<ChangeTask>(`/api/tasks/${id}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    });
  },
  deleteTask(id: number) {
    return request<void>(`/api/tasks/${id}`, { method: 'DELETE' });
  },
  runTask(id: number) {
    return request<unknown>(`/api/tasks/${id}/run`, { method: 'POST' });
  },
  runs(hostId?: number, taskId?: number, limit = 100, signal?: AbortSignal) {
    return request<TaskRun[]>(
      `/api/runs${queryString({ host_id: hostId, task_id: taskId, limit })}`,
      { signal },
    );
  },
  run(id: string, signal?: AbortSignal) {
    return request<TaskRun>(`/api/runs/${encodeURIComponent(id)}`, { signal });
  },
  clusters(type?: string, signal?: AbortSignal) {
    return request<Cluster[]>(`/api/clusters${queryString({ type })}`, { signal });
  },
  cluster(id: number, signal?: AbortSignal) {
    return request<Cluster>(`/api/clusters/${id}`, { signal });
  },
  createCluster(input: ClusterInput) {
    return request<Cluster>('/api/clusters', { method: 'POST', body: JSON.stringify(input) });
  },
  updateCluster(id: number, input: ClusterInput) {
    return request<Cluster>(`/api/clusters/${id}`, { method: 'PUT', body: JSON.stringify(input) });
  },
  deleteCluster(id: number) {
    return request<void>(`/api/clusters/${id}`, { method: 'DELETE' });
  },
  testCluster(id: number, signal?: AbortSignal) {
    return request<Job>(`/api/clusters/${id}/test`, { method: 'POST', signal });
  },
  workers(signal?: AbortSignal) {
    return request<Worker[]>('/api/workers', { signal });
  },
  worker(id: number, signal?: AbortSignal) {
    return request<Worker>(`/api/workers/${id}`, { signal });
  },
  workerLogs(id: number, lines = 200, signal?: AbortSignal) {
    return request<WorkerLogs>(`/api/workers/${id}/logs${queryString({ lines })}`, { signal });
  },
  createWorker(input: WorkerInput) {
    return request<Worker>('/api/workers', { method: 'POST', body: JSON.stringify(input) });
  },
  provisionWorker(id: number, input: ProvisionInput) {
    return request<WorkerProvisionResult>(`/api/workers/${id}/provision`, {
      method: 'POST',
      body: JSON.stringify(input),
    });
  },
  provisionHostWorker(hostId: number, platform?: string) {
    return request<WorkerProvisionResult>(`/api/hosts/${hostId}/worker`, {
      method: 'POST',
      body: JSON.stringify(platform ? { platform } : {}),
    });
  },
  deleteWorker(id: number) {
    return request<void>(`/api/workers/${id}`, { method: 'DELETE' });
  },
  createJob(workerId: number, input: JobInput, signal?: AbortSignal) {
    return request<Job>(`/api/workers/${workerId}/jobs`, {
      method: 'POST',
      body: JSON.stringify(input),
      signal,
    });
  },
  job(id: string, signal?: AbortSignal) {
    return request<Job>(`/api/jobs/${encodeURIComponent(id)}`, { signal });
  },
  jobs(
    filters: { worker_id?: number; cluster_id?: number; operation?: string; limit?: number } = {},
    signal?: AbortSignal,
  ) {
    return request<Job[]>(`/api/jobs${queryString(filters)}`, { signal });
  },
  cancelJob(id: string, signal?: AbortSignal) {
    return request<Job>(`/api/jobs/${encodeURIComponent(id)}/cancel`, { method: 'POST', signal });
  },
  testSchedules(clusterType?: string, signal?: AbortSignal) {
    return request<TestSchedule[]>(`/api/test-schedules${queryString({ cluster_type: clusterType })}`, { signal });
  },
  createTestSchedule(input: TestScheduleInput) {
    return request<TestSchedule>('/api/test-schedules', {
      method: 'POST',
      body: JSON.stringify(input),
    });
  },
  updateTestSchedule(id: string, input: TestScheduleInput) {
    return request<TestSchedule>(`/api/test-schedules/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    });
  },
  deleteTestSchedule(id: string) {
    return request<void>(`/api/test-schedules/${encodeURIComponent(id)}`, { method: 'DELETE' });
  },
  runTestSchedule(id: string, idempotencyKey?: string) {
    return request<Job>(`/api/test-schedules/${encodeURIComponent(id)}/run`, {
      method: 'POST',
      body: JSON.stringify(idempotencyKey ? { idempotency_key: idempotencyKey } : {}),
    });
  },
  toggleTestSchedule(id: string, enabled: boolean) {
    return request<TestSchedule>(`/api/test-schedules/${encodeURIComponent(id)}/toggle`, {
      method: 'POST',
      body: JSON.stringify({ enabled }),
    });
  },
  testScheduleRuns(id: string, signal?: AbortSignal) {
    return request<TestScheduleRun[]>(`/api/test-schedules/${encodeURIComponent(id)}/runs`, { signal });
  },
  kuduTestSchedules(signal?: AbortSignal) {
    return request<KuduTestSchedule[]>('/api/kudu/test-schedules', { signal });
  },
  createKuduTestSchedule(input: KuduTestScheduleInput) {
    return request<KuduTestSchedule>('/api/kudu/test-schedules', {
      method: 'POST',
      body: JSON.stringify(input),
    });
  },
  updateKuduTestSchedule(id: string, input: KuduTestScheduleInput) {
    return request<KuduTestSchedule>(`/api/kudu/test-schedules/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    });
  },
  deleteKuduTestSchedule(id: string) {
    return request<void>(`/api/kudu/test-schedules/${encodeURIComponent(id)}`, { method: 'DELETE' });
  },
  runKuduTestSchedule(id: string, idempotencyKey?: string) {
    return request<Job>(`/api/kudu/test-schedules/${encodeURIComponent(id)}/run`, {
      method: 'POST',
      body: JSON.stringify(idempotencyKey ? { idempotency_key: idempotencyKey } : {}),
    });
  },
  toggleKuduTestSchedule(id: string, enabled: boolean) {
    return request<KuduTestSchedule>(`/api/kudu/test-schedules/${encodeURIComponent(id)}/toggle`, {
      method: 'POST',
      body: JSON.stringify({ enabled }),
    });
  },
  kuduTestScheduleRuns(id: string, signal?: AbortSignal) {
    return request<KuduTestRunRecord[]>(`/api/kudu/test-schedules/${encodeURIComponent(id)}/runs`, { signal });
  },
  audit(limit = 100, signal?: AbortSignal) {
    return request<AuditLog[]>(`/api/audit${queryString({ limit })}`, { signal });
  },
  files(hostId: number, path: string, signal?: AbortSignal) {
    return request<FileListResult>(
      `/api/hosts/${hostId}/files${queryString({ path })}`,
      { signal },
    );
  },
  mkdir(hostId: number, path: string) {
    return request<void>(`/api/hosts/${hostId}/files/mkdir`, {
      method: 'POST',
      body: JSON.stringify({ path }),
    });
  },
  renameFile(hostId: number, source: string, destination: string) {
    return request<void>(`/api/hosts/${hostId}/files/rename`, {
      method: 'POST',
      body: JSON.stringify({ source, destination }),
    });
  },
  deleteFile(hostId: number, path: string) {
    return request<void>(`/api/hosts/${hostId}/files${queryString({ path })}`, {
      method: 'DELETE',
    });
  },
  fileContent(hostId: number, path: string, signal?: AbortSignal) {
    return request<FileContentResult>(
      `/api/hosts/${hostId}/files/content${queryString({ path })}`,
      { signal },
    );
  },
  saveFileContent(hostId: number, path: string, content: string, expectedHash: string) {
    return request<void>(`/api/hosts/${hostId}/files/content`, {
      method: 'PUT',
      body: JSON.stringify({
        path,
        content_base64: encodeBase64(content),
        expected_hash: expectedHash,
      }),
    });
  },
  uploadFile(hostId: number, path: string, file: File) {
    const form = new FormData();
    form.append('path', path);
    form.append('file', file);
    return request<void>(`/api/hosts/${hostId}/files/upload`, {
      method: 'POST',
      body: form,
    });
  },
  async downloadFile(hostId: number, path: string): Promise<void> {
    let response: Response;
    try {
      response = await fetch(
        `${API_BASE}/api/hosts/${hostId}/files/download${queryString({ path })}`,
        { credentials: 'include' },
      );
    } catch {
      throw new ApiError('下载失败，请检查网络或主机状态。', 0);
    }
    if (response.status === 401) window.dispatchEvent(new Event(UNAUTHORIZED_EVENT));
    if (!response.ok) {
      const text = await response.text();
      let payload: unknown = text;
      try {
        payload = JSON.parse(text);
      } catch {
        // Keep the plain-text error.
      }
      throw new ApiError(errorMessage(payload, '文件下载失败。'), response.status, payload);
    }

    const blob = await response.blob();
    const url = URL.createObjectURL(blob);
    const link = document.createElement('a');
    link.href = url;
    link.download =
      contentDispositionFilename(response.headers.get('Content-Disposition')) ??
      path.split('/').filter(Boolean).pop() ??
      'download';
    document.body.appendChild(link);
    link.click();
    link.remove();
    window.setTimeout(() => URL.revokeObjectURL(url), 1000);
  },
};

export interface JobRunOptions {
  signal?: AbortSignal;
  onUpdate?: (job: Job) => void;
  pollIntervalMs?: number;
  timeoutMs?: number;
  idempotencyKey?: string;
}

export function apiErrorCode(reason: unknown): string | undefined {
  if (!(reason instanceof ApiError) || !reason.payload || typeof reason.payload !== 'object') return undefined;
  const payload = reason.payload as Record<string, unknown>;
  if (typeof payload.code === 'string') return payload.code;
  if (payload.job && typeof payload.job === 'object') {
    const code = apiErrorCode(new ApiError(reason.message, reason.status, payload.job));
    if (code) return code;
  }
  if (payload.result && typeof payload.result === 'object') {
    const result = payload.result as Record<string, unknown>;
    if (typeof result.code === 'string') return result.code;
    if (result.error && typeof result.error === 'object') {
      const code = (result.error as Record<string, unknown>).code;
      if (typeof code === 'string') return code;
    }
  }
  return undefined;
}

function terminalJobStatus(status: string): 'success' | 'failed' | 'cancelled' | undefined {
  switch (status.toLowerCase()) {
    case 'success':
    case 'succeeded':
    case 'completed':
      return 'success';
    case 'failed':
    case 'error':
    case 'timeout':
      return 'failed';
    case 'canceled':
    case 'cancelled':
      return 'cancelled';
    default:
      return undefined;
  }
}

function waitForNextPoll(milliseconds: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(new DOMException('任务已取消', 'AbortError'));
      return;
    }
    const timer = window.setTimeout(() => {
      signal?.removeEventListener('abort', abort);
      resolve();
    }, milliseconds);
    const abort = () => {
      window.clearTimeout(timer);
      reject(new DOMException('任务已取消', 'AbortError'));
    };
    signal?.addEventListener('abort', abort, { once: true });
  });
}

export async function waitForJob<T = unknown>(initial: Job, options: JobRunOptions = {}): Promise<T> {
  const { signal, onUpdate, pollIntervalMs = 1000, timeoutMs = 10 * 60 * 1000 } = options;
  const deadline = Date.now() + timeoutMs;
  let current = initial;
  onUpdate?.(current);

  while (!terminalJobStatus(current.status)) {
    if (signal?.aborted) throw new DOMException('任务已取消', 'AbortError');
    if (Date.now() >= deadline) {
      throw new ApiError(`任务 ${current.id} 等待超时，请前往任务记录检查`, 0, current);
    }
    await waitForNextPoll(pollIntervalMs, signal);
    current = await api.job(current.id, signal);
    onUpdate?.(current);
  }

  const terminal = terminalJobStatus(current.status);
  if (terminal === 'failed') {
    throw new ApiError(current.error || `任务 ${current.id} 执行失败`, 500, current);
  }
  if (terminal === 'cancelled') {
    throw new ApiError(`任务 ${current.id} 已取消`, 0, current);
  }
  return current.result as T;
}

export async function runJob<T = unknown>(
  workerId: number,
  input: JobInput,
  options: JobRunOptions = {},
): Promise<T> {
  const request = options.idempotencyKey
    ? { ...input, idempotency_key: options.idempotencyKey }
    : input;
  const job = await api.createJob(workerId, request, options.signal);
  return waitForJob<T>(job, options);
}

export function encodeBase64(value: string): string {
  const bytes = new TextEncoder().encode(value);
  let binary = '';
  for (let index = 0; index < bytes.length; index += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(index, index + 0x8000));
  }
  return btoa(binary);
}

export function decodeBase64(value: string): string {
  const binary = atob(value);
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index);
  return new TextDecoder('utf-8', { fatal: true }).decode(bytes);
}

export { UNAUTHORIZED_EVENT };
