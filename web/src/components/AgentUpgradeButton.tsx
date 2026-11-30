import { ThunderboltOutlined } from '@ant-design/icons';
import { App, Button } from 'antd';
import { useState } from 'react';
import { api } from '@/lib/api';
import type { Host } from '@/types';

interface AgentUpgradeButtonProps {
  host: Host;
  onUpgraded?: () => void;
  size?: 'small' | 'middle';
  label?: string;
}

export function AgentUpgradeButton({ host, onUpgraded, size = 'small', label = '一键升级' }: AgentUpgradeButtonProps) {
  const { message, modal } = App.useApp();
  const [upgrading, setUpgrading] = useState(false);
  const pending = host.upgrade_state === 'upgrading';

  const upgrade = () => {
    modal.confirm({
      title: `升级「${host.name}」的 Agent？`,
      content: '将通过保存的 SSH 凭据连接目标主机，在后台重新安装当前版本的 Agent 并重启服务。升级期间该主机会短暂离线，请避开正在执行的任务。',
      okText: '开始后台升级',
      cancelText: '取消',
      onOk: async () => {
        setUpgrading(true);
        try {
          await api.upgradeHost(host.id);
          message.success('已提交后台升级，完成状态会自动刷新');
          onUpgraded?.();
        } catch (reason) {
          message.error(reason instanceof Error ? reason.message : 'Agent 升级失败');
          throw reason;
        } finally {
          setUpgrading(false);
        }
      },
    });
  };

  return (
    <Button type="link" size={size} icon={<ThunderboltOutlined />} loading={upgrading || pending} onClick={upgrade}>
      {pending ? '升级中' : label}
    </Button>
  );
}
