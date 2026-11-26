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

export const STEP_FIELDS: Array<{ field: keyof TaskStep; description: string }> = [
  { field: 'type', description: '步骤类型：create_file、append_file、overwrite_file、create_dir、rename_file、delete_files。' },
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
