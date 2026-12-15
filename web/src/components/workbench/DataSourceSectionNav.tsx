import { DatabaseOutlined, DiffOutlined, ExperimentOutlined, UnorderedListOutlined } from '@ant-design/icons';
import { NavLink, useLocation } from 'react-router-dom';
import type { ClusterType } from '@/types';

const labels: Record<ClusterType, string> = {
  kudu: 'Kudu',
  hdfs: 'HDFS',
  hive: 'Hive',
  hbase: 'HBase',
};

export function DataSourceSectionNav({ type }: { type: ClusterType }) {
  const location = useLocation();
  const workbenchPath = type === 'kudu' ? '/kudu' : `/${type}`;
  const testPath = `/test-schedules?type=${type}`;
  const isTestActive = location.pathname === '/test-schedules'
    && (new URLSearchParams(location.search).get('type') ?? 'hdfs') === type;
  const items: { to: string; label: string; icon: React.ReactNode; active?: boolean; end?: boolean }[] = [
    { to: workbenchPath, label: `${labels[type]} 工作台`, icon: <DatabaseOutlined />, end: true },
  ];
  if (type === 'kudu') {
    items.push({ to: '/kudu/compare', label: '表比对', icon: <DiffOutlined /> });
  }
  items.push(
    { to: testPath, label: '测试调度', icon: <ExperimentOutlined />, active: isTestActive },
    { to: '/jobs', label: '任务中心', icon: <UnorderedListOutlined /> },
  );
  return (
    <nav className="kudu-section-nav" aria-label={`${labels[type]} 操作导航`}>
      {items.map((item) => (
        <NavLink
          key={item.to}
          to={item.to}
          end={item.end}
          className={({ isActive }) => `kudu-section-nav__item${(item.active ?? isActive) ? ' is-active' : ''}`}
        >
          {item.icon}
          <span>{item.label}</span>
        </NavLink>
      ))}
    </nav>
  );
}
