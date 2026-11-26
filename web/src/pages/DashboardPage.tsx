import { CheckCircleOutlined, ClockCircleOutlined, CloudServerOutlined, CloseCircleOutlined, DisconnectOutlined, ExclamationCircleOutlined, HistoryOutlined, ReloadOutlined, ScheduleOutlined } from '@ant-design/icons';
import { Button, Card, Col, Progress, Row, Space, Typography } from 'antd';
import type { ReactNode } from 'react';
import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { PageState } from '@/components/PageState';
import { RunDetails } from '@/components/RunDetails';
import { RunsTable } from '@/components/RunsTable';
import { api } from '@/lib/api';
import type { DashboardStats, TaskRun } from '@/types';

export function DashboardPage() {
  const [data, setData] = useState<DashboardStats>();
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string>();
  const [selectedRun, setSelectedRun] = useState<TaskRun>();

  const load = useCallback(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.dashboard(controller.signal)
      .then(setData)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) {
          setError(reason instanceof Error ? reason.message : '仪表盘加载失败');
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, []);

  useEffect(() => load(), [load]);

  const onlineRate = data?.hosts_total ? Math.round((data.hosts_online / data.hosts_total) * 100) : 0;
  const metrics: Array<{ label: string; value: number; note: string; icon: ReactNode; tone: string }> = [
    { label: '主机总数', value: data?.hosts_total ?? 0, note: `${data?.hosts_online ?? 0} 在线 · ${data?.hosts_pending ?? 0} 待注册 · ${data?.hosts_offline ?? 0} 离线`, icon: <CloudServerOutlined />, tone: 'blue' },
    { label: '在线主机', value: data?.hosts_online ?? 0, note: `在线率 ${onlineRate}%`, icon: <CheckCircleOutlined />, tone: 'green' },
    { label: '待注册主机', value: data?.hosts_pending ?? 0, note: '等待 Agent 首次连接', icon: <ExclamationCircleOutlined />, tone: 'blue' },
    { label: '离线主机', value: data?.hosts_offline ?? 0, note: '已注册但当前不可达', icon: <DisconnectOutlined />, tone: 'red' },
    { label: '变更任务', value: data?.tasks_total ?? 0, note: `${data?.tasks_enabled ?? 0} 个已启用`, icon: <ScheduleOutlined />, tone: 'blue' },
    { label: '今日运行', value: data?.runs_today ?? 0, note: '按服务端日期统计', icon: <HistoryOutlined />, tone: 'blue' },
    { label: '今日失败', value: data?.runs_failed ?? 0, note: data?.runs_today ? `失败率 ${Math.round((data.runs_failed / data.runs_today) * 100)}%` : '暂无运行', icon: <CloseCircleOutlined />, tone: 'red' },
    { label: '任务启用率', value: data?.tasks_total ? Math.round((data.tasks_enabled / data.tasks_total) * 100) : 0, note: '已启用 / 全部任务', icon: <ClockCircleOutlined />, tone: 'green' },
  ];

  return (
    <div>
      <div className="page-header">
        <div><Typography.Title level={2} className="page-header__title">运行概览</Typography.Title><Typography.Text type="secondary">主机健康、任务规模与今日执行结果</Typography.Text></div>
        <Button icon={<ReloadOutlined />} loading={loading} onClick={load}>刷新数据</Button>
      </div>
      <PageState loading={loading} error={error} onRetry={load} empty={!loading && !data && !error}>
        {data && (
          <>
            <div className="dashboard-rail">
              <span>HOST AVAILABILITY</span>
              <Progress percent={onlineRate} showInfo={false} strokeColor="#3b8b86" trailColor="#d9e5e7" />
              <strong className="mono">{data.hosts_online} / {data.hosts_total}</strong>
            </div>
            <Row gutter={[18, 18]}>
              {metrics.map((metric) => (
                <Col xs={24} sm={12} xl={8} key={metric.label}>
                  <Card className={`metric-card metric-card--${metric.tone}`} variant="borderless">
                    <div className="metric-card__top"><span>{metric.label}</span><span className="metric-card__icon">{metric.icon}</span></div>
                    <div className="metric-card__value mono">{metric.value.toLocaleString('zh-CN')}{metric.label.includes('率') ? <small>%</small> : null}</div>
                    <div className="metric-card__note">{metric.note}</div>
                  </Card>
                </Col>
              ))}
            </Row>
            <Card className="content-card section-gap" title="最近运行" extra={<Link to="/runs">查看全部记录</Link>}>
              {data.recent_runs.length ? (
                <RunsTable runs={data.recent_runs.slice(0, 10)} onView={setSelectedRun} compact />
              ) : (
                <div className="inline-empty"><HistoryOutlined /><span>今天还没有运行记录</span><Link to="/tasks">前往创建或执行任务</Link></div>
              )}
            </Card>
            <Space className="dashboard-shortcuts" wrap>
              <Link to="/hosts">管理主机</Link><span>/</span><Link to="/tasks">配置变更任务</Link><span>/</span><Link to="/audit">查看审计日志</Link>
            </Space>
          </>
        )}
      </PageState>
      <RunDetails runId={selectedRun?.id} initialRun={selectedRun} onClose={() => setSelectedRun(undefined)} />
    </div>
  );
}
