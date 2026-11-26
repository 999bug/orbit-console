import { Tag } from 'antd';
import { statusColor, statusLabel } from '@/lib/format';

export function StatusTag({ status }: { status: string }) {
  return <Tag color={statusColor(status)}>{statusLabel(status)}</Tag>;
}
