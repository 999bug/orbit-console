import { Navigate, Outlet, Route, Routes, useLocation } from 'react-router-dom';
import { useAuth } from '@/context/AuthContext';
import { MainLayout } from '@/components/MainLayout';
import { DashboardPage } from '@/pages/DashboardPage';
import { HostsPage } from '@/pages/HostsPage';
import { HostDetailPage } from '@/pages/HostDetailPage';
import { TasksPage } from '@/pages/TasksPage';
import { RunsPage } from '@/pages/RunsPage';
import { AuditPage } from '@/pages/AuditPage';
import { LoginPage } from '@/pages/LoginPage';
import { ClustersPage } from '@/pages/ClustersPage';
import { KuduPage } from '@/pages/KuduPage';
import { KuduComparePage } from '@/pages/KuduComparePage';
import { HdfsPage } from '@/pages/HdfsPage';
import { HivePage } from '@/pages/HivePage';
import { HBasePage } from '@/pages/HBasePage';
import { TestOpsPage } from '@/pages/TestOpsPage';
import { JobsPage } from '@/pages/JobsPage';
import { WorkersPage } from '@/pages/WorkersPage';

function RequireAuth() {
  const { user } = useAuth();
  const location = useLocation();
  if (!user) return <Navigate to="/login" replace state={{ from: `${location.pathname}${location.search}` }} />;
  return <Outlet />;
}

export function AppRoutes() {
  const { loading } = useAuth();
  if (loading) {
    return <div className="app-loading" role="status"><span className="loading-mark" /><span>正在验证登录状态…</span></div>;
  }
  return (
    <Routes>
      <Route path="/login" element={<LoginPage />} />
      <Route element={<RequireAuth />}>
        <Route element={<MainLayout />}>
          <Route index element={<Navigate to="/dashboard" replace />} />
          <Route path="/dashboard" element={<DashboardPage />} />
          <Route path="/hosts" element={<HostsPage />} />
          <Route path="/hosts/:id" element={<HostDetailPage />} />
          <Route path="/clusters" element={<ClustersPage />} />
          <Route path="/workers" element={<WorkersPage />} />
          <Route path="/kudu" element={<KuduPage />} />
          <Route path="/kudu/compare" element={<KuduComparePage />} />
          <Route path="/kudu/jobs" element={<Navigate to="/jobs" replace />} />
          <Route path="/kudu/test-ops" element={<Navigate to="/test-schedules?type=kudu" replace />} />
          <Route path="/hdfs" element={<HdfsPage />} />
          <Route path="/hive" element={<HivePage />} />
          <Route path="/hbase" element={<HBasePage />} />
          <Route path="/test-schedules" element={<TestOpsPage />} />
          <Route path="/jobs" element={<JobsPage />} />
          <Route path="/tasks" element={<TasksPage />} />
          <Route path="/runs" element={<RunsPage />} />
          <Route path="/audit" element={<AuditPage />} />
        </Route>
      </Route>
      <Route path="*" element={<Navigate to="/dashboard" replace />} />
    </Routes>
  );
}
