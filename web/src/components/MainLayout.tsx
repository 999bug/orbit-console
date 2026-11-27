import {
  ApiOutlined,
  AuditOutlined,
  CloudServerOutlined,
  ClusterOutlined,
  DashboardOutlined,
  DatabaseOutlined,
  DiffOutlined,
  CodeOutlined,
  ExperimentOutlined,
  HistoryOutlined,
  LogoutOutlined,
  MenuFoldOutlined,
  MenuUnfoldOutlined,
  ScheduleOutlined,
  UnorderedListOutlined,
  UserOutlined,
} from '@ant-design/icons';
import { App, Avatar, Dropdown, Layout, Menu, Space, Typography } from 'antd';
import { useState } from 'react';
import { NavLink, Outlet, useLocation } from 'react-router-dom';
import { useAuth } from '@/context/AuthContext';
import { userInitial } from '@/lib/format';

const { Header, Sider, Content, Footer } = Layout;

const navigation = [
  { key: '/dashboard', icon: <DashboardOutlined />, label: '仪表盘' },
  { key: '/hosts', icon: <CloudServerOutlined />, label: '主机管理' },
  { key: '/clusters', icon: <ClusterOutlined />, label: 'Kudu 集群' },
  { key: '/workers', icon: <CodeOutlined />, label: 'Kudu Worker' },
  { key: '/kudu/compare', icon: <DiffOutlined />, label: '表比对' },
  { key: '/kudu/jobs', icon: <UnorderedListOutlined />, label: '任务中心' },
  { key: '/kudu/test-ops', icon: <ExperimentOutlined />, label: '测试调度' },
  { key: '/kudu', icon: <DatabaseOutlined />, label: 'Kudu 工作台' },
  { key: '/tasks', icon: <ScheduleOutlined />, label: '变更任务' },
  { key: '/runs', icon: <HistoryOutlined />, label: '执行记录' },
  { key: '/audit', icon: <AuditOutlined />, label: '审计日志' },
];

const navigationSections = [
  { label: '工作空间', keys: ['/dashboard', '/hosts'] },
  { label: 'Kudu 操作', keys: ['/kudu', '/kudu/compare', '/kudu/jobs', '/kudu/test-ops'] },
  { label: 'Kudu 管理', keys: ['/clusters', '/workers'] },
  { label: '变更与审计', keys: ['/tasks', '/runs', '/audit'] },
];

const titles: Record<string, string> = {
  '/dashboard': '仪表盘',
  '/hosts': '主机管理',
  '/clusters': 'Kudu 集群',
  '/workers': 'Kudu Worker',
  '/kudu/compare': '表比对',
  '/kudu/jobs': '任务中心',
  '/kudu/test-ops': '测试调度',
  '/kudu': 'Kudu 工作台',
  '/tasks': '变更任务',
  '/runs': '执行记录',
  '/audit': '审计日志',
};

export function MainLayout() {
  const { user, logout } = useAuth();
  const { message } = App.useApp();
  const location = useLocation();
  const [collapsed, setCollapsed] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const rootPath = `/${location.pathname.split('/').filter(Boolean)[0] ?? 'dashboard'}`;
  const activeNavigationKey = navigation.find((item) => (
    location.pathname === item.key || (item.key === '/hosts' && location.pathname.startsWith('/hosts/'))
  ))?.key ?? rootPath;
  const title = rootPath === '/hosts' && location.pathname.includes('/hosts/')
    ? '主机详情'
    : titles[location.pathname] ?? titles[rootPath] ?? '控制台';
  const kicker = rootPath === '/kudu'
    ? `Kudu 操作 / ${title}`
    : rootPath === '/clusters' || rootPath === '/workers'
      ? `Kudu 管理 / ${title}`
      : `控制台 / ${rootPath === '/hosts' ? '主机' : title}`;

  const handleLogout = async () => {
    setLoggingOut(true);
    try {
      await logout();
      message.destroy();
    } catch {
      message.destroy();
      message.warning('服务端退出请求失败，本地登录状态已清除');
    } finally {
      setLoggingOut(false);
    }
  };

  return (
    <Layout className="app-layout">
      <Sider
        theme="dark"
        collapsible
        collapsed={collapsed}
        onCollapse={setCollapsed}
        trigger={null}
        breakpoint="lg"
        onBreakpoint={(broken) => setCollapsed(broken)}
        width={232}
        className="app-sider"
      >
        <NavLink to="/dashboard" className="brand">
          <span className="brand__mark"><ApiOutlined /></span>
          {!collapsed && (
            <span className="brand__text">
              <strong>Orbit Console</strong>
              <small>FILE CHANGE CONTROL</small>
            </span>
          )}
        </NavLink>
        <Menu
          theme="dark"
          mode="inline"
          selectedKeys={[activeNavigationKey]}
          items={navigationSections.map((section) => ({
            type: 'group' as const,
            label: section.label,
            children: section.keys.map((key) => {
              const item = navigation.find((entry) => entry.key === key)!;
              return {
                key: item.key,
                icon: item.icon,
                label: <NavLink to={item.key}>{item.label}</NavLink>,
              };
            }),
          }))}
          className="app-menu"
        />
        <div className="sider-footer">
          <span className="session-indicator" />
          {!collapsed && <span>安全会话 · COOKIE AUTH</span>}
        </div>
      </Sider>
      <Layout className="app-body">
        <Header className="app-topbar">
          <Space size="middle" className="topbar-left">
            <button
              type="button"
              className="sidebar-toggle"
              aria-label={collapsed ? '展开侧边栏' : '收起侧边栏'}
              onClick={() => setCollapsed((value) => !value)}
            >
              {collapsed ? <MenuUnfoldOutlined /> : <MenuFoldOutlined />}
            </button>
            <div>
              <Typography.Text className="topbar-kicker">{kicker}</Typography.Text>
              <Typography.Title level={4} className="topbar-title">{title}</Typography.Title>
            </div>
          </Space>
          <Dropdown
            menu={{
              items: [
                { key: 'user', label: `${user?.username ?? '当前用户'}${user?.role ? ` · ${user.role}` : ''}`, disabled: true },
                { type: 'divider' },
                { key: 'logout', icon: <LogoutOutlined />, label: '退出登录', danger: true },
              ],
              onClick: ({ key }) => key === 'logout' && void handleLogout(),
            }}
            trigger={['click']}
          >
            <button type="button" className="user-trigger" aria-label="用户菜单">
              <Avatar size={32} icon={<UserOutlined />}>{userInitial(user)}</Avatar>
              <span>{user?.username ?? '用户'}</span>
            </button>
          </Dropdown>
        </Header>
        <Content className="app-content">
          <Outlet />
        </Content>
        <Footer className="app-footer">Orbit Console · 文件与大数据平台统一控制</Footer>
      </Layout>
      {loggingOut && <div className="logout-mask" role="status">正在退出…</div>}
    </Layout>
  );
}
