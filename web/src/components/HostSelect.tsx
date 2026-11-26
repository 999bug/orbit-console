import { Select } from 'antd';
import { useEffect, useState } from 'react';
import { api } from '@/lib/api';
import type { Host } from '@/types';

interface HostSelectProps {
  value?: number;
  onChange?: (value?: number) => void;
  allowClear?: boolean;
  placeholder?: string;
  style?: React.CSSProperties;
}

export function HostSelect({
  value,
  onChange,
  allowClear = true,
  placeholder = '全部主机',
  style,
}: HostSelectProps) {
  const [hosts, setHosts] = useState<Host[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string>();

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    api
      .hosts(controller.signal)
      .then(setHosts)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) {
          setError(reason instanceof Error ? reason.message : '主机加载失败');
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, []);

  return (
    <Select
      showSearch
      allowClear={allowClear}
      loading={loading}
      status={error ? 'error' : undefined}
      value={value}
      onChange={onChange}
      placeholder={placeholder}
      optionFilterProp="label"
      options={hosts.map((host) => ({ value: host.id, label: host.name }))}
      style={{ minWidth: 190, ...style }}
      notFoundContent={error ?? '暂无主机'}
    />
  );
}
