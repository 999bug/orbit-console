import { Button, Result, Spin, Empty } from 'antd';
import type { ReactNode } from 'react';
import { ReloadOutlined } from '@ant-design/icons';

interface PageStateProps {
  loading?: boolean;
  error?: string;
  empty?: boolean;
  emptyDescription?: string;
  onRetry?: () => void;
  children: ReactNode;
}

export function PageState({
  loading = false,
  error,
  empty = false,
  emptyDescription = '暂无数据',
  onRetry,
  children,
}: PageStateProps) {
  if (loading) {
    return (
      <div className="page-state" role="status" aria-label="正在加载">
        <Spin size="large" />
        <span>正在加载数据…</span>
      </div>
    );
  }
  if (error) {
    return (
      <Result
        status="warning"
        title="数据加载失败"
        subTitle={error}
        extra={
          onRetry ? (
            <Button type="primary" icon={<ReloadOutlined />} onClick={onRetry}>
              重新加载
            </Button>
          ) : undefined
        }
      />
    );
  }
  if (empty) {
    return (
      <div className="page-state">
        <Empty image={Empty.PRESENTED_IMAGE_SIMPLE} description={emptyDescription} />
      </div>
    );
  }
  return <>{children}</>;
}
