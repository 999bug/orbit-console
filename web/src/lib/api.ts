import type {
  AuditLog,
  ChangeTask,
  DashboardStats,
  FileContentResult,
  FileListResult,
  Host,
  HostInput,
  InstallCommand,
  ProvisionInput,
  QuickAddHostInput,
  QuickAddHostResult,
  SSHCredential,
  SSHCredentialInput,
  SSHConnection,
  SSHTestResult,
  TaskInput,
  TaskRun,
  User,
} from '@/types';

const API_BASE = (import.meta.env.VITE_API_BASE_URL ?? '').replace(/\/$/, '');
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

function unwrapData<T>(payload: T): T {
  if (payload && typeof payload === 'object' && !Array.isArray(payload)) {
    const record = payload as Record<string, unknown>;
    if (Object.prototype.hasOwnProperty.call(record, 'data')) return record.data as T;
  }
  return payload;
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

  return unwrapData(payload as T);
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
  provision(id: number, input: ProvisionInput) {
    return request<unknown>(`/api/hosts/${id}/provision`, {
      method: 'POST',
      body: JSON.stringify(input),
    });
  },
  installCommand(id: number) {
    return request<InstallCommand>(`/api/hosts/${id}/install-command`);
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
