import { Alert, Col, Empty, Row, Table, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { formatCount, kuduCellDisplay } from '@/lib/format';
import type { KuduHashPartition, KuduRangeBound, KuduTableDetail } from '@/types';

function PartitionCell({ value, type }: { value: unknown; type?: string }) {
  if (value === null || value === undefined) return <Typography.Text type="secondary">无界</Typography.Text>;
  const display = kuduCellDisplay(value, type);
  return <Typography.Text className={display.numeric ? 'mono' : undefined} ellipsis={{ tooltip: display.title }} title={display.title}>{display.text}</Typography.Text>;
}

export function PartitionTab({ detail }: { detail: KuduTableDetail }) {
  const partition = detail.partition;
  const hashPartitions = partition?.hashPartitions ?? [];
  const rangeColumns = partition?.rangeColumns ?? [];
  const rangeBounds = partition?.rangeBounds;
  const columnMap = new Map(detail.columns.map((column) => [column.name, column]));
  const hashColumns: ColumnsType<KuduHashPartition> = [
    { title: '#', key: 'index', width: 60, render: (_, __, index) => index + 1 },
    { title: 'Hash 分区列', dataIndex: 'columns', render: (columns: string[]) => <span className="mono">{columns.join(', ')}</span> },
    { title: 'Buckets', dataIndex: 'buckets', width: 110, align: 'right', render: (value: number) => formatCount(value) },
    { title: 'Seed', dataIndex: 'seed', width: 110, align: 'right', render: (value?: number) => value ?? '—' },
  ];
  const rangeColumnsTable: ColumnsType<KuduRangeBound> = [
    { title: '#', key: 'index', width: 60, render: (_, __, index) => index + 1 },
    ...rangeColumns.map((column) => ({
      title: `${column} 下界`,
      key: `lower-${column}`,
      render: (_: KuduRangeBound, bound: KuduRangeBound) => <PartitionCell value={bound.lower?.[column]} type={columnMap.get(column)?.type} />,
    })),
    ...rangeColumns.map((column) => ({
      title: `${column} 上界`,
      key: `upper-${column}`,
      render: (_: KuduRangeBound, bound: KuduRangeBound) => <PartitionCell value={bound.upper?.[column]} type={columnMap.get(column)?.type} />,
    })),
  ];

  return (
    <div className="tab-content">
      <Row gutter={[16, 16]} className="kudu-stat-strip">
        <Col xs={12} md={6}><div className="kudu-stat"><span>Hash 分区组</span><strong className="mono">{hashPartitions.length}</strong></div></Col>
        <Col xs={12} md={6}><div className="kudu-stat"><span>Range 分区列</span><strong className="mono tiny-text">{rangeColumns.join(', ') || '无'}</strong></div></Col>
        <Col xs={12} md={6}><div className="kudu-stat"><span>Range 分区数</span><strong className="mono">{rangeBounds ? rangeBounds.length : '—'}</strong></div></Col>
        <Col xs={12} md={6}><div className="kudu-stat"><span>Tablet（推算）</span><strong className="mono">{formatCount(partition?.estimatedTablets)}</strong></div></Col>
      </Row>
      <div className="kudu-partition-section">
        <Typography.Title level={5}>Hash 分区</Typography.Title>
        <Table<KuduHashPartition>
          rowKey={(_, index) => String(index)}
          columns={hashColumns}
          dataSource={hashPartitions}
          size="small"
          pagination={false}
          locale={{ emptyText: '没有 Hash 分区，整表按 Range 或单分区组织。' }}
        />
      </div>
      <div className="kudu-partition-section">
        <Typography.Title level={5}>Range 分区边界</Typography.Title>
        <Typography.Text type="secondary" className="kudu-partition-note">下界包含、上界不包含；客户端不暴露 bound 类型时按 Kudu 默认语义展示。</Typography.Text>
        {rangeBounds === null ? (
          <Alert className="section-gap-small" type="warning" showIcon message="当前 Kudu Client 无法读取已有表的 Range 分区边界（rangeBounds=null），仅能展示分区列。" />
        ) : rangeBounds && rangeBounds.length ? (
          <Table<KuduRangeBound>
            rowKey={(_, index) => String(index)}
            columns={rangeColumnsTable}
            dataSource={rangeBounds}
            size="small"
            scroll={{ x: Math.max(680, rangeColumns.length * 260 + 60) }}
            pagination={false}
          />
        ) : (
          <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={rangeColumns.length ? '没有读取到 Range 分区边界。' : '该表没有使用 Range 分区。'} />
        )}
      </div>
    </div>
  );
}
