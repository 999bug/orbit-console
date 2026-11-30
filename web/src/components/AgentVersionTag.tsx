import { Tag } from 'antd';

export type AgentVersionState = 'latest' | 'outdated' | 'unknown';

export function agentVersionState(agentVersion?: string, serverVersion?: string): AgentVersionState {
  if (!serverVersion || serverVersion === 'dev') return 'unknown';
  if (!agentVersion || agentVersion === 'dev') return 'outdated';
  return agentVersion === serverVersion ? 'latest' : 'outdated';
}

interface AgentVersionTagProps {
  agentVersion?: string;
  serverVersion?: string;
}

export function AgentVersionTag({ agentVersion, serverVersion }: AgentVersionTagProps) {
  const state = agentVersionState(agentVersion, serverVersion);
  if (state === 'latest') return <Tag color="success">最新</Tag>;
  if (state === 'outdated') return <Tag color="warning">待升级</Tag>;
  return null;
}
