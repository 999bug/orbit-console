import {
  CloudUploadOutlined,
  DownloadOutlined,
  FileOutlined,
  FolderAddOutlined,
  FolderOutlined,
  HomeOutlined,
  ReloadOutlined,
} from '@ant-design/icons';
import { Alert, App, Breadcrumb, Button, Input, Modal, Space, Table, Tooltip, Typography, Upload } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useMemo, useState } from 'react';
import { api } from '@/lib/api';
import { formatBytes, formatDateTime, isWindowsPath, joinPath } from '@/lib/format';
import type { FileEntry, FileListResult } from '@/types';
import { PageState } from './PageState';
import { FileEditorModal } from './FileEditorModal';

interface FileManagerProps {
  hostId: number;
  online?: boolean;
  allowedRoots?: string[];
}

export function FileManager({ hostId, online = false, allowedRoots = [] }: FileManagerProps) {
  const { message, modal } = App.useApp();
  const root = allowedRoots[0] ?? '/';
  const [path, setPath] = useState(root);
  const [result, setResult] = useState<FileListResult>();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string>();
  const [reloadKey, setReloadKey] = useState(0);
  const [uploading, setUploading] = useState(false);
  const [operation, setOperation] = useState<'mkdir' | 'rename'>();
  const [target, setTarget] = useState<FileEntry>();
  const [name, setName] = useState('');
  const [operationLoading, setOperationLoading] = useState(false);
  const [editingPath, setEditingPath] = useState<string>();

  const reload = useCallback(() => setReloadKey((value) => value + 1), []);

  useEffect(() => {
    setPath(root);
  }, [root]);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.files(hostId, path, controller.signal)
      .then((data) => {
        setResult(data);
        if (data.path && data.path !== path) setPath(data.path);
      })
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) {
          setError(reason instanceof Error ? reason.message : '目录加载失败');
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [hostId, path, reloadKey]);

  const entries = useMemo(
    () => [...(result?.entries ?? [])].sort((a, b) => Number(b.is_dir) - Number(a.is_dir) || a.name.localeCompare(b.name, 'zh-CN')),
    [result],
  );

  const openOperation = (kind: 'mkdir' | 'rename', entry?: FileEntry) => {
    setOperation(kind);
    setTarget(entry);
    setName(kind === 'rename' ? entry?.name ?? '' : '');
  };

  const performOperation = async () => {
    if (!operation || !name.trim()) return;
    setOperationLoading(true);
    try {
      if (operation === 'mkdir') {
        await api.mkdir(hostId, joinPath(path, name.trim()));
        message.success('目录已创建');
      } else if (target) {
        await api.renameFile(hostId, target.path, joinPath(path, name.trim()));
        message.success('重命名完成');
      }
      setOperation(undefined);
      setName('');
      reload();
    } catch (reason) {
      message.error(reason instanceof Error ? reason.message : '操作失败');
      throw reason;
    } finally {
      setOperationLoading(false);
    }
  };

  const submitOperation = async () => {
    if (!operation || !name.trim()) return;
    if (operation === 'rename' && target) {
      const destination = joinPath(path, name.trim());
      if (destination === target.path) {
        setOperation(undefined);
        return;
      }
      modal.confirm({
        title: '确认重命名',
        content: `将 ${target.path} 移动到 ${destination}。如果目标已存在，可能被覆盖。`,
        okText: '确认重命名',
        onOk: performOperation,
      });
      return;
    }
    await performOperation();
  };

  const remove = (entry: FileEntry) => {
    modal.confirm({
      title: entry.is_dir ? '确认删除目录' : '确认删除文件',
      content: `${entry.path}${entry.is_dir ? ' 及其全部内容' : ''} 将被永久删除，此操作无法撤销。`,
      okText: '永久删除',
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          await api.deleteFile(hostId, entry.path);
          message.success('删除完成');
          reload();
        } catch (reason) {
          message.error(reason instanceof Error ? reason.message : '删除失败');
          throw reason;
        }
      },
    });
  };

  const download = (entry: FileEntry) => {
    api.downloadFile(hostId, entry.path)
      .then(() => message.success('下载已开始'))
      .catch((reason: Error) => message.error(reason.message));
  };

  const separator = isWindowsPath(path) ? '\\' : '/';
  const rootPrefix = root.replace(/[\\/]+$/, '');
  const relativePath = path === root ? '' : path.startsWith(`${rootPrefix}${separator}`) ? path.slice(rootPrefix.length + 1) : path;
  const segments = relativePath.split(/[\\/]+/).filter(Boolean);
  const columns: ColumnsType<FileEntry> = [
    {
      title: '名称',
      dataIndex: 'name',
      width: '38%',
      render: (name: string, entry) => (
        <button
          type="button"
          className="file-name"
          onClick={() => entry.is_dir ? setPath(entry.path) : setEditingPath(entry.path)}
        >
          {entry.is_dir ? <FolderOutlined className="folder-icon" /> : <FileOutlined className="file-icon" />}
          <span>{name}</span>
        </button>
      ),
    },
    {
      title: '大小',
      dataIndex: 'size',
      width: 100,
      render: (size: number, entry) => entry.is_dir ? '—' : formatBytes(size),
    },
    { title: '权限', dataIndex: 'mode', width: 100, render: (mode: string) => <span className="mono">{mode || '—'}</span> },
    { title: '修改时间', dataIndex: 'modified', width: 190, render: (value: string) => <span className="mono">{formatDateTime(value)}</span> },
    {
      title: '操作',
      key: 'actions',
      width: 240,
      fixed: 'right',
      render: (_, entry) => (
        <Space size={0} wrap>
          <Button type="link" size="small" onClick={() => entry.is_dir ? setPath(entry.path) : setEditingPath(entry.path)}>
            {entry.is_dir ? '打开' : '编辑'}
          </Button>
          {!entry.is_dir && <Button type="link" size="small" icon={<DownloadOutlined />} onClick={() => download(entry)}>下载</Button>}
          <Button type="link" size="small" onClick={() => openOperation('rename', entry)}>重命名</Button>
          <Tooltip title={entry.is_dir ? '删除目录及内容' : '删除文件'}>
            <Button type="link" size="small" danger onClick={() => remove(entry)}>删除</Button>
          </Tooltip>
        </Space>
      ),
    },
  ];

  return (
    <div className="file-manager">
      {!online && <Alert className="section-gap-small" type="warning" showIcon message="主机当前离线" description="目录浏览和文件操作需要 Agent 在线，主机恢复后请重试。" />}
      <div className="file-toolbar">
        <Breadcrumb
          items={[
            { title: <button type="button" className="breadcrumb-button" onClick={() => setPath(root)}><HomeOutlined /> <span className="mono">{root}</span></button> },
            ...segments.map((segment, index) => ({
              title: (
                <button
                  type="button"
                  className="breadcrumb-button"
                  onClick={() => setPath(joinPath(root, segments.slice(0, index + 1).join(separator)))}
                >
                  {segment}
                </button>
              ),
            })),
          ]}
        />
        <Space wrap>
          <Upload
            showUploadList={false}
            beforeUpload={(file) => {
              setUploading(true);
              api.uploadFile(hostId, joinPath(path, file.name), file)
                .then(() => {
                  message.success(`已上传 ${file.name}`);
                  reload();
                })
                .catch((reason: Error) => message.error(reason.message))
                .finally(() => setUploading(false));
              return false;
            }}
          >
            <Button icon={<CloudUploadOutlined />} loading={uploading}>上传到当前目录</Button>
          </Upload>
          <Button icon={<FolderAddOutlined />} onClick={() => openOperation('mkdir')}>新建目录</Button>
          <Button icon={<ReloadOutlined />} loading={loading} onClick={reload}>刷新</Button>
        </Space>
      </div>
      <PageState
        loading={loading}
        error={error}
        empty={!loading && !error && entries.length === 0}
        emptyDescription="当前目录为空，可以上传文件或新建目录"
        onRetry={reload}
      >
        <Table<FileEntry>
          rowKey={(entry) => entry.path}
          columns={columns}
          dataSource={entries}
          size="middle"
          scroll={{ x: 980 }}
          pagination={{ pageSize: 50, showSizeChanger: true, hideOnSinglePage: true, showTotal: (total) => `共 ${total} 项` }}
          locale={{ emptyText: '当前目录为空' }}
        />
      </PageState>
      <Modal
        title={operation === 'mkdir' ? '新建目录' : '重命名'}
        open={Boolean(operation)}
        onCancel={() => setOperation(undefined)}
        onOk={submitOperation}
        confirmLoading={operationLoading}
        okButtonProps={{ disabled: !name.trim() }}
        okText={operation === 'mkdir' ? '创建目录' : '下一步'}
        cancelText="取消"
      >
        <Space direction="vertical" className="full-width">
          <Typography.Text type="secondary">所在目录：<span className="mono">{path}</span></Typography.Text>
          <Input
            autoFocus
            value={name}
            onChange={(event) => setName(event.target.value)}
            onPressEnter={() => void submitOperation()}
            placeholder={operation === 'mkdir' ? '目录名称，例如 reports' : '新的文件或目录名称'}
            maxLength={255}
          />
          {operation === 'rename' && target && <Typography.Text type="secondary">原路径：<span className="mono">{target.path}</span></Typography.Text>}
        </Space>
      </Modal>
      <FileEditorModal hostId={hostId} path={editingPath} onClose={() => setEditingPath(undefined)} onSaved={reload} />
    </div>
  );
}
