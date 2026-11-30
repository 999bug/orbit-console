import type { TaskStep } from '@/types';

export const DEFAULT_STEPS: TaskStep[] = [
  { type: 'create_dir', path: 'daily' },
  {
    type: 'overwrite_file',
    path: 'daily/report.txt',
    content: '生成时间：{{timestamp}}\n',
  },
  { type: 'append_file', path: 'daily/report.txt', content: '任务执行成功\n' },
];

export const DEFAULT_STEPS_JSON = JSON.stringify(DEFAULT_STEPS, null, 2);

export type SimpleTaskAction = 'create_dir' | 'create_file' | 'append_file';

export const SIMPLE_TASK_ACTIONS: Array<{ value: SimpleTaskAction; label: string }> = [
  { value: 'create_dir', label: '新建文件夹' },
  { value: 'create_file', label: '新建或覆盖文件' },
  { value: 'append_file', label: '向文件追加内容' },
];

export function buildSimpleTaskStep(action: SimpleTaskAction, path: string, content = ''): TaskStep {
  const value = path.trim();
  if (!value) throw new Error('请输入文件或目录路径。');
  if (/^[\\/]/.test(value) || /^[A-Za-z]:/.test(value)) {
    throw new Error('请填写相对于文件根目录的路径，不要使用绝对路径。');
  }
  if (/[\u0000-\u001f]/.test(value)) throw new Error('路径中不能包含控制字符。');
  const segments = value.split(/[\\/]/);
  if (segments.includes('..')) throw new Error('路径中不能包含 ..。');
  const normalized = segments.filter((segment) => segment && segment !== '.').join('/');
  if (!normalized) throw new Error('请输入有效的文件或目录路径。');
  return action === 'create_dir'
    ? { type: action, path: normalized }
    : { type: action, path: normalized, content };
}

export function simpleTaskName(action: SimpleTaskAction, path: string): string {
  const label = SIMPLE_TASK_ACTIONS.find((item) => item.value === action)?.label ?? '文件任务';
  return `${label}：${path.trim()}`.slice(0, 100);
}

export const GENERATOR_DEFAULTS = {
  path: 'test-data',
  levels: 2,
  dirsPerLevel: 10,
  filesPerDir: 5,
  dirName: 'dir-L{level}-{index}',
  fileName: 'file-{index}.bin',
  minSize: '1KB',
  maxSize: '10KB',
};

export interface GeneratorInput {
  path: string;
  levels: number;
  dirsPerLevel: number;
  filesPerDir: number;
  dirName: string;
  fileName: string;
  minSize: string;
  maxSize: string;
}

export interface GeneratorEstimate {
  dirs: number;
  files: number;
  minBytes: number;
  maxBytes: number;
}

export function parseSizeBytes(value: string): number | null {
  const text = value.trim();
  if (!text) return 0;
  const match = /^(\d+(?:\.\d+)?)\s*(B|KB|MB|GB|TB)?$/i.exec(text);
  if (!match) return null;
  const units: Record<string, number> = { '': 1, B: 1, KB: 1024, MB: 1024 ** 2, GB: 1024 ** 3, TB: 1024 ** 4 };
  const bytes = Number(match[1]) * units[(match[2] ?? '').toUpperCase()];
  return Number.isSafeInteger(bytes) ? bytes : null;
}

export function estimateGenerateTree(input: GeneratorInput): GeneratorEstimate {
  const levels = Math.max(1, Math.floor(input.levels) || 1);
  const dirsPerLevel = Math.max(0, Math.floor(input.dirsPerLevel) || 0);
  const filesPerDir = Math.max(0, Math.floor(input.filesPerDir) || 0);
  let dirs = 0;
  if (dirsPerLevel > 0) {
    let power = 1;
    for (let level = 1; level <= levels; level += 1) {
      power *= dirsPerLevel;
      dirs += power;
      if (!Number.isSafeInteger(dirs)) return { dirs: Number.MAX_SAFE_INTEGER, files: Number.MAX_SAFE_INTEGER, minBytes: 0, maxBytes: Number.MAX_SAFE_INTEGER };
    }
  }
  const files = (dirs || 1) * filesPerDir;
  let minimum = parseSizeBytes(input.minSize);
  let maximum = parseSizeBytes(input.maxSize);
  if (!input.minSize.trim() && !input.maxSize.trim()) {
    minimum = 1024;
    maximum = 1024;
  } else if (!input.maxSize.trim()) {
    maximum = minimum;
  } else if (!input.minSize.trim()) {
    minimum = 0;
  }
  if (minimum === null || maximum === null || maximum < minimum) {
    return { dirs, files, minBytes: 0, maxBytes: 0 };
  }
  return { dirs, files, minBytes: files * minimum, maxBytes: files * maximum };
}

export function buildGenerateTreeStep(input: GeneratorInput): TaskStep {
  const value = input.path.trim().replace(/^[\\/]+/, '').replace(/[\\/]+$/, '');
  if (!value) throw new Error('请输入用于存放测试数据的目录。');
  if (/^[A-Za-z]:/.test(value) || value.includes('..')) throw new Error('目录必须是相对于根目录的相对路径，且不能包含 ..。');
  const levels = Math.floor(input.levels) || 0;
  const dirsPerLevel = Math.floor(input.dirsPerLevel) || 0;
  const filesPerDir = Math.floor(input.filesPerDir) || 0;
  if (levels < 1 || levels > 10) throw new Error('递归层级需要在 1 到 10 之间。');
  if (dirsPerLevel < 0 || dirsPerLevel > 1000) throw new Error('每层目录数需要在 0 到 1000 之间。');
  if (filesPerDir < 0 || filesPerDir > 1000) throw new Error('每个目录的文件数需要在 0 到 1000 之间。');
  if (dirsPerLevel === 0 && filesPerDir === 0) throw new Error('每层目录数和每个目录文件数不能同时为 0。');
  const dirName = input.dirName.trim() || GENERATOR_DEFAULTS.dirName;
  const fileName = input.fileName.trim() || GENERATOR_DEFAULTS.fileName;
  for (const [label, name] of [['目录名模板', dirName], ['文件名模板', fileName]] as const) {
    if (/[\\/]/.test(name) || /[\u0000-\u001f]/.test(name)) throw new Error(`${label}不能包含路径分隔符。`);
    if (name.replace(/\{(level|index)\}/g, 'x').trim() === '') throw new Error(`${label}无效。`);
  }
  const minimum = parseSizeBytes(input.minSize);
  const maximum = parseSizeBytes(input.maxSize);
  if (minimum === null || maximum === null) throw new Error('文件大小格式无效，例如 1KB、10MB。');
  if (input.maxSize.trim() && maximum < minimum) throw new Error('最大文件不能小于最小文件。');
  return {
    type: 'generate_tree',
    path: value,
    levels: dirsPerLevel > 0 ? levels : 1,
    dirs_per_level: dirsPerLevel,
    files_per_dir: filesPerDir,
    dir_name: dirName,
    file_name: fileName,
    min_size: input.minSize.trim() || undefined,
    max_size: input.maxSize.trim() || undefined,
  };
}

export function generatorTaskName(input: GeneratorInput): string {
  const estimate = estimateGenerateTree(input);
  return `生成测试数据：${input.path.trim()}（${estimate.dirs} 目录 / ${estimate.files} 文件）`.slice(0, 100);
}

export const STEP_FIELDS: Array<{ field: keyof TaskStep; description: string }> = [
  { field: 'type', description: '步骤类型：generate_tree、create_file、append_file、overwrite_file、create_dir、rename_file、delete_files。' },
  { field: 'path', description: '相对任务根目录的路径；支持 {{timestamp}}、{{random}}、{{hostname}} 模板。' },
  { field: 'destination', description: 'rename_file 的目标路径。' },
  { field: 'prefix', description: 'create_file 自动生成文件名时使用的前缀。' },
  { field: 'suffix', description: 'create_file 自动生成文件名时使用的扩展名，例如 .txt。' },
  { field: 'pattern', description: 'delete_files 匹配的文件名模式，默认 *。' },
  { field: 'count', description: 'create_file 生成文件的数量，默认 1。' },
  { field: 'min_size', description: '内容大小下限，例如 1KB；text 内容本身必须落在配置范围内。' },
  { field: 'max_size', description: '内容大小上限，例如 10MB；random 编码会在范围内随机选择。' },
  { field: 'content', description: 'create_file / append_file / overwrite_file 使用的内容模板。' },
  { field: 'encoding', description: 'text（默认）或 random；random 生成指定大小的随机字节。' },
  { field: 'repeat', description: '内容重复次数，默认 1。' },
  { field: 'older_than', description: 'delete_files 仅删除早于指定时长的文件，例如 24h。' },
  { field: 'levels', description: 'generate_tree 递归层级数（1-10）。' },
  { field: 'dirs_per_level', description: 'generate_tree 每层每个目录下创建的子目录数（0-1000）。' },
  { field: 'files_per_dir', description: 'generate_tree 每个生成的目录内创建的文件数（0-1000）。' },
  { field: 'dir_name', description: 'generate_tree 目录名模板，可用 {level} 与 {index}，默认 dir-L{level}-{index}。' },
  { field: 'file_name', description: 'generate_tree 文件名模板，可用 {level} 与 {index}，默认 file-{index}.bin。' },
];

export function parseSteps(value: string): TaskStep[] {
  let parsed: unknown;
  try {
    parsed = JSON.parse(value);
  } catch (error) {
    throw new Error(`步骤 JSON 格式错误：${error instanceof Error ? error.message : '请检查输入'}`);
  }
  if (!Array.isArray(parsed)) throw new Error('步骤必须是 JSON 数组。');
  if (parsed.length === 0) throw new Error('请至少添加一个步骤。');
  parsed.forEach((step, index) => {
    if (!step || typeof step !== 'object' || Array.isArray(step)) {
      throw new Error(`第 ${index + 1} 个步骤必须是对象。`);
    }
    const record = step as Record<string, unknown>;
    if (typeof record.type !== 'string' || !record.type.trim()) {
      throw new Error(`第 ${index + 1} 个步骤缺少有效的 type。`);
    }
  });
  return parsed as TaskStep[];
}
