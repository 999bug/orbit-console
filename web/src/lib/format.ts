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
    dispatched: '执行中',
    running: '运行中',
    success: '成功',
    succeeded: '成功',
    completed: '已完成',
    failed: '失败',
    error: '错误',
    timeout: '已超时',
    cancelled: '已取消',
    canceled: '已取消',
    skipped: '已跳过',
    consistent: '一致',
    schema_diff: '结构不一致',
    data_diff: '数据不一致',
    missing_in_right: '目标缺表',
    missing_in_left: '源缺表',
  };
  return labels[status.toLowerCase()] ?? status;
}

export function statusColor(status: string): string {
  const value = status.toLowerCase();
  if (['online', 'success', 'succeeded', 'completed', 'consistent'].includes(value)) return 'success';
  if (['failed', 'error', 'timeout', 'schema_diff', 'data_diff', 'missing_in_right', 'missing_in_left'].includes(value)) return 'error';
  if (['running', 'queued', 'pending', 'dispatched', 'skipped'].includes(value)) return 'processing';
  return 'default';
}

export function triggerLabel(trigger: string): string {
  const labels: Record<string, string> = {
    manual: '手动',
    once: '一次性',
    cron: '定时',
    schedule: '定时',
    scheduled: '定时',
    api: 'API',
  };
  return labels[trigger] ?? trigger;
}

export function runErrorHint(error?: string): string | undefined {
  if (!error) return undefined;
  if (error.includes('unsupported task step')) {
    return '目标主机的 Agent 版本较旧，不支持该任务步骤。请在主机管理中对这台主机点击“升级”（或“注册 / 安装”重新生成安装命令）升级 Agent，升级完成后点击“立即执行”重跑。';
  }
  if (error.includes('one-time task must run immediately')) {
    return '一次性任务需要目标主机在线，请先上线 Agent 或改为周期性任务。';
  }
  return undefined;
}

export function isWindowsPath(path: string): boolean {
  return /^[A-Za-z]:[\\/]/.test(path) || path.startsWith('\\\\');
}

export function joinPath(base: string, name: string): string {
  const separator = isWindowsPath(base) ? '\\' : '/';
  const trimmedName = name.replace(/^[\\/]+/, '').replace(/[\\/]+/g, separator);
  if (!trimmedName) return base || separator;
  if (!base) return trimmedName;
  if (separator === '/') {
    return `${base === '/' ? '' : base.replace(/\/+$/, '')}/${trimmedName}`;
  }
  const trimmedBase = base.replace(/\\+$/, '');
  return `${trimmedBase}\\${trimmedName}`;
}

export function parentPath(path: string): string {
  if (!path) return '/';
  const separator = isWindowsPath(path) ? '\\' : '/';
  const normalized = path.replace(/[\\/]+$/, '');
  if (separator === '/') {
    const index = normalized.lastIndexOf('/');
    return index <= 0 ? '/' : normalized.slice(0, index);
  }
  if (/^[A-Za-z]:$/.test(normalized)) return `${normalized}\\`;
  const index = normalized.lastIndexOf('\\');
  if (index <= 0) return '\\';
  if (/^[A-Za-z]:$/.test(normalized.slice(0, index))) return normalized.slice(0, index + 1);
  return normalized.slice(0, index);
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

export function formatEpochMs(value?: number | string | null): string {
  if (value === null || value === undefined || value === '') return '—';
  const date = new Date(typeof value === 'number' ? value : Number(value));
  return Number.isNaN(date.getTime()) ? '—' : formatDateTime(date.toISOString());
}

export function formatElapsedMs(value?: number | null): string {
  if (value === null || value === undefined || !Number.isFinite(value)) return '—';
  if (value < 1000) return `${Math.max(0, Math.round(value))} ms`;
  if (value < 60_000) return `${(value / 1000).toFixed(value < 10_000 ? 1 : 0)} 秒`;
  return formatDuration(new Date(0).toISOString(), new Date(value).toISOString());
}

function dateInputParts(value: Date): string {
  const pad = (part: number) => String(part).padStart(2, '0');
  return `${value.getFullYear()}-${pad(value.getMonth() + 1)}-${pad(value.getDate())}T${pad(value.getHours())}:${pad(value.getMinutes())}:${pad(value.getSeconds())}`;
}

function parseMicros(value: unknown): bigint | undefined {
  if (typeof value === 'bigint') return value;
  if (typeof value === 'number') {
    return Number.isFinite(value) && Number.isInteger(value) ? BigInt(value) : undefined;
  }
  if (typeof value === 'string' && /^-?\d+$/.test(value.trim())) return BigInt(value.trim());
  return undefined;
}

function splitMicros(value: unknown): { milliseconds: number; fraction: bigint } | undefined {
  const micros = parseMicros(value);
  if (micros === undefined) return undefined;
  let seconds = micros / 1_000_000n;
  let fraction = micros % 1_000_000n;
  if (fraction < 0n) {
    seconds -= 1n;
    fraction += 1_000_000n;
  }
  return { milliseconds: Number(seconds * 1000n), fraction };
}

export function formatMicros(value: unknown): string {
  if (value === null || value === undefined || value === '') return '—';
  const parts = splitMicros(value);
  if (!parts) return String(value);
  const date = new Date(parts.milliseconds);
  if (Number.isNaN(date.getTime())) return String(value);
  return `${dateInputParts(date).replace('T', ' ')}.${parts.fraction.toString().padStart(6, '0')}`;
}

export function microsToLocalInput(value: unknown): string {
  if (value === null || value === undefined || value === '') return '';
  const parts = splitMicros(value);
  if (!parts) return '';
  const date = new Date(parts.milliseconds);
  return Number.isNaN(date.getTime())
    ? ''
    : `${dateInputParts(date)}.${parts.fraction.toString().padStart(6, '0')}`;
}

/** Returns a canonical integer string so values above Number.MAX_SAFE_INTEGER stay exact. */
export function localInputToMicros(value: string): string | null {
  const text = value.trim();
  if (!text) return null;
  if (/^-?\d+$/.test(text)) return BigInt(text).toString();
  const match = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}):(\d{2}):(\d{2})(?:\.(\d{1,6}))?$/.exec(text);
  if (!match) return null;
  const milliseconds = new Date(`${match[1]}T${match[2]}:${match[3]}:${match[4]}`).getTime();
  if (Number.isNaN(milliseconds)) return null;
  const fraction = BigInt((match[5] ?? '').padEnd(6, '0'));
  return (BigInt(milliseconds) * 1000n + fraction).toString();
}

export function kuduCellDisplay(value: unknown, type?: string): { text: string; title: string; numeric: boolean } {
  if (value === null || value === undefined) return { text: 'NULL', title: 'NULL', numeric: false };
  if (type === 'UNIXTIME_MICROS') {
    const text = formatMicros(value);
    return { text, title: `${text} · ${String(value)}`, numeric: true };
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
