import { ApiOutlined, ArrowRightOutlined, LockOutlined, SafetyCertificateOutlined, UserOutlined } from '@ant-design/icons';
import { Alert, Button, Card, Form, Input, Typography } from 'antd';
import { useState } from 'react';
import { Navigate, useLocation, useNavigate } from 'react-router-dom';
import { useAuth } from '@/context/AuthContext';

export function LoginPage() {
  const { user, login } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string>();
  const from = (location.state as { from?: string } | null)?.from ?? '/dashboard';

  if (user) return <Navigate to={from} replace />;

  const submit = async (values: { username: string; password: string }) => {
    setSubmitting(true);
    setError(undefined);
    try {
      await login(values.username.trim(), values.password);
      navigate(from, { replace: true });
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : '登录失败，请检查用户名和密码');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="login-page">
      <section className="login-story" aria-label="产品介绍">
        <div className="login-brand"><span className="brand__mark"><ApiOutlined /></span><span>Orbit Console<small>CONTROL PLANE</small></span></div>
        <div className="login-story__content">
          <Typography.Text className="login-eyebrow">LINUX FILE OPERATIONS / CONTROLLED</Typography.Text>
          <Typography.Title>让每一次文件变更，<br />都有计划、有边界、<br /><span>有迹可循。</span></Typography.Title>
          <Typography.Paragraph>面向受控文件变更的 Agent 调度台。集中管理主机、任务与执行结果，不开放任意 Shell 命令。</Typography.Paragraph>
          <div className="change-flow" aria-label="变更流程">
            {[
              ['01', '编排', '限定根目录与执行步骤'],
              ['02', '执行', '预演、限额与失败策略'],
              ['03', '追溯', '运行统计与审计日志'],
            ].map(([number, title, text]) => (
              <div className="change-flow__item" key={number}>
                <span className="change-flow__number">{number}</span>
                <div><strong>{title}</strong><span>{text}</span></div>
                <ArrowRightOutlined />
              </div>
            ))}
          </div>
        </div>
        <div className="login-story__footer"><SafetyCertificateOutlined /> COOKIE 会话 · 路径边界 · 完整审计</div>
      </section>
      <section className="login-panel">
        <Card className="login-card" variant="borderless">
          <div className="login-card__heading">
            <Typography.Title level={2}>登录控制台</Typography.Title>
            <Typography.Text type="secondary">使用管理员账号继续</Typography.Text>
          </div>
          {error && <Alert className="section-gap" type="error" showIcon message="无法登录" description={error} />}
          <Form layout="vertical" onFinish={submit} requiredMark={false} size="large">
            <Form.Item name="username" label="用户名" rules={[{ required: true, message: '请输入用户名' }]}>
              <Input prefix={<UserOutlined />} placeholder="请输入用户名" autoComplete="username" autoFocus />
            </Form.Item>
            <Form.Item name="password" label="密码" rules={[{ required: true, message: '请输入密码' }]}>
              <Input.Password prefix={<LockOutlined />} placeholder="请输入密码" autoComplete="current-password" />
            </Form.Item>
            <Button type="primary" htmlType="submit" block loading={submitting}>登录</Button>
          </Form>
          <div className="login-security"><LockOutlined /> 登录状态由服务端 Cookie 验证</div>
        </Card>
        <Typography.Text type="secondary" className="login-version">ORBIT CONSOLE · MANAGEMENT MVP</Typography.Text>
      </section>
    </main>
  );
}
