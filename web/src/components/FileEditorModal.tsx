import { DownloadOutlined, FileTextOutlined, SaveOutlined } from '@ant-design/icons';
import { Alert, Button, Input, Modal, Space, Spin, Typography } from 'antd';
import { useEffect, useState } from 'react';
import { api, decodeBase64 } from '@/lib/api';
import { copyText } from '@/lib/clipboard';
import { formatBytes } from '@/lib/format';
import { App } from 'antd';

const MAX_PREVIEW_BYTES = 1024 * 1024;

interface FileEditorModalProps {
  hostId: number;
  path?: string;
  onClose: () => void;
  onSaved: () => void;
}

export function FileEditorModal({ hostId, path, onClose, onSaved }: FileEditorModalProps) {
  const { message } = App.useApp();
  const [content, setContent] = useState('');
  const [original, setOriginal] = useState('');
  const [hash, setHash] = useState('');
  const [size, setSize] = useState(0);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const [reloadKey, setReloadKey] = useState(0);

  useEffect(() => {
    if (!path) {
      setContent('');
      setOriginal('');
      setHash('');
      setError(undefined);
      return;
    }
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.fileContent(hostId, path, controller.signal)
      .then((result) => {
        if (result.size > MAX_PREVIEW_BYTES) {
          setError(`文件大小为 ${formatBytes(result.size)}，超过 1 MB 文本预览限制。请下载后使用本地编辑器。`);
          return;
        }
        let text: string;
        try {
          text = decodeBase64(result.content_base64);
        } catch {
          throw new Error('NON_UTF8_TEXT');
        }
        setContent(text);
        setOriginal(text);
        setHash(result.hash);
        setSize(result.size);
      })
      .catch((reason: unknown) => {
        if (reason instanceof DOMException && reason.name === 'AbortError') return;
        if (reason instanceof Error && reason.message === 'NON_UTF8_TEXT') {
          setError('该文件不是有效的 UTF-8 文本，无法在线编辑。请下载后处理。');
        } else {
          setError(reason instanceof Error ? reason.message : '文件内容加载失败');
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [hostId, path, reloadKey]);

  const save = async () => {
    if (!path) return;
    setSaving(true);
    try {
      await api.saveFileContent(hostId, path, content, hash);
      setOriginal(content);
      message.success('文件已保存');
      onSaved();
    } catch (reason) {
      message.error(reason instanceof Error ? reason.message : '保存失败；如发生冲突，请重新打开文件');
    } finally {
      setSaving(false);
    }
  };

  const download = () => {
    if (!path) return;
    api.downloadFile(hostId, path)
      .then(() => message.success('下载已开始'))
      .catch((reason: Error) => message.error(reason.message));
  };

  return (
    <Modal
      title={<Space><FileTextOutlined />文本编辑器</Space>}
      open={Boolean(path)}
      onCancel={onClose}
      width="min(960px, 95vw)"
      footer={
        <Space wrap>
          <Button onClick={onClose}>关闭</Button>
          <Button icon={<DownloadOutlined />} onClick={download}>下载文件</Button>
          <Button type="primary" icon={<SaveOutlined />} loading={saving} disabled={loading || Boolean(error) || content === original} onClick={save}>
            保存修改
          </Button>
        </Space>
      }
    >
      {path && (
        <Space direction="vertical" size="middle" className="full-width">
          <Alert
            type="info"
            showIcon={false}
            message={<span className="mono path-text">{path}</span>}
            description={`UTF-8 文本 · ${formatBytes(size)} · 保存时校验 expected_hash，避免覆盖他人的修改`}
          />
          {loading ? (
            <div className="editor-loading"><Spin size="large" /><Typography.Text type="secondary">正在读取文件…</Typography.Text></div>
          ) : error ? (
            <Alert type="warning" showIcon message="无法预览或编辑" description={error} action={<Button onClick={() => setReloadKey((value) => value + 1)}>重试</Button>} />
          ) : (
            <>
              <Input.TextArea
                value={content}
                onChange={(event) => setContent(event.target.value)}
                rows={22}
                className="code-editor file-code-editor"
                spellCheck={false}
                aria-label="文件内容"
              />
              <Space wrap>
                <Typography.Text type="secondary">SHA-256：</Typography.Text>
                <Typography.Text copyable={{ text: hash }} className="mono hash-text">{hash || '计算中'}</Typography.Text>
                <Button size="small" onClick={() => void copyText(content).then(() => message.success('内容已复制')).catch((reason: Error) => message.error(reason.message))}>复制内容</Button>
              </Space>
            </>
          )}
        </Space>
      )}
    </Modal>
  );
}
