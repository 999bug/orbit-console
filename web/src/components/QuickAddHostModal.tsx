import { KeyOutlined, ReloadOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { Alert, App, Button, Checkbox, Form, Input, InputNumber, Modal, Select, Space, Typography } from 'antd';
import { useCallback, useEffect, useState } from 'react';
import { api } from '@/lib/api';
import { PLATFORM_OPTIONS, platformLabel } from '@/lib/datasource';
import type { QuickAddHostInput, QuickAddHostResult, SSHCredential } from '@/types';

export interface QuickAddInstallDraft {
  host: QuickAddHostResult['host'];
  credentialId: number;
  address: string;
  port: number;
  testResult: QuickAddHostResult['ssh_test'];
}

interface QuickAddHostModalProps {
  open: boolean;
  onClose: () => void;
  onManageCredentials?: () => void;
  onCompleted: (result: QuickAddHostResult) => void;
}

interface QuickAddFormValues {
  credential_id: number | 'manual';
  address: string;
  port: number;
  username?: string;
  password?: string;
  sudo_password?: string;
  name?: string;
  allowed_roots: string[];
  deploy_worker?: boolean;
  platform?: string;
}

function QuickAddForm({ onClose, onManageCredentials, onCompleted }: Omit<QuickAddHostModalProps, 'open'>) {
  const [form] = Form.useForm<QuickAddFormValues>();
  const [credentials, setCredentials] = useState<SSHCredential[]>([]);
  const [loading, setLoading] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();
  const credentialValue = Form.useWatch('credential_id', form);
  const deployWorker = Form.useWatch('deploy_worker', form);
  const manual = credentialValue === 'manual' || credentialValue === undefined;

  const loadCredentials = useCallback(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.sshCredentials(controller.signal)
      .then((items) => {
        setCredentials(items);
        const current = form.getFieldValue('credential_id');
        if (current === undefined) {
          if (items[0]) form.setFieldsValue({ credential_id: items[0].id, port: items[0].port });
          else form.setFieldsValue({ credential_id: 'manual', port: 22 });
        }
      })
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) {
          setError(reason instanceof Error ? reason.message : 'SSH 凭据加载失败');
          if (form.getFieldValue('credential_id') === undefined) form.setFieldsValue({ credential_id: 'manual', port: 22 });
        }
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [form]);

  useEffect(() => loadCredentials(), [loadCredentials]);

  const submit = async (values: QuickAddFormValues) => {
    setSubmitting(true);
    setError(undefined);
    const input: QuickAddHostInput = {
      name: values.name?.trim() ?? '',
      description: '',
      allowed_roots: values.allowed_roots.map((root) => root.trim()).filter(Boolean),
      address: values.address.trim(),
      port: Number(values.port) || 22,
      install_agent: true,
      install_root: '/opt/orbit-console',
      deploy_worker: Boolean(values.deploy_worker),
      platform: values.deploy_worker ? values.platform || 'apache' : undefined,
      changes_confirmed: true,
    };
    if (values.credential_id === 'manual') {
      input.username = values.username?.trim() ?? '';
      input.password = values.password ?? '';
      input.sudo_password = values.sudo_password ?? '';
    } else {
      input.credential_id = Number(values.credential_id);
    }
    try {
      const result = await api.quickAddHost(input);
      const workerHint = result.worker ? `，Worker「${result.worker.name}」正在后台部署` : '';
      message.success(`主机已添加并安装 Agent${workerHint}`);
      onCompleted(result);
      onClose();
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '一键添加失败';
      setError(text);
      message.error(text);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Form
      form={form}
      layout="vertical"
      initialValues={{ port: 22, allowed_roots: ['/srv/data'], deploy_worker: false, platform: 'apache' }}
      onFinish={submit}
      requiredMark="optional"
    >
      <Alert
        type="info"
        showIcon
        message="验证 SSH 后自动创建主机、安装 Agent（可选同时部署 Worker）"
        description="点击一次即可完成：验证 SSH → 创建主机记录 → 安装 Agent；勾选“同时部署 Worker”后会继续按所选平台在后台部署 Worker。"
      />
      {error && <Alert className="section-gap" type="error" showIcon message="添加未完成" description={error} />}
      <div className="form-section-title section-gap">SSH 连接</div>
      <Form.Item name="credential_id" label="认证方式" extra="可直接填写 SSH 密码，也可选择已保存凭据。">
        <Select
          loading={loading}
          placeholder={loading ? '正在加载凭据…' : '选择认证方式'}
          notFoundContent={!loading && !error ? <div className="inline-empty"><KeyOutlined /><span>还没有可用凭据</span><Button type="link" onClick={onManageCredentials}>管理 SSH 凭据</Button></div> : undefined}
          options={[
            { value: 'manual', label: '手动输入用户名和密码' },
            ...credentials.map((credential) => ({ value: credential.id, label: `${credential.name} · ${credential.username}@:${credential.port}` })),
          ]}
          onChange={(value: number | 'manual') => {
            if (typeof value === 'number') {
              const credential = credentials.find((item) => item.id === value);
              if (credential) form.setFieldsValue({ port: credential.port });
            }
          }}
        />
      </Form.Item>
      {manual && (
        <div className="form-grid two-columns">
          <Form.Item name="username" label="SSH 用户名" rules={[{ required: true, whitespace: true, message: '请输入 SSH 用户名' }]}>
            <Input placeholder="root" maxLength={200} />
          </Form.Item>
          <Form.Item name="sudo_password" label="sudo 密码" extra="免密 sudo 可留空">
            <Input.Password placeholder="可选" autoComplete="new-password" />
          </Form.Item>
          <Form.Item name="password" label="SSH 密码" rules={[{ required: true, message: '请输入 SSH 密码' }]} style={{ gridColumn: '1 / -1' }}>
            <Input.Password placeholder="请输入 SSH 密码" autoComplete="new-password" />
          </Form.Item>
        </div>
      )}
      <div className="form-grid two-columns">
        <Form.Item name="address" label="SSH 地址" rules={[{ required: true, whitespace: true, message: '请输入 IP 或域名' }]}>
          <Input placeholder="192.168.1.10" maxLength={255} />
        </Form.Item>
        <Form.Item name="port" label="SSH 端口" rules={[{ required: true }]}>
          <InputNumber min={1} max={65535} className="full-width" />
        </Form.Item>
      </div>
      <div className="form-section-title">主机信息与保护目录</div>
      <Form.Item name="name" label="主机名称" extra="留空时使用 SSH 返回的主机名">
        <Input placeholder="可选，例如：backup-source-01" maxLength={100} />
      </Form.Item>
      <Form.Item name="allowed_roots" label="允许访问的根目录" rules={[{ required: true, message: '请至少配置一个保护目录' }]} extra="Agent 只能在这些绝对路径内执行文件操作；输入后按回车添加。">
        <Select mode="tags" tokenSeparators={[',']} placeholder="/srv/data 或 /opt" options={['/srv/data', '/opt', '/data'].map((value) => ({ value }))} />
      </Form.Item>
      <div className="form-section-title">可选组件</div>
      <Form.Item name="deploy_worker" valuePropName="checked">
        <Checkbox>同时部署 Worker（用于 Kudu / HDFS / Hive / HBase 测试）</Checkbox>
      </Form.Item>
      {deployWorker && (
        <>
          <Form.Item name="platform" label="Worker 平台" rules={[{ required: true, message: '请选择平台' }]} extra="需与待连接集群的平台一致；目标主机需预装 Java 17 或 21。">
            <Select options={PLATFORM_OPTIONS.map((item) => ({ value: item.value, label: item.label }))} />
          </Form.Item>
          <Alert
            className="section-gap-small"
            type="warning"
            showIcon
            message={`安装 Agent 后将自动部署 ${platformLabel(form.getFieldValue('platform') || 'apache')} Worker`}
            description="Worker 将在后台下载对应平台 JAR 并注册，进度可在 Worker 管理页查看。"
          />
        </>
      )}
      <Alert
        className="section-gap"
        type="warning"
        showIcon
        message="将在目标主机执行安装"
        description="创建 orbit-console 和 orbit-worker 系统账号，配置允许目录 ACL、systemd 服务与 Worker 目录；不会安装系统软件包，也不会修改 SSH 或防火墙配置。"
      />
      <div className="modal-actions">
        <Space>
          <Button onClick={onClose} disabled={submitting}>取消</Button>
          <Button icon={<ReloadOutlined />} loading={loading} onClick={() => loadCredentials()} disabled={submitting}>刷新凭据</Button>
        </Space>
        <Button type="primary" icon={<ThunderboltOutlined />} htmlType="submit" loading={submitting}>验证并自动安装</Button>
      </div>
      <Typography.Paragraph type="secondary" className="form-tip">主机创建后可继续在主机管理页编辑描述和目录，在 Worker 管理页查看日志或重新部署。</Typography.Paragraph>
    </Form>
  );
}

export function QuickAddHostModal(props: QuickAddHostModalProps) {
  return (
    <Modal title="一键添加主机" open={props.open} onCancel={props.onClose} footer={null} width={680} destroyOnHidden>
      {props.open && <QuickAddForm {...props} />}
    </Modal>
  );
}
