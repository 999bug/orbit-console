import type { ChangeTask, Host, TaskRun, User } from '@/types';

export function formatDateTime(value?: string | null): string {
  if (!value || value.startsWith('0001-')) return '—';
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return '—';
  return new Intl.DateTimeFormat('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  }).format(date);
}

export function formatBytes(value: number): string {
  if (!Number.isFinite(value) || value <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  const index = Math.min(Math.floor(Math.log(value) / Math.log(1024)), units.length - 1);
  const amount = value / 1024 ** index;
  return `${amount >= 100 || index === 0 ? amount.toFixed(0) : amount.toFixed(1)} ${units[index]}`;
}

export function formatDuration(start: string, finish?: string): string {
  if (!start || start.startsWith('0001-')) return '—';
  const started = new Date(start).getTime();
  const ended = finish ? new Date(finish).getTime() : Date.now();
  if (!Number.isFinite(started) || !Number.isFinite(ended) || ended < started) return '—';
  const seconds = Math.floor((ended - started) / 1000);
  if (seconds < 60) return `${seconds} 秒`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes} 分 ${seconds % 60} 秒`;
  const hours = Math.floor(minutes / 60);
  return `${hours} 时 ${minutes % 60} 分`;
}

export function statusLabel(status: string): string {
  const labels: Record<string, string> = {
    online: '在线',
    offline: '离线',
    pending: '等待中',
    queued: '排队中',
    running: '运行中',
    success: '成功',
    succeeded: '成功',
    completed: '已完成',
    failed: '失败',
    error: '错误',
    timeout: '已超时',
    cancelled: '已取消',
    canceled: '已取消',
  };
  return labels[status] ?? status;
}

export function statusColor(status: string): string {
  if (['online', 'success', 'succeeded', 'completed'].includes(status)) return 'success';
  if (['failed', 'error', 'timeout'].includes(status)) return 'error';
  if (['running', 'queued', 'pending'].includes(status)) return 'processing';
  return 'default';
}

export function triggerLabel(trigger: string): string {
  const labels: Record<string, string> = {
    manual: '手动',
    cron: '定时',
    schedule: '定时',
    scheduled: '定时',
    api: 'API',
  };
  return labels[trigger] ?? trigger;
}

export function joinPath(base: string, name: string): string {
  if (!name) return base || '/';
  return `${base === '/' ? '' : base.replace(/\/$/, '')}/${name.replace(/^\/+/, '')}`;
}

export function parentPath(path: string): string {
  if (!path || path === '/') return '/';
  const normalized = path.replace(/\/+$/, '');
  const index = normalized.lastIndexOf('/');
  return index <= 0 ? '/' : normalized.slice(0, index);
}

export function actionLabel(action: string): string {
  const labels: Record<string, string> = {
    'host.create': '创建主机',
    'host.delete': '删除主机',
    'host.provision': '安装 Agent',
    'task.create': '创建任务',
    'task.update': '更新任务',
    'task.delete': '删除任务',
    'task.run': '执行任务',
    'file.mkdir': '新建目录',
    'file.rename': '重命名',
    'file.delete': '删除文件',
    'file.write': '保存文件',
    'file.update': '保存文件',
    'file.upload': '上传文件',
    'auth.login': '登录',
    'auth.logout': '退出登录',
  };
  return labels[action] ?? action;
}

export function taskPayload(task: ChangeTask, changes: Partial<ChangeTask>): ChangeTask {
  return { ...task, ...changes };
}

export function displayHost(hosts: Host[], id: number): string {
  return hosts.find((host) => host.id === id)?.name ?? `主机 #${id}`;
}

export function userInitial(user: User | null): string {
  return (user?.username || 'U').slice(0, 1).toUpperCase();
}

export function runStats(run: TaskRun): string {
  const stats = run.stats ?? {
    files_created: 0,
    files_modified: 0,
    files_deleted: 0,
    bytes_written: 0,
  };
  return `+${stats.files_created} / ~${stats.files_modified} / -${stats.files_deleted}`;
}

export function formatCount(value?: number | null): string {
  return value === null || value === undefined ? '—' : value.toLocaleString('zh-CN');
}

function dateInputParts(value: Date): string {
  const pad = (part: number) => String(part).padStart(2, '0');
  return `${value.getFullYear()}-${pad(value.getMonth() + 1)}-${pad(value.getDate())}T${pad(value.getHours())}:${pad(value.getMinutes())}:${pad(value.getSeconds())}`;
}

export function microsToLocalInput(value: unknown): string {
  if (value === null || value === undefined || value === '') return '';
  const date = new Date(Number(value) / 1000);
  return Number.isNaN(date.getTime()) ? '' : dateInputParts(date);
}

export function localInputToMicros(value: string): number | null {
  if (!value) return null;
  const milliseconds = new Date(value).getTime();
  return Number.isNaN(milliseconds) ? null : milliseconds * 1000;
}

export function kuduCellDisplay(value: unknown, type?: string): { text: string; title: string; numeric: boolean } {
  if (value === null || value === undefined) return { text: 'NULL', title: 'NULL', numeric: false };
  if (type === 'UNIXTIME_MICROS') {
    const date = new Date(Number(value) / 1000);
    const text = Number.isNaN(date.getTime()) ? String(value) : formatDateTime(date.toISOString());
    return { text, title: String(value), numeric: true };
  }
  if (typeof value === 'object') {
    const text = JSON.stringify(value);
    return { text, title: text, numeric: false };
  }
  const text = type === 'BOOL' ? (value ? 'true' : 'false') : String(value);
  return {
    text,
    title: text,
    numeric: ['INT8', 'INT16', 'INT32', 'INT64', 'FLOAT', 'DOUBLE', 'DECIMAL'].includes(type ?? ''),
  };
}
