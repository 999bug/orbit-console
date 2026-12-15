import {
  ArrowUpOutlined,
  DeleteOutlined,
  EditOutlined,
  FileAddOutlined,
  FileTextOutlined,
  FolderAddOutlined,
  FolderOutlined,
  ReloadOutlined,
  SearchOutlined,
} from '@ant-design/icons';
import { Alert, App, Button, Card, Input, Modal, Space, Table, Tag, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useState } from 'react';
import { PageState } from '@/components/PageState';
import { DataSourceSectionNav } from '@/components/workbench/DataSourceSectionNav';
import { DataSourceTargetBar } from '@/components/workbench/DataSourceTargetBar';
import { useDataSourceTargets } from '@/components/workbench/useDataSourceTargets';
import { hdfsPath } from '@/lib/hdfs';
import { formatBytes, formatDateTime } from '@/lib/format';
import type { HdfsList, HdfsRead, HdfsStat } from '@/types';

function bytesToBase64(bytes: Uint8Array): string {
  let binary = '';
  bytes.forEach((byte) => { binary += String.fromCharCode(byte); });
  return btoa(binary);
}

function textToBase64(text: string): string {
  return bytesToBase64(new TextEncoder().encode(text));
}

function base64ToText(value: string): string {
  const binary = atob(value);
  const bytes = new Uint8Array(binary.length);
  for (let index = 0; index < binary.length; index += 1) bytes[index] = binary.charCodeAt(index);
  return new TextDecoder('utf-8', { fatal: false }).decode(bytes);
}

function parentPath(path: string): string {
  const trimmed = path.replace(/\/+$/, '');
  const index = trimmed.lastIndexOf('/');
  if (index <= 0) return '/';
  return trimmed.slice(0, index);
}

function childPath(directory: string, name: string): string {
  return directory === '/' ? `/${name}` : `${directory.replace(/\/+$/, '')}/${name}`;
}

export function HdfsPage() {
  const targets = useDataSourceTargets('hdfs');
  const { message } = App.useApp();
  const [path, setPath] = useState('/');
  const [pathInput, setPathInput] = useState('/');
  const [list, setList] = useState<HdfsList>();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string>();
  const [mkdirPath, setMkdirPath] = useState<string>();
  const [createPath, setCreatePath] = useState<string>();
  const [createContent, setCreateContent] = useState('');
  const [editor, setEditor] = useState<{ path: string; content: string }>();
  const [appendTarget, setAppendTarget] = useState<string>();
  const [appendContent, setAppendContent] = useState('');
  const [renameTarget, setRenameTarget] = useState<string>();
  const [renameDestination, setRenameDestination] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<HdfsStat>();
  const [deleteRecursive, setDeleteRecursive] = useState(false);
  const [deleteConfirm, setDeleteConfirm] = useState('');

  const loadList = useCallback(async (targetPath = path) => {
    if (!targets.canOperate || targets.clusterId === undefined) return;
    const requestPath = hdfsPath(targetPath);
    setLoading(true);
    setError(undefined);
    try {
      const result = await targets.run<HdfsList>(targets.clusterId, '浏览 HDFS 目录', 'hdfs.fs.list', { path: requestPath });
      const normalized: HdfsList = {
        ...result,
        path: hdfsPath(result.path || requestPath),
        entries: (result.entries ?? []).map((entry) => ({ ...entry, path: hdfsPath(entry.path) })),
      };
      setList(normalized);
      setPath(normalized.path);
      setPathInput(normalized.path);
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : 'HDFS 目录加载失败');
      setList(undefined);
    } finally {
      setLoading(false);
    }
  }, [path, targets]);

  const allowedPaths = (targets.selectedCluster?.config?.allowed_paths as string[] | undefined) ?? [];

  useEffect(() => {
    if (!targets.canOperate) return;
    let next = path;
    if (allowedPaths.length > 0 && !allowedPaths.some((root) => {
      const trimmed = root.replace(/\/+$/, '');
      return path === trimmed || path.startsWith(`${trimmed}/`);
    })) {
      next = allowedPaths[0];
      setPath(next);
      setPathInput(next);
    }
    void loadList(next);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [targets.canOperate, targets.clusterId, targets.workerId]);

  const atProtectedRoot = path === '/' || allowedPaths.some((root) => root.replace(/\/+$/, '') === path);

  const openPath = (next: string) => {
    const normalized = hdfsPath(next);
    setPath(normalized);
    setPathInput(normalized);
    void loadList(normalized);
  };

  const runSimple = async (label: string, operation: string, payload: unknown, success: string) => {
    if (!targets.canOperate || targets.clusterId === undefined) return;
    try {
      await targets.run(targets.clusterId, label, operation, payload);
      message.success(success);
      await loadList(path);
    } catch (reason) {
      message.error(reason instanceof Error ? reason.message : `${label}失败`);
      throw reason;
    }
  };

  const openEditor = async (entry: HdfsStat) => {
    if (!targets.canOperate || targets.clusterId === undefined) return;
    try {
      const targetPath = hdfsPath(entry.path);
      const result = await targets.run<HdfsRead>(targets.clusterId, '读取 HDFS 文件', 'hdfs.fs.read', { path: targetPath });
      setEditor({ path: targetPath, content: base64ToText(result.content_base64) });
    } catch (reason) {
      message.error(reason instanceof Error ? reason.message : '文件读取失败');
    }
  };

  const submitCreate = async () => {
    if (!createPath?.trim()) return;
    const target = createPath.trim();
    try {
      await runSimple('新建文件', 'hdfs.fs.write', {
        path: target,
        content_base64: textToBase64(createContent),
        overwrite: false,
        confirm: target,
      }, 'HDFS 文件已创建');
      setCreatePath(undefined);
      setCreateContent('');
    } catch {
      // 错误已提示
    }
  };

  const submitEditor = async () => {
    if (!editor) return;
    try {
      await runSimple('写入 HDFS 文件', 'hdfs.fs.write', {
        path: editor.path,
        content_base64: textToBase64(editor.content),
        overwrite: true,
        confirm: editor.path,
      }, 'HDFS 文件已保存');
      setEditor(undefined);
    } catch {
      // 错误已提示
    }
  };

  const submitAppend = async () => {
    if (!appendTarget) return;
    try {
      await runSimple('追加 HDFS 文件', 'hdfs.fs.write', {
        path: appendTarget,
        content_base64: textToBase64(appendContent),
        append: true,
        confirm: appendTarget,
      }, '内容已追加');
      setAppendTarget(undefined);
      setAppendContent('');
    } catch {
      // 错误已提示
    }
  };

  const submitRename = async () => {
    if (!renameTarget || !renameDestination.trim()) return;
    try {
      await runSimple('重命名 HDFS 路径', 'hdfs.fs.rename', {
        path: renameTarget,
        destination: renameDestination.trim(),
        confirm: renameTarget,
      }, 'HDFS 路径已重命名');
      setRenameTarget(undefined);
      setRenameDestination('');
    } catch {
      // 错误已提示
    }
  };

  const submitDelete = async () => {
    if (!deleteTarget) return;
    if (deleteConfirm !== deleteTarget.path) {
      message.warning('确认内容必须与目标路径一致');
      return;
    }
    try {
      await runSimple('删除 HDFS 路径', 'hdfs.fs.delete', {
        path: deleteTarget.path,
        recursive: deleteRecursive,
        confirm: deleteTarget.path,
      }, 'HDFS 路径已删除');
      setDeleteTarget(undefined);
      setDeleteConfirm('');
    } catch {
      // 错误已提示
    }
  };

  const columns: ColumnsType<HdfsStat> = [
    {
      title: '名称',
      key: 'name',
      render: (_, entry) => (
        <button type="button" className="link-button" onClick={() => (entry.is_dir ? openPath(entry.path) : void openEditor(entry))}>
          {entry.is_dir ? <FolderOutlined /> : <FileTextOutlined />} {entry.name}
        </button>
      ),
    },
    { title: '类型', key: 'type', width: 90, render: (_, entry) => entry.is_dir ? <Tag color="blue">目录</Tag> : <Tag>文件</Tag> },
    { title: '大小', key: 'size', width: 120, align: 'right', render: (_, entry) => entry.is_dir ? '—' : formatBytes(entry.size) },
    { title: '权限', dataIndex: 'mode', width: 130, render: (value: string) => <span className="mono">{value || '—'}</span> },
    { title: '修改时间', dataIndex: 'modified', width: 190, render: (value?: string) => <span className="mono tiny-text">{value ? formatDateTime(value) : '—'}</span> },
    {
      title: '操作',
      key: 'actions',
      width: 260,
      render: (_, entry) => (
        <Space size={0} wrap>
          {entry.is_dir ? (
            <>
              <Button type="link" size="small" onClick={() => openPath(entry.path)}>进入</Button>
              <Button type="link" size="small" onClick={() => { setMkdirPath(childPath(entry.path, '')); }}>子目录</Button>
            </>
          ) : (
            <>
              <Button type="link" size="small" icon={<EditOutlined />} onClick={() => void openEditor(entry)}>编辑</Button>
              <Button type="link" size="small" onClick={() => { setAppendTarget(entry.path); setAppendContent(''); }}>追加</Button>
            </>
          )}
          <Button type="link" size="small" onClick={() => { setRenameTarget(entry.path); setRenameDestination(entry.path); }}>重命名</Button>
          <Button type="link" size="small" danger icon={<DeleteOutlined />} onClick={() => {
            setDeleteTarget(entry);
            setDeleteRecursive(entry.is_dir);
            setDeleteConfirm('');
          }}>删除</Button>
        </Space>
      ),
    },
  ];

  return (
    <div>
      <div className="page-header">
        <div>
          <Typography.Title level={2} className="page-header__title">HDFS 文件</Typography.Title>
          <Typography.Text type="secondary">目录浏览、文件读写、重命名与删除，用于构造和变更备份测试数据</Typography.Text>
        </div>
        <Button icon={<ReloadOutlined />} loading={loading} disabled={!targets.canOperate || Boolean(targets.busyOperation)}
          onClick={() => void loadList(path)}>刷新</Button>
      </div>
      <DataSourceSectionNav type="hdfs" />
      <DataSourceTargetBar targets={targets} />
      {allowedPaths.length > 0 && (
        <Alert className="section-gap-small" type="info" showIcon
          message={`操作范围限制：仅允许访问 ${allowedPaths.join('、')} 下的路径`} />
      )}
      <Card className="content-card section-gap" variant="borderless">
        <div className="workbench-toolbar">
          <Space wrap>
            <Button icon={<ArrowUpOutlined />} disabled={atProtectedRoot || loading} onClick={() => openPath(parentPath(path))}>上级</Button>
            <Input
              value={pathInput}
              onChange={(event) => setPathInput(event.target.value)}
              onPressEnter={() => openPath(pathInput.trim() || '/')}
              placeholder="/backup-test"
              style={{ width: 360, maxWidth: '100%' }}
              spellCheck={false}
            />
            <Button icon={<SearchOutlined />} disabled={loading} onClick={() => openPath(pathInput.trim() || '/')}>转到</Button>
          </Space>
          <Space wrap>
            <Button icon={<FolderAddOutlined />} disabled={!targets.canOperate || Boolean(targets.busyOperation)}
              onClick={() => setMkdirPath(childPath(path, ''))}>新建目录</Button>
            <Button icon={<FileAddOutlined />} disabled={!targets.canOperate || Boolean(targets.busyOperation)}
              onClick={() => { setCreatePath(childPath(path, 'new-file.txt')); setCreateContent(''); }}>新建文件</Button>
          </Space>
        </div>
        <PageState
          loading={loading && !list}
          error={error}
          empty={!loading && !error && Boolean(list && list.entries.length === 0)}
          emptyDescription={`目录 ${path} 为空`}
          onRetry={() => void loadList(path)}
        >
          <Table<HdfsStat>
            rowKey="path"
            size="small"
            columns={columns}
            dataSource={list?.entries ?? []}
            loading={loading && Boolean(list)}
            pagination={false}
            scroll={{ x: 980 }}
            locale={{ emptyText: '暂无文件' }}
          />
          {list?.truncated && <Alert className="section-gap-small" type="warning" showIcon message="目录条目超过显示上限，仅展示前一部分" />}
        </PageState>
      </Card>

      <Modal title="新建目录" open={mkdirPath !== undefined} onCancel={() => setMkdirPath(undefined)} footer={null} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Typography.Text>目录完整路径</Typography.Text>
          <Input value={mkdirPath ?? ''} onChange={(event) => setMkdirPath(event.target.value)} placeholder="/backup-test/new-dir" />
          <div className="modal-actions">
            <Button onClick={() => setMkdirPath(undefined)}>取消</Button>
            <Button type="primary" onClick={() => {
              if (!mkdirPath?.trim()) return;
              const target = mkdirPath.trim();
              runSimple('新建 HDFS 目录', 'hdfs.fs.mkdir', { path: target }, 'HDFS 目录已创建')
                .then(() => setMkdirPath(undefined)).catch(() => undefined);
            }}>创建</Button>
          </div>
        </Space>
      </Modal>

      <Modal title="新建 HDFS 文件" open={createPath !== undefined} onCancel={() => setCreatePath(undefined)} footer={null} width={640} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Typography.Text>文件完整路径（覆盖已有文件会被拒绝）</Typography.Text>
          <Input value={createPath ?? ''} onChange={(event) => setCreatePath(event.target.value)} placeholder="/backup-test/new-file.txt" />
          <Typography.Text>文件内容（UTF-8 文本）</Typography.Text>
          <Input.TextArea rows={8} value={createContent} onChange={(event) => setCreateContent(event.target.value)} className="code-editor" placeholder="输入测试内容" />
          <div className="modal-actions">
            <Button onClick={() => setCreatePath(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitCreate()}>创建</Button>
          </div>
        </Space>
      </Modal>

      <Modal title={`编辑文件 · ${editor?.path ?? ''}`} open={Boolean(editor)} onCancel={() => setEditor(undefined)} footer={null} width={760} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Input.TextArea rows={14} value={editor?.content ?? ''} onChange={(event) => setEditor((current) => (current ? { ...current, content: event.target.value } : current))}
            className="code-editor" spellCheck={false} />
          <Alert type="info" showIcon message="保存将以 overwrite 方式写入整个文件内容" />
          <div className="modal-actions">
            <Button onClick={() => setEditor(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitEditor()}>保存</Button>
          </div>
        </Space>
      </Modal>

      <Modal title={`追加内容 · ${appendTarget ?? ''}`} open={Boolean(appendTarget)} onCancel={() => setAppendTarget(undefined)} footer={null} width={620} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Input.TextArea rows={8} value={appendContent} onChange={(event) => setAppendContent(event.target.value)} className="code-editor" placeholder="追加的文本内容" />
          <div className="modal-actions">
            <Button onClick={() => setAppendTarget(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitAppend()}>追加</Button>
          </div>
        </Space>
      </Modal>

      <Modal title="重命名 / 移动 HDFS 路径" open={Boolean(renameTarget)} onCancel={() => setRenameTarget(undefined)} footer={null} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Typography.Text>源路径：<span className="mono">{renameTarget}</span></Typography.Text>
          <Typography.Text>目标路径</Typography.Text>
          <Input value={renameDestination} onChange={(event) => setRenameDestination(event.target.value)} placeholder="/backup-test/new-name" />
          <div className="modal-actions">
            <Button onClick={() => setRenameTarget(undefined)}>取消</Button>
            <Button type="primary" onClick={() => void submitRename()}>确认重命名</Button>
          </div>
        </Space>
      </Modal>

      <Modal title="删除 HDFS 路径" open={Boolean(deleteTarget)} onCancel={() => setDeleteTarget(undefined)} footer={null} destroyOnHidden>
        <Space direction="vertical" className="full-width">
          <Alert type="warning" showIcon message={`将删除 ${deleteTarget?.is_dir ? '目录及其内容' : '文件'}`} description={deleteTarget?.path} />
          {deleteTarget?.is_dir && (
            <label>
              <input type="checkbox" checked={deleteRecursive} onChange={(event) => setDeleteRecursive(event.target.checked)} /> 递归删除目录内容
            </label>
          )}
          <Typography.Text>请输入目标路径以确认删除</Typography.Text>
          <Input value={deleteConfirm} onChange={(event) => setDeleteConfirm(event.target.value)} placeholder={deleteTarget?.path} />
          <div className="modal-actions">
            <Button onClick={() => setDeleteTarget(undefined)}>取消</Button>
            <Button type="primary" danger disabled={deleteConfirm !== deleteTarget?.path} onClick={() => void submitDelete()}>确认删除</Button>
          </div>
        </Space>
      </Modal>
    </div>
  );
}
