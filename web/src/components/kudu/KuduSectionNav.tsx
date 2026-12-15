import { DatabaseOutlined, DiffOutlined, ExperimentOutlined, UnorderedListOutlined } from '@ant-design/icons';
import { NavLink } from 'react-router-dom';

const items = [
  { to: '/kudu', label: '工作台', icon: <DatabaseOutlined />, end: true },
  { to: '/kudu/compare', label: '表比对', icon: <DiffOutlined /> },
  { to: '/test-schedules?type=kudu', label: '测试调度', icon: <ExperimentOutlined />, end: true },
  { to: '/jobs', label: '任务中心', icon: <UnorderedListOutlined /> },
];

export function KuduSectionNav() {
  return (
    <nav className="kudu-section-nav" aria-label="Kudu 操作导航">
      {items.map((item) => (
        <NavLink
          key={item.to}
          to={item.to}
          end={item.end}
          className={({ isActive }) => `kudu-section-nav__item${isActive ? ' is-active' : ''}`}
        >
          {item.icon}
          <span>{item.label}</span>
        </NavLink>
      ))}
    </nav>
  );
}
