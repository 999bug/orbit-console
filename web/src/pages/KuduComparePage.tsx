import { PlayCircleOutlined, ReloadOutlined } from '@ant-design/icons';
import {
  Alert, App, Button, Card, Col, Descriptions, Input, InputNumber, Row, Segmented, Select, Space,
  Switch, Table, Tag, Typography,
} from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { KuduSectionNav } from '@/components/kudu/KuduSectionNav';
import { KuduTargetBar } from '@/components/kudu/KuduTargetBar';
import { useKuduTargets } from '@/components/kudu/useKuduTargets';
import { StatusTag } from '@/components/StatusTag';
import { api } from '@/lib/api';
import { formatCount, formatElapsedMs } from '@/lib/format';
import {
  createIdempotencyKey, isBatchCompareResult, normalizeCompareResult, tableShortName,
} from '@/lib/kudu';
import type {
  Job, KuduCompareBatchItem, KuduCompareColumnDiff, KuduCompareMode, KuduCompareRequest,
  KuduCompareResult, KuduCompareSample, KuduTableList,
} from '@/types';

function isAbort(reason: unknown): boolean {
  return reason instanceof DOMException && reason.name === 'AbortError';
}

function tableOptions(tableList?: KuduTableList) {
  return (tableList?.dbs ?? []).map((group) => ({
    label: `${group.db}（${group.tableCount}）`,
    options: group.tables.map((table) => ({
      value: table.name,
      label: `${tableShortName(table.name)} · ${formatCount(table.liveRowCount)} 行`,
    })),
  }));
}

function dbOptions(tableList?: KuduTableList) {
  return (tableList?.dbs ?? []).map((group) => ({ value: group.db, label: `${group.db}（${group.tableCount} 张表）` }));
}

function diffKind(kind: string): string {
  return ({ MISSING_IN_RIGHT: '目标缺失', EXTRA_IN_RIGHT: '目标多出', CHANGED: '定义不同' } as Record<string, string>)[kind] ?? kind;
}

function SampleGroup({ title, count, samples }: { title: string; count: number; samples: KuduCompareSample[] }) {
  if (!samples.length) return null;
  return (
    <div className="kudu-compare-samples">
      <Typography.Text strong>{title} · 共 {formatCount(count)} 行，展示前 {samples.length} 条</Typography.Text>
      {samples.map((sample, index) => (
        <pre key={`${sample.key}-${index}`} className="kudu-code-preview">
          {`KEY ${sample.key}\n源  : ${sample.leftRow ?? '—'}\n目标: ${sample.rightRow ?? '—'}`}
        </pre>
      ))}
    </div>
  );
}

export function KuduComparePage() {
  const targets = useKuduTargets();
  const { message } = App.useApp();
  const [mode, setMode] = useState<KuduCompareMode>('table');
  const [rightClusterId, setRightClusterId] = useState<number>();
  const [leftTables, setLeftTables] = useState<KuduTableList>();
  const [rightTables, setRightTables] = useState<KuduTableList>();
  const [leftLoading, setLeftLoading] = useState(false);
  const [rightLoading, setRightLoading] = useState(false);
  const [leftError, setLeftError] = useState<string>();
  const [rightError, setRightError] = useState<string>();
  const [leftTable, setLeftTable] = useState<string>();
  const [rightTable, setRightTable] = useState<string>();
  const [leftDb, setLeftDb] = useState<string>();
  const [rightDb, setRightDb] = useState<string>();
  const [prefix, setPrefix] = useState('rec_');
  const [compareData, setCompareData] = useState(true);
  const [maxRows, setMaxRows] = useState(200000);
  const [sampleLimit, setSampleLimit] = useState(10);
  const [result, setResult] = useState<KuduCompareResult>();
  const [error, setError] = useState<string>();
  const [submittedJob, setSubmittedJob] = useState<Job>();
  const [recovering, setRecovering] = useState(false);
  const running = targets.busyOperation === '表比对';

  useEffect(() => {
    if (rightClusterId === undefined && targets.clusterId !== undefined) setRightClusterId(targets.clusterId);
  }, [rightClusterId, targets.clusterId]);
  useEffect(() => {
    setLeftTable(undefined);
    setLeftDb(undefined);
    setResult(undefined);
  }, [targets.clusterId]);
  useEffect(() => {
    setRightTable(undefined);
    setRightDb(undefined);
    setResult(undefined);
  }, [rightClusterId]);

  const loadTables = useCallback(async () => {
    const leftId = targets.clusterId;
    if (!targets.canOperate || leftId === undefined) {
      setLeftTables(undefined);
      setRightTables(undefined);
      return;
    }
    setLeftLoading(true);
    setRightLoading(false);
    setLeftError(undefined);
    setRightError(undefined);
    try {
      const left = await targets.run<KuduTableList>(leftId, '加载源表清单', 'kudu.tables.list', {});
      setLeftTables(left);
      const leftNames = new Set(left.dbs.flatMap((group) => group.tables.map((table) => table.name)));
      setLeftTable((current) => current && leftNames.has(current) ? current : undefined);
      const leftDbs = new Set(left.dbs.map((group) => group.db));
      setLeftDb((current) => current && leftDbs.has(current) ? current : undefined);
      if (rightClusterId === leftId || rightClusterId === undefined) {
        setRightTables(left);
        setRightTable((current) => current && leftNames.has(current) ? current : undefined);
        setRightDb((current) => current && leftDbs.has(current) ? current : undefined);
      } else {
        setRightLoading(true);
        try {
          const right = await targets.run<KuduTableList>(rightClusterId, '加载目标表清单', 'kudu.tables.list', {});
          setRightTables(right);
          const rightNames = new Set(right.dbs.flatMap((group) => group.tables.map((table) => table.name)));
          setRightDbsSafe(right);
          setRightTable((current) => current && rightNames.has(current) ? current : undefined);
        } catch (reason) {
          if (!isAbort(reason)) {
            setRightError(reason instanceof Error ? reason.message : '目标表清单加载失败');
            setRightTables(undefined);
          }
        } finally {
          setRightLoading(false);
        }
      }
    } catch (reason) {
      if (!isAbort(reason)) {
        setLeftError(reason instanceof Error ? reason.message : '源表清单加载失败');
        setLeftTables(undefined);
      }
    } finally {
      setLeftLoading(false);
    }
  }, [rightClusterId, targets.canOperate, targets.clusterId, targets.run]);

  function setRightDbsSafe(list: KuduTableList) {
    const names = new Set(list.dbs.map((group) => group.db));
    setRightDb((current) => current && names.has(current) ? current : undefined);
  }

  useEffect(() => {
    void loadTables();
  }, [loadTables]);

  const executeCompare = async (override?: { mode: KuduCompareMode; leftTable?: string; rightTable?: string }) => {
    const compareMode = override?.mode ?? mode;
    const sourceTable = override?.leftTable ?? leftTable;
    const targetTable = override?.rightTable ?? rightTable;
    if (!targets.canOperate || targets.clusterId === undefined || rightClusterId === undefined) {
      message.warning('请先选择源集群、目标集群和在线 Worker');
      return;
    }
    if (!Number.isInteger(maxRows) || maxRows < 1 || maxRows > 1000000) {
      message.warning('最大扫描行数需为 1..1000000 的整数');
      return;
    }
    if (!Number.isInteger(sampleLimit) || sampleLimit < 0 || sampleLimit > 50) {
      message.warning('差异样本数需为 0..50 的整数');
      return;
    }
    const request: KuduCompareRequest = {
      mode: compareMode,
      compare_data: compareData,
      max_rows: maxRows,
      sample_limit: sampleLimit,
      target_cluster_id: rightClusterId,
    };
    if (compareMode === 'table') {
      if (!sourceTable || !targetTable) {
        message.warning('请选择源表和目标表');
        return;
      }
      request.left_table = sourceTable;
      request.right_table = targetTable;
    } else {
      if (!leftDb) {
        message.warning('请选择源库');
        return;
      }
      request.left_db = leftDb;
      if (compareMode === 'database') {
        if (!rightDb) {
          message.warning('请选择目标库');
          return;
        }
        request.right_db = rightDb;
      } else {
        if (!prefix.trim()) {
          message.warning('请输入目标库前缀');
          return;
        }
        request.prefix = prefix.trim();
      }
    }
    setError(undefined);
    setResult(undefined);
    setSubmittedJob(undefined);
    try {
      const compareResult = await targets.run<unknown>(targets.clusterId, '表比对', 'kudu.compare.run', request, {
        idempotencyKey: createIdempotencyKey('compare'),
      });
      setResult(normalizeCompareResult(compareResult));
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '表比对失败';
      setError(text);
      const job = targets.timeoutJob(reason);
      if (job) setSubmittedJob(job);
    }
  };

  const recoverResult = async () => {
    if (!submittedJob) return;
    setRecovering(true);
    setError(undefined);
    try {
      const job = await api.job(submittedJob.id);
      setSubmittedJob(job);
      if (['success', 'succeeded', 'completed'].includes(job.status.toLowerCase()) && job.result) {
        setResult(normalizeCompareResult(job.result));
        message.success('已加载比对结果');
      } else if (['failed', 'error', 'timeout'].includes(job.status.toLowerCase())) {
        setError(job.error || '比对任务失败');
      } else {
        message.info('任务仍在运行，请稍后重试');
      }
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : '任务状态加载失败');
    } finally {
      setRecovering(false);
    }
  };

  const canStart = targets.canOperate && rightClusterId !== undefined && !running && (
    mode === 'table' ? Boolean(leftTable && rightTable)
      : mode === 'database' ? Boolean(leftDb && rightDb)
        : Boolean(leftDb && prefix.trim())
  );

  const columnDiffColumns: ColumnsType<KuduCompareColumnDiff> = [
    { title: '差异', key: 'kind', width: 130, render: (_, diff) => diffKind(diff.kind) },
    { title: '列', dataIndex: 'name', render: (name: string) => <span className="mono">{name}</span> },
    { title: '源', dataIndex: 'left', render: (value?: string | null) => <span className="mono">{value || '—'}</span> },
    { title: '目标', dataIndex: 'right', render: (value?: string | null) => <span className="mono">{value || '—'}</span> },
  ];
  const batchColumns: ColumnsType<KuduCompareBatchItem> = [
    { title: '表', key: 'table', width: 150, render: (_, item) => <span className="mono">{tableShortName(item.leftTable || item.rightTable || '')}</span> },
    { title: '源表', dataIndex: 'leftTable', width: 210, render: (value?: string) => <span className="mono tiny-text">{value || '—'}</span> },
    { title: '目标表', dataIndex: 'rightTable', width: 210, render: (value?: string) => <span className="mono tiny-text">{value || '—'}</span> },
    { title: '结果', dataIndex: 'state', width: 140, render: (state: string) => <StatusTag status={state} /> },
    { title: '源行数', dataIndex: 'leftRows', width: 100, align: 'right', render: (value?: number | null) => formatCount(value) },
    { title: '目标行数', dataIndex: 'rightRows', width: 100, align: 'right', render: (value?: number | null) => formatCount(value) },
    { title: '缺失', dataIndex: 'missing', width: 90, align: 'right', render: (value?: number | null) => formatCount(value) },
    { title: '多出', dataIndex: 'extra', width: 90, align: 'right', render: (value?: number | null) => formatCount(value) },
    { title: '不一致', dataIndex: 'mismatch', width: 90, align: 'right', render: (value?: number | null) => formatCount(value) },
    { title: '说明', dataIndex: 'message', width: 220, render: (value?: string) => value || '—' },
    {
      title: '操作',
      key: 'actions',
      width: 90,
      fixed: 'right',
      render: (_, item) => item.leftTable && item.rightTable ? (
        <Button type="link" size="small" disabled={running} onClick={() => {
          setMode('table');
          setLeftTable(item.leftTable);
          setRightTable(item.rightTable);
          setResult(undefined);
          void executeCompare({ mode: 'table', leftTable: item.leftTable, rightTable: item.rightTable });
        }}>单表详情</Button>
      ) : '—',
    },
  ];

  return (
    <div>
      <div className="page-header">
        <div>
          <Typography.Title level={2} className="page-header__title">Kudu 表比对</Typography.Title>
          <Typography.Text type="secondary">跨集群比较表结构与行数据，只读操作；支持单表、按库和按恢复前缀批量比对。</Typography.Text>
        </div>
        <Button icon={<ReloadOutlined />} loading={leftLoading || rightLoading} disabled={running} onClick={() => void loadTables()}>刷新表清单</Button>
      </div>

      <KuduSectionNav />
      <KuduTargetBar targets={targets} />
      <Alert
        className="section-gap-small"
        type="warning"
        showIcon
        message="比对期间请停止并发写入"
        description="这不是一致快照；并发写入可能导致结果自相矛盾。列顺序、encoding、compression、副本数与分区不参与比较。"
      />

      <Card className="content-card section-gap" variant="borderless" title="比对范围">
        <Segmented
          value={mode}
          disabled={running}
          onChange={(value) => { setMode(value as KuduCompareMode); setResult(undefined); setError(undefined); }}
          options={[{ value: 'table', label: '单表' }, { value: 'database', label: '按逻辑库' }, { value: 'prefix', label: '按恢复前缀' }]}
          className="kudu-compare-mode"
        />
        <Row gutter={[20, 20]} className="section-gap-small" align="top">
          <Col xs={24} lg={12}>
            <Card size="small" title="源集群">
              <Space direction="vertical" size="middle" className="full-width">
                <Select
                  value={targets.clusterId}
                  disabled={running || targets.metadataLoading}
                  aria-label="源 Kudu 集群"
                  placeholder="选择源集群"
                  style={{ width: '100%' }}
                  onChange={targets.setClusterId}
                  options={targets.clusters.map((cluster) => ({ value: cluster.id, label: cluster.name }))}
                />
                {mode === 'table' ? (
                  <Select value={leftTable} loading={leftLoading} disabled={running} placeholder="选择源表" style={{ width: '100%' }} options={tableOptions(leftTables)} onChange={setLeftTable} showSearch optionFilterProp="label" />
                ) : (
                  <Select value={leftDb} loading={leftLoading} disabled={running} placeholder="选择源库" style={{ width: '100%' }} options={dbOptions(leftTables)} onChange={setLeftDb} />
                )}
                {leftError && <Alert type="error" showIcon message={leftError} />}
              </Space>
            </Card>
          </Col>
          <Col xs={24} lg={12}>
            <Card size="small" title="目标集群">
              <Space direction="vertical" size="middle" className="full-width">
                <Select
                  value={rightClusterId}
                  disabled={running || targets.metadataLoading}
                  placeholder="选择目标集群"
                  style={{ width: '100%' }}
                  aria-label="目标 Kudu 集群"
                  onChange={setRightClusterId}
                  options={targets.clusters.map((cluster) => ({ value: cluster.id, label: cluster.name }))}
                />
                <Typography.Text type="secondary" className="tiny-text">比对任务由源集群的 Worker 执行。</Typography.Text>
                {mode === 'table' ? (
                  <Select value={rightTable} loading={rightLoading} disabled={running} placeholder="选择目标表" style={{ width: '100%' }} options={tableOptions(rightTables)} onChange={setRightTable} showSearch optionFilterProp="label" />
                ) : mode === 'database' ? (
                  <Select value={rightDb} loading={rightLoading} disabled={running} placeholder="选择目标库" style={{ width: '100%' }} options={dbOptions(rightTables)} onChange={setRightDb} />
                ) : (
                  <>
                    <Input className="mono" value={prefix} disabled={running} placeholder="例如 rec_" onChange={(event) => setPrefix(event.target.value)} addonBefore="目标库前缀" />
                    <Typography.Text type="secondary" className="mono tiny-text">目标库 = {prefix || '—'}{leftDb || '源库'}</Typography.Text>
                  </>
                )}
                {rightError && <Alert type="error" showIcon message={rightError} />}
              </Space>
            </Card>
          </Col>
        </Row>
        <Row gutter={16} align="bottom">
          <Col xs={24} md={5}>
            <Typography.Text type="secondary">比对数据</Typography.Text>
            <div><Switch checked={compareData} disabled={running} onChange={setCompareData} /></div>
          </Col>
          <Col xs={12} md={5}>
            <Typography.Text type="secondary">最大扫描行数 / 单表</Typography.Text>
            <InputNumber value={maxRows} min={1} max={1000000} precision={0} disabled={running} style={{ width: '100%' }} onChange={(value) => setMaxRows(value ?? 200000)} />
          </Col>
          <Col xs={12} md={5}>
            <Typography.Text type="secondary">差异样本数 / 单表</Typography.Text>
            <InputNumber value={sampleLimit} min={0} max={50} precision={0} disabled={running} style={{ width: '100%' }} onChange={(value) => setSampleLimit(value ?? 10)} />
          </Col>
          <Col xs={24} md={9}>
            <Button type="primary" icon={<PlayCircleOutlined />} loading={running} disabled={!canStart} onClick={() => void executeCompare()}>开始比对</Button>
          </Col>
        </Row>
        <Typography.Text type="secondary" className="kudu-partition-note">默认 200,000 行 / 10 条样本；单表最多 1,000,000 行 / 50 条样本。批量模式按表短名配对。</Typography.Text>
      </Card>

      {(error || submittedJob) && (
        <Alert
          className="section-gap-small"
          type={submittedJob && !error ? 'info' : 'error'}
          showIcon
          message={error || `比对任务 ${submittedJob?.id} 已提交`}
          description={(
            <Space wrap>
              {submittedJob && <StatusTag status={submittedJob.status} />}
              <Link to="/kudu/jobs">前往任务中心</Link>
              {submittedJob && <Button size="small" loading={recovering} onClick={() => void recoverResult()}>重新加载结果</Button>}
            </Space>
          )}
        />
      )}

      {result && (
        <Card className="content-card section-gap" variant="borderless" title="比对结果">
          {isBatchCompareResult(result) ? (
            <>
              <Alert type={result.allConsistent ? 'success' : 'error'} showIcon message={result.message || (result.allConsistent ? '全部一致' : '存在差异')} description={`源 ${result.leftClusterName ?? result.leftCluster ?? '—'} · ${result.leftDb ?? '—'} → 目标 ${result.rightClusterName ?? result.rightCluster ?? '—'} · ${result.rightDb ?? '—'}${result.prefix ? `（前缀 ${result.prefix}）` : ''} · ${formatElapsedMs(result.elapsedMs)}`} />
              <Row gutter={[12, 12]} className="section-gap-small">
                <Col xs={12} md={6}><div className="kudu-stat"><span>总表数</span><strong className="mono">{result.totalTables}</strong></div></Col>
                <Col xs={12} md={6}><div className="kudu-stat"><span>一致</span><strong className="mono">{result.consistentTables}</strong></div></Col>
                <Col xs={12} md={6}><div className="kudu-stat"><span>不一致</span><strong className="mono">{result.inconsistentTables}</strong></div></Col>
                <Col xs={12} md={6}><div className="kudu-stat"><span>失败</span><strong className="mono">{result.failedTables}</strong></div></Col>
              </Row>
              <Table<KuduCompareBatchItem>
                rowKey={(item) => `${item.leftTable || ''}|${item.rightTable || ''}`}
                columns={batchColumns}
                dataSource={result.items}
                size="small"
                scroll={{ x: 1450 }}
                pagination={{ pageSize: 20, showSizeChanger: true }}
              />
              <Typography.Text type="secondary" className="kudu-partition-note">批量结果只包含汇总；对差异表点击“单表详情”重新比对以获取行级样本。</Typography.Text>
            </>
          ) : (
            <>
              <Alert type={result.consistent ? 'success' : 'error'} showIcon message={result.message || (result.consistent ? '表结构与数据一致' : '表存在差异')} description={`耗时 ${formatElapsedMs(result.elapsedMs)}`} />
              <Row gutter={[16, 16]} className="section-gap-small">
                <Col xs={24} md={12}>
                  <Descriptions size="small" bordered column={1} title="源表" items={[
                    { key: 'cluster', label: '集群', children: result.left.clusterName ?? String(result.left.clusterId ?? '—') },
                    { key: 'table', label: '表', children: <span className="mono">{result.left.table}</span> },
                    { key: 'rows', label: '行数', children: result.left.exists ? `${formatCount(result.left.rows)} 行` : '不存在' },
                  ]} />
                </Col>
                <Col xs={24} md={12}>
                  <Descriptions size="small" bordered column={1} title="目标表" items={[
                    { key: 'cluster', label: '集群', children: result.right.clusterName ?? String(result.right.clusterId ?? '—') },
                    { key: 'table', label: '表', children: <span className="mono">{result.right.table}</span> },
                    { key: 'rows', label: '行数', children: result.right.exists ? `${formatCount(result.right.rows)} 行` : '不存在' },
                  ]} />
                </Col>
              </Row>
              {!result.left.exists || !result.right.exists ? (
                <Alert className="section-gap-small" type="warning" showIcon message="有一侧表不存在，未进行结构与数据比对。" />
              ) : (
                <>
                  <Typography.Title level={5} className="section-gap-small">表结构</Typography.Title>
                  <Space wrap>
                    <Tag color={result.schemaEqual ? 'success' : 'error'}>{result.schemaEqual ? 'Schema 一致' : 'Schema 不一致'}</Tag>
                    <Tag color={result.primaryKeyEqual ? 'success' : 'error'}>{result.primaryKeyEqual ? '主键一致' : '主键不一致'}</Tag>
                  </Space>
                  {!result.schemaEqual && <Table<KuduCompareColumnDiff> rowKey={(diff) => `${diff.kind}-${diff.name}`} columns={columnDiffColumns} dataSource={result.columnDiffs ?? []} size="small" pagination={false} className="section-gap-small" />}
                  {!result.primaryKeyEqual && <Alert className="section-gap-small" type="warning" showIcon message={`主键顺序不一致：源 ${result.leftPrimaryKey?.join('、') || '—'} / 目标 ${result.rightPrimaryKey?.join('、') || '—'}`} />}
                  <Typography.Title level={5} className="section-gap-small">数据</Typography.Title>
                  {result.data ? (
                    <>
                      <Row gutter={[12, 12]}>
                        <Col xs={12} md={6}><div className="kudu-stat"><span>一致行</span><strong className="mono">{formatCount(result.data.matched)}</strong></div></Col>
                        <Col xs={12} md={6}><div className="kudu-stat"><span>目标缺失</span><strong className="mono">{formatCount(result.data.missing)}</strong></div></Col>
                        <Col xs={12} md={6}><div className="kudu-stat"><span>目标多出</span><strong className="mono">{formatCount(result.data.extra)}</strong></div></Col>
                        <Col xs={12} md={6}><div className="kudu-stat"><span>内容不一致</span><strong className="mono">{formatCount(result.data.mismatch)}</strong></div></Col>
                      </Row>
                      <SampleGroup title="目标缺失（源有目标无）" count={result.data.missing} samples={result.data.missingSamples ?? []} />
                      <SampleGroup title="目标多出（源无目标有）" count={result.data.extra} samples={result.data.extraSamples ?? []} />
                      <SampleGroup title="内容不一致" count={result.data.mismatch} samples={result.data.mismatchSamples ?? []} />
                    </>
                  ) : !result.schemaEqual ? (
                    <Alert type="warning" showIcon message="表结构不一致，已跳过数据比对。" />
                  ) : (
                    <Alert type="info" showIcon message="未比对数据（选项已关闭）。" />
                  )}
                </>
              )}
            </>
          )}
        </Card>
      )}
      {running && !result && (
        <Alert className="section-gap-small" type="info" showIcon message="正在扫描并比对" description={<Link to="/kudu/jobs">可离开页面，在任务中心继续跟踪</Link>} />
      )}
    </div>
  );
}
