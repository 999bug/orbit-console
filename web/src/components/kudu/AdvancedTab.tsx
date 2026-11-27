import { DeleteOutlined, EditOutlined, ReloadOutlined } from '@ant-design/icons';
import { Alert, App, Button, Card, Checkbox, Descriptions, Input, Modal, Select, Space, Typography } from 'antd';
import { useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { DropPatternModal } from '@/components/kudu/DropPatternModal';
import { apiErrorCode } from '@/lib/api';
import { formatCount } from '@/lib/format';
import {
  createIdempotencyKey, KUDU_OPERATIONS, previewTablePattern, tableDb, tablesInDb,
} from '@/lib/kudu';
import type { KuduTableDetail, KuduTableSummary } from '@/types';

interface AdvancedTabProps {
  detail: KuduTableDetail;
  tables: KuduTableSummary[];
  disabled: boolean;
  busyOperation?: string;
  onRun: (operation: string, payload: unknown, label: string, idempotencyKey?: string) => Promise<unknown>;
  onChanged: (refreshDetail?: boolean) => Promise<void>;
  onDropped: () => void;
}

type DestructiveAction = 'truncate' | 'dropDb' | null;

export function AdvancedTab({ detail, tables, disabled, busyOperation, onRun, onChanged, onDropped }: AdvancedTabProps) {
  const { message } = App.useApp();
  const [destructiveAction, setDestructiveAction] = useState<DestructiveAction>(null);
  const [patternMode, setPatternMode] = useState<'prefix' | 'suffix' | null>(null);
  const [confirmation, setConfirmation] = useState('');
  const [acknowledged, setAcknowledged] = useState(false);
  const [idempotencyKey, setIdempotencyKey] = useState('');
  const [error, setError] = useState<string>();
  const [replicas, setReplicas] = useState(detail.numReplicas ?? 1);
  const [replicaIdempotencyKey, setReplicaIdempotencyKey] = useState(() => createIdempotencyKey('replicas'));
  const [replicaError, setReplicaError] = useState<string>();
  const [replicaCode, setReplicaCode] = useState<string>();
  const systemTable = detail.systemTable === true;
  const db = detail.db || tableDb(detail.name);
  const dbTables = useMemo(() => tablesInDb(tables, db), [db, tables]);
  const target = destructiveAction === 'dropDb' ? db : detail.name;
  const canConfirm = confirmation === target && acknowledged && !disabled && !busyOperation
    && (destructiveAction !== 'dropDb' || dbTables.length > 0);

  const openDestructive = (action: DestructiveAction) => {
    setDestructiveAction(action);
    setConfirmation('');
    setAcknowledged(false);
    setError(undefined);
    setIdempotencyKey(createIdempotencyKey(action ?? 'kudu'));
  };

  const submitDestructive = async () => {
    if (!destructiveAction || !canConfirm) return;
    setError(undefined);
    const operation = destructiveAction === 'truncate' ? KUDU_OPERATIONS.truncate : KUDU_OPERATIONS.tablesDrop;
    const payload = destructiveAction === 'truncate'
      ? { table: detail.name, confirm: target, acknowledge: true }
      : { mode: 'DB', value: target, confirm: target, acknowledge: true };
    try {
      await onRun(operation, payload, destructiveAction === 'truncate' ? '清空表数据' : '删除库', idempotencyKey);
      const dropped = destructiveAction === 'dropDb';
      message.success(destructiveAction === 'truncate' ? '清空任务已完成' : '删库任务已完成');
      setDestructiveAction(null);
      if (dropped) onDropped();
      await onChanged(!dropped);
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '维护任务执行失败';
      setError(text);
      message.error(text);
    }
  };

  const openPattern = (mode: 'prefix' | 'suffix') => {
    setPatternMode(mode);
    setIdempotencyKey(createIdempotencyKey(mode));
  };

  const submitPattern = async (mode: 'prefix' | 'suffix', pattern: string) => {
    try {
      await onRun(KUDU_OPERATIONS.tablesDrop, {
        mode: mode === 'prefix' ? 'PREFIX' : 'SUFFIX',
        value: pattern,
        confirm: pattern,
        acknowledge: true,
      }, mode === 'prefix' ? '按前缀删表' : '按后缀删表', idempotencyKey);
      message.success('批量删表任务已完成');
      setPatternMode(null);
      const dropped = previewTablePattern(tables, mode, pattern).tables.includes(detail.name);
      if (dropped) onDropped();
      await onChanged(!dropped);
    } catch (reason) {
      throw reason;
    }
  };

  const applyReplicas = async () => {
    setReplicaError(undefined);
    setReplicaCode(undefined);
    try {
      await onRun(KUDU_OPERATIONS.replicas, { table: detail.name, replicas }, '修改副本数', replicaIdempotencyKey);
      message.success(`副本数已修改为 ${replicas}`);
      await onChanged();
    } catch (reason) {
      const code = apiErrorCode(reason);
      const text = reason instanceof Error ? reason.message : '修改副本数失败';
      setReplicaCode(code);
      setReplicaError(code === 'UNSUPPORTED'
        ? `UNSUPPORTED：${text}。当前 Kudu Java Client 不支持修改副本数，此请求未执行成功。`
        : text);
      message.error(text);
    }
  };

  return (
    <div className="tab-content kudu-advanced-tab">
      {systemTable && <Alert type="warning" showIcon message="系统表的所有维护与写操作已禁用。" />}
      {detail.impalaManaged && <Alert className="section-gap-small" type="info" showIcon message="该表由 Impala 管理；结构变更后请在 Impala 执行 INVALIDATE METADATA。" />}
      <Descriptions
        className="section-gap-small"
        size="small"
        bordered
        column={{ xs: 1, sm: 2, xl: 3 }}
        items={[
          { key: 'table', label: '当前表', children: <span className="mono path-text">{detail.name}</span> },
          { key: 'db', label: '库 / 前缀', children: <span className="mono">{db}</span> },
          { key: 'replicas', label: '当前副本数', children: detail.numReplicas ?? '—' },
          { key: 'owner', label: 'Owner', children: detail.owner || '—' },
        ]}
      />

      <Card size="small" title="清空表数据" className="kudu-maintenance-card">
        <Typography.Paragraph type="secondary">扫描主键并分批 Delete，可跟踪进度和取消；不会回收磁盘空间，数据不可恢复。</Typography.Paragraph>
        <Button danger icon={<DeleteOutlined />} disabled={disabled || Boolean(busyOperation)} onClick={() => openDestructive('truncate')}>清空表数据…</Button>
      </Card>

      <Card size="small" title="删除库 / 前缀" className="kudu-maintenance-card">
        <Typography.Paragraph type="secondary">
          删除库会删除 <span className="mono">{db}</span> 下的全部表；按前缀或后缀删表会跨库匹配。系统表自动跳过。
        </Typography.Paragraph>
        <Space wrap>
          <Button danger disabled={disabled || Boolean(busyOperation)} onClick={() => openDestructive('dropDb')}>删除库 {db}（{dbTables.length} 张表）…</Button>
          <Button danger disabled={disabled || Boolean(busyOperation)} onClick={() => openPattern('prefix')}>按前缀删表…</Button>
          <Button danger disabled={disabled || Boolean(busyOperation)} onClick={() => openPattern('suffix')}>按后缀删表…</Button>
        </Space>
      </Card>

      <Card size="small" title="修改副本数" className="kudu-maintenance-card">
        <Alert
          type="warning"
          showIcon
          message="当前 Kudu Java Client 不支持通过 API 修改副本数"
          description="入口会实际调用 kudu.table.replicas；服务端返回 UNSUPPORTED 时将原样展示，不会伪装成功。"
        />
        <Space wrap className="section-gap-small">
          <Select
            value={replicas}
            style={{ width: 150 }}
            disabled={disabled || Boolean(busyOperation)}
            onChange={(value) => {
              setReplicas(value);
              setReplicaIdempotencyKey(createIdempotencyKey('replicas'));
              setReplicaError(undefined);
              setReplicaCode(undefined);
            }}
            options={[1, 3, 5, 7].map((value) => ({ value, label: `${value} 副本` }))}
          />
          <Button icon={<EditOutlined />} loading={busyOperation === '修改副本数'} disabled={disabled || Boolean(busyOperation)} onClick={() => void applyReplicas()}>调用 API 应用</Button>
        </Space>
        {(replicaError || replicaCode) && (
          <Alert
            className="section-gap-small"
            type={replicaCode === 'UNSUPPORTED' ? 'warning' : 'error'}
            showIcon
            message={replicaCode === 'UNSUPPORTED' ? '服务端返回 UNSUPPORTED' : '修改副本数失败'}
            description={replicaError}
          />
        )}
      </Card>

      <Modal
        title={destructiveAction === 'dropDb' ? '删除整个库' : '清空表数据'}
        open={Boolean(destructiveAction)}
        onCancel={() => { if (!busyOperation) setDestructiveAction(null); }}
        footer={(
          <Space>
            <Button disabled={Boolean(busyOperation)} onClick={() => setDestructiveAction(null)}>取消</Button>
            <Button danger type="primary" disabled={!canConfirm} loading={Boolean(busyOperation)} onClick={() => void submitDestructive()}>
              {destructiveAction === 'dropDb' ? `永久删除 ${dbTables.length} 张表` : '开始清空'}
            </Button>
          </Space>
        )}
        width={640}
        destroyOnHidden
      >
        <Alert
          type="error"
          showIcon
          message={destructiveAction === 'dropDb'
            ? `将永久删除库 ${db} 下的 ${dbTables.length} 张表及全部数据。`
            : `将永久删除表 ${detail.name} 的全部行。`}
          description="此操作不可恢复，提交后可在任务中心跟踪；浏览器等待超时不代表服务端任务已停止。"
        />
        {destructiveAction === 'dropDb' && (
          <div className="kudu-drop-preview section-gap-small">
            <Typography.Text strong>当前表清单预览</Typography.Text>
            <div className="kudu-drop-preview__list mono">
              {dbTables.map((table) => <div key={table.name}>{table.name}</div>)}
            </div>
            {!dbTables.length && <Typography.Text type="secondary">当前清单没有匹配表，无法提交。</Typography.Text>}
          </div>
        )}
        {error && <Alert className="section-gap-small" type="error" showIcon message={error} description={<Link to="/kudu/jobs">前往任务中心确认任务状态</Link>} />}
        <div className="section-gap-small">
          <Typography.Text strong>请输入 <span className="mono">{target}</span> 确认</Typography.Text>
          <Input className="mono section-gap-small" value={confirmation} placeholder={target} onChange={(event) => setConfirmation(event.target.value)} autoFocus />
        </div>
        <Checkbox checked={acknowledged} onChange={(event) => setAcknowledged(event.target.checked)}>
          我确认已知晓全部数据将永久删除，并同意执行此不可恢复的操作。
        </Checkbox>
      </Modal>

      {patternMode && (
        <DropPatternModal
          mode={patternMode}
          tables={tables}
          busy={Boolean(busyOperation)}
          onClose={() => setPatternMode(null)}
          onSubmit={submitPattern}
        />
      )}
      <div className="kudu-advanced-footer">
        <Button icon={<ReloadOutlined />} disabled={disabled || Boolean(busyOperation)} onClick={() => void onChanged()}>刷新表清单与详情</Button>
        <Typography.Text type="secondary">清空任务按行计数；删库 / 批量删表按表计数。预计表数：{formatCount(dbTables.length)}。</Typography.Text>
      </div>
    </div>
  );
}
