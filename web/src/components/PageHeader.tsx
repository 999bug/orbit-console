import { ArrowLeftOutlined } from '@ant-design/icons';
import { Button, Space, Typography } from 'antd';
import { useNavigate } from 'react-router-dom';
import type { ReactNode } from 'react';

interface PageHeaderProps {
  title: string;
  description?: string;
  extra?: ReactNode;
  back?: boolean;
}

export function PageHeader({ title, description, extra, back }: PageHeaderProps) {
  const navigate = useNavigate();
  return (
    <div className="page-header">
      <div className="page-header__main">
        {back && (
          <Button className="page-header__back" type="text" icon={<ArrowLeftOutlined />} onClick={() => navigate(-1)}>
            返回
          </Button>
        )}
        <div>
          <Typography.Title level={2} className="page-header__title">{title}</Typography.Title>
          {description && <Typography.Text type="secondary">{description}</Typography.Text>}
        </div>
      </div>
      {extra && <Space wrap>{extra}</Space>}
    </div>
  );
}
