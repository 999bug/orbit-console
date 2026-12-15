import { ReloadOutlined } from '@ant-design/icons';
import { Alert, Button, Modal, Select, Space, Typography } from 'antd';
import { useCallback, useEffect, useState } from 'react';
import { api } from '@/lib/api';
import type { Worker } from '@/types';

interface WorkerLogsModalProps {
  worker: Worker;
  onClose: () => void;
}

const LINE_OPTIONS = [100, 200, 500, 1000];

export function WorkerLogsModal({ worker, onClose }: WorkerLogsModalProps) {
  const [lines, setLines] = useState(200);
  const [content, setContent] = useState('');
  const [unit, setUnit] = useState('');
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string>();

  const load = useCallback((requestedLines = lines, signal?: AbortSignal) => {
    setLoading(true);
    setError(undefined);
    api.workerLogs(worker.id, requestedLines, signal)
      .then((result) => {
        setContent(result.content || '');
        setUnit(result.unit || `orbit-console-worker@${worker.id}`);
      })
      .catch((reason: unknown) => {
        if (reason instanceof DOMException && reason.name === 'AbortError') return;
        setError(reason instanceof Error ? reason.message : '日志加载失败');
        setContent('');
      })
      .finally(() => {
        if (!signal?.aborted) setLoading(false);
      });
  }, [lines, worker.id]);

  useEffect(() => {
    const controller = new AbortController();
    load(lines, controller.signal);
    return () => controller.abort();
  }, [load, lines]);

  return (
    <Modal
      title={`Worker 日志 · ${worker.name}`}
      open
      onCancel={onClose}
      footer={null}
      width="min(980px, 96vw)"
      destroyOnHidden
    >
      <Space wrap className="section-gap-small">
        <Typography.Text type="secondary">最近</Typography.Text>
        <Select
          value={lines}
          onChange={setLines}
          options={LINE_OPTIONS.map((value) => ({ value, label: `${value} 行` }))}
          style={{ width: 120 }}
        />
        <Button icon={<ReloadOutlined />} loading={loading} onClick={() => load(lines)}>刷新</Button>
        <Typography.Text type="secondary" className="mono tiny-text">{unit || `orbit-console-worker@${worker.id}`}</Typography.Text>
      </Space>
      {error && (
        <Alert
          className="section-gap-small"
          type="error"
          showIcon
          message="日志读取失败"
          description={error}
          action={<Button size="small" onClick={() => load(lines)}>重试</Button>}
        />
      )}
      <pre
        className="mono"
        style={{
          margin: '12px 0 0',
          padding: 12,
          minHeight: 220,
          maxHeight: '62vh',
          overflow: 'auto',
          fontSize: 12,
          lineHeight: 1.55,
          whiteSpace: 'pre-wrap',
          wordBreak: 'break-word',
          background: '#101418',
          color: '#e6edf3',
          borderRadius: 6,
        }}
      >
        {loading && !content ? '正在读取日志…' : (content || '暂无日志')}
      </pre>
    </Modal>
  );
}
