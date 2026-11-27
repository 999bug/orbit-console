import { CloudServerOutlined, ReloadOutlined, RightOutlined } from '@ant-design/icons';
import { Alert, Button, Card, Select, Space, Tag, Tooltip, Typography } from 'antd';
import { Link } from 'react-router-dom';
import { StatusTag } from '@/components/StatusTag';
import { operationLabel } from '@/lib/kudu';
import type { useKuduTargets } from '@/components/kudu/useKuduTargets';

export function KuduTargetBar({ targets }: { targets: ReturnType<typeof useKuduTargets> }) {
  const ready = targets.clusterId !== undefined && targets.workerId !== undefined && !targets.metadataError;
  return (
    <Card className="content-card kudu-context-card" variant="borderless">
      <div className="kudu-context-heading">
        <div>
          <Typography.Text className="kudu-eyebrow">执行上下文</Typography.Text>
          <Typography.Text strong>所有操作都会下发到所选 Worker</Typography.Text>
        </div>
        <Button
          icon={<ReloadOutlined />}
          aria-label="刷新执行节点"
          loading={targets.metadataLoading}
          disabled={Boolean(targets.busyOperation)}
          onClick={() => void targets.loadMetadata()}
        />
      </div>
      {targets.metadataError && (
        <Alert
          className="section-gap-small"
          type="error"
          showIcon
          message={targets.metadataError}
          action={<Button onClick={() => void targets.loadMetadata()}>重试</Button>}
        />
      )}
      <div className="kudu-context-ribbon">
        <div className="kudu-context-node">
          <Typography.Text type="secondary">源集群</Typography.Text>
          <Select
            aria-label="源 Kudu 集群"
            value={targets.clusterId}
            loading={targets.metadataLoading}
            placeholder="选择已启用集群"
            style={{ width: '100%' }}
            disabled={targets.metadataLoading || !targets.clusters.length || Boolean(targets.busyOperation)}
            onChange={targets.setClusterId}
            options={targets.clusters.map((cluster) => ({ value: cluster.id, label: cluster.name }))}
          />
          {targets.selectedCluster && (
            <Tooltip title={targets.selectedCluster.config.masters}>
              <Typography.Text type="secondary" className="mono tiny-text kudu-context-detail">{targets.selectedCluster.config.masters}</Typography.Text>
            </Tooltip>
          )}
        </div>
        <RightOutlined className="kudu-context-arrow" />
        <div className="kudu-context-node">
          <Typography.Text type="secondary">执行 Worker</Typography.Text>
          <Select
            aria-label="执行 Kudu Worker"
            value={targets.workerId}
            loading={targets.metadataLoading}
            placeholder="选择在线 Worker"
            style={{ width: '100%' }}
            disabled={targets.metadataLoading || !targets.workers.length || Boolean(targets.busyOperation)}
            onChange={targets.setWorkerId}
            options={targets.workers.map((worker) => ({ value: worker.id, label: `${worker.name}${worker.hostname ? ` · ${worker.hostname}` : ''}` }))}
          />
          {targets.selectedWorker && (
            <Typography.Text type="secondary" className="tiny-text kudu-context-detail">
              {targets.selectedWorker.version || '版本未知'} · {targets.selectedWorker.capabilities.join(' / ')}
            </Typography.Text>
          )}
        </div>
        <div className="kudu-context-status">
          <Tag color={ready ? 'success' : 'default'}>{ready ? '可以执行' : '等待选择'}</Tag>
          <Typography.Text type="secondary" className="tiny-text">控制面与 Worker 可跨地域部署，建议 Worker 靠近 Kudu 集群。</Typography.Text>
        </div>
      </div>
      {!targets.metadataLoading && !targets.metadataError && !targets.clusters.length && <Alert className="section-gap-small" type="warning" showIcon message="没有已启用的 Kudu 集群" />}
      {!targets.metadataLoading && !targets.metadataError && !targets.workers.length && <Alert className="section-gap-small" type="warning" showIcon message="没有在线且具备 Kudu 能力的 Worker" />}
      {targets.busyOperation && (
        <Alert
          className="section-gap-small"
          type="info"
          showIcon
          icon={<CloudServerOutlined />}
          message={`${targets.busyOperation}${targets.activeJob ? ` · ${targets.activeJob.id}` : ''}`}
          description={(
            <Space wrap>
              {targets.activeJob && <StatusTag status={targets.activeJob.status} />}
              <Typography.Text type="secondary">任务在服务端继续执行，离开页面不会取消。</Typography.Text>
              <Link to="/kudu/jobs">查看任务中心</Link>
              {targets.activeJob && <Typography.Text type="secondary">{operationLabel(targets.activeJob.operation)}</Typography.Text>}
            </Space>
          )}
        />
      )}
    </Card>
  );
}
