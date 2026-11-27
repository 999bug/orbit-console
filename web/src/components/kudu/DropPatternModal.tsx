import { Alert, App, Button, Checkbox, Input, Modal, Space, Typography } from 'antd';
import { useMemo, useState } from 'react';
import { previewTablePattern } from '@/lib/kudu';
import type { KuduTableSummary } from '@/types';

export interface DropPatternModalProps {
  mode: 'prefix' | 'suffix' | null;
  tables: KuduTableSummary[];
  busy?: boolean;
  onClose: () => void;
  onSubmit: (mode: 'prefix' | 'suffix', pattern: string) => Promise<void>;
}

export function DropPatternModal({ mode, tables, busy, onClose, onSubmit }: DropPatternModalProps) {
  const [pattern, setPattern] = useState('');
  const [confirmation, setConfirmation] = useState('');
  const [acknowledged, setAcknowledged] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();
  const normalized = pattern.trim();
  const preview = useMemo(() => mode ? previewTablePattern(tables, mode, normalized) : { count: 0, tables: [], systemSkipped: 0 }, [mode, normalized, tables]);
  const isPrefix = mode === 'prefix';
  const canSubmit = Boolean(mode) && !busy && preview.count > 0 && confirmation === normalized && acknowledged;

  const submit = async () => {
    if (!mode || !canSubmit) return;
    setError(undefined);
    try {
      await onSubmit(mode, normalized);
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '删除任务提交失败';
      setError(text);
      message.error(text);
    }
  };

  return (
    <Modal
      title={isPrefix ? '按前缀删除表' : '按后缀删除表'}
      open={Boolean(mode)}
      onCancel={() => { if (!busy) onClose(); }}
      footer={(
        <Space>
          <Button disabled={busy} onClick={onClose}>取消</Button>
          <Button danger type="primary" disabled={!canSubmit} loading={busy} onClick={() => void submit()}>
            删除 {preview.count} 张表
          </Button>
        </Space>
      )}
      width={680}
      destroyOnHidden
    >
      <Alert
        type="warning"
        showIcon
        message={`将按完整表名${isPrefix ? '前缀' : '后缀'}匹配并逐张永久删除，匹配不区分大小写；sys.* / kudu.* 系统表自动跳过。`}
        description={<Typography.Text type="secondary">* 和 % 均按字面量字符匹配，不是通配符。删除通过异步任务执行，可在任务中心跟踪。</Typography.Text>}
      />
      <div className="section-gap-small">
        <Typography.Text strong>表名{isPrefix ? '前缀' : '后缀'}</Typography.Text>
        <Input
          className="mono section-gap-small"
          value={pattern}
          placeholder={isPrefix ? '例如 tmp_ 或 db.' : '例如 _bak'}
          onChange={(event) => {
            setPattern(event.target.value);
            setConfirmation('');
            setAcknowledged(false);
            setError(undefined);
          }}
          autoFocus
        />
      </div>
      {error && <Alert className="section-gap-small" type="error" showIcon message={error} />}
      {normalized && (
        <div className="kudu-drop-preview section-gap-small">
          <Typography.Text strong>{preview.count ? `匹配到 ${preview.count} 张可删除表` : '没有匹配的可删除表'}</Typography.Text>
          {preview.systemSkipped > 0 && <Typography.Text type="secondary" className="tiny-text">另有 {preview.systemSkipped} 张系统表命中，已跳过。</Typography.Text>}
          {preview.tables.length > 0 && (
            <div className="kudu-drop-preview__list mono">
              {preview.tables.map((name) => <div key={name}>{name}</div>)}
            </div>
          )}
        </div>
      )}
      {preview.count > 0 && (
        <>
          <div className="section-gap-small">
            <Typography.Text strong>请输入 <span className="mono">{normalized}</span> 确认</Typography.Text>
            <Input className="mono section-gap-small" value={confirmation} placeholder={normalized} onChange={(event) => setConfirmation(event.target.value)} />
          </div>
          <Checkbox checked={acknowledged} onChange={(event) => setAcknowledged(event.target.checked)}>
            我确认上述 {preview.count} 张表及其全部数据将被永久删除，此操作不可恢复。
          </Checkbox>
        </>
      )}
    </Modal>
  );
}
