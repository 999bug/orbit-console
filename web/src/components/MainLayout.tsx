import {
  AppstoreOutlined,
  AuditOutlined,
  CloudServerOutlined,
  ClusterOutlined,
  CodeOutlined,
  DashboardOutlined,
  DatabaseOutlined,
  ExperimentOutlined,
  FolderOutlined,
  HistoryOutlined,
  LogoutOutlined,
  MenuFoldOutlined,
  MenuUnfoldOutlined,
  ScheduleOutlined,
  TableOutlined,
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
  { key: '/kudu', icon: <DatabaseOutlined />, label: 'Kudu 工作台' },
  { key: '/hdfs', icon: <FolderOutlined />, label: 'HDFS 文件' },
  { key: '/hive', icon: <TableOutlined />, label: 'Hive 库表' },
  { key: '/hbase', icon: <AppstoreOutlined />, label: 'HBase 表' },
  { key: '/clusters', icon: <ClusterOutlined />, label: '集群管理' },
  { key: '/workers', icon: <CodeOutlined />, label: 'Worker 管理' },
  { key: '/test-schedules', icon: <ExperimentOutlined />, label: '测试调度' },
  { key: '/jobs', icon: <UnorderedListOutlined />, label: '任务中心' },
  { key: '/hosts', icon: <CloudServerOutlined />, label: '主机管理' },
  { key: '/tasks', icon: <ScheduleOutlined />, label: '变更任务' },
  { key: '/runs', icon: <HistoryOutlined />, label: '执行记录' },
  { key: '/audit', icon: <AuditOutlined />, label: '审计日志' },
];

const navigationSections = [
  { label: '概览', keys: ['/dashboard'] },
  { label: '数据源工作台', keys: ['/kudu', '/hdfs', '/hive', '/hbase'] },
  { label: '集群与节点', keys: ['/clusters', '/workers'] },
  { label: '测试与任务', keys: ['/test-schedules', '/jobs'] },
  { label: '主机与变更', keys: ['/hosts', '/tasks', '/runs'] },
  { label: '系统', keys: ['/audit'] },
];

const titles: Record<string, string> = {
  '/dashboard': '仪表盘',
  '/kudu': 'Kudu 工作台',
  '/hdfs': 'HDFS 文件',
  '/hive': 'Hive 库表',
  '/hbase': 'HBase 表',
  '/kudu/compare': '表比对',
  '/clusters': '集群管理',
  '/workers': 'Worker 管理',
  '/test-schedules': '测试调度',
  '/jobs': '任务中心',
  '/hosts': '主机管理',
  '/tasks': '变更任务',
  '/runs': '执行记录',
  '/audit': '审计日志',
};

const sectionLabels: Record<string, string> = {
  '/dashboard': '概览',
  '/kudu': '数据源工作台',
  '/hdfs': '数据源工作台',
  '/hive': '数据源工作台',
  '/hbase': '数据源工作台',
  '/clusters': '集群与节点',
  '/workers': '集群与节点',
  '/test-schedules': '测试与任务',
  '/jobs': '测试与任务',
  '/hosts': '主机与变更',
  '/tasks': '主机与变更',
  '/runs': '主机与变更',
  '/audit': '系统',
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
  const kicker = `${sectionLabels[activeNavigationKey] ?? sectionLabels[rootPath] ?? '控制台'} / ${title}`;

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
          <img className="brand__mark" src="/favicon.svg" alt="" />
          {!collapsed && (
            <span className="brand__text">
              <strong>Orbit Console</strong>
              <small>DATA PLATFORM CONTROL</small>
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
        <Footer className="app-footer">Orbit Console · 主机与大数据平台统一控制台</Footer>
      </Layout>
      {loggingOut && <div className="logout-mask" role="status">正在退出…</div>}
    </Layout>
  );
}
